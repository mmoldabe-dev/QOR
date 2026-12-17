// Package domain содержит правила закрытия временного фонда: препятствия и расчёт долей выплаты.
// Суммы это целые zatoshi.
package domain

import (
	"bytes"
	"errors"
	"math/bits"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// Тип и статусы фонда, которые важны закрытию.
const (
	FundTemporary = "temporary"
	FundActive    = "active"
	FundClosing   = "closing"
	FundClosed    = "closed"
)

// Кто начал закрытие; значения совпадают со схемой события fund.closing.
const (
	InitiatedByOwner    = "owner"
	InitiatedBySchedule = "schedule"
)

// Blocker это препятствие закрытию или выплате; значения совпадают с enum blockers в OpenAPI.
type Blocker string

const (
	LoansOutstanding     Blocker = "loans_outstanding"
	PotsNotEmpty         Blocker = "pots_not_empty"
	GuaranteesActive     Blocker = "guarantees_active"
	ProposalsInFlight    Blocker = "proposals_in_flight"
	PayoutAddressMissing Blocker = "payout_address_missing"
	PayoutInProgress     Blocker = "payout_in_progress"
)

// Комиссия по умолчанию для расчёта: ZIP-317 берёт 5000 zatoshi за логическое действие, а транзакции
// выплаты нужны выход каждому участнику, сдача и вход. Владелец может задать свой предел при создании выплаты.
// Оценка предполагает небольшое число входных нот: комиссия ZIP-317 растёт и с числом входов (spends), а их
// число зависит от состояния кошелька. Формулу нужно сверить с zcash-svc.
//
// По этому же пределу решается, есть ли что делить: остаток не больше него считается пылью, и фонд закрывается.
const (
	MarginalFeeZat      = 5_000
	MinDefaultMaxFeeZat = 20_000
)

// DefaultMaxFee возвращает предел комиссии для расчёта выплаты на данное число участников.
func DefaultMaxFee(members int) int64 {
	return max(MinDefaultMaxFeeZat, MarginalFeeZat*int64(members+2))
}

var (
	ErrClosingNotAllowed = apperr.New(apperr.Conflict, "closing_not_allowed", "only a temporary fund can be closed")
	ErrFundState         = apperr.New(apperr.Conflict, "fund_state_conflict", "the fund state does not allow this operation")
	ErrAddressMissing    = apperr.New(apperr.Conflict, "payout_address_missing", "a member with a share has no payout address")
	ErrPayoutInProgress  = apperr.New(apperr.Conflict, "payout_in_progress", "a closing payout is already being voted on or signed")
	ErrNothingToPay      = apperr.New(apperr.Unprocessable, "invalid_amount", "nothing to pay out: the free balance does not exceed the fee limit, close the fund with POST /funds/{id}/close")
	ErrInvalidAddress    = apperr.New(apperr.Unprocessable, "invalid_recipient", "payout address is not a valid testnet address")
	ErrAddressNotSet     = apperr.New(apperr.NotFound, "payout_address_not_set", "the member has not set a payout address")
	ErrUnavailable       = apperr.New(apperr.Unavailable, "service_unavailable", "the payment provider is temporarily unavailable")
	// ErrEquityTooLarge: суммарный вклад не помещается в 64 бита; на реальных суммах невозможно.
	ErrEquityTooLarge = errors.New("total equity overflows")
)

// Blocked возвращает ошибку closing_blocked со списком препятствий.
func Blocked(blockers []Blocker) error {
	names := make([]string, len(blockers))
	for i, b := range blockers {
		names[i] = string(b)
	}
	return apperr.New(apperr.Conflict, "closing_blocked", "closing is blocked: "+strings.Join(names, ", "))
}

// Share это вклад участника и его адрес выплаты (пустой, если не задан).
type Share struct {
	MemberID uuid.UUID
	NetZat   int64
	Address  string
}

// Payout это доля выплаты участника.
type Payout struct {
	MemberID  uuid.UUID
	NetZat    int64
	PayoutZat int64
	Address   string
}

// Allocate делит pool между участниками пропорционально чистому вкладу. Каждому достаётся floor(pool * net / сумма),
// оставшиеся zatoshi раздаются по одному тем, у кого больше дробный остаток; равные остатки разрешаются по
// возрастанию идентификатора участника, поэтому результат не зависит от порядка shares. Сумма выплат
// всегда равна pool, если есть кого платить.
//
// Если общий вклад нулевой, а pool положителен, pool делится поровну между участниками с адресом выплаты.
// Если и таких нет, платить некому: все выплаты нулевые.
func Allocate(pool int64, shares []Share) ([]Payout, error) {
	weights := make([]uint64, len(shares))
	var total uint64
	for i, s := range shares {
		weights[i] = uint64(max(s.NetZat, 0))
		var carry uint64
		if total, carry = bits.Add64(total, weights[i], 0); carry != 0 {
			return nil, ErrEquityTooLarge
		}
	}
	if total == 0 {
		for i, s := range shares {
			if s.Address != "" {
				weights[i] = 1
				total++
			}
		}
	}
	out := make([]Payout, len(shares))
	for i, s := range shares {
		out[i] = Payout{MemberID: s.MemberID, NetZat: max(s.NetZat, 0), Address: s.Address}
	}
	if total == 0 || pool <= 0 {
		return out, nil
	}

	remainders := make([]uint64, len(shares))
	var given uint64
	for i, w := range weights {
		if w == 0 {
			continue
		}
		// pool * w до 128 бит: произведение не переполняется. Частное не больше pool, поэтому Div64 не паникует.
		hi, lo := bits.Mul64(uint64(pool), w)
		quotient, remainder := bits.Div64(hi, lo, total)
		out[i].PayoutZat, remainders[i] = int64(quotient), remainder
		given += quotient
	}
	byRemainder := make([]int, 0, len(shares))
	for i, r := range remainders {
		if r > 0 {
			byRemainder = append(byRemainder, i)
		}
	}
	slices.SortFunc(byRemainder, func(a, b int) int {
		if remainders[a] != remainders[b] {
			if remainders[a] > remainders[b] {
				return -1
			}
			return 1
		}
		return bytes.Compare(shares[a].MemberID[:], shares[b].MemberID[:])
	})
	// Сумма остатков равна left * total, а каждый остаток меньше total: остатков больше нуля не меньше left + 1.
	for _, i := range byRemainder[:uint64(pool)-given] {
		out[i].PayoutZat++
	}
	return out, nil
}
