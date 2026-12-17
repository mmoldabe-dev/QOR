package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// testProvider оборачивает FakePaymentProvider и позволяет ломать отдельные вызовы.
type testProvider struct {
	*walletfake.Provider
	failRegister atomic.Bool
	failAddress  atomic.Bool
	// unstableAddress: каждый вызов MemberAddress возвращает новый адрес.
	unstableAddress atomic.Bool
	addressCalls    atomic.Int64
	// script, если задан, заменяет поток провайдера: отдаются только его события после курсора.
	script []walletdomain.TransactionEvent
	// dropAfter > 0: первый поток закрывается после стольких событий.
	dropAfter int

	mu      sync.Mutex
	cursors []string
}

func (p *testProvider) RegisterFundWallet(ctx context.Context, req walletdomain.RegisterFundWalletRequest) (walletdomain.FundWallet, error) {
	if p.failRegister.Load() {
		return walletdomain.FundWallet{}, errors.New("zcash-svc is down")
	}
	return p.Provider.RegisterFundWallet(ctx, req)
}

func (p *testProvider) MemberAddress(ctx context.Context, fundID, memberID string) (string, error) {
	n := p.addressCalls.Add(1)
	if p.failAddress.Load() {
		return "", errors.New("zcash-svc is down")
	}
	if p.unstableAddress.Load() {
		return fmt.Sprintf("utest1unstable%d", n), nil
	}
	return p.Provider.MemberAddress(ctx, fundID, memberID)
}

func (p *testProvider) WatchTransactions(ctx context.Context, after string) (<-chan walletdomain.TransactionEvent, error) {
	p.mu.Lock()
	p.cursors = append(p.cursors, after)
	first := len(p.cursors) == 1
	p.mu.Unlock()

	if p.script != nil {
		return p.scripted(ctx, after), nil
	}
	inner, err := p.Provider.WatchTransactions(ctx, after)
	if err != nil || !first || p.dropAfter == 0 {
		return inner, err
	}
	// Обрыв потока посреди работы: после dropAfter событий канал закрывается, ctx жив.
	cut, cancel := context.WithCancel(ctx)
	out := make(chan walletdomain.TransactionEvent)
	go func() {
		defer close(out)
		defer cancel()
		for range p.dropAfter {
			select {
			case event, ok := <-inner:
				if !ok {
					return
				}
				select {
				case out <- event:
				case <-cut.Done():
					return
				}
			case <-cut.Done():
				return
			}
		}
	}()
	return out, nil
}

func (p *testProvider) scripted(ctx context.Context, after string) <-chan walletdomain.TransactionEvent {
	out := make(chan walletdomain.TransactionEvent)
	go func() {
		defer close(out)
		for _, event := range p.script {
			if event.Cursor <= after {
				continue
			}
			select {
			case out <- event:
			case <-ctx.Done():
				return
			}
		}
		<-ctx.Done()
	}()
	return out
}

func (p *testProvider) watchCursors() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.cursors...)
}

type fixture struct {
	t        *testing.T
	svc      *services.Services
	provider *testProvider
	fundID   uuid.UUID
	owner    uuid.UUID // пользователи
	alice    uuid.UUID
	ownerMem uuid.UUID // участники фонда
	aliceMem uuid.UUID
	events   int // сколько событий отдано провайдером
}

var groupPackage = []byte("group-package-1")

// newFixture создаёт фонд из двух участников без зарегистрированного кошелька.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	provider := &testProvider{Provider: walletfake.New()}
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), provider)
	if err != nil {
		t.Fatal(err)
	}
	svc.Watcher.Logger, svc.Wallet.Logger = quiet, quiet
	svc.Watcher.BackoffMin, svc.Watcher.BackoffMax = 5*time.Millisecond, 20*time.Millisecond
	svc.Watcher.OnDeposit = nil
	f := &fixture{t: t, svc: svc, provider: provider}
	f.owner = f.user("owner")
	fund, err := svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.alice = f.join("alice")
	f.ownerMem, f.aliceMem = f.member(f.owner), f.member(f.alice)
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.3.3."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) join(name string) uuid.UUID {
	f.t.Helper()
	id := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner, f.fundID, membership.MemberRole, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, id, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) member(user uuid.UUID) uuid.UUID {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return m.ID
}

func (f *fixture) registerInput(pkg []byte) walletapp.RegisterWalletInput {
	return walletapp.RegisterWalletInput{
		FundID: f.fundID, GroupPublicPackage: pkg, Threshold: 2,
		Signers: []walletapp.Signer{{MemberID: f.ownerMem, FrostIdentifier: 1}, {MemberID: f.aliceMem, FrostIdentifier: 2}},
	}
}

// ready регистрирует кошелёк фонда.
func (f *fixture) ready() *fixture {
	f.t.Helper()
	if err := f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage)); err != nil {
		f.t.Fatal(err)
	}
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) address(user uuid.UUID) string {
	f.t.Helper()
	address, err := f.svc.Wallet.DepositAddress(ctx, user, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return address
}

func txid(n int) string { return fmt.Sprintf("%064x", n) }

// deposit передаёт провайдеру пополнение; confirm доводит его до подтверждения.
func (f *fixture) detect(address, tx string, output uint32, amount int64) {
	f.t.Helper()
	if err := f.provider.SimulateDepositOutput(ctx, f.fundID.String(), address, tx, output, walletdomain.Zatoshi(amount)); err != nil {
		f.t.Fatal(err)
	}
	f.events++
}

func (f *fixture) confirm(address, tx string, output uint32, amount int64) {
	f.t.Helper()
	if err := f.provider.SimulateDepositOutputConfirmed(ctx, f.fundID.String(), address, tx, output, walletdomain.Zatoshi(amount), 3); err != nil {
		f.t.Fatal(err)
	}
	f.events++
}

func (f *fixture) deposit(address, tx string, amount int64) {
	f.t.Helper()
	f.detect(address, tx, 0, amount)
	f.confirm(address, tx, 0, amount)
}

// startWatcher запускает наблюдателя; остановка идемпотентна и выполняется при завершении теста.
func (f *fixture) startWatcher() (stop func()) {
	f.t.Helper()
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.svc.Watcher.Run(runCtx)
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
	f.t.Cleanup(stop)
	return stop
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *fixture) storedCursor() string {
	var cursor string
	err := f.svc.DB.Pool().QueryRow(ctx, "SELECT cursor FROM watcher_cursors WHERE name = 'zcash'").Scan(&cursor)
	if err != nil {
		return ""
	}
	return cursor
}

// waitProcessed ждёт, пока наблюдатель обработает все события, отданные провайдером.
func (f *fixture) waitProcessed() {
	f.t.Helper()
	want := fmt.Sprintf("%020d", f.events)
	eventually(f.t, "watcher cursor "+want, func() bool { return f.storedCursor() == want })
}

func (f *fixture) account(code string) int64 {
	f.t.Helper()
	balances, err := f.svc.Ledger.Balances(ctx, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, b := range balances {
		if b.Code == code {
			return int64(b.Balance)
		}
	}
	f.t.Fatalf("no account %s", code)
	return 0
}

func (f *fixture) balance(user uuid.UUID) walletapp.Balance {
	f.t.Helper()
	b, err := f.svc.Wallet.Balance(ctx, user, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

type outboxEvent struct {
	Type string
	Data map[string]any
}

func (f *fixture) outbox(prefix string) []outboxEvent {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT type, data FROM outbox WHERE fund_id = $1 AND type LIKE $2 ORDER BY id", f.fundID, prefix+"%")
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxEvent
	for rows.Next() {
		var e outboxEvent
		if err := rows.Scan(&e.Type, &e.Data); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}
