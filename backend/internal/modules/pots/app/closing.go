package app

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// HasUnsettled сообщает, есть ли в фонде копилка, которая не закрыта или не пуста: закрытию фонда мешает
// любая. Права проверяет вызывающий.
func (s *Service) HasUnsettled(ctx context.Context, fundID uuid.UUID) (bool, error) {
	open, err := s.repo.HasOpen(ctx, fundID)
	if err != nil || open {
		return open, err
	}
	balances, err := s.ledger.Balances(ctx, fundID)
	if err != nil {
		return false, err
	}
	for code, balance := range balances {
		if strings.HasPrefix(code, "pot:") && balance != 0 {
			return true, nil
		}
	}
	return false, nil
}
