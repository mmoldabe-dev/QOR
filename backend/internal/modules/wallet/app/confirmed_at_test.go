package app_test

import (
	"testing"
	"time"

	walletpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/postgres"
)

// confirmed_at ставится в момент подтверждения в той же транзакции, что и проводка пополнения:
// аналитика видит пополнение в том же периоде, что и ledger. Рост подтверждений его не двигает.
func TestConfirmedAtMatchesLedgerCreditAndIgnoresLaterConfirmations(t *testing.T) {
	f := newFixture(t).ready()
	f.startWatcher()
	address := f.address(f.owner)

	f.detect(address, txid(1), 0, 1_000_000)
	f.waitProcessed()
	var confirmedAt *time.Time
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT confirmed_at FROM chain_transactions WHERE fund_id = $1", f.fundID).Scan(&confirmedAt); err != nil || confirmedAt != nil {
		t.Fatalf("pending deposit confirmed_at = %v, %v", confirmedAt, err)
	}

	time.Sleep(20 * time.Millisecond)
	f.confirm(address, txid(1), 0, 1_000_000)
	f.waitProcessed()
	var detected, confirmed, credited time.Time
	err := f.svc.DB.Pool().QueryRow(ctx, `SELECT c.detected_at, c.confirmed_at, l.created_at FROM chain_transactions c, ledger_transactions l
		WHERE c.fund_id = $1 AND l.fund_id = $1 AND l.kind = 'deposit'`, f.fundID).Scan(&detected, &confirmed, &credited)
	if err != nil {
		t.Fatal(err)
	}
	if !confirmed.Equal(credited) || !confirmed.After(detected) {
		t.Fatalf("detected %v, confirmed %v, credited %v", detected, confirmed, credited)
	}

	var id int64
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM chain_transactions WHERE fund_id = $1", f.fundID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := walletpg.NewRepository(f.svc.DB).SetConfirmations(ctx, id, 6); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT confirmed_at FROM chain_transactions WHERE fund_id = $1", f.fundID).Scan(&after); err != nil || !after.Equal(confirmed) {
		t.Fatalf("confirmed_at moved: %v -> %v, %v", confirmed, after, err)
	}
}
