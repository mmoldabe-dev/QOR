// Package domain содержит правила учёта по двойной записи. Суммы это целые zatoshi.
package domain

import (
	"slices"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Zatoshi int64

// Коды стандартных счетов фонда.
const (
	AccAvailable = "fund:available"
	AccHold      = "hold:outgoing"
	AccExternal  = "external"
	AccFees      = "fees"
)

// StandardAccounts: external и fees могут уходить в минус, остальные нет.
var StandardAccounts = []struct {
	Code          string
	AllowNegative bool
}{
	{AccAvailable, false}, {AccHold, false}, {AccExternal, true}, {AccFees, true},
}

var (
	ErrInvalidAmount       = apperr.Invalid("amount must be positive")
	ErrInsufficientFunds   = apperr.New(apperr.Conflict, "insufficient_funds", "not enough available funds")
	ErrIdempotencyConflict = apperr.New(apperr.Conflict, "idempotency_key_reused", "idempotency key was used for a different operation")
	ErrFeeExceedsReserve   = apperr.New(apperr.Conflict, "fee_exceeds_reserve", "amount and fee exceed the reserved sum")
)

// Posting это изменение одного счёта: плюс прибыло, минус убыло.
type Posting struct {
	Account string
	Amount  Zatoshi
}

// Sum возвращает сумму проводок. Для корректной транзакции она равна нулю.
func Sum(postings []Posting) Zatoshi {
	var total Zatoshi
	for _, p := range postings {
		total += p.Amount
	}
	return total
}

// Normalize сортирует проводки по счёту, чтобы повтор операции сравнивался однозначно.
func Normalize(postings []Posting) []Posting {
	out := slices.Clone(postings)
	slices.SortFunc(out, func(a, b Posting) int {
		switch {
		case a.Account < b.Account:
			return -1
		case a.Account > b.Account:
			return 1
		}
		return 0
	})
	return out
}

// Deposit: пополнение из внешнего мира в свободные деньги.
func Deposit(amount Zatoshi) ([]Posting, error) {
	if amount <= 0 {
		return nil, ErrInvalidAmount
	}
	return []Posting{{AccExternal, -amount}, {AccAvailable, amount}}, nil
}

// Reserve: резерв под одобренный платёж. Резервируется сумма вместе с максимальной комиссией.
func Reserve(reserved Zatoshi) ([]Posting, error) {
	if reserved <= 0 {
		return nil, ErrInvalidAmount
	}
	return []Posting{{AccAvailable, -reserved}, {AccHold, reserved}}, nil
}

// Release: возврат резерва, когда платёж не состоялся.
func Release(reserved Zatoshi) ([]Posting, error) {
	if reserved <= 0 {
		return nil, ErrInvalidAmount
	}
	return []Posting{{AccHold, -reserved}, {AccAvailable, reserved}}, nil
}

// Settle: окончательное списание после подтверждения сетью. Из резерва уходит платёж и
// фактическая комиссия, неиспользованный остаток комиссии возвращается в свободные деньги.
func Settle(reserved, amount, fee Zatoshi) ([]Posting, error) {
	if reserved <= 0 || amount <= 0 || fee < 0 {
		return nil, ErrInvalidAmount
	}
	if amount+fee > reserved || amount+fee < amount {
		return nil, ErrFeeExceedsReserve
	}
	postings := []Posting{{AccHold, -reserved}, {AccExternal, amount}}
	if fee > 0 {
		postings = append(postings, Posting{AccFees, fee})
	}
	if refund := reserved - amount - fee; refund > 0 {
		postings = append(postings, Posting{AccAvailable, refund})
	}
	return postings, nil
}
