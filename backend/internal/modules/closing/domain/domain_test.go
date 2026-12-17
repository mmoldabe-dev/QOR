package domain_test

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
)

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

func sum(payouts []domain.Payout) (total int64) {
	for _, p := range payouts {
		total += p.PayoutZat
	}
	return total
}

func byMember(payouts []domain.Payout) map[uuid.UUID]int64 {
	out := make(map[uuid.UUID]int64, len(payouts))
	for _, p := range payouts {
		out[p.MemberID] = p.PayoutZat
	}
	return out
}

func randomShares(r *rand.Rand, n int, maxNet int64) []domain.Share {
	shares := make([]domain.Share, n)
	for i := range shares {
		shares[i] = domain.Share{MemberID: uuid.UUID{14: byte(i >> 8), 15: byte(i)}, NetZat: r.Int64N(maxNet + 1), Address: "utest1a"}
		// Часть участников без вклада: они ничего не получают.
		if r.IntN(5) == 0 {
			shares[i].NetZat = 0
		}
	}
	return shares
}

// Сумма выплат всегда равна пулу, а каждая доля отличается от точной не больше чем на один zatoshi.
func TestAllocateSumsToPoolAndStaysProportional(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		shares := randomShares(r, 1+r.IntN(12), []int64{10, 1000, 1_000_000, 2_100_000_000_000_000}[r.IntN(4)])
		pool := r.Int64N(2_100_000_000_000_000)
		payouts, err := domain.Allocate(pool, shares)
		if err != nil {
			t.Fatal(err)
		}
		total := new(big.Int)
		for _, s := range shares {
			total.Add(total, big.NewInt(s.NetZat))
		}
		if total.Sign() == 0 {
			continue
		}
		if got := sum(payouts); got != pool {
			t.Fatalf("payouts add up to %d, want pool %d (shares %v)", got, pool, shares)
		}
		for i, p := range payouts {
			exact := new(big.Int).Mul(big.NewInt(pool), big.NewInt(shares[i].NetZat))
			floor, rem := new(big.Int).QuoRem(exact, total, new(big.Int))
			want := floor.Int64()
			if p.PayoutZat != want && (rem.Sign() == 0 || p.PayoutZat != want+1) {
				t.Fatalf("member %d: payout %d, exact floor %d (rem %v), net %d, total %v, pool %d", i, p.PayoutZat, want, rem, shares[i].NetZat, total, pool)
			}
			if shares[i].NetZat == 0 && p.PayoutZat != 0 {
				t.Fatalf("member without a share got %d", p.PayoutZat)
			}
		}
	}
}

// Остаток от округления достаётся большим дробным остаткам, равные решаются по идентификатору участника,
// порядок входных данных на результат не влияет.
func TestAllocateRoundingIsDeterministic(t *testing.T) {
	// 10 делится на 1:1:1 -> по 3, один лишний zatoshi у наименьшего идентификатора.
	shares := []domain.Share{{MemberID: id(3), NetZat: 5}, {MemberID: id(1), NetZat: 5}, {MemberID: id(2), NetZat: 5}}
	got, err := domain.Allocate(10, shares)
	if err != nil {
		t.Fatal(err)
	}
	if m := byMember(got); m[id(1)] != 4 || m[id(2)] != 3 || m[id(3)] != 3 {
		t.Errorf("tie split = %v, want id1:4 id2:3 id3:3", m)
	}

	// Пример из контракта: 899 980 000 между 600 000 000 и 300 000 000.
	got, err = domain.Allocate(899_980_000, []domain.Share{{MemberID: id(1), NetZat: 600_000_000}, {MemberID: id(2), NetZat: 300_000_000}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].PayoutZat != 599_986_667 || got[1].PayoutZat != 299_993_333 {
		t.Errorf("contract example = %d / %d, want 599986667 / 299993333", got[0].PayoutZat, got[1].PayoutZat)
	}

	r := rand.New(rand.NewPCG(7, 7))
	for range 500 {
		shares := randomShares(r, 2+r.IntN(8), 1000)
		pool := r.Int64N(5000)
		first, err := domain.Allocate(pool, shares)
		if err != nil {
			t.Fatal(err)
		}
		shuffled := slices.Clone(shares)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		second, err := domain.Allocate(pool, shuffled)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(flatten(first), flatten(second)) {
			t.Fatalf("result depends on the order of members: %v vs %v", first, second)
		}
	}
}

func flatten(payouts []domain.Payout) []int64 {
	sorted := slices.Clone(payouts)
	slices.SortFunc(sorted, func(a, b domain.Payout) int { return slices.Compare(a.MemberID[:], b.MemberID[:]) })
	out := make([]int64, len(sorted))
	for i, p := range sorted {
		out[i] = p.PayoutZat
	}
	return out
}

// Если общий вклад нулевой, пул делится поровну между участниками с адресом; остаток по идентификатору.
func TestAllocateZeroEquitySplitsEquallyAmongMembersWithAddress(t *testing.T) {
	shares := []domain.Share{
		{MemberID: id(1), Address: "utest1a"}, {MemberID: id(2)}, {MemberID: id(3), Address: "utest1c"}, {MemberID: id(4), Address: "utest1d"},
	}
	got, err := domain.Allocate(100, shares)
	if err != nil {
		t.Fatal(err)
	}
	if m := byMember(got); m[id(1)] != 34 || m[id(2)] != 0 || m[id(3)] != 33 || m[id(4)] != 33 {
		t.Errorf("fallback split = %v, want 34/0/33/33", m)
	}

	// Участник с вкладом отключает запасной путь: платят пропорционально, адреса значения не имеют.
	shares[1].NetZat = 1
	if got, _ = domain.Allocate(100, shares); byMember(got)[id(2)] != 100 {
		t.Errorf("sole contributor got %d, want 100", byMember(got)[id(2)])
	}

	// Адресов нет ни у кого: платить некому.
	got, err = domain.Allocate(100, []domain.Share{{MemberID: id(1)}, {MemberID: id(2)}})
	if err != nil || sum(got) != 0 {
		t.Errorf("no addresses: sum = %d, err = %v, want 0", sum(got), err)
	}
}

func TestAllocateEdges(t *testing.T) {
	shares := []domain.Share{{MemberID: id(1), NetZat: 3, Address: "a"}, {MemberID: id(2), NetZat: -5, Address: "b"}}
	got, err := domain.Allocate(0, shares)
	if err != nil || sum(got) != 0 {
		t.Errorf("zero pool: sum = %d, err = %v", sum(got), err)
	}
	// Отрицательный вклад считается нулевым и в расчёте, и в отчёте.
	got, err = domain.Allocate(10, shares)
	if err != nil || got[0].PayoutZat != 10 || got[1].PayoutZat != 0 || got[1].NetZat != 0 {
		t.Errorf("negative net: %+v, err = %v", got, err)
	}
	// Пул у границы int64 с большим вкладом не переполняется.
	got, err = domain.Allocate(math.MaxInt64, []domain.Share{{MemberID: id(1), NetZat: math.MaxInt64}, {MemberID: id(2), NetZat: math.MaxInt64}})
	if err != nil || sum(got) != math.MaxInt64 {
		t.Errorf("huge pool: sum = %d, err = %v", sum(got), err)
	}
	// Суммарный вклад больше 64 бит это ошибка, а не паника. Такие числа невозможны, но проверка дешёвая.
	_, err = domain.Allocate(1, []domain.Share{{MemberID: id(1), NetZat: math.MaxInt64}, {MemberID: id(2), NetZat: math.MaxInt64}, {MemberID: id(3), NetZat: math.MaxInt64}})
	if !errors.Is(err, domain.ErrEquityTooLarge) {
		t.Errorf("overflow err = %v, want ErrEquityTooLarge", err)
	}
	if got, err := domain.Allocate(5, nil); err != nil || len(got) != 0 {
		t.Errorf("no members: %v, %v", got, err)
	}
}

func TestDefaultMaxFee(t *testing.T) {
	for members, want := range map[int]int64{1: 20_000, 2: 20_000, 3: 25_000, 10: 60_000} {
		if got := domain.DefaultMaxFee(members); got != want {
			t.Errorf("DefaultMaxFee(%d) = %d, want %d", members, got, want)
		}
	}
}
