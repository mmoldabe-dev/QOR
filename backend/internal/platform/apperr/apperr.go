// Package apperr содержит ошибки приложения, не привязанные к HTTP: вид ошибки и машинный код.
// Транспорт сам переводит вид в статус ответа.
package apperr

import "errors"

type Kind int

const (
	Validation Kind = iota + 1
	Unauthenticated
	Forbidden
	NotFound
	Conflict
	Gone
	RateLimited
	NotImplemented
	Unprocessable
	Unavailable
)

type Error struct {
	Kind    Kind
	Code    string
	Message string
}

func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// As возвращает ошибку приложения из цепочки, если она там есть.
func As(err error) (*Error, bool) {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

// Invalid создаёт ошибку проверки входных данных.
func Invalid(message string) *Error { return New(Validation, "validation_failed", message) }

var (
	ErrNotFound  = New(NotFound, "not_found", "resource not found")
	ErrForbidden = New(Forbidden, "forbidden", "insufficient permissions")
)
