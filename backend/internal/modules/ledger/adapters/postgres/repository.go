// Package postgres хранит счета и проводки в PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) OpenAccounts(ctx context.Context, fundID uuid.UUID) error {
	for _, acc := range domain.StandardAccounts {
		err := r.q(ctx).CreateAccount(ctx, sqlcgen.CreateAccountParams{FundID: fundID, Code: acc.Code, AllowNegative: acc.AllowNegative})
		if err != nil {
			return fmt.Errorf("create account %s: %w", acc.Code, err)
		}
	}
	return nil
}

func (r *Repository) OpenAccount(ctx context.Context, fundID uuid.UUID, code string) error {
	if err := r.q(ctx).CreateAccount(ctx, sqlcgen.CreateAccountParams{FundID: fundID, Code: code}); err != nil {
		return fmt.Errorf("create account %s: %w", code, err)
	}
	return nil
}

func (r *Repository) Balance(ctx context.Context, fundID uuid.UUID, account string) (domain.Zatoshi, error) {
	balance, err := r.q(ctx).GetAccountBalance(ctx, sqlcgen.GetAccountBalanceParams{FundID: fundID, Code: account})
	if err != nil {
		return 0, fmt.Errorf("get balance of %s: %w", account, err)
	}
	return domain.Zatoshi(balance), nil
}

func (r *Repository) Balances(ctx context.Context, fundID uuid.UUID) ([]app.AccountBalance, error) {
	rows, err := r.q(ctx).ListAccountBalances(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list balances: %w", err)
	}
	out := make([]app.AccountBalance, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.AccountBalance{Code: row.Code, Balance: domain.Zatoshi(row.Balance)})
	}
	return out, nil
}

func (r *Repository) Find(ctx context.Context, fundID uuid.UUID, key string) (*app.Recorded, error) {
	tx, err := r.q(ctx).FindTransaction(ctx, sqlcgen.FindTransactionParams{FundID: fundID, IdempotencyKey: key})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find transaction: %w", err)
	}
	rows, err := r.q(ctx).ListTransactionEntries(ctx, tx.ID)
	if err != nil {
		return nil, fmt.Errorf("list transaction entries: %w", err)
	}
	recorded := &app.Recorded{Kind: tx.Kind}
	for _, row := range rows {
		recorded.Postings = append(recorded.Postings, domain.Posting{Account: row.Code, Amount: domain.Zatoshi(row.AmountZat)})
	}
	return recorded, nil
}

func (r *Repository) Post(ctx context.Context, fundID uuid.UUID, key, kind string, postings []domain.Posting) error {
	q := r.q(ctx)
	txID, err := q.InsertTransaction(ctx, sqlcgen.InsertTransactionParams{FundID: fundID, IdempotencyKey: key, Kind: kind})
	if err != nil {
		return fmt.Errorf("insert transaction: %w", err)
	}
	for _, p := range postings {
		accountID, err := q.GetAccountID(ctx, sqlcgen.GetAccountIDParams{FundID: fundID, Code: p.Account})
		if db.IsNoRows(err) {
			return fmt.Errorf("post to %s: %w", p.Account, domain.ErrAccountNotFound)
		}
		if err != nil {
			return fmt.Errorf("find account %s: %w", p.Account, err)
		}
		if err := q.InsertEntry(ctx, sqlcgen.InsertEntryParams{TransactionID: txID, AccountID: accountID, FundID: fundID, AmountZat: int64(p.Amount)}); err != nil {
			return fmt.Errorf("insert entry: %w", err)
		}
	}
	// Триггеры БД проверяют баланс и отрицательные счета при COMMIT. Дёргаем проверку сейчас,
	// чтобы вернуть понятную ошибку, а не отложить её до коммита.
	if _, err := r.db.Q(ctx).Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23514" {
			return domain.ErrInsufficientFunds
		}
		return fmt.Errorf("check ledger constraints: %w", err)
	}
	// Возвращаем отложенный режим для следующих операций той же транзакции.
	if _, err := r.db.Q(ctx).Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
		return fmt.Errorf("restore deferred constraints: %w", err)
	}
	return nil
}
