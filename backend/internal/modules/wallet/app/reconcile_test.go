package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

type stubLedger struct{ accounts []walletapp.AccountBalance }

func (stubLedger) Deposit(context.Context, uuid.UUID, string, int64) error { return nil }

func (s stubLedger) Balances(context.Context, uuid.UUID) ([]walletapp.AccountBalance, error) {
	return s.accounts, nil
}

type stubProvider struct {
	walletdomain.PaymentProvider
	balance walletdomain.Balance
}

func (s stubProvider) Balance(context.Context, string) (walletdomain.Balance, error) {
	return s.balance, nil
}

type stubRepo struct {
	walletapp.Repository
	pending int64
}

func (stubRepo) Wallet(_ context.Context, fundID uuid.UUID) (*walletapp.Wallet, error) {
	return &walletapp.Wallet{FundID: fundID}, nil
}

func (s stubRepo) PendingIncoming(context.Context, uuid.UUID) (int64, error) { return s.pending, nil }

type stubMembers struct{}

func (stubMembers) Require(context.Context, uuid.UUID, uuid.UUID) (walletapp.Member, error) {
	return walletapp.Member{ID: uuid.New()}, nil
}

func accounts(pairs ...any) []walletapp.AccountBalance {
	var out []walletapp.AccountBalance
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, walletapp.AccountBalance{Code: pairs[i].(string), Zat: int64(pairs[i+1].(int))})
	}
	return out
}

func TestBalanceMapsLedgerAccountsAndIgnoresForeignOnes(t *testing.T) {
	svc := walletapp.NewService(walletapp.Deps{
		Repo: stubRepo{pending: 40}, Members: stubMembers{},
		Ledger: stubLedger{accounts(
			"fund:available", 700, "hold:outgoing", 50, "pot:1", 20, "pot:2", 30, "pot:3", -1,
			"hold:guarantee:a", 5, "hold:guarantee:b", 6,
			"receivable:loan:x", 100, "external", -800, "fees", -5, "unknown:thing", 99)},
	})
	got, err := svc.Balance(context.Background(), uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	want := walletapp.Balance{AvailableZat: 700, PotsZat: 50, OutgoingHoldZat: 50, GuaranteeHoldZat: 11, PendingIncomingZat: 40}
	if got != want {
		t.Errorf("balance = %+v, want %+v", got, want)
	}
}

func TestCheckFundFormula(t *testing.T) {
	tests := []struct {
		name     string
		accounts []walletapp.AccountBalance
		chain    walletdomain.Balance
		diff     int64
	}{
		{"equal", accounts("fund:available", 1000), walletdomain.Balance{Confirmed: 1000}, 0},
		{"reserved but not sent yet", accounts("fund:available", 900, "hold:outgoing", 100), walletdomain.Balance{Confirmed: 1000}, 0},
		{"sent and unconfirmed: change in flight", accounts("fund:available", 900, "hold:outgoing", 100), walletdomain.Balance{Confirmed: 0, PendingChange: 905}, 0},
		{"pending change counts as chain money", accounts("fund:available", 1000), walletdomain.Balance{Confirmed: 800, PendingChange: 200}, 0},
		{"pots and guarantees belong to the fund", accounts("fund:available", 500, "pot:a", 300, "hold:guarantee:x", 200, "receivable:loan:y", 999, "external", -1000, "fees", -3), walletdomain.Balance{Confirmed: 1000}, 0},
		{"pending incoming is not chain money yet", accounts("fund:available", 1000), walletdomain.Balance{Confirmed: 1000, PendingIncoming: 500}, 0},
		{"chain has more than ledger", accounts("fund:available", 1000), walletdomain.Balance{Confirmed: 1250}, 250},
		{"chain lost one zatoshi", accounts("fund:available", 1000), walletdomain.Balance{Confirmed: 999}, -1},
		{"chain below the in-flight tolerance", accounts("fund:available", 900, "hold:outgoing", 100), walletdomain.Balance{Confirmed: 850}, -50},
		{"chain above ledger even with a hold", accounts("fund:available", 900, "hold:outgoing", 100), walletdomain.Balance{Confirmed: 1001}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := walletapp.NewService(walletapp.Deps{Ledger: stubLedger{tc.accounts}, Provider: stubProvider{balance: tc.chain}})
			got, err := svc.CheckFund(context.Background(), uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			if got.DiffZat != tc.diff {
				t.Errorf("diff = %d, want %d (%+v)", got.DiffZat, tc.diff, got)
			}
		})
	}
}

func TestReconcileDetectsMismatchAndRecovers(t *testing.T) {
	f := newFixture(t).ready()
	var mu sync.Mutex
	var reported []int64
	f.svc.Wallet.OnReconciled = func(fundID uuid.UUID, diff int64) {
		if fundID != f.fundID {
			t.Errorf("reported fund %s", fundID)
		}
		mu.Lock()
		reported = append(reported, diff)
		mu.Unlock()
	}
	address := f.address(f.owner)

	stop := f.startWatcher()
	f.deposit(address, txid(1), 1_000_000)
	f.waitProcessed()
	if err := f.svc.Wallet.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	stop()

	// Деньги пришли в цепочку, а наблюдатель их ещё не обработал: сверка это видит и ничего не правит.
	f.deposit(address, txid(2), 250_000)
	if err := f.svc.Wallet.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.account("fund:available"); got != 1_000_000 {
		t.Errorf("reconciliation changed the ledger: available = %d", got)
	}

	f.startWatcher()
	f.waitProcessed()
	if err := f.svc.Wallet.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reported) != 3 || reported[0] != 0 || reported[1] != 250_000 || reported[2] != 0 {
		t.Errorf("reported diffs = %v, want [0 250000 0]", reported)
	}
}

func TestReconcileContinuesPastBrokenFund(t *testing.T) {
	f := newFixture(t).ready()
	// Второй фонд есть в БД, но провайдер его не знает.
	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Второй", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.exec("INSERT INTO fund_wallets SELECT $1, address, ufvk, birthday_height, group_package_hash FROM fund_wallets WHERE fund_id = $2", other.ID, f.fundID)
	reported := map[uuid.UUID]bool{}
	f.svc.Wallet.OnReconciled = func(fundID uuid.UUID, _ int64) { reported[fundID] = true }

	err = f.svc.Wallet.Reconcile(ctx)
	if !errors.Is(err, walletdomain.ErrNotFound) {
		t.Fatalf("err = %v, want the broken fund reported", err)
	}
	if !reported[f.fundID] || len(reported) != 1 {
		t.Errorf("reported = %v, want only the healthy fund", reported)
	}
}
