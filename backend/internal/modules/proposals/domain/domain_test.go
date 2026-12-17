package domain_test

import (
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

func TestTally(t *testing.T) {
	cases := []struct {
		name                                       string
		approvals, rejections, eligible, threshold int32
		want                                       domain.Outcome
	}{
		{"nobody voted", 0, 0, 3, 2, domain.Pending},
		{"threshold reached", 2, 0, 3, 2, domain.Reached},
		{"threshold reached with a rejection", 2, 1, 3, 2, domain.Reached},
		{"one rejection still leaves enough voters", 0, 1, 3, 2, domain.Pending},
		{"two rejections make the threshold unreachable", 0, 2, 3, 2, domain.Unreachable},
		{"approval and rejection leave one voter short", 1, 2, 3, 2, domain.Unreachable},
		{"unanimity of three", 2, 1, 3, 3, domain.Unreachable},
	}
	for _, c := range cases {
		if got := domain.Tally(c.approvals, c.rejections, c.eligible, c.threshold); got != c.want {
			t.Errorf("%s: Tally = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestValidateAmounts(t *testing.T) {
	cases := []struct {
		name        string
		amount, fee int64
		wantCode    string
	}{
		{"ok", 1, 0, ""},
		{"max total", math.MaxInt64 - 5, 5, ""},
		{"zero amount", 0, 1, "invalid_amount"},
		{"negative amount", -1, 1, "invalid_amount"},
		{"negative fee", 1, -1, "invalid_fee_limit"},
		{"amount plus fee overflows", math.MaxInt64, 1, "invalid_fee_limit"},
	}
	for _, c := range cases {
		err := domain.ValidateAmounts(c.amount, c.fee)
		switch {
		case c.wantCode == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.wantCode != "" && (err == nil || err.Error()[:len(c.wantCode)] != c.wantCode):
			t.Errorf("%s: error = %v, want code %s", c.name, err, c.wantCode)
		}
	}
}

func TestCanAdvanceFollowsSigningBranchOnly(t *testing.T) {
	allowed := map[[2]domain.Status]bool{
		{domain.Approved, domain.Signing}:    true,
		{domain.Signing, domain.Approved}:    true,
		{domain.Approved, domain.Approved}:   true, // замена сессии до сборки пакета
		{domain.Signing, domain.Broadcast}:   true,
		{domain.Broadcast, domain.Confirmed}: true,
		{domain.Approved, domain.Failed}:     true,
		{domain.Signing, domain.Failed}:      true,
		{domain.Broadcast, domain.Failed}:    true,
	}
	all := []domain.Status{
		domain.Voting, domain.Approved, domain.InsufficientFunds, domain.Rejected, domain.Cancelled, domain.Expired,
		domain.Signing, domain.Broadcast, domain.Confirmed, domain.Failed,
	}
	for _, from := range all {
		for _, to := range all {
			if got := domain.CanAdvance(from, to); got != allowed[[2]domain.Status{from, to}] {
				t.Errorf("CanAdvance(%s, %s) = %t, want %t", from, to, got, !got)
			}
		}
	}
}

func TestOnlyApprovedBranchIsClosedToEdits(t *testing.T) {
	for _, s := range []domain.Status{domain.Approved, domain.Signing, domain.Broadcast, domain.Confirmed, domain.Failed} {
		if s.Open() || !s.Signable() {
			t.Errorf("%s: open = %t, signable = %t", s, s.Open(), s.Signable())
		}
	}
	for _, s := range []domain.Status{domain.Voting, domain.InsufficientFunds, domain.Rejected, domain.Cancelled, domain.Expired} {
		if s.Signable() {
			t.Errorf("%s must not have a signing session", s)
		}
	}
}

// Условия сравниваются по значениям изменяемых полей: два указателя на один и тот же id
// не должны делать условия «разными» и повышать версию заявки зря.
func TestSameEditableComparesValuesNotPointers(t *testing.T) {
	id := uuid.New()
	a := domain.Terms{Kind: domain.KindPotTransfer, AmountZat: 10, Purpose: "x", PotID: &id, Direction: domain.ToPot}
	copyOfID := id
	b := a
	b.PotID = &copyOfID
	if !a.SameEditable(b) {
		t.Error("terms that differ only in pointer identity are reported as changed")
	}
	for name, mutate := range map[string]func(*domain.Terms){
		"amount":    func(t *domain.Terms) { t.AmountZat++ },
		"fee":       func(t *domain.Terms) { t.MaxFeeZat++ },
		"recipient": func(t *domain.Terms) { t.Recipient = "other" },
		"purpose":   func(t *domain.Terms) { t.Purpose = "other" },
	} {
		c := a
		mutate(&c)
		if a.SameEditable(c) {
			t.Errorf("a change of %s is not noticed", name)
		}
	}
}

func TestOnlyPotTransferStaysInsideTheFund(t *testing.T) {
	for kind, signed := range map[domain.Kind]bool{
		domain.KindSpend: true, domain.KindLoan: true, domain.KindReimbursement: true, domain.KindPotTransfer: false,
	} {
		if !kind.Valid() || kind.Signed() != signed {
			t.Errorf("%s: valid = %t, signed = %t", kind, kind.Valid(), kind.Signed())
		}
	}
	if domain.Kind("").Valid() || domain.Kind("donation").Valid() {
		t.Error("an unknown kind is valid")
	}
}
