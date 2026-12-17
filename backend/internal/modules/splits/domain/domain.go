// Package domain содержит правила разделения расходов и расчёта долгов между участниками.
// Всё здесь вне ledger: деньги фонда не двигаются, это взаимные обязательства участников.
package domain

import (
	"bytes"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	MaxTitleLength = 200
	// MaxTotalZat это весь выпуск ZEC в zatoshi: больший расход невозможен, а суммы
	// по сотням записей заведомо помещаются в int64.
	MaxTotalZat int64 = 21_000_000 * 100_000_000
	// MaxShares ограничивает размер одного расхода (и число строк в ответе).
	MaxShares = 500
)

var (
	ErrInvalidSplit      = apperr.New(apperr.Unprocessable, "invalid_split", "split is inconsistent: shares must be distinct active members and add up to the total")
	ErrAmountExceedsDebt = apperr.New(apperr.Conflict, "amount_exceeds_debt", "amount exceeds the current debt")
	ErrSelfSettlement    = apperr.Invalid("a member cannot settle a debt with themselves")
)

type Share struct {
	MemberID uuid.UUID
	ShareZat int64
}

type Split struct {
	ID                uuid.UUID
	FundID            uuid.UUID
	Title             string
	TotalZat          int64
	PaidByMemberID    uuid.UUID
	CreatedByMemberID uuid.UUID
	Shares            []Share
	CreatedAt         time.Time
}

type Settlement struct {
	ID           uuid.UUID
	FundID       uuid.UUID
	FromMemberID uuid.UUID
	ToMemberID   uuid.UUID
	AmountZat    int64
	CreatedAt    time.Time
}

// Balance это сальдо участника: положительное значит, что ему должны, отрицательное, что должен он.
type Balance struct {
	MemberID uuid.UUID
	NetZat   int64
}

func (b Balance) Owed() int64 { return max(b.NetZat, 0) }
func (b Balance) Owes() int64 { return max(-b.NetZat, 0) }

type Transfer struct {
	FromMemberID uuid.UUID
	ToMemberID   uuid.UUID
	AmountZat    int64
}

// EqualShares делит total поровну; остаток в zatoshi по одному достаётся первым участникам списка.
func EqualShares(total int64, memberIDs []uuid.UUID) []Share {
	n := int64(len(memberIDs))
	base, rest := total/n, total%n
	shares := make([]Share, len(memberIDs))
	for i, id := range memberIDs {
		shares[i] = Share{MemberID: id, ShareZat: base}
		if int64(i) < rest {
			shares[i].ShareZat++
		}
	}
	return shares
}

// ValidateSplit проверяет всё, что видно без БД: название, сумму, непустые различные доли,
// их сумму и наличие хотя бы одной положительной.
func ValidateSplit(title string, total int64, shares []Share) error {
	if n := len([]rune(title)); n < 1 || n > MaxTitleLength {
		return apperr.Invalid("title must be 1-200 characters")
	}
	if total <= 0 || total > MaxTotalZat || len(shares) == 0 || len(shares) > MaxShares {
		return ErrInvalidSplit
	}
	var sum int64
	seen := make(map[uuid.UUID]struct{}, len(shares))
	positive := false
	for _, s := range shares {
		if s.ShareZat < 0 || s.ShareZat > total {
			return ErrInvalidSplit
		}
		if _, dup := seen[s.MemberID]; dup {
			return ErrInvalidSplit
		}
		seen[s.MemberID] = struct{}{}
		sum += s.ShareZat // каждое слагаемое <= total, число долей мало: переполнения нет
		positive = positive || s.ShareZat > 0
	}
	if sum != total || !positive {
		return ErrInvalidSplit
	}
	return nil
}

// Referenced возвращает всех участников расхода без повторов: плательщик и держатели долей.
func Referenced(payer uuid.UUID, shares []Share) []uuid.UUID {
	ids := []uuid.UUID{payer}
	for _, s := range shares {
		if s.MemberID != payer {
			ids = append(ids, s.MemberID)
		}
	}
	return ids
}

// SortBalances упорядочивает сальдо по идентификатору участника: ответ стабилен.
func SortBalances(balances []Balance) {
	slices.SortFunc(balances, func(a, b Balance) int { return bytes.Compare(a.MemberID[:], b.MemberID[:]) })
}

// Simplify строит переводы, после которых все сальдо равны нулю: самый большой должник
// платит самому большому кредитору (при равенстве меньший идентификатор), пока долги не погашены.
// Сумма сальдо должна быть нулевой, иначе остаток не погасить.
func Simplify(balances []Balance) []Transfer {
	debtors := make([]Balance, 0, len(balances))
	creditors := make([]Balance, 0, len(balances))
	for _, b := range balances {
		switch {
		case b.NetZat < 0:
			debtors = append(debtors, Balance{MemberID: b.MemberID, NetZat: -b.NetZat})
		case b.NetZat > 0:
			creditors = append(creditors, b)
		}
	}
	var transfers []Transfer
	for len(debtors) > 0 && len(creditors) > 0 {
		d, c := largest(debtors), largest(creditors)
		amount := min(debtors[d].NetZat, creditors[c].NetZat)
		transfers = append(transfers, Transfer{FromMemberID: debtors[d].MemberID, ToMemberID: creditors[c].MemberID, AmountZat: amount})
		debtors[d].NetZat -= amount
		creditors[c].NetZat -= amount
		if debtors[d].NetZat == 0 {
			debtors = slices.Delete(debtors, d, d+1)
		}
		if creditors[c].NetZat == 0 {
			creditors = slices.Delete(creditors, c, c+1)
		}
	}
	return transfers
}

func largest(items []Balance) int {
	best := 0
	for i := 1; i < len(items); i++ {
		if items[i].NetZat > items[best].NetZat ||
			(items[i].NetZat == items[best].NetZat && bytes.Compare(items[i].MemberID[:], items[best].MemberID[:]) < 0) {
			best = i
		}
	}
	return best
}

// CheckSettlement проверяет расчёт по текущим сальдо: не больше того, что должник должен и что кредитору должны.
func CheckSettlement(balances []Balance, from, to uuid.UUID, amount int64) error {
	if from == to {
		return ErrSelfSettlement
	}
	if amount <= 0 {
		return apperr.Invalid("amount_zat must be positive")
	}
	var owes, owed int64
	for _, b := range balances {
		switch b.MemberID {
		case from:
			owes = b.Owes()
		case to:
			owed = b.Owed()
		}
	}
	if amount > min(owes, owed) {
		return ErrAmountExceedsDebt
	}
	return nil
}
