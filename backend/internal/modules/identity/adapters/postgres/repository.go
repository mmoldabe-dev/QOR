// Package postgres хранит учётные записи и сессии в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) CreateUser(ctx context.Context, email, name, passwordHash string) (domain.User, error) {
	row, err := r.q(ctx).CreateUser(ctx, sqlcgen.CreateUserParams{Email: email, Name: name, PasswordHash: passwordHash})
	if db.IsUniqueViolation(err, "users_email_lower_key") {
		return domain.User{}, domain.ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	return domain.User{ID: row.ID, Email: row.Email, Name: row.Name}, nil
}

func (r *Repository) UserByEmail(ctx context.Context, email string) (app.StoredUser, error) {
	row, err := r.q(ctx).GetUserByEmail(ctx, email)
	if db.IsNoRows(err) {
		return app.StoredUser{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return app.StoredUser{}, fmt.Errorf("get user by email: %w", err)
	}
	return app.StoredUser{User: domain.User{ID: row.ID, Email: row.Email, Name: row.Name}, PasswordHash: row.PasswordHash}, nil
}

func (r *Repository) CreateSession(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error {
	if err := r.q(ctx).CreateSession(ctx, sqlcgen.CreateSessionParams{UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt}); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (r *Repository) UserBySession(ctx context.Context, tokenHash []byte) (domain.User, error) {
	row, err := r.q(ctx).GetSessionUser(ctx, tokenHash)
	if db.IsNoRows(err) {
		return domain.User{}, domain.ErrUnauthenticated
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("get session user: %w", err)
	}
	return domain.User{ID: row.ID, Email: row.Email, Name: row.Name}, nil
}

func (r *Repository) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if err := r.q(ctx).DeleteSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (r *Repository) HitRateLimit(ctx context.Context, key string, window time.Duration) (int, error) {
	hits, err := r.q(ctx).HitRateLimit(ctx, sqlcgen.HitRateLimitParams{Key: key, WindowSeconds: window.Seconds()})
	if err != nil {
		return 0, fmt.Errorf("hit rate limit: %w", err)
	}
	return int(hits), nil
}

func (r *Repository) ResetRateLimit(ctx context.Context, key string) error {
	if err := r.q(ctx).ResetRateLimit(ctx, key); err != nil {
		return fmt.Errorf("reset rate limit: %w", err)
	}
	return nil
}

func (r *Repository) PurgeExpiredSessions(ctx context.Context) error {
	if _, err := r.q(ctx).DeleteExpiredSessions(ctx); err != nil {
		return fmt.Errorf("delete expired sessions: %w", err)
	}
	return nil
}
