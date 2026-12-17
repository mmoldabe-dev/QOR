package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// MemberDepositsBetween возвращает суммы подтверждённых пополнений по участникам за [from, to).
// Время берётся по подтверждению: это же время у проводки пополнения в ledger.
// Пополнения без привязки к участнику не входят. Права проверяет вызывающий.
func (s *Service) MemberDepositsBetween(ctx context.Context, fundID uuid.UUID, from, to time.Time) (map[uuid.UUID]int64, error) {
	return s.Repo.MemberDepositsBetween(ctx, fundID, from, to)
}
