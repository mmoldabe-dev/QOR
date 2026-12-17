package app

import (
	"context"

	"github.com/google/uuid"
)

// HasOutstanding сообщает, есть ли в фонде заём с остатком долга. Права проверяет вызывающий.
func (s *Service) HasOutstanding(ctx context.Context, fundID uuid.UUID) (bool, error) {
	return s.repo.HasActiveLoans(ctx, fundID)
}

// HasActiveGuarantees сообщает, есть ли в фонде действующая гарантия. Права проверяет вызывающий.
func (s *Service) HasActiveGuarantees(ctx context.Context, fundID uuid.UUID) (bool, error) {
	return s.repo.HasActiveGuarantees(ctx, fundID)
}
