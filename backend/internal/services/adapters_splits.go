package services

import (
	"context"

	"github.com/google/uuid"

	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	splitsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/app"
)

type splitsMembers struct{ members *membershipapp.Service }

func (a splitsMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (splitsapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return splitsapp.Member{}, err
	}
	return splitsapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

func (a splitsMembers) ActiveIDs(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := a.members.ActiveByIDs(ctx, fundID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, len(rows))
	for i, m := range rows {
		out[i] = m.ID
	}
	return out, nil
}
