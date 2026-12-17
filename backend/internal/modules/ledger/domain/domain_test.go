package domain

import (
	"errors"
	"testing"
)

func TestPostingsAreBalanced(t *testing.T) {
	for name, build := range map[string]func() ([]Posting, error){
		"deposit":            func() ([]Posting, error) { return Deposit(100) },
		"reserve":            func() ([]Posting, error) { return Reserve(100) },
		"release":            func() ([]Posting, error) { return Release(100) },
		"settle with refund": func() ([]Posting, error) { return Settle(115, 100, 10) },
		"settle exact":       func() ([]Posting, error) { return Settle(110, 100, 10) },
		"settle no fee":      func() ([]Posting, error) { return Settle(100, 100, 0) },
	} {
		postings, err := build()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if sum := Sum(postings); sum != 0 {
			t.Errorf("%s: postings sum = %d, want 0", name, sum)
		}
	}
}

func TestSettleDistributesReserve(t *testing.T) {
	postings, _ := Settle(115, 100, 10)
	want := map[string]Zatoshi{AccHold: -115, AccExternal: 100, AccFees: 10, AccAvailable: 5}
	got := map[string]Zatoshi{}
	for _, p := range postings {
		got[p.Account] += p.Amount
	}
	for account, amount := range want {
		if got[account] != amount {
			t.Errorf("%s = %d, want %d", account, got[account], amount)
		}
	}
}

func TestInvalidAmounts(t *testing.T) {
	for _, amount := range []Zatoshi{0, -1} {
		if _, err := Deposit(amount); !errors.Is(err, ErrInvalidAmount) {
			t.Errorf("Deposit(%d): err = %v", amount, err)
		}
		if _, err := Reserve(amount); !errors.Is(err, ErrInvalidAmount) {
			t.Errorf("Reserve(%d): err = %v", amount, err)
		}
	}
	if _, err := Settle(100, 100, 1); !errors.Is(err, ErrFeeExceedsReserve) {
		t.Errorf("fee above reserve: err = %v", err)
	}
	if _, err := Settle(100, 50, -1); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("negative fee: err = %v", err)
	}
	const huge = Zatoshi(1<<63 - 1)
	if _, err := Settle(huge, huge, 1); !errors.Is(err, ErrFeeExceedsReserve) {
		t.Errorf("overflowing amount and fee: err = %v", err)
	}
}
