package domain

import "github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"

// Ошибки кошелька фонда. Коды совпадают с OpenAPI.
var (
	ErrWalletNotReady = apperr.New(apperr.Conflict, "wallet_not_ready", "the fund wallet is not registered yet")
	// ErrFundClosing: закрывающийся и закрытый фонд новых адресов пополнения не выдаёт.
	ErrFundClosing = apperr.New(apperr.Conflict, "fund_state_conflict", "the fund is closing or closed and accepts no new deposit addresses")
	// ErrResultConflict: кошелёк уже зарегистрирован с другим групповым пакетом.
	ErrResultConflict = apperr.New(apperr.Conflict, "keygen_result_conflict", "the fund wallet is registered with a different group package")
	// ErrUnavailable: провайдер сейчас не ответил. Повтор с теми же данными безопасен.
	ErrUnavailable = apperr.New(apperr.Unavailable, "service_unavailable", "the payment provider is temporarily unavailable")
	// ErrDepositNotOwned: пополнение есть, но сделано не на адрес этого участника.
	ErrDepositNotOwned = apperr.New(apperr.Unprocessable, "deposit_not_owned", "the deposit was not made to this member's address")
)
