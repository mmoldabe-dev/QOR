package domain_test

import (
	"math"
	"testing"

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
