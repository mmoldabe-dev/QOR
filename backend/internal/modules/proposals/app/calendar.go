package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Deadline это срок голосования открытой заявки для календаря.
type Deadline struct {
	ProposalID uuid.UUID
	Purpose    string
	ExpiresAt  time.Time
}

// OpenDeadlines возвращает сроки голосования заявок фонда в статусе voting или insufficient_funds,
// истекающие в [from, to), по возрастанию срока.
func (s *Service) OpenDeadlines(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]Deadline, error) {
	return s.repo.OpenDeadlines(ctx, fundID, from, to)
}
