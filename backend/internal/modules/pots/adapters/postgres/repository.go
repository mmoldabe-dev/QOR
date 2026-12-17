// Package postgres хранит копилки в PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Insert(ctx context.Context, fundID, memberID uuid.UUID, name string, target *int64) (domain.Pot, error) {
	row, err := r.q(ctx).InsertPot(ctx, sqlcgen.InsertPotParams{FundID: fundID, Name: name, TargetZat: int8(target), CreatedByMemberID: memberID})
	if db.IsUniqueViolation(err, "pots_active_name_idx") {
		return domain.Pot{}, domain.ErrNameTaken
	}
	if err != nil {
		return domain.Pot{}, fmt.Errorf("insert pot: %w", err)
	}
	return toPot(row), nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Pot, error) {
	row, err := r.q(ctx).GetPot(ctx, id)
	if db.IsNoRows(err) {
		return domain.Pot{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Pot{}, fmt.Errorf("get pot: %w", err)
	}
	return toPot(row), nil
}

func (r *Repository) List(ctx context.Context, fundID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Pot, error) {
	params := sqlcgen.ListPotsParams{FundID: fundID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListPots(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list pots: %w", err)
	}
	out := make([]domain.Pot, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPot(row))
	}
	return out, nil
}

func (r *Repository) Update(ctx context.Context, id uuid.UUID, name *string, target *int64) (domain.Pot, error) {
	row, err := r.q(ctx).UpdatePot(ctx, sqlcgen.UpdatePotParams{ID: id, Name: name, TargetZat: int8(target)})
	if db.IsUniqueViolation(err, "pots_active_name_idx") {
		return domain.Pot{}, domain.ErrNameTaken
	}
	if err != nil {
		return domain.Pot{}, fmt.Errorf("update pot: %w", err)
	}
	return toPot(row), nil
}

func (r *Repository) Close(ctx context.Context, id uuid.UUID) (domain.Pot, error) {
	row, err := r.q(ctx).ClosePot(ctx, id)
	if err != nil {
		return domain.Pot{}, fmt.Errorf("close pot: %w", err)
	}
	return toPot(row), nil
}

func int8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func toPot(row sqlcgen.Pot) domain.Pot {
	p := domain.Pot{ID: row.ID, FundID: row.FundID, Name: row.Name, Status: domain.Status(row.Status), CreatedAt: row.CreatedAt}
	if row.TargetZat.Valid {
		p.TargetZat = &row.TargetZat.Int64
	}
	return p
}

func (r *Repository) HasOpen(ctx context.Context, fundID uuid.UUID) (bool, error) {
	open, err := r.q(ctx).HasOpenPots(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check open pots: %w", err)
	}
	return open, nil
}
