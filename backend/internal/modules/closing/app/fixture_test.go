package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	closingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var (
	ctx   = context.Background()
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
)

// Комиссия FakePaymentProvider 10 000, предел заявки на выплату 20 000: 10 000 возвращаются в фонд пылью.
const (
	maxFee    = 20_000
	actualFee = int64(walletfake.FakeFee)
)

// spyProvider запоминает сборки пакетов и позволяет ломать проверку адреса.
type spyProvider struct {
	walletdomain.PaymentProvider
	mu          sync.Mutex
	builds      []walletdomain.BuildSigningPackageRequest
	validateErr error
}

func (p *spyProvider) BuildSigningPackage(ctx context.Context, req walletdomain.BuildSigningPackageRequest) (walletdomain.SigningPackage, error) {
	p.mu.Lock()
	p.builds = append(p.builds, req)
	p.mu.Unlock()
	return p.PaymentProvider.BuildSigningPackage(ctx, req)
}

func (p *spyProvider) ValidateAddress(ctx context.Context, address string) error {
	p.mu.Lock()
	err := p.validateErr
	p.mu.Unlock()
	if err != nil {
		return err
	}
	return p.PaymentProvider.ValidateAddress(ctx, address)
}

func (p *spyProvider) failValidation(err error) {
	p.mu.Lock()
	p.validateErr = err
	p.mu.Unlock()
}

func (p *spyProvider) lastBuild() walletdomain.BuildSigningPackageRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.builds[len(p.builds)-1]
}

// fixture это фонд из трёх участников с порогом 2: owner, alice и bob. У всех доля ключа.
type fixture struct {
	t        *testing.T
	svc      *services.Services
	fake     *walletfake.Provider
	provider *spyProvider
	fundID   uuid.UUID
	users    []uuid.UUID
	members  []uuid.UUID
	// deposit адреса участников выданы заранее: закрывающийся фонд новых не выдаёт.
	deposits []string
	txs      atomic.Int64
}

const (
	owner = 0
	alice = 1
	bob   = 2
)

// newFixture создаёт активный фонд с зарегистрированным кошельком и запущенным наблюдателем блокчейна.
func newFixture(t *testing.T, fundType fundsdomain.Type) *fixture {
	t.Helper()
	fake := walletfake.New()
	provider := &spyProvider{PaymentProvider: fake}
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), provider)
	if err != nil {
		t.Fatal(err)
	}
	svc.Watcher.Logger, svc.Wallet.Logger = quiet, quiet
	svc.Watcher.BackoffMin, svc.Watcher.BackoffMax = 5*time.Millisecond, 20*time.Millisecond
	f := &fixture{t: t, svc: svc, fake: fake, provider: provider}

	in := fundsapp.CreateInput{Name: "Поездка", Type: fundType, Threshold: 2}
	if fundType == fundsdomain.Temporary {
		ends := time.Now().Add(time.Hour)
		in.EndsAt = &ends
	}
	f.users = []uuid.UUID{f.user("owner")}
	fund, err := svc.Funds.Create(ctx, f.users[owner], in)
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.users = append(f.users, f.join("alice"), f.join("bob"))

	var signers []walletapp.Signer
	for i, user := range f.users {
		m, err := svc.Members.Require(ctx, f.fundID, user)
		if err != nil {
			t.Fatal(err)
		}
		f.members = append(f.members, m.ID)
		f.exec("UPDATE fund_members SET frost_identifier = $1 WHERE id = $2", i+1, m.ID)
		signers = append(signers, walletapp.Signer{MemberID: m.ID, FrostIdentifier: uint32(i + 1)})
	}
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", f.fundID)
	err = svc.Wallet.RegisterFundWallet(ctx, walletapp.RegisterWalletInput{FundID: f.fundID, GroupPublicPackage: []byte("group-package"), Threshold: 2, Signers: signers})
	if err != nil {
		t.Fatal(err)
	}

	for _, user := range f.users {
		address, err := svc.Wallet.DepositAddress(ctx, user, f.fundID)
		if err != nil {
			t.Fatal(err)
		}
		f.deposits = append(f.deposits, address)
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Watcher.Run(runCtx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.5.5."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) join(name string) uuid.UUID {
	f.t.Helper()
	id := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.users[owner], f.fundID, membership.MemberRole, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, id, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return id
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

func (f *fixture) balance(account string) int64 {
	f.t.Helper()
	b, err := f.svc.Ledger.Balance(ctx, f.fundID, account)
	if err != nil {
		f.t.Fatal(err)
	}
	return int64(b)
}

// wantBooks проверяет все счета фонда сразу: сумма сходится в ноль.
func (f *fixture) wantBooks(available, hold, external, fees int64) {
	f.t.Helper()
	got := [4]int64{f.balance(ledgerdomain.AccAvailable), f.balance(ledgerdomain.AccHold), f.balance(ledgerdomain.AccExternal), f.balance(ledgerdomain.AccFees)}
	if want := [4]int64{available, hold, external, fees}; got != want {
		f.t.Errorf("available/hold/external/fees = %v, want %v", got, want)
	}
	if got[0]+got[1]+got[2]+got[3] != 0 {
		f.t.Errorf("balances do not sum to zero: %v", got)
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// deposit пополняет фонд с адреса участника через провайдера: деньги и вклад появляются тем же путём, что в работе.
// Возвращает txid пополнения; выход всегда нулевой.
func (f *fixture) deposit(user int, amount int64) string {
	f.t.Helper()
	address := f.deposits[user]
	before := f.balance(ledgerdomain.AccAvailable)
	tx := fmt.Sprintf("%064x", 1_000+f.txs.Add(1))
	z := walletdomain.Zatoshi(amount)
	if err := f.fake.SimulateDeposit(ctx, f.fundID.String(), address, tx, z); err != nil {
		f.t.Fatal(err)
	}
	if err := f.fake.SimulateDepositConfirmed(ctx, f.fundID.String(), address, tx, z, 3); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "deposit to reach the ledger", func() bool { return f.balance(ledgerdomain.AccAvailable) == before+amount })
	return tx
}

func (f *fixture) setAddress(user int, address string) {
	f.t.Helper()
	if err := f.svc.Closing.SetPayoutAddress(ctx, f.users[user], f.fundID, address); err != nil {
		f.t.Fatal(err)
	}
}

// addresses задаёт адреса выплаты всем участникам, кроме указанных.
func (f *fixture) addressesExcept(skip ...int) {
	f.t.Helper()
	for i, name := range []string{"owner", "alice", "bob"} {
		if !contains(skip, i) {
			f.setAddress(i, "utest1"+name+"payout")
		}
	}
}

func contains(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (f *fixture) start() closingapp.View {
	f.t.Helper()
	view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

func (f *fixture) closingView() closingapp.View {
	f.t.Helper()
	view, err := f.svc.Closing.Get(ctx, f.users[owner], f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

func (f *fixture) fundStatus() string {
	f.t.Helper()
	fund, err := f.svc.Funds.Get(ctx, f.users[owner], f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return fund.Status
}

// payout создаёт заявку на выплату от имени владельца.
func (f *fixture) payout(fee int64) (proposals.Proposal, error) {
	id, err := f.svc.Closing.CreatePayout(ctx, f.users[owner], f.fundID, closingapp.PayoutInput{MaxFeeZat: fee, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		return proposals.Proposal{}, err
	}
	return f.svc.Proposals.Get(ctx, f.users[owner], id)
}

func (f *fixture) mustPayout(fee int64) proposals.Proposal {
	f.t.Helper()
	p, err := f.payout(fee)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) vote(user int, p proposals.Proposal, decision proposals.Decision) (proposals.Proposal, error) {
	in := proposalsapp.VoteInput{Version: p.Version, Decision: decision}
	if decision == proposals.Approve {
		in.Commitment = []byte(fmt.Sprintf("commitment-%d-%s", user, p.ID))
	}
	return f.svc.Proposals.Vote(ctx, f.users[user], p.ID, in)
}

func (f *fixture) get(p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	got, err := f.svc.Proposals.Get(ctx, f.users[owner], p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// approve набирает порог голосами owner и alice.
func (f *fixture) approve(p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	if _, err := f.vote(owner, p, proposals.Approve); err != nil {
		f.t.Fatal(err)
	}
	got, err := f.vote(alice, p, proposals.Approve)
	if err != nil {
		f.t.Fatal(err)
	}
	if got.Status != proposals.Approved {
		f.t.Fatalf("status after threshold = %s", got.Status)
	}
	return got
}

// spend создаёт обычную заявку на расход в активном фонде.
func (f *fixture) spend(amount int64) (proposals.Proposal, error) {
	return f.svc.Proposals.Create(ctx, f.users[owner], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: amount, MaxFeeZat: 15_000, Recipient: "utest1recipient", Purpose: "Билеты"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
}

func (f *fixture) mustSpend(amount int64) proposals.Proposal {
	f.t.Helper()
	p, err := f.spend(amount)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) process() {
	f.t.Helper()
	f.exec("UPDATE signing_sessions SET next_attempt_at = now() - interval '1 second'")
	if err := f.svc.Signing.Process(ctx); err != nil {
		f.t.Fatalf("process: %v", err)
	}
}

// broadcast доводит одобренную заявку до отправки в сеть двумя подписантами и возвращает txid.
func (f *fixture) broadcast(p proposals.Proposal) string {
	f.t.Helper()
	f.process()
	got := f.get(p)
	if got.Status != proposals.Signing || got.Signing.SessionID == nil {
		f.t.Fatalf("after package: status %s, session %v", got.Status, got.Signing.SessionID)
	}
	for _, user := range []int{owner, alice} {
		share := []byte(fmt.Sprintf("share-%d-%s", user, got.Signing.SessionID))
		if _, err := f.svc.Signing.SubmitShare(ctx, f.users[user], *got.Signing.SessionID, share); err != nil {
			f.t.Fatal(err)
		}
	}
	f.process()
	if got = f.get(p); got.Status != proposals.Broadcast || got.Signing.Txid == nil {
		f.t.Fatalf("after broadcast: status %s, txid %v", got.Status, got.Signing.Txid)
	}
	return *got.Signing.Txid
}

// confirmChain подтверждает транзакцию в сети: исход доходит до учёта через наблюдателя.
func (f *fixture) confirmChain(p proposals.Proposal, txid string) {
	f.t.Helper()
	if err := f.fake.SimulateTxConfirmed(ctx, txid, 3); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "proposal to be confirmed", func() bool { return f.get(p).Status == proposals.Confirmed })
}

func (f *fixture) failChain(p proposals.Proposal, txid string) {
	f.t.Helper()
	if err := f.fake.SimulateTxFailed(ctx, txid); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "proposal to fail", func() bool { return f.get(p).Status == proposals.Failed })
}

type event struct {
	Data      map[string]any
	MemberIDs []uuid.UUID
}

func (f *fixture) events(eventType string) []event {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT data, member_ids FROM outbox WHERE fund_id = $1 AND type = $2 ORDER BY id", f.fundID, eventType)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []event
	for rows.Next() {
		var raw []byte
		var e event
		if err := rows.Scan(&raw, &e.MemberIDs); err != nil {
			f.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &e.Data); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

type auditEntry struct {
	Action  string
	Actor   *uuid.UUID
	Payload string
}

func (f *fixture) audit(action string) []auditEntry {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT action, actor_user_id, payload FROM audit_log WHERE fund_id = $1 AND action = $2 ORDER BY id", f.fundID, action)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []auditEntry
	for rows.Next() {
		var e auditEntry
		if err := rows.Scan(&e.Action, &e.Actor, &e.Payload); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func wantBlockers(t *testing.T, got []closing.Blocker, want ...closing.Blocker) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("blockers = %v, want %v", got, want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("blockers = %v, want %v", got, want)
			return
		}
	}
}

func wantBlockedBy(t *testing.T, err error, blockers ...closing.Blocker) {
	t.Helper()
	wantCode(t, err, "closing_blocked")
	for _, b := range blockers {
		if appErr, ok := apperr.As(err); ok && !strings.Contains(appErr.Message, string(b)) {
			t.Errorf("message %q does not mention %s", appErr.Message, b)
		}
	}
}

// openPot создаёт копилку владельцем.
func (f *fixture) openPot(name string) uuid.UUID {
	f.t.Helper()
	pot, err := f.svc.Pots.Create(ctx, f.users[owner], f.fundID, potsapp.CreateInput{Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return pot.ID
}
