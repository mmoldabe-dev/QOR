package services

import (
	"context"

	"github.com/google/uuid"

	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
)

// Адаптеры портов модуля копилок.

type potsMembers struct{ members *membershipapp.Service }

func (a potsMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (potsapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return potsapp.Member{}, err
	}
	return potsapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

type potsLedger struct{ ledger *ledgerapp.Service }

func (a potsLedger) OpenAccount(ctx context.Context, fundID uuid.UUID, code string) error {
	return a.ledger.OpenAccount(ctx, fundID, code)
}

func (a potsLedger) Balance(ctx context.Context, fundID uuid.UUID, code string) (int64, error) {
	balance, err := a.ledger.Balance(ctx, fundID, code)
	return int64(balance), err
}

func (a potsLedger) Balances(ctx context.Context, fundID uuid.UUID) (map[string]int64, error) {
	rows, err := a.ledger.Balances(ctx, fundID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.Code] = int64(row.Balance)
	}
	return out, nil
}
