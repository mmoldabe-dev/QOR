// Package postgres хранит адреса выплат и отметки неудавшегося планового закрытия в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) SetAddress(ctx context.Context, fundID, memberID uuid.UUID, address string) error {
	err := r.q(ctx).UpsertPayoutAddress(ctx, sqlcgen.UpsertPayoutAddressParams{MemberID: memberID, FundID: fundID, Address: address})
	if err != nil {
		return fmt.Errorf("set payout address: %w", err)
	}
	return nil
}

func (r *Repository) Address(ctx context.Context, memberID uuid.UUID) (string, error) {
	address, err := r.q(ctx).GetPayoutAddress(ctx, memberID)
	if db.IsNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get payout address: %w", err)
	}
	return address, nil
}

func (r *Repository) Addresses(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := r.q(ctx).ListPayoutAddresses(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list payout addresses: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		out[row.MemberID] = row.Address
	}
	return out, nil
}

func (r *Repository) NoteBlocked(ctx context.Context, fundID uuid.UUID, endsAt time.Time, blockers []string) (bool, error) {
	_, err := r.q(ctx).NoteClosingBlocked(ctx, sqlcgen.NoteClosingBlockedParams{FundID: fundID, EndsAt: endsAt, Blockers: blockers})
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("note blocked closing: %w", err)
	}
	return true, nil
}

func (r *Repository) BlockNoted(ctx context.Context, fundID uuid.UUID, endsAt time.Time) (bool, error) {
	noted, err := r.q(ctx).IsClosingBlockNoted(ctx, sqlcgen.IsClosingBlockNotedParams{FundID: fundID, EndsAt: endsAt})
	if err != nil {
		return false, fmt.Errorf("check closing block mark: %w", err)
	}
	return noted, nil
}

func (r *Repository) MarkScheduled(ctx context.Context, fundID uuid.UUID) error {
	if err := r.q(ctx).MarkScheduledClosing(ctx, fundID); err != nil {
		return fmt.Errorf("mark scheduled closing: %w", err)
	}
	return nil
}

func (r *Repository) ForgetScheduled(ctx context.Context, fundID uuid.UUID) error {
	if err := r.q(ctx).ForgetScheduledClosing(ctx, fundID); err != nil {
		return fmt.Errorf("forget scheduled closing: %w", err)
	}
	return nil
}

func (r *Repository) ScheduledClosings(ctx context.Context, after uuid.UUID, limit int32) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListScheduledClosings(ctx, sqlcgen.ListScheduledClosingsParams{AfterID: after, PageSize: limit})
	if err != nil {
		return nil, fmt.Errorf("list scheduled closings: %w", err)
	}
	return ids, nil
}
