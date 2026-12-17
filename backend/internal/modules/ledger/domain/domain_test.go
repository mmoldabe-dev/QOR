package domain

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

var (
	testPot  = PotAccount(uuid.MustParse("11111111-1111-4111-8111-111111111111"))
	testLoan = LoanAccount(uuid.MustParse("22222222-2222-4222-8222-222222222222"))
)

func TestPostingsAreBalanced(t *testing.T) {
	for name, build := range map[string]func() ([]Posting, error){
		"deposit":                  func() ([]Posting, error) { return Deposit(100) },
		"reserve":                  func() ([]Posting, error) { return Reserve(AccAvailable, 100) },
		"reserve from pot":         func() ([]Posting, error) { return Reserve(testPot, 100) },
		"release":                  func() ([]Posting, error) { return Release(AccAvailable, 100) },
		"release to pot":           func() ([]Posting, error) { return Release(testPot, 100) },
		"settle with refund":       func() ([]Posting, error) { return Settle(AccAvailable, 115, 100, 10) },
		"settle exact":             func() ([]Posting, error) { return Settle(AccAvailable, 110, 100, 10) },
		"settle no fee":            func() ([]Posting, error) { return Settle(AccAvailable, 100, 100, 0) },
		"settle from pot":          func() ([]Posting, error) { return Settle(testPot, 115, 100, 10) },
		"settle to asset":          func() ([]Posting, error) { return SettleToAsset(AccAvailable, testLoan, 115, 100, 10) },
		"settle to asset from pot": func() ([]Posting, error) { return SettleToAsset(testPot, testLoan, 115, 100, 10) },
		"transfer to pot":          func() ([]Posting, error) { return Transfer(AccAvailable, testPot, 100) },
		"transfer from pot":        func() ([]Posting, error) { return Transfer(testPot, AccAvailable, 100) },
		"repayment":                func() ([]Posting, error) { return Repayment(testLoan, 100) },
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

func sumByAccount(postings []Posting) map[string]Zatoshi {
	out := map[string]Zatoshi{}
	for _, p := range postings {
		out[p.Account] += p.Amount
	}
	return out
}

func wantAccounts(t *testing.T, name string, postings []Posting, want map[string]Zatoshi) {
	t.Helper()
	got := sumByAccount(postings)
	if len(got) != len(want) {
		t.Errorf("%s: accounts = %v, want %v", name, got, want)
	}
	for account, amount := range want {
		if got[account] != amount {
			t.Errorf("%s: %s = %d, want %d", name, account, got[account], amount)
		}
	}
}

func TestSettleDistributesReserve(t *testing.T) {
	postings, _ := Settle(AccAvailable, 115, 100, 10)
	wantAccounts(t, "settle", postings, map[string]Zatoshi{AccHold: -115, AccExternal: 100, AccFees: 10, AccAvailable: 5})
}

// Неиспользованная комиссия возвращается туда, откуда взят резерв.
func TestSettleRefundsToSource(t *testing.T) {
	postings, _ := Settle(testPot, 115, 100, 10)
	wantAccounts(t, "settle from pot", postings, map[string]Zatoshi{AccHold: -115, AccExternal: 100, AccFees: 10, testPot: 5})

	postings, _ = Release(testPot, 115)
	wantAccounts(t, "release to pot", postings, map[string]Zatoshi{AccHold: -115, testPot: 115})
}

// Заём не уходит наружу: платёж оседает в требовании, внешний счёт не затрагивается.
func TestSettleToAssetKeepsAmountInReceivable(t *testing.T) {
	postings, _ := SettleToAsset(testPot, testLoan, 115, 100, 10)
	wantAccounts(t, "settle to asset", postings, map[string]Zatoshi{AccHold: -115, testLoan: 100, AccFees: 10, testPot: 5})
}

func TestRepaymentReducesReceivable(t *testing.T) {
	postings, _ := Repayment(testLoan, 40)
	wantAccounts(t, "repayment", postings, map[string]Zatoshi{testLoan: -40, AccExternal: 40})
}

func TestInvalidAmounts(t *testing.T) {
	for _, amount := range []Zatoshi{0, -1} {
		for name, build := range map[string]func() ([]Posting, error){
			"deposit":   func() ([]Posting, error) { return Deposit(amount) },
			"reserve":   func() ([]Posting, error) { return Reserve(AccAvailable, amount) },
			"release":   func() ([]Posting, error) { return Release(AccAvailable, amount) },
			"transfer":  func() ([]Posting, error) { return Transfer(AccAvailable, testPot, amount) },
			"repayment": func() ([]Posting, error) { return Repayment(testLoan, amount) },
		} {
			if _, err := build(); !errors.Is(err, ErrInvalidAmount) {
				t.Errorf("%s(%d): err = %v", name, amount, err)
			}
		}
	}
	if _, err := Settle(AccAvailable, 100, 100, 1); !errors.Is(err, ErrFeeExceedsReserve) {
		t.Errorf("fee above reserve: err = %v", err)
	}
	if _, err := Settle(AccAvailable, 100, 50, -1); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("negative fee: err = %v", err)
	}
	const huge = Zatoshi(1<<63 - 1)
	if _, err := Settle(AccAvailable, huge, huge, 1); !errors.Is(err, ErrFeeExceedsReserve) {
		t.Errorf("overflowing amount and fee: err = %v", err)
	}
	if _, err := SettleToAsset(AccAvailable, testLoan, huge, huge, 1); !errors.Is(err, ErrFeeExceedsReserve) {
		t.Errorf("overflowing amount and fee to asset: err = %v", err)
	}
}

func TestAccountValidation(t *testing.T) {
	id := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	for account, want := range map[string]bool{
		AccAvailable:                           true,
		"pot:" + id.String():                   true,
		AccHold:                                false,
		AccExternal:                            false,
		AccFees:                                false,
		"":                                     false,
		"pot:":                                 false,
		"pot:not-a-uuid":                       false,
		"pot:" + id.URN():                      false,
		"pot:{" + id.String() + "}":            false,
		"pot:" + id.String() + " ":             false,
		"POT:" + id.String():                   false,
		LoanAccount(id):                        false,
		"receivable:" + id.String():            false,
		"pot:11111111111141118111111111111111": false,
	} {
		if got := ValidSource(account); got != want {
			t.Errorf("ValidSource(%q) = %v, want %v", account, got, want)
		}
	}
	if !ValidAsset(LoanAccount(id)) || ValidAsset(PotAccount(id)) || ValidAsset(AccAvailable) {
		t.Error("ValidAsset accepts something other than a loan account")
	}
}

func TestOperationsRejectWrongAccounts(t *testing.T) {
	for name, build := range map[string]func() ([]Posting, error){
		"reserve from hold":     func() ([]Posting, error) { return Reserve(AccHold, 10) },
		"reserve from external": func() ([]Posting, error) { return Reserve(AccExternal, 10) },
		"release to loan":       func() ([]Posting, error) { return Release(testLoan, 10) },
		"settle from fees":      func() ([]Posting, error) { return Settle(AccFees, 10, 10, 0) },
		"asset is a pot":        func() ([]Posting, error) { return SettleToAsset(AccAvailable, testPot, 10, 10, 0) },
		"asset is available":    func() ([]Posting, error) { return SettleToAsset(AccAvailable, AccAvailable, 10, 10, 0) },
		"transfer to hold":      func() ([]Posting, error) { return Transfer(AccAvailable, AccHold, 10) },
		"transfer from loan":    func() ([]Posting, error) { return Transfer(testLoan, AccAvailable, 10) },
		"transfer to itself":    func() ([]Posting, error) { return Transfer(testPot, testPot, 10) },
		"repay a pot":           func() ([]Posting, error) { return Repayment(testPot, 10) },
		"repay available":       func() ([]Posting, error) { return Repayment(AccAvailable, 10) },
	} {
		if _, err := build(); !errors.Is(err, ErrInvalidAccount) {
			t.Errorf("%s: err = %v, want ErrInvalidAccount", name, err)
		}
	}
}
