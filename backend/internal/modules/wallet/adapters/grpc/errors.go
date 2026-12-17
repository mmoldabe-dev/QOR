package grpc

import (
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	zcashv1 "github.com/mmoldabe-dev/QOR/backend/internal/gen/zcash/v1"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// ErrProtocol означает, что zcash-svc ответил данными, которых контракт не допускает
// (отрицательная сумма, неизвестное значение enum, пустой идентификатор). Повтор не поможет.
var ErrProtocol = errors.New("zcash-svc protocol violation")

// Error это ошибка вызова zcash-svc. В текст попадают только метод, код gRPC и причина:
// сообщение статуса и тела запросов не включаются, чтобы в логи не уехали ключ просмотра и доли.
type Error struct {
	Method string
	Code   codes.Code
	Reason zcashv1.ErrorReason
	// MemberIDs это участники, чьи commitments или доли не прошли проверку, если сервис их назвал.
	MemberIDs []string
}

func (e *Error) Error() string {
	if e.Reason == zcashv1.ErrorReason_ERROR_REASON_UNSPECIFIED {
		return fmt.Sprintf("zcash-svc %s: %s", e.Method, e.Code)
	}
	return fmt.Sprintf("zcash-svc %s: %s: %s", e.Method, e.Code, e.Reason)
}

// Unwrap связывает причину с ошибкой порта, чтобы работал errors.Is. Причины без
// аналога в порту (WALLET_SYNCING, NETWORK_UNAVAILABLE и коды без ErrorDetail) наружу
// не превращаются: для вызывающего это временный сбой.
func (e *Error) Unwrap() error {
	switch e.Reason {
	case zcashv1.ErrorReason_ERROR_REASON_INVALID_ADDRESS:
		return domain.ErrInvalidAddress
	case zcashv1.ErrorReason_ERROR_REASON_INVALID_SIGNATURE_SHARE:
		return domain.ErrInvalidShare
	case zcashv1.ErrorReason_ERROR_REASON_INVALID_INPUT,
		zcashv1.ErrorReason_ERROR_REASON_INVALID_COMMITMENT,
		zcashv1.ErrorReason_ERROR_REASON_COMMITMENT_REUSED:
		return domain.ErrInvalidInput
	// Закрытый пакет для вызывающего то же, что неизвестный: нужна новая сессия подписи.
	case zcashv1.ErrorReason_ERROR_REASON_FUND_NOT_FOUND,
		zcashv1.ErrorReason_ERROR_REASON_PACKAGE_NOT_FOUND,
		zcashv1.ErrorReason_ERROR_REASON_TRANSACTION_NOT_FOUND,
		zcashv1.ErrorReason_ERROR_REASON_PACKAGE_CLOSED:
		return domain.ErrNotFound
	case zcashv1.ErrorReason_ERROR_REASON_REQUEST_CONFLICT,
		zcashv1.ErrorReason_ERROR_REASON_PACKAGE_ALREADY_SUBMITTED:
		return domain.ErrConflict
	// Раздробленные деньги для попытки подписи так же окончательны, как нехватка денег.
	case zcashv1.ErrorReason_ERROR_REASON_INSUFFICIENT_FUNDS,
		zcashv1.ErrorReason_ERROR_REASON_TOO_MANY_NOTES:
		return domain.ErrInsufficientFunds
	case zcashv1.ErrorReason_ERROR_REASON_FEE_LIMIT_EXCEEDED:
		return domain.ErrFeeLimitExceeded
	default:
		return nil
	}
}

func newError(method string, err error) *Error {
	st := status.Convert(err)
	e := &Error{Method: method, Code: st.Code()}
	for _, d := range st.Details() {
		if detail, ok := d.(*zcashv1.ErrorDetail); ok {
			e.Reason = detail.GetReason()
			e.MemberIDs = detail.GetMemberIds()
			break
		}
	}
	return e
}

// retryable: повторять с тем же request_id имеет смысл только при недоступности и таймауте.
func retryable(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	default:
		return false
	}
}

func protocolError(method, what string) error {
	return fmt.Errorf("zcash-svc %s: %s: %w", method, what, ErrProtocol)
}
