package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	calendarapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/app"
	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
)

// Адаптеры портов модуля календаря.

type calendarMembers struct{ members *membershipapp.Service }

func (a calendarMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (calendarapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return calendarapp.Member{}, err
	}
	return calendarapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

type calendarProposals struct{ proposals *proposalsapp.Service }

func (a calendarProposals) OpenDeadlines(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]calendarapp.ProposalDeadline, error) {
	rows, err := a.proposals.OpenDeadlines(ctx, fundID, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]calendarapp.ProposalDeadline, len(rows))
	for i, row := range rows {
		out[i] = calendarapp.ProposalDeadline{ProposalID: row.ProposalID, Purpose: row.Purpose, ExpiresAt: row.ExpiresAt}
	}
	return out, nil
}

type calendarLoans struct{ loans *loansapp.Service }

func (a calendarLoans) DueLoans(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]calendarapp.LoanDeadline, error) {
	rows, err := a.loans.DueLoans(ctx, fundID, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]calendarapp.LoanDeadline, len(rows))
	for i, row := range rows {
		out[i] = calendarapp.LoanDeadline{LoanID: row.LoanID, DueAt: row.DueAt}
	}
	return out, nil
}

type calendarFunds struct{ repo *fundspg.Repository }

func (a calendarFunds) EndsAt(ctx context.Context, fundID uuid.UUID) (*time.Time, error) {
	fund, err := a.repo.Get(ctx, fundID)
	if err != nil {
		return nil, err
	}
	return fund.EndsAt, nil
}
