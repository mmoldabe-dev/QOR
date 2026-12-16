// Package domain содержит сущности и правила учётных записей.
package domain

import (
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type User struct {
	ID    uuid.UUID
	Email string
	Name  string
}

var (
	ErrEmailTaken         = apperr.New(apperr.Conflict, "email_taken", "email is already registered")
	ErrInvalidCredentials = apperr.New(apperr.Unauthenticated, "invalid_credentials", "invalid email or password")
	ErrUnauthenticated    = apperr.New(apperr.Unauthenticated, "unauthenticated", "a valid session is required")
	ErrRateLimited        = apperr.New(apperr.RateLimited, "rate_limited", "too many attempts, try again later")
)

const (
	MinPasswordLength = 12
	MaxPasswordLength = 128
	MaxEmailLength    = 254
	MaxNameLength     = 100
)

// NormalizeEmail проверяет адрес и приводит его к виду для хранения.
func NormalizeEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > MaxEmailLength || !strings.Contains(email, "@") {
		return "", apperr.Invalid("email is invalid")
	}
	return email, nil
}

func NormalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return "", apperr.Invalid("name must be 1 to 100 characters")
	}
	return name, nil
}

func ValidatePassword(password string) error {
	if n := utf8.RuneCountInString(password); n < MinPasswordLength || n > MaxPasswordLength {
		return apperr.Invalid("password must be 12 to 128 characters")
	}
	return nil
}
