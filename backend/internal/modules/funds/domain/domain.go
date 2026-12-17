// Package domain содержит сущность фонда и правила её параметров.
package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Type string

const (
	Permanent Type = "permanent"
	Temporary Type = "temporary"
	Family    Type = "family"
)

const (
	StatusKeygen  = "keygen"
	StatusActive  = "active"
	StatusClosing = "closing"
	StatusClosed  = "closed"

	MinThreshold  = 2
	MaxNameLength = 100
)

type Fund struct {
	ID        uuid.UUID
	Name      string
	Type      Type
	Status    string
	Threshold int32
	EndsAt    *time.Time
	CreatedAt time.Time
	MyRole    string
}

var (
	ErrFundConflict = apperr.New(apperr.Conflict, "fund_conflict", "the fund state does not allow this operation")
	// ErrClosingNotAllowed: закрывать можно только временный фонд.
	ErrClosingNotAllowed = apperr.New(apperr.Conflict, "closing_not_allowed", "only a temporary fund can be closed")
)

func (t Type) Valid() bool { return t == Permanent || t == Temporary || t == Family }

// CanClose сообщает, можно ли закрыть фонд такого типа.
func (t Type) CanClose() bool { return t == Temporary }

func NormalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return "", apperr.Invalid("fund name must be 1 to 100 characters")
	}
	return name, nil
}

// ValidateParams проверяет сочетание типа, порога и даты окончания при создании.
func ValidateParams(t Type, threshold int32, endsAt *time.Time, now time.Time) error {
	if !t.Valid() {
		return apperr.Invalid("unknown fund type")
	}
	if threshold < MinThreshold {
		return apperr.Invalid("threshold must be at least 2")
	}
	return ValidateEndsAt(t, endsAt, now, t == Temporary)
}

// ValidateEndsAt: дата окончания только у временного фонда и обязательно в будущем.
func ValidateEndsAt(t Type, endsAt *time.Time, now time.Time, required bool) error {
	switch {
	case endsAt == nil && required:
		return apperr.Invalid("a temporary fund requires ends_at")
	case endsAt != nil && t != Temporary:
		return apperr.Invalid("ends_at is allowed only for a temporary fund")
	case endsAt != nil && !endsAt.After(now):
		return apperr.Invalid("ends_at must be in the future")
	}
	return nil
}
