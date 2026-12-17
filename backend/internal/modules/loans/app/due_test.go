package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
)

// newLoanDue выдаёт заём со сроком возврата.
func (f *fixture) newLoanDue(borrower uuid.UUID, principal int64, due *time.Time) uuid.UUID {
	f.t.Helper()
	in := f.reserved(borrower, principal, ledgerdomain.AccAvailable)
	in.DueAt = due
	if err := f.disburse(in); err != nil {
		f.t.Fatal(err)
	}
	return f.loanOf(in.ProposalID)
}

func TestDisburseKeepsTheDueDateAndDueLoansListsOnlyActiveOnesInRange(t *testing.T) {
	f := newFixture(t)
	base := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	at := func(days int) *time.Time { d := base.AddDate(0, 0, days); return &d }

	soon := f.newLoanDue(f.aliceM, 100_000, at(1))
	later := f.newLoanDue(f.bobM, 200_000, at(10))
	noDue := f.newLoanDue(f.aliceM, 50_000, nil)
	repaid := f.newLoanDue(f.aliceM, 10_000, at(2))
	f.payOff(repaid, 10_000)
	writtenOff := f.newLoanDue(f.aliceM, 10_000, at(3))
	if err := f.writeOff(writtenOff, f.proposal(f.ownerM, 10_000)); err != nil {
		t.Fatal(err)
	}

	if l := f.loan(soon); l.DueAt == nil || !l.DueAt.Equal(*at(1)) {
		t.Errorf("due date of the loan = %v, want %v", l.DueAt, at(1))
	}
	if l := f.loan(noDue); l.DueAt != nil {
		t.Errorf("due date of a loan without one = %v, want nil", l.DueAt)
	}

	// Границы [from, to): левая включается, правая нет; погашенные, списанные и безсрочные займы не попадают.
	due, err := f.svc.Loans.DueLoans(ctx, f.fundID, *at(1), *at(10))
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].LoanID != soon || due[0].BorrowerMemberID != f.aliceM || !due[0].DueAt.Equal(*at(1)) || due[0].OutstandingZat != 100_000 {
		t.Fatalf("due loans in [1, 10) = %+v, want only the first loan", due)
	}
	due, err = f.svc.Loans.DueLoans(ctx, f.fundID, *at(0), *at(11))
	if err != nil || len(due) != 2 || due[0].LoanID != soon || due[1].LoanID != later {
		t.Errorf("due loans in [0, 11) = %+v, err %v, want the first two by date", due, err)
	}

	// Частичный возврат уменьшает остаток в напоминании; займы другого фонда не видны.
	f.payOff(soon, 40_000)
	due, err = f.svc.Loans.DueLoans(ctx, f.fundID, *at(0), *at(2))
	if err != nil || len(due) != 1 || due[0].OutstandingZat != 60_000 {
		t.Errorf("due loans after a partial repayment = %+v, err %v, want outstanding 60000", due, err)
	}
	if due, err = f.svc.Loans.DueLoans(ctx, uuid.New(), *at(0), *at(11)); err != nil || len(due) != 0 {
		t.Errorf("due loans of another fund = %+v, err %v", due, err)
	}
	if l := f.loan(later); l.Status != loans.Active {
		t.Errorf("loan status = %s", l.Status)
	}
}
