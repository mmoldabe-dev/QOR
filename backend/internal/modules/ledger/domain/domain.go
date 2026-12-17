// Package domain содержит правила учёта по двойной записи. Суммы это целые zatoshi.
package domain

import (
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"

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

// Префиксы счетов, которые открываются по требованию: копилки, займы и блокировки под гарантии.
const (
	potPrefix       = "pot:"
	loanPrefix      = "receivable:loan:"
	guaranteePrefix = "hold:guarantee:"
)

// PotAccount это счёт копилки.
func PotAccount(id uuid.UUID) string { return potPrefix + id.String() }

// LoanAccount это счёт требования по займу.
func LoanAccount(id uuid.UUID) string { return loanPrefix + id.String() }

// GuaranteeAccount это счёт, на котором заблокированы деньги гаранта под гарантию.
func GuaranteeAccount(id uuid.UUID) string { return guaranteePrefix + id.String() }

// hasID сообщает, что account состоит из prefix и канонической записи UUID: так нельзя подсунуть
// код с лишними символами или другой формой записи того же идентификатора.
func hasID(account, prefix string) bool {
	rest, ok := strings.CutPrefix(account, prefix)
	if !ok {
		return false
	}
	id, err := uuid.Parse(rest)
	return err == nil && id.String() == rest
}

// ValidSource: из этих счетов платят и между ними переводят деньги: свободные деньги и копилка.
func ValidSource(account string) bool {
	return account == AccAvailable || hasID(account, potPrefix)
}

// ValidAsset: счёт требования по займу.
func ValidAsset(account string) bool { return hasID(account, loanPrefix) }

// ValidGuarantee: счёт блокировки под гарантию. Деньги на нём остаются в фонде, но не тратятся.
func ValidGuarantee(account string) bool { return hasID(account, guaranteePrefix) }

// Openable: счета, которые открываются по требованию, а не при создании фонда.
func Openable(account string) bool {
	return hasID(account, potPrefix) || ValidAsset(account) || ValidGuarantee(account)
}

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
	// ErrInvalidAccount это ошибка вызывающего кода: счёт не подходит для операции.
	ErrInvalidAccount = errors.New("invalid ledger account")
	// ErrAccountNotFound: проводка на счёт, который не открыт.
	ErrAccountNotFound = errors.New("ledger account is not open")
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

// Reserve: резерв под одобренный платёж. Резервируется сумма вместе с максимальной комиссией
// со счёта source: свободных денег или копилки.
func Reserve(source string, reserved Zatoshi) ([]Posting, error) {
	if reserved <= 0 {
		return nil, ErrInvalidAmount
	}
	if !ValidSource(source) {
		return nil, ErrInvalidAccount
	}
	return []Posting{{source, -reserved}, {AccHold, reserved}}, nil
}

// Release: возврат резерва на счёт source, когда платёж не состоялся.
func Release(source string, reserved Zatoshi) ([]Posting, error) {
	if reserved <= 0 {
		return nil, ErrInvalidAmount
	}
	if !ValidSource(source) {
		return nil, ErrInvalidAccount
	}
	return []Posting{{AccHold, -reserved}, {source, reserved}}, nil
}

// Settle: окончательное списание после подтверждения сетью. Из резерва уходит платёж и
// фактическая комиссия, неиспользованный остаток комиссии возвращается на счёт source.
func Settle(source string, reserved, amount, fee Zatoshi) ([]Posting, error) {
	return settle(source, AccExternal, reserved, amount, fee)
}

// SettleToAsset: то же, что Settle, но платёж не уходит наружу, а становится требованием
// на счёте asset (заём участнику).
func SettleToAsset(source, asset string, reserved, amount, fee Zatoshi) ([]Posting, error) {
	if !ValidAsset(asset) {
		return nil, ErrInvalidAccount
	}
	return settle(source, asset, reserved, amount, fee)
}

func settle(source, destination string, reserved, amount, fee Zatoshi) ([]Posting, error) {
	if reserved <= 0 || amount <= 0 || fee < 0 {
		return nil, ErrInvalidAmount
	}
	if !ValidSource(source) {
		return nil, ErrInvalidAccount
	}
	if amount+fee > reserved || amount+fee < amount {
		return nil, ErrFeeExceedsReserve
	}
	postings := []Posting{{AccHold, -reserved}, {destination, amount}}
	if fee > 0 {
		postings = append(postings, Posting{AccFees, fee})
	}
	if refund := reserved - amount - fee; refund > 0 {
		postings = append(postings, Posting{source, refund})
	}
	return postings, nil
}

// Transfer: перенос денег между свободными деньгами и копилкой либо между двумя копилками, а
// также между свободными деньгами и счётом блокировки под гарантию.
func Transfer(from, to string, amount Zatoshi) ([]Posting, error) {
	if amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if from == to || !transferEnd(from, to) || !transferEnd(to, from) {
		return nil, ErrInvalidAccount
	}
	return []Posting{{from, -amount}, {to, amount}}, nil
}

// transferEnd проверяет один конец переноса: гарантийный счёт соединяется только со свободными деньгами.
func transferEnd(account, other string) bool {
	if ValidGuarantee(account) {
		return other == AccAvailable
	}
	return ValidSource(account)
}

// Repayment: погашение займа. Деньги уже зачислены как пополнение (external -> available),
// здесь гасится требование: оно убывает, external возвращается к исходному значению.
func Repayment(asset string, amount Zatoshi) ([]Posting, error) {
	if amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if !ValidAsset(asset) {
		return nil, ErrInvalidAccount
	}
	return []Posting{{asset, -amount}, {AccExternal, amount}}, nil
}

// WriteOff: списание остатка долга по займу. Требование гасится без поступления денег:
// проводка та же, что у возврата, но вид операции другой.
func WriteOff(asset string, amount Zatoshi) ([]Posting, error) {
	return Repayment(asset, amount)
}
