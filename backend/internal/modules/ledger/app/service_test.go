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
	must(svc.Reserve(ctx, fundID, "res-1", domain.AccAvailable, 400))
	got := balances(t, svc, fundID)
	if got[domain.AccAvailable] != 600 || got[domain.AccHold] != 400 || got[domain.AccExternal] != -1_000 {
		t.Errorf("after reserve: %v", got)
	}

	must(svc.Settle(ctx, fundID, "set-1", domain.AccAvailable, 400, 350, 30)) // 20 неиспользованной комиссии возвращается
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

	must(svc.Reserve(ctx, fundID, "res-2", domain.AccAvailable, 100))
	must(svc.Release(ctx, fundID, "rel-2", domain.AccAvailable, 100))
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
	if err := svc.Reserve(ctx, fundID, "dep-1", domain.AccAvailable, 500); !errors.Is(err, domain.ErrIdempotencyConflict) {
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
	if err := svc.Reserve(ctx, fundID, "res-1", domain.AccAvailable, 101); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("reserve above balance: err = %v", err)
	}
	if err := svc.Release(ctx, fundID, "rel-1", domain.AccAvailable, 50); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("release of money that is not reserved: err = %v", err)
	}
	if err := svc.Settle(ctx, fundID, "set-1", domain.AccAvailable, 50, 40, 5); !errors.Is(err, domain.ErrInsufficientFunds) {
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
			err := svc.Reserve(ctx, fundID, "res-"+uuid.NewString()+string(rune('a'+i%26)), domain.AccAvailable, 1)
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

func openPot(t *testing.T, svc *app.Service, fundID uuid.UUID) string {
	t.Helper()
	account := domain.PotAccount(uuid.New())
	if err := svc.OpenAccount(context.Background(), fundID, account); err != nil {
		t.Fatal(err)
	}
	return account
}

func balanceOf(t *testing.T, svc *app.Service, fundID uuid.UUID, account string) domain.Zatoshi {
	t.Helper()
	got, err := svc.Balance(context.Background(), fundID, account)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOpenAccountValidatesCodes(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	pot, loan := domain.PotAccount(uuid.New()), domain.LoanAccount(uuid.New())
	for _, code := range []string{pot, loan} {
		for range 2 {
			if err := svc.OpenAccount(ctx, fundID, code); err != nil {
				t.Fatalf("OpenAccount(%s): %v", code, err)
			}
		}
	}
	if got := len(balances(t, svc, fundID)); got != 6 {
		t.Errorf("accounts = %d, want 4 standard and 2 opened once each", got)
	}
	for _, code := range []string{domain.AccAvailable, domain.AccHold, domain.AccExternal, "pot:x", "pot:" + uuid.NewString() + "x", "receivable:loan:", "hold:guarantee:", "hold:guarantee:x", "hold:outgoing:" + uuid.NewString(), "hold:guarantee:" + uuid.NewString() + "x"} {
		if err := svc.OpenAccount(ctx, fundID, code); !errors.Is(err, domain.ErrInvalidAccount) {
			t.Errorf("OpenAccount(%q): err = %v, want ErrInvalidAccount", code, err)
		}
	}
}

// Открытые счета копилки и займа не уходят в минус: это держит БД, а не только проверка в app.
func TestOpenedAccountsAreNotNegative(t *testing.T) {
	ctx := context.Background()
	svc, database, fundID := setup(t)
	pot := openPot(t, svc, fundID)
	var allow bool
	if err := database.Pool().QueryRow(ctx, `SELECT allow_negative FROM ledger_accounts WHERE fund_id = $1 AND code = $2`, fundID, pot).Scan(&allow); err != nil || allow {
		t.Errorf("allow_negative = %v, err = %v, want false", allow, err)
	}
}

func TestTransferBetweenAvailableAndPot(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	pot := openPot(t, svc, fundID)
	if err := svc.Deposit(ctx, fundID, "dep-1", 1_000); err != nil {
		t.Fatal(err)
	}

	if err := svc.Transfer(ctx, fundID, "tr-1", domain.AccAvailable, pot, 400); err != nil {
		t.Fatal(err)
	}
	if a, p := balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, pot); a != 600 || p != 400 {
		t.Errorf("after to_pot: available = %d, pot = %d, want 600 and 400", a, p)
	}
	if err := svc.Transfer(ctx, fundID, "tr-2", pot, domain.AccAvailable, 150); err != nil {
		t.Fatal(err)
	}
	if a, p := balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, pot); a != 750 || p != 250 {
		t.Errorf("after from_pot: available = %d, pot = %d, want 750 and 250", a, p)
	}

	// Повтор ключа ничего не двигает, другой состав операции под тем же ключом конфликт.
	if err := svc.Transfer(ctx, fundID, "tr-1", domain.AccAvailable, pot, 400); err != nil {
		t.Errorf("replay: %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "tr-1", domain.AccAvailable, pot, 401); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("same key, other amount: err = %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "tr-1", pot, domain.AccAvailable, 400); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("same key, other direction: err = %v", err)
	}
	if a, p := balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, pot); a != 750 || p != 250 {
		t.Errorf("after replays: available = %d, pot = %d, want 750 and 250", a, p)
	}

	// Нехватка на источнике: копилка не уходит в минус, свободные деньги тоже.
	if err := svc.Transfer(ctx, fundID, "tr-3", pot, domain.AccAvailable, 251); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("from pot above its balance: err = %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "tr-4", domain.AccAvailable, pot, 751); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("to pot above available: err = %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "tr-5", domain.AccAvailable, domain.AccHold, 10); !errors.Is(err, domain.ErrInvalidAccount) {
		t.Errorf("transfer into hold: err = %v", err)
	}
	// Перевод в копилку, которой нет, не оставляет следа в учёте.
	if err := svc.Transfer(ctx, fundID, "tr-6", domain.AccAvailable, domain.PotAccount(uuid.New()), 10); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Errorf("transfer to unknown pot: err = %v", err)
	}
	if a := balanceOf(t, svc, fundID, domain.AccAvailable); a != 750 {
		t.Errorf("failed transfers changed available: %d", a)
	}
}

// Резерв, возврат и неиспользованная комиссия идут через ту же копилку, из которой взят платёж.
func TestPotBackedSpendLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	pot := openPot(t, svc, fundID)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(svc.Deposit(ctx, fundID, "dep-1", 1_000))
	must(svc.Transfer(ctx, fundID, "tr-1", domain.AccAvailable, pot, 500))

	if err := svc.Reserve(ctx, fundID, "res-big", pot, 501); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("reserve above the pot: err = %v", err)
	}
	must(svc.Reserve(ctx, fundID, "res-1", pot, 300))
	if p, a, h := balanceOf(t, svc, fundID, pot), balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, domain.AccHold); p != 200 || a != 500 || h != 300 {
		t.Errorf("after reserve: pot = %d, available = %d, hold = %d", p, a, h)
	}
	must(svc.Settle(ctx, fundID, "set-1", pot, 300, 250, 20)) // 30 возвращаются в копилку
	if p, a := balanceOf(t, svc, fundID, pot), balanceOf(t, svc, fundID, domain.AccAvailable); p != 230 || a != 500 {
		t.Errorf("after settle: pot = %d, available = %d, want 230 and 500", p, a)
	}

	must(svc.Reserve(ctx, fundID, "res-2", pot, 100))
	must(svc.Release(ctx, fundID, "rel-2", pot, 100))
	if p, a, h := balanceOf(t, svc, fundID, pot), balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, domain.AccHold); p != 230 || a != 500 || h != 0 {
		t.Errorf("after release: pot = %d, available = %d, hold = %d", p, a, h)
	}
	// Тот же ключ с другим источником это другая операция.
	if err := svc.Release(ctx, fundID, "rel-2", domain.AccAvailable, 100); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("release to another source under the same key: err = %v", err)
	}
	assertZeroSum(t, svc, fundID)
}

func assertZeroSum(t *testing.T, svc *app.Service, fundID uuid.UUID) {
	t.Helper()
	var total domain.Zatoshi
	for _, b := range balances(t, svc, fundID) {
		total += b
	}
	if total != 0 {
		t.Errorf("sum of all accounts = %d, want 0", total)
	}
}

func TestLoanDisbursementAndRepayment(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	loan := domain.LoanAccount(uuid.New())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(svc.OpenAccount(ctx, fundID, loan))
	must(svc.Deposit(ctx, fundID, "dep-1", 1_000))
	must(svc.Reserve(ctx, fundID, "res-1", domain.AccAvailable, 600))
	must(svc.SettleToAsset(ctx, fundID, "set-1", domain.AccAvailable, loan, 600, 550, 20))
	got := balances(t, svc, fundID)
	want := map[string]domain.Zatoshi{domain.AccAvailable: 430, domain.AccHold: 0, domain.AccExternal: -1_000, domain.AccFees: 20, loan: 550}
	for account, amount := range want {
		if got[account] != amount {
			t.Errorf("after disbursement %s = %d, want %d", account, got[account], amount)
		}
	}
	// Повтор тем же ключом ничего не меняет; обычное списание под этим ключом конфликт.
	must(svc.SettleToAsset(ctx, fundID, "set-1", domain.AccAvailable, loan, 600, 550, 20))
	if err := svc.Settle(ctx, fundID, "set-1", domain.AccAvailable, 600, 550, 20); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("plain settle under a disbursement key: err = %v", err)
	}

	// Погашение: пополнение уже зачислено watcher'ом, здесь гасится только требование.
	must(svc.Deposit(ctx, fundID, "dep-repay", 200))
	must(svc.ApplyRepayment(ctx, fundID, "rep-1", loan, 200))
	got = balances(t, svc, fundID)
	if got[loan] != 350 || got[domain.AccAvailable] != 630 || got[domain.AccExternal] != -1_000 {
		t.Errorf("after repayment: %v", got)
	}
	must(svc.ApplyRepayment(ctx, fundID, "rep-1", loan, 200))
	if balanceOf(t, svc, fundID, loan) != 350 {
		t.Error("repayment applied twice for the same key")
	}
	if err := svc.ApplyRepayment(ctx, fundID, "rep-1", loan, 201); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("same key, other amount: err = %v", err)
	}
	// Требование не уходит в минус.
	if err := svc.ApplyRepayment(ctx, fundID, "rep-2", loan, 351); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("repayment above the receivable: err = %v", err)
	}
	must(svc.ApplyRepayment(ctx, fundID, "rep-3", loan, 350))
	if balanceOf(t, svc, fundID, loan) != 0 {
		t.Errorf("receivable after full repayment = %d", balanceOf(t, svc, fundID, loan))
	}
	assertZeroSum(t, svc, fundID)
}

// Перевод из копилки и резерв из неё одновременно не уводят копилку в минус: каждая копейка
// копилки достаётся ровно одной операции.
func TestConcurrentPotOperationsNeverOverdrawPot(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	pot := openPot(t, svc, fundID)
	if err := svc.Deposit(ctx, fundID, "dep-1", 100); err != nil {
		t.Fatal(err)
	}
	if err := svc.Transfer(ctx, fundID, "tr-in", domain.AccAvailable, pot, 40); err != nil {
		t.Fatal(err)
	}

	var ok, insufficient atomic.Int64
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			key := "op-" + uuid.NewString()
			if i%2 == 0 {
				err = svc.Transfer(ctx, fundID, key, pot, domain.AccAvailable, 1)
			} else {
				err = svc.Reserve(ctx, fundID, key, pot, 1)
			}
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, domain.ErrInsufficientFunds):
				insufficient.Add(1)
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 40 || insufficient.Load() != 20 {
		t.Errorf("ok = %d, insufficient = %d, want 40 and 20", ok.Load(), insufficient.Load())
	}
	if p := balanceOf(t, svc, fundID, pot); p != 0 {
		t.Errorf("pot = %d, want 0", p)
	}
	assertZeroSum(t, svc, fundID)
}

// Деньги под гарантию остаются в учёте фонда, но не доступны для резерва: блокировка и снятие
// идут через Transfer, счёт гарантии не уходит в минус.
func TestGuaranteeHoldLocksAndUnlocksAvailableFunds(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	hold := domain.GuaranteeAccount(uuid.New())
	if err := svc.OpenAccount(ctx, fundID, hold); err != nil {
		t.Fatal(err)
	}
	if err := svc.Deposit(ctx, fundID, "dep-1", 1_000); err != nil {
		t.Fatal(err)
	}
	if err := svc.Transfer(ctx, fundID, "lock-1", domain.AccAvailable, hold, 700); err != nil {
		t.Fatal(err)
	}
	if a, h := balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, hold); a != 300 || h != 700 {
		t.Errorf("after lock: available = %d, hold = %d, want 300 and 700", a, h)
	}
	// Заблокированное нельзя зарезервировать, а блокировать больше свободного нельзя.
	if err := svc.Reserve(ctx, fundID, "res-1", domain.AccAvailable, 301); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("reserve above the unlocked part: err = %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "lock-2", domain.AccAvailable, hold, 301); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("lock above available: err = %v", err)
	}
	if err := svc.Reserve(ctx, fundID, "res-2", hold, 1); !errors.Is(err, domain.ErrInvalidAccount) {
		t.Errorf("reserve from a guarantee hold: err = %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "unlock-big", hold, domain.AccAvailable, 701); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("unlock above the hold: err = %v", err)
	}

	// Повтор блокировки тем же ключом ничего не двигает.
	if err := svc.Transfer(ctx, fundID, "lock-1", domain.AccAvailable, hold, 700); err != nil {
		t.Errorf("replay: %v", err)
	}
	if err := svc.Transfer(ctx, fundID, "unlock-1", hold, domain.AccAvailable, 700); err != nil {
		t.Fatal(err)
	}
	if a, h := balanceOf(t, svc, fundID, domain.AccAvailable), balanceOf(t, svc, fundID, hold); a != 1_000 || h != 0 {
		t.Errorf("after unlock: available = %d, hold = %d, want 1000 and 0", a, h)
	}
	// Перевод на гарантию, которой нет, не оставляет следа.
	if err := svc.Transfer(ctx, fundID, "lock-x", domain.AccAvailable, domain.GuaranteeAccount(uuid.New()), 1); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Errorf("lock to an unopened guarantee: err = %v", err)
	}
	assertZeroSum(t, svc, fundID)
}

// Списание гасит дебиторку без поступления денег и идемпотентно по ключу; свободные деньги не меняются.
func TestWriteOffPostsOffReceivableOnce(t *testing.T) {
	ctx := context.Background()
	svc, _, fundID := setup(t)
	loan := domain.LoanAccount(uuid.New())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(svc.OpenAccount(ctx, fundID, loan))
	must(svc.Deposit(ctx, fundID, "dep-1", 1_000))
	must(svc.Reserve(ctx, fundID, "res-1", domain.AccAvailable, 600))
	must(svc.SettleToAsset(ctx, fundID, "set-1", domain.AccAvailable, loan, 600, 600, 0))
	external, available := balanceOf(t, svc, fundID, domain.AccExternal), balanceOf(t, svc, fundID, domain.AccAvailable)

	must(svc.WriteOff(ctx, fundID, "wo-1", loan, 600))
	must(svc.WriteOff(ctx, fundID, "wo-1", loan, 600))
	if got := balanceOf(t, svc, fundID, loan); got != 0 {
		t.Errorf("receivable after write-off = %d, want 0", got)
	}
	if got := balanceOf(t, svc, fundID, domain.AccExternal); got != external+600 {
		t.Errorf("external = %d, want %d", got, external+600)
	}
	if got := balanceOf(t, svc, fundID, domain.AccAvailable); got != available {
		t.Errorf("available changed by a write-off: %d, want %d", got, available)
	}
	if err := svc.ApplyRepayment(ctx, fundID, "wo-1", loan, 600); !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("repayment under a write-off key: err = %v", err)
	}
	// Требование не уходит в минус.
	if err := svc.WriteOff(ctx, fundID, "wo-2", loan, 1); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("write-off above the receivable: err = %v", err)
	}
	if err := svc.WriteOff(ctx, fundID, "wo-3", domain.AccAvailable, 1); !errors.Is(err, domain.ErrInvalidAccount) {
		t.Errorf("write-off of a non-loan account: err = %v", err)
	}
	assertZeroSum(t, svc, fundID)
}
