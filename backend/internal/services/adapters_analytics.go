package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	analyticsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/analytics/app"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
)

type analyticsMembers struct{ members *membershipapp.Service }

func (a analyticsMembers) Require(ctx context.Context, fundID, userID uuid.UUID) error {
	_, err := a.members.Require(ctx, fundID, userID)
	return err
}

type analyticsLedger struct{ ledger *ledgerapp.Analytics }

func (a analyticsLedger) Series(ctx context.Context, fundID uuid.UUID, from, to time.Time, bucket analyticsapp.Bucket) ([]analyticsapp.Period, error) {
	periods, err := a.ledger.Series(ctx, fundID, from, to, ledgerapp.Bucket(bucket))
	if err != nil {
		return nil, err
	}
	out := make([]analyticsapp.Period, len(periods))
	for i, p := range periods {
		out[i] = analyticsapp.Period{Start: p.Start, InflowZat: p.InflowZat, OutflowZat: p.OutflowZat, FeesZat: p.FeesZat, BalanceZat: p.BalanceZat}
	}
	return out, nil
}

type analyticsRecipients struct{ proposals *proposalsapp.Analytics }

func (a analyticsRecipients) TopRecipients(ctx context.Context, fundID uuid.UUID, from, to time.Time, limit int32) ([]analyticsapp.Recipient, error) {
	rows, err := a.proposals.TopRecipients(ctx, fundID, from, to, limit)
	if err != nil {
		return nil, err
	}
	out := make([]analyticsapp.Recipient, len(rows))
	for i, r := range rows {
		out[i] = analyticsapp.Recipient{Address: r.Address, TotalZat: r.TotalZat, Count: r.Count}
	}
	return out, nil
}
