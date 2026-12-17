// Package postgres хранит фонды в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Create(ctx context.Context, creator uuid.UUID, in app.CreateInput) (domain.Fund, error) {
	row, err := r.q(ctx).CreateFund(ctx, sqlcgen.CreateFundParams{Name: in.Name, Type: string(in.Type), Threshold: in.Threshold, EndsAt: in.EndsAt, CreatedBy: creator})
	if err != nil {
		return domain.Fund{}, fmt.Errorf("create fund: %w", err)
	}
	return toFund(row.ID, row.Name, row.Type, row.Status, row.Threshold, row.EndsAt, row.CreatedAt, ""), nil
}

func (r *Repository) Get(ctx context.Context, fundID uuid.UUID) (domain.Fund, error) {
	row, err := r.q(ctx).GetFund(ctx, fundID)
	if db.IsNoRows(err) {
		return domain.Fund{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Fund{}, fmt.Errorf("get fund: %w", err)
	}
	return toFund(row.ID, row.Name, row.Type, row.Status, row.Threshold, row.EndsAt, row.CreatedAt, ""), nil
}

func (r *Repository) Lock(ctx context.Context, fundID uuid.UUID) (string, error) {
	row, err := r.q(ctx).LockFund(ctx, fundID)
	if db.IsNoRows(err) {
		return "", apperr.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock fund: %w", err)
	}
	return row.Status, nil
}

func (r *Repository) Update(ctx context.Context, fundID uuid.UUID, in app.UpdateInput) (domain.Fund, error) {
	row, err := r.q(ctx).UpdateFund(ctx, sqlcgen.UpdateFundParams{ID: fundID, Name: in.Name, SetEndsAt: in.EndsAt != nil, EndsAt: in.EndsAt})
	if err != nil {
		return domain.Fund{}, fmt.Errorf("update fund: %w", err)
	}
	return toFund(row.ID, row.Name, row.Type, row.Status, row.Threshold, row.EndsAt, row.CreatedAt, ""), nil
}

func (r *Repository) ListForUser(ctx context.Context, userID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Fund, error) {
	params := sqlcgen.ListFundsForUserParams{UserID: userID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListFundsForUser(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list funds: %w", err)
	}
	out := make([]domain.Fund, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFund(row.ID, row.Name, row.Type, row.Status, row.Threshold, row.EndsAt, row.CreatedAt, row.MyRole))
	}
	return out, nil
}

func toFund(id uuid.UUID, name, fundType, status string, threshold int32, endsAt *time.Time, createdAt time.Time, role string) domain.Fund {
	return domain.Fund{ID: id, Name: name, Type: domain.Type(fundType), Status: status, Threshold: threshold, EndsAt: endsAt, CreatedAt: createdAt, MyRole: role}
}

// Status нужен модулю участников, чтобы не принимать приглашения в закрытый фонд.
func (r *Repository) Status(ctx context.Context, fundID uuid.UUID) (string, error) {
	fund, err := r.Get(ctx, fundID)
	return fund.Status, err
}

// LockFund берёт блокировку строки фонда до конца транзакции: основа защиты от двойной траты.
// Реализует интерфейс FundLocker модуля ledger.
func (r *Repository) LockFund(ctx context.Context, fundID uuid.UUID) error {
	_, err := r.Lock(ctx, fundID)
	return err
}

// Activate переводит фонд из keygen в active по итогам создания ключа.
func (r *Repository) Activate(ctx context.Context, fundID uuid.UUID) error {
	n, err := r.q(ctx).ActivateFund(ctx, fundID)
	if err != nil {
		return fmt.Errorf("activate fund: %w", err)
	}
	if n == 0 {
		return domain.ErrFundConflict
	}
	return nil
}

// BeginClosing переводит временный активный фонд в closing; иначе domain.ErrFundConflict.
func (r *Repository) BeginClosing(ctx context.Context, fundID uuid.UUID) error {
	n, err := r.q(ctx).BeginClosingFund(ctx, fundID)
	if err != nil {
		return fmt.Errorf("begin fund closing: %w", err)
	}
	if n == 0 {
		return domain.ErrFundConflict
	}
	return nil
}

// MarkClosed переводит фонд из closing в closed; иначе domain.ErrFundConflict.
func (r *Repository) MarkClosed(ctx context.Context, fundID uuid.UUID) error {
	n, err := r.q(ctx).MarkFundClosed(ctx, fundID)
	if err != nil {
		return fmt.Errorf("mark fund closed: %w", err)
	}
	if n == 0 {
		return domain.ErrFundConflict
	}
	return nil
}

func (r *Repository) ListEnded(ctx context.Context, now time.Time, after uuid.UUID, limit int32) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListEndedFunds(ctx, sqlcgen.ListEndedFundsParams{Now: now, AfterID: after, PageSize: limit})
	if err != nil {
		return nil, fmt.Errorf("list ended funds: %w", err)
	}
	return ids, nil
}
