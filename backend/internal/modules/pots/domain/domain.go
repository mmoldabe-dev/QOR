// Package domain содержит правила копилок: названия, цель, статусы.
package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Status string

const (
	Active Status = "active"
	Closed Status = "closed"
)

const MaxNameLength = 100

type Pot struct {
	ID        uuid.UUID
	FundID    uuid.UUID
	Name      string
	TargetZat *int64
	Status    Status
	CreatedAt time.Time
	// BalanceZat заполняется из проводок ledger, в таблице не хранится.
	BalanceZat int64
}

var (
	ErrNotEmpty  = apperr.New(apperr.Conflict, "pot_not_empty", "the pot has a balance or open proposals")
	ErrClosed    = apperr.New(apperr.Conflict, "pot_closed", "the pot is closed")
	ErrNameTaken = apperr.New(apperr.Conflict, "pot_conflict", "an active pot with this name already exists")
	ErrFundState = apperr.New(apperr.Conflict, "fund_state_conflict", "the fund is not active")
)

func NormalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return "", apperr.Invalid("pot name must be 1 to 100 characters")
	}
	return name, nil
}

func ValidateTarget(target *int64) error {
	if target != nil && *target <= 0 {
		return apperr.Invalid("target_zat must be positive")
	}
	return nil
}
