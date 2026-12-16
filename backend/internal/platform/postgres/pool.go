package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxConnectAttempts = 5
	connectTimeout     = 3 * time.Second
	connectRetryDelay  = time.Second
)

func Open(ctx context.Context, databaseURL string, logger *slog.Logger) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL is invalid")
	}
	poolConfig.ConnConfig.ConnectTimeout = connectTimeout

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}

	if err := waitForConnection(ctx, pool.Ping, logger); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func waitForConnection(ctx context.Context, ping func(context.Context) error, logger *slog.Logger) error {
	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, connectTimeout)
		err := ping(attemptCtx)
		cancel()

		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			logger.InfoContext(ctx, "postgres connected", "attempt", attempt)
			return nil
		}

		reason := connectionFailureReason(err)
		if !isRetryable(err) {
			return fmt.Errorf("connect to PostgreSQL: %s", reason)
		}
		if attempt == maxConnectAttempts {
			return fmt.Errorf("connect to PostgreSQL after %d attempts: %s", attempt, reason)
		}

		logger.WarnContext(ctx, "postgres connection failed, retrying",
			"attempt", attempt,
			"max_attempts", maxConnectAttempts,
			"reason", reason,
			"retry_in_ms", connectRetryDelay.Milliseconds(),
		)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(connectRetryDelay):
		}
	}
}

// isRetryable отделяет временные сбои от ошибок конфигурации: неверный пароль или
// несуществующая БД не исправятся повтором. Ошибки класса 28 (авторизация), 3D000, 42xxx.
// 57P03 означает, что сервер ещё запускается, это стоит повторить.
func isRetryable(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return true
	}
	if pgErr.Code == "57P03" {
		return true
	}
	return !strings.HasPrefix(pgErr.Code, "28") && pgErr.Code != "3D000" && !strings.HasPrefix(pgErr.Code, "42")
}

func connectionFailureReason(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.As(err, &pgErr):
		return "SQLSTATE " + pgErr.SQLState()
	default:
		return "connection_failed"
	}
}
