package app

import (
	"context"

	"github.com/google/uuid"
)

// MemberDeposits возвращает суммы подтверждённых пополнений по участникам за всё время: только
// входящие на адрес участника. Участники без пополнений в результат не попадают.
func (s *Service) MemberDeposits(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]int64, error) {
	return s.Repo.MemberDeposits(ctx, fundID)
}
