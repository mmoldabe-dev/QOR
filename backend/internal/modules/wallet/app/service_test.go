package app_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

func TestRegisterFundWalletStoresWalletAndIsIdempotent(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage)); err != nil {
		t.Fatal(err)
	}
	var address, ufvk string
	var birthday int64
	err := f.svc.DB.Pool().QueryRow(ctx, "SELECT address, ufvk, birthday_height FROM fund_wallets WHERE fund_id = $1", f.fundID).Scan(&address, &ufvk, &birthday)
	if err != nil || address == "" || ufvk == "" || birthday == 0 {
		t.Fatalf("stored wallet = %q %q %d, err %v", address, ufvk, birthday, err)
	}

	if err := f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage)); err != nil {
		t.Errorf("repeat with the same package: %v", err)
	}
	wantCode(t, f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput([]byte("another-package"))), "keygen_result_conflict")
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'wallet.registered'", f.fundID); n != 1 {
		t.Errorf("audit entries = %d, want 1", n)
	}
}

func TestRegisterFundWalletConcurrentSamePackage(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent registration: %v", err)
		}
	}
	if n := f.count("SELECT count(*) FROM fund_wallets WHERE fund_id = $1", f.fundID); n != 1 {
		t.Errorf("wallet rows = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'wallet.registered'", f.fundID); n != 1 {
		t.Errorf("audit entries = %d, want 1", n)
	}
}

func TestRegisterFundWalletProviderDisagreementAndOutage(t *testing.T) {
	f := newFixture(t)

	f.provider.failRegister.Store(true)
	err := f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage))
	if appErr, ok := apperr.As(err); !ok || appErr.Kind != apperr.Unavailable {
		t.Errorf("outage err = %v, want an Unavailable error", err)
	}
	if n := f.count("SELECT count(*) FROM fund_wallets"); n != 0 {
		t.Errorf("wallet stored despite outage: %d", n)
	}
	f.provider.failRegister.Store(false)
	if err := f.svc.Wallet.RegisterFundWallet(ctx, f.registerInput(groupPackage)); err != nil {
		t.Fatalf("retry after outage: %v", err)
	}

	// Провайдер уже знает этот фонд с другим пакетом, а в БД записи нет.
	g := newFixture(t)
	if err := g.svc.Wallet.RegisterFundWallet(ctx, g.registerInput([]byte("first"))); err != nil {
		t.Fatal(err)
	}
	g.exec("DELETE FROM fund_wallets")
	wantCode(t, g.svc.Wallet.RegisterFundWallet(ctx, g.registerInput([]byte("second"))), "keygen_result_conflict")

	wantCode(t, f.svc.Wallet.RegisterFundWallet(ctx, walletapp.RegisterWalletInput{FundID: f.fundID}), "validation_failed")
}

func TestWalletNotReadyAndMembership(t *testing.T) {
	f := newFixture(t)
	stranger := f.user("stranger")

	for _, user := range []uuid.UUID{f.owner, f.alice} {
		_, err := f.svc.Wallet.DepositAddress(ctx, user, f.fundID)
		wantCode(t, err, "wallet_not_ready")
		_, err = f.svc.Wallet.Balance(ctx, user, f.fundID)
		wantCode(t, err, "wallet_not_ready")
		_, err = f.svc.Wallet.Transactions(ctx, user, f.fundID, nil, 10)
		wantCode(t, err, "wallet_not_ready")
	}

	// Не участник получает 404 и до готовности кошелька, и после: наличие кошелька не раскрывается.
	for range 2 {
		_, err := f.svc.Wallet.DepositAddress(ctx, stranger, f.fundID)
		wantCode(t, err, "not_found")
		_, err = f.svc.Wallet.Balance(ctx, stranger, f.fundID)
		wantCode(t, err, "not_found")
		_, err = f.svc.Wallet.Transactions(ctx, stranger, f.fundID, nil, 10)
		wantCode(t, err, "not_found")
		f.ready()
	}
}

func TestDepositAddressIsStablePerMemberAndConvergesUnderConcurrency(t *testing.T) {
	f := newFixture(t).ready()
	// Провайдер, выдающий новый адрес на каждый вызов, проверяет, что параллельные запросы
	// сходятся на одном сохранённом адресе.
	f.provider.unstableAddress.Store(true)

	const callers = 16
	addresses := make(chan string, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			address, err := f.svc.Wallet.DepositAddress(ctx, f.owner, f.fundID)
			if err != nil {
				t.Error(err)
			}
			addresses <- address
		}()
	}
	wg.Wait()
	close(addresses)
	first := ""
	for address := range addresses {
		if first == "" {
			first = address
		}
		if address != first || address == "" {
			t.Errorf("address = %q, want the same %q for every caller", address, first)
		}
	}
	if n := f.count("SELECT count(*) FROM member_addresses WHERE member_id = $1", f.ownerMem); n != 1 {
		t.Errorf("stored addresses = %d, want 1", n)
	}

	calls := f.provider.addressCalls.Load()
	if again := f.address(f.owner); again != first {
		t.Errorf("repeat address = %q, want %q", again, first)
	}
	if f.provider.addressCalls.Load() != calls {
		t.Error("stored address is derived again")
	}
	if other := f.address(f.alice); other == first {
		t.Error("two members share an address")
	}
}

func TestDepositAddressProviderOutageIsUnavailable(t *testing.T) {
	f := newFixture(t).ready()
	f.provider.failAddress.Store(true)
	_, err := f.svc.Wallet.DepositAddress(ctx, f.owner, f.fundID)
	if appErr, ok := apperr.As(err); !ok || appErr.Kind != apperr.Unavailable || appErr.Code != "service_unavailable" {
		t.Fatalf("err = %v, want service_unavailable", err)
	}
	if n := f.count("SELECT count(*) FROM member_addresses"); n != 0 {
		t.Errorf("address stored despite outage: %d", n)
	}
	f.provider.failAddress.Store(false)
	if f.address(f.owner) == "" {
		t.Error("no address after the provider recovered")
	}
}

func TestTransactionsPaginationNewestFirstWithTieBreak(t *testing.T) {
	f := newFixture(t).ready()
	address := f.address(f.owner)

	// Три транзакции с одинаковым detected_at: порядок задаёт txid, ни одна не теряется между страницами.
	same := "2026-01-02 03:04:05.123456+00"
	for i := 1; i <= 3; i++ {
		f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, status, detected_at)
			VALUES ($1, $2, 'incoming', $3, $4, 'confirmed', $5)`, f.fundID, txid(i), 100*i, address, same)
	}
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, status, detected_at)
		VALUES ($1, $2, 'incoming', 7, $3, 'confirmed', '2026-02-01 00:00:00+00')`, f.fundID, txid(9), address)

	var got []string
	var cursor *walletapp.Cursor
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination does not terminate")
		}
		page, err := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			got = append(got, item.TxID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = page.NextCursor
	}
	want := []string{txid(9), txid(3), txid(2), txid(1)}
	if len(got) != len(want) {
		t.Fatalf("txids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("txids = %v, want %v", got, want)
		}
	}
}
