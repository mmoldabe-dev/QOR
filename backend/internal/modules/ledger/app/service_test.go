package app_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/adapters/postgres"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

type sqlLocker struct{ db *db.DB }

func (l sqlLocker) LockFund(ctx context.Context, fundID uuid.UUID) error {
	var id uuid.UUID
	return l.db.Q(ctx).QueryRow(ctx, `SELECT id FROM funds WHERE id = $1 FOR UPDATE`, fundID).Scan(&id)
}

func setup(t *testing.T) (*app.Service, *db.DB, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	database := db.New(pgtest.New(t))
	var userID, fundID uuid.UUID
	if err := database.Pool().QueryRow(ctx, `INSERT INTO users(email,name,password_hash) VALUES ('l@x.test','L','h') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := database.Pool().QueryRow(ctx, `INSERT INTO funds(name,threshold,created_by) VALUES ('F',2,$1) RETURNING id`, userID).Scan(&fundID); err != nil {
		t.Fatal(err)
	}
	svc := app.NewService(postgres.NewRepository(database), sqlLocker{database}, database)
	if err := svc.OpenAccounts(ctx, fundID); err != nil {
		t.Fatal(err)
	}
	return svc, database, fundID
}

func balances(t *testing.T, svc *app.Service, fundID uuid.UUID) map[string]domain.Zatoshi {
	t.Helper()
	rows, err := svc.Balances(context.Background(), fundID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.Zatoshi{}
	for _, row := range rows {
		out[row.Code] = row.Balance
	}
	return out
}

func TestOpenAccountsIsRepeatable(t *testing.T) {
	svc, _, fundID := setup(t)
	if err := svc.OpenAccounts(context.Background(), fundID); err != nil {
		t.Fatalf("second OpenAccounts: %v", err)
	}
	if got := len(balances(t, svc, fundID)); got != 4 {
		t.Errorf("accounts = %d, want 4", got)
	}
}

func TestSpendLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(svc.Deposit(ctx, fundID, "dep-1", 1_000))
	must(svc.Reserve(ctx, fundID, "res-1", 400))
	got := balances(t, svc, fundID)
	if got[domain.AccAvailable] != 600 || got[domain.AccHold] != 400 || got[domain.AccExternal] != -1_000 {
		t.Errorf("after reserve: %v", got)
	}

	must(svc.Settle(ctx, fundID, "set-1", 400, 350, 30)) // 20 неиспользованной комиссии возвращается
	got = balances(t, svc, fundID)
	want := map[string]domain.Zatoshi{domain.AccAvailable: 620, domain.AccHold: 0, domain.AccExternal: -650, domain.AccFees: 30}
	for account, amount := range want {
		if got[account] != amount {
			t.Errorf("after settle %s = %d, want %d", account, got[account], amount)
		}
	}
	var total domain.Zatoshi
	for _, v := range got {
		total += v
	}
	if total != 0 {
		t.Errorf("sum of all accounts = %d, want 0", total)
	}

	must(svc.Reserve(ctx, fundID, "res-2", 100))
	must(svc.Release(ctx, fundID, "rel-2", 100))
	if got := balances(t, svc, fundID); got[domain.AccAvailable] != 620 || got[domain.AccHold] != 0 {
		t.Errorf("after release: %v", got)
	}
}

func TestIdempotency(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	var posted []string
	svc.OnPosted = func(kind string) { posted = append(posted, kind) }

	if err := svc.Deposit(ctx, fundID, "dep-1", 500); err != nil {
		t.Fatal(err)
	}
	if err := svc.Deposit(ctx, fundID, "dep-1", 500); err != nil {
		t.Errorf("repeat with the same key and amount: %v", err)
	}
	if got := balances(t, svc, fundID)[domain.AccAvailable]; got != 500 {
		t.Errorf("available = %d after repeat, want 500: money was credited twice", got)
	}
	if err := svc.Deposit(ctx, fundID, "dep-1", 700); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("same key with other amount: err = %v, want ErrIdempotencyConflict", err)
	}
	if err := svc.Reserve(ctx, fundID, "dep-1", 500); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("same key for other operation: err = %v, want ErrIdempotencyConflict", err)
	}
	if len(posted) != 1 {
		t.Errorf("OnPosted called %d times, want 1 (repeat must not count)", len(posted))
	}
}

func TestInsufficientFundsAndInvalidInput(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	if err := svc.Deposit(ctx, fundID, "dep-1", 100); err != nil {
		t.Fatal(err)
	}
	if err := svc.Reserve(ctx, fundID, "res-1", 101); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("reserve above balance: err = %v", err)
	}
	if err := svc.Release(ctx, fundID, "rel-1", 50); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("release of money that is not reserved: err = %v", err)
	}
	if err := svc.Settle(ctx, fundID, "set-1", 50, 40, 5); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("settle without reserve: err = %v", err)
	}
	if err := svc.Deposit(ctx, fundID, "", 10); err == nil {
		t.Error("empty idempotency key accepted")
	}
	if got := balances(t, svc, fundID); got[domain.AccAvailable] != 100 || got[domain.AccHold] != 0 {
		t.Errorf("failed operations changed balances: %v", got)
	}
}

// Главный тест денег: сто одновременных резервов по 1 при балансе 50. Ровно 50 проходят,
// остальные получают ErrInsufficientFunds, баланс не уходит в минус.
func TestConcurrentReservesNeverOverspend(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	if err := svc.Deposit(ctx, fundID, "dep-1", 50); err != nil {
		t.Fatal(err)
	}

	var ok, insufficient, other atomic.Int64
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := svc.Reserve(ctx, fundID, "res-"+uuid.NewString()+string(rune('a'+i%26)), 1)
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, domain.ErrInsufficientFunds):
				insufficient.Add(1)
			default:
				other.Add(1)
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()

	if ok.Load() != 50 || insufficient.Load() != 50 || other.Load() != 0 {
		t.Errorf("ok=%d insufficient=%d other=%d, want 50, 50, 0", ok.Load(), insufficient.Load(), other.Load())
	}
	got := balances(t, svc, fundID)
	if got[domain.AccAvailable] != 0 || got[domain.AccHold] != 50 {
		t.Errorf("balances = %v, want available 0 and hold 50", got)
	}
}

// Один и тот же ключ из 20 горутин проводится ровно один раз.
func TestConcurrentSameKeyPostsOnce(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.Deposit(ctx, fundID, "dep-same", 10); err != nil {
				t.Errorf("deposit: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := balances(t, svc, fundID)[domain.AccAvailable]; got != 10 {
		t.Errorf("available = %d, want 10", got)
	}
}
