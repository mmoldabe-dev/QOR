// Package domain содержит правила чата фонда: неизменяемое сообщение и проверка текста.
package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	MaxBodyRunes = 2000
	// RateLimit это число сообщений участника за RateWindow.
	RateLimit  = 30
	RateWindow = time.Minute
)

var (
	ErrInvalidBody = apperr.Invalid("message body must be 1-2000 characters without leading or trailing whitespace")
	ErrRateLimited = apperr.New(apperr.RateLimited, "rate_limited", "too many messages, try again later")
)

type Message struct {
	ID             uuid.UUID
	FundID         uuid.UUID
	AuthorMemberID uuid.UUID
	Body           string
	CreatedAt      time.Time
}

// NormalizeBody обрезает пробелы и проверяет длину в символах. Нулевой байт Postgres в text не принимает.
func NormalizeBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", ErrInvalidBody
	}
	if n := utf8.RuneCountInString(body); n < 1 || n > MaxBodyRunes {
		return "", ErrInvalidBody
	}
	return body, nil
}
