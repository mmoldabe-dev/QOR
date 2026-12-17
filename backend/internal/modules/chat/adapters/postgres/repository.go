// Package postgres хранит сообщения чата в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) LockAuthor(ctx context.Context, memberID uuid.UUID) error {
	if err := r.q(ctx).LockChatAuthor(ctx, memberID.String()); err != nil {
		return fmt.Errorf("lock chat author: %w", err)
	}
	return nil
}

func (r *Repository) CountSince(ctx context.Context, memberID uuid.UUID, since time.Time) (int, error) {
	n, err := r.q(ctx).CountChatMessagesSince(ctx, sqlcgen.CountChatMessagesSinceParams{AuthorMemberID: memberID, Since: since})
	if err != nil {
		return 0, fmt.Errorf("count chat messages: %w", err)
	}
	return int(n), nil
}

func (r *Repository) Insert(ctx context.Context, m domain.Message) (domain.Message, error) {
	row, err := r.q(ctx).InsertChatMessage(ctx, sqlcgen.InsertChatMessageParams{
		FundID: m.FundID, AuthorMemberID: m.AuthorMemberID, Body: m.Body, CreatedAt: m.CreatedAt,
	})
	if err != nil {
		return domain.Message{}, fmt.Errorf("insert chat message: %w", err)
	}
	return toMessage(row), nil
}

func (r *Repository) List(ctx context.Context, fundID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Message, error) {
	params := sqlcgen.ListChatMessagesParams{FundID: fundID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListChatMessages(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	out := make([]domain.Message, len(rows))
	for i, row := range rows {
		out[i] = toMessage(row)
	}
	return out, nil
}

func toMessage(row sqlcgen.ChatMessage) domain.Message {
	return domain.Message{ID: row.ID, FundID: row.FundID, AuthorMemberID: row.AuthorMemberID, Body: row.Body, CreatedAt: row.CreatedAt}
}
