package domain

import "testing"

func TestNetFollowsTheFormulaAndClampsAtZero(t *testing.T) {
	for name, tc := range map[string]struct {
		deposits, borrowed, paid, received, want int64
	}{
		"deposits only":                    {deposits: 500, want: 500},
		"loan reduces":                     {deposits: 500, borrowed: 100, want: 400},
		"cover received offsets the loan":  {deposits: 500, borrowed: 100, received: 30, want: 430},
		"cover paid reduces":               {deposits: 500, paid: 30, want: 470},
		"all four terms":                   {deposits: 500, borrowed: 100, paid: 20, received: 30, want: 410},
		"debt above deposits is clamped":   {deposits: 50, borrowed: 300, want: 0},
		"cover can lift a debt above zero": {deposits: 50, borrowed: 300, received: 280, want: 30},
		"exactly zero":                     {deposits: 100, borrowed: 100, want: 0},
		"nothing":                          {want: 0},
	} {
		if got := Net(tc.deposits, tc.borrowed, tc.paid, tc.received); got != tc.want {
			t.Errorf("%s: Net = %d, want %d", name, got, tc.want)
		}
	}
}
