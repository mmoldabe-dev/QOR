// Package postgres хранит события календаря в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) LockMember(ctx context.Context, memberID uuid.UUID) error {
	if err := r.q(ctx).LockMemberCalendar(ctx, memberID.String()); err != nil {
		return fmt.Errorf("lock member calendar: %w", err)
	}
	return nil
}

func (r *Repository) CountMember(ctx context.Context, memberID uuid.UUID) (int, error) {
	n, err := r.q(ctx).CountMemberEvents(ctx, memberID)
	if err != nil {
		return 0, fmt.Errorf("count member events: %w", err)
	}
	return int(n), nil
}

func (r *Repository) Insert(ctx context.Context, e domain.Event) (domain.Event, error) {
	row, err := r.q(ctx).InsertEvent(ctx, sqlcgen.InsertEventParams{
		FundID: e.FundID, Title: e.Title, StartsAt: e.StartsAt, RemindAt: e.RemindAt,
		Visibility: string(e.Visibility), CreatedByMemberID: e.CreatedByMemberID,
	})
	if err != nil {
		return domain.Event{}, fmt.Errorf("insert calendar event: %w", err)
	}
	return toEvent(row), nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Event, error) {
	row, err := r.q(ctx).GetEvent(ctx, id)
	if db.IsNoRows(err) {
		return domain.Event{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Event{}, fmt.Errorf("get calendar event: %w", err)
	}
	return toEvent(row), nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	n, err := r.q(ctx).DeleteEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("delete calendar event: %w", err)
	}
	if n == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (r *Repository) List(ctx context.Context, fundID, memberID uuid.UUID, from, to time.Time) ([]domain.Event, error) {
	rows, err := r.q(ctx).ListEvents(ctx, sqlcgen.ListEventsParams{FundID: fundID, MemberID: memberID, FromAt: from, ToAt: to})
	if err != nil {
		return nil, fmt.Errorf("list calendar events: %w", err)
	}
	out := make([]domain.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, toEvent(row))
	}
	return out, nil
}

func (r *Repository) ClaimDue(ctx context.Context, limit int32) ([]app.Reminder, error) {
	rows, err := r.q(ctx).ClaimDueReminders(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("claim due reminders: %w", err)
	}
	out := make([]app.Reminder, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Reminder{
			EventID: row.ID, FundID: row.FundID, Title: row.Title, StartsAt: row.StartsAt.UTC(),
			Visibility: domain.Visibility(row.Visibility), AuthorID: row.CreatedByMemberID,
		})
	}
	return out, nil
}

func toEvent(row sqlcgen.CalendarEvent) domain.Event {
	e := domain.Event{
		ID: row.ID, FundID: row.FundID, Title: row.Title, StartsAt: row.StartsAt.UTC(),
		Visibility: domain.Visibility(row.Visibility), CreatedByMemberID: row.CreatedByMemberID, CreatedAt: row.CreatedAt.UTC(),
	}
	if row.RemindAt != nil {
		remindAt := row.RemindAt.UTC()
		e.RemindAt = &remindAt
	}
	return e
}
