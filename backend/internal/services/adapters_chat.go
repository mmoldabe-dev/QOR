package services

import (
	"context"

	"github.com/google/uuid"

	chatapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
)

type chatMembers struct{ members *membershipapp.Service }

func (a chatMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (chatapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return chatapp.Member{}, err
	}
	return chatapp.Member{ID: m.ID}, nil
}
