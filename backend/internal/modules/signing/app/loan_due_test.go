package app_test

import (
	"testing"
	"time"

	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// Срок возврата из заявки доходит до займа через подтверждение платежа сетью; без срока заём бессрочный.
func TestLoanDueDateSurvivesThePaymentConfirmation(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	due := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Microsecond)
	withDue := f.decide(proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Заём со сроком",
		BorrowerMemberID: &f.members[2], DueAt: &due,
	})
	withoutDue := f.decide(proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Заём без срока",
		BorrowerMemberID: &f.members[2],
	})
	if withDue.DueAt == nil || !withDue.DueAt.Equal(due) || withoutDue.DueAt != nil {
		t.Fatalf("due dates on the proposals = %v and %v", withDue.DueAt, withoutDue.DueAt)
	}

	for _, p := range []proposals.Proposal{withDue, withoutDue} {
		txid := f.broadcast(p)
		if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
			t.Fatal(err)
		}
	}
	loanOf := func(p proposals.Proposal) time.Time {
		t.Helper()
		got := f.get(p)
		if got.LoanID == nil {
			t.Fatalf("no loan for proposal %s", p.ID)
		}
		loan, err := f.svc.Loans.Get(ctx, f.users[0], *got.LoanID)
		if err != nil {
			t.Fatal(err)
		}
		if loan.DueAt == nil {
			return time.Time{}
		}
		return *loan.DueAt
	}
	if got := loanOf(withDue); !got.Equal(due) {
		t.Errorf("due date of the loan = %v, want %v", got, due)
	}
	if got := loanOf(withoutDue); !got.IsZero() {
		t.Errorf("a loan without a due date got %v", got)
	}
}
