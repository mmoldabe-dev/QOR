package domain_test

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/domain"
)

func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.New()
	}
	return out
}

func TestEqualSharesSumToTotalAndGiveRemainderToFirst(t *testing.T) {
	for n := 1; n <= 40; n++ {
		members := ids(n)
		for _, total := range []int64{1, 2, 3, 7, 99, 100, 10_000_000, 2_100_000_000_000_000, 2_099_999_999_999_999} {
			shares := domain.EqualShares(total, members)
			var sum int64
			for i, s := range shares {
				sum += s.ShareZat
				if s.MemberID != members[i] {
					t.Fatalf("order changed at %d", i)
				}
				if i > 0 && s.ShareZat > shares[i-1].ShareZat {
					t.Fatalf("n=%d total=%d: later share %d bigger than earlier %d", n, total, s.ShareZat, shares[i-1].ShareZat)
				}
				if d := s.ShareZat - total/int64(n); d != 0 && d != 1 {
					t.Fatalf("share deviates by %d", d)
				}
			}
			if sum != total {
				t.Fatalf("n=%d total=%d: sum %d", n, total, sum)
			}
		}
	}
	got := domain.EqualShares(10_000_000, ids(3))
	if got[0].ShareZat != 3333334 || got[1].ShareZat != 3333333 || got[2].ShareZat != 3333333 {
		t.Fatalf("contract example: %+v", got)
	}
}

func TestValidateSplit(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	cases := map[string]struct {
		title  string
		total  int64
		shares []domain.Share
		ok     bool
	}{
		"ok":             {"t", 10, []domain.Share{{a, 4}, {b, 6}}, true},
		"zero share ok":  {"t", 10, []domain.Share{{a, 0}, {b, 10}}, true},
		"sum mismatch":   {"t", 10, []domain.Share{{a, 4}, {b, 5}}, false},
		"all zero":       {"t", 0, []domain.Share{{a, 0}}, false},
		"duplicate":      {"t", 10, []domain.Share{{a, 5}, {a, 5}}, false},
		"negative":       {"t", 10, []domain.Share{{a, -1}, {b, 11}}, false},
		"empty":          {"t", 10, nil, false},
		"above supply":   {"t", domain.MaxTotalZat + 1, []domain.Share{{a, domain.MaxTotalZat + 1}}, false},
		"overflow trick": {"t", 10, []domain.Share{{a, 1 << 62}, {b, -(1 << 62) + 10}}, false},
	}
	for name, c := range cases {
		err := domain.ValidateSplit(c.title, c.total, c.shares)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
		if !c.ok && !errors.Is(err, domain.ErrInvalidSplit) {
			t.Errorf("%s: want invalid_split, got %v", name, err)
		}
	}
	if err := domain.ValidateSplit("", 10, []domain.Share{{a, 10}}); err == nil {
		t.Error("empty title accepted")
	}
}

// randomBalances моделирует расходы и расчёты: сумма сальдо всегда нулевая.
func randomBalances(r *rand.Rand, members []uuid.UUID) []domain.Balance {
	net := make(map[uuid.UUID]int64, len(members))
	for range 1 + r.IntN(8) {
		payer := members[r.IntN(len(members))]
		total := 1 + r.Int64N(1_000_000)
		holders := members[:1+r.IntN(len(members))]
		net[payer] += total
		for _, s := range domain.EqualShares(total, holders) {
			net[s.MemberID] -= s.ShareZat
		}
	}
	out := make([]domain.Balance, 0, len(net))
	for id, v := range net {
		out = append(out, domain.Balance{MemberID: id, NetZat: v})
	}
	domain.SortBalances(out)
	return out
}

func TestSimplifyZeroesEveryoneAndIsDeterministic(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for iter := 0; iter < 2000; iter++ {
		members := ids(2 + r.IntN(12))
		balances := randomBalances(r, members)
		var sum int64
		for _, b := range balances {
			sum += b.NetZat
		}
		if sum != 0 {
			t.Fatalf("balances sum %d", sum)
		}
		transfers := domain.Simplify(balances)

		left := make(map[uuid.UUID]int64)
		for _, b := range balances {
			left[b.MemberID] = b.NetZat
		}
		for _, tr := range transfers {
			if tr.AmountZat <= 0 || tr.FromMemberID == tr.ToMemberID {
				t.Fatalf("bad transfer %+v", tr)
			}
			left[tr.FromMemberID] += tr.AmountZat
			left[tr.ToMemberID] -= tr.AmountZat
		}
		for id, v := range left {
			if v != 0 {
				t.Fatalf("member %s left with %d", id, v)
			}
		}
		if len(transfers) > len(balances)-1 && len(balances) > 0 {
			t.Fatalf("%d transfers for %d members", len(transfers), len(balances))
		}
		// Порядок входа не влияет на результат.
		shuffled := append([]domain.Balance(nil), balances...)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		again := domain.Simplify(shuffled)
		if len(again) != len(transfers) {
			t.Fatal("simplify depends on input order")
		}
		for i := range again {
			if again[i] != transfers[i] {
				t.Fatalf("transfer %d differs: %+v vs %+v", i, again[i], transfers[i])
			}
		}
	}
}

func TestSimplifyTiesBrokenByMemberID(t *testing.T) {
	lo, hi := uuid.UUID{1}, uuid.UUID{2}
	debtor := uuid.UUID{9}
	got := domain.Simplify([]domain.Balance{{MemberID: hi, NetZat: 5}, {MemberID: lo, NetZat: 5}, {MemberID: debtor, NetZat: -10}})
	if len(got) != 2 || got[0].ToMemberID != lo || got[1].ToMemberID != hi {
		t.Fatalf("got %+v", got)
	}
	if bytes.Compare(lo[:], hi[:]) >= 0 {
		t.Fatal("test setup")
	}
}

func TestCheckSettlement(t *testing.T) {
	debtor, creditor, other := uuid.New(), uuid.New(), uuid.New()
	balances := []domain.Balance{{MemberID: debtor, NetZat: -30}, {MemberID: creditor, NetZat: 20}, {MemberID: other, NetZat: 10}}
	if err := domain.CheckSettlement(balances, debtor, creditor, 20); err != nil {
		t.Errorf("exact min: %v", err)
	}
	if err := domain.CheckSettlement(balances, debtor, creditor, 21); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("above creditor's claim: %v", err)
	}
	if err := domain.CheckSettlement(balances, creditor, debtor, 1); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("reverse direction: %v", err)
	}
	if err := domain.CheckSettlement(balances, debtor, debtor, 1); !errors.Is(err, domain.ErrSelfSettlement) {
		t.Errorf("self: %v", err)
	}
	if err := domain.CheckSettlement(balances, uuid.New(), creditor, 1); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("unknown debtor: %v", err)
	}
}
