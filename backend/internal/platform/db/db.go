// Package db даёт модулям общую транзакцию: несколько модулей меняют данные
// атомарно, не зная друг о друге. Транзакция передаётся через context.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBTX это то, что принимает sqlc: подходит и пул, и транзакция.
type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type DB struct {
	pool *pgxpool.Pool
}

type txKey struct{}

func New(pool *pgxpool.Pool) *DB { return &DB{pool: pool} }

func (d *DB) Pool() *pgxpool.Pool { return d.pool }

// Q возвращает транзакцию из контекста или пул, если транзакции нет.
func (d *DB) Q(ctx context.Context) DBTX {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return tx
	}
	return d.pool
}

// InTx возвращает true, если контекст уже внутри транзакции.
func InTx(ctx context.Context) bool {
	_, ok := ctx.Value(txKey{}).(pgx.Tx)
	return ok
}

// Do выполняет fn в одной транзакции. Вложенный вызов использует внешнюю транзакцию.
func (d *DB) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if InTx(ctx) {
		return fn(ctx)
	}
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		// Откат идёт на свежем контексте, чтобы отмена запроса не оставила транзакцию висеть.
		if rbErr := tx.Rollback(context.WithoutCancel(ctx)); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
			return errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// IsUniqueViolation сообщает о нарушении уникального ограничения (опционально по имени).
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}

// IsNoRows сообщает, что запрос ничего не вернул.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
