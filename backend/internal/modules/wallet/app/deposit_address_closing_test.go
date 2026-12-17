package app_test

import "testing"

// Закрывающийся и закрытый фонд не выдаёт новых адресов пополнения; активный выдаёт.
func TestDepositAddressIsRefusedForClosingAndClosedFunds(t *testing.T) {
	f := newFixture(t).ready()
	if _, err := f.svc.Wallet.DepositAddress(ctx, f.owner, f.fundID); err != nil {
		t.Fatalf("active fund: %v", err)
	}
	for _, status := range []string{"closing", "closed"} {
		f.exec("UPDATE funds SET status = $2 WHERE id = $1", f.fundID, status)
		address, err := f.svc.Wallet.DepositAddress(ctx, f.owner, f.fundID)
		wantCode(t, err, "fund_state_conflict")
		if address != "" {
			t.Errorf("%s: address %q was returned", status, address)
		}
	}
}
