// Package postgres хранит займы и возвраты в PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Insert(ctx context.Context, fundID, proposalID, borrowerMemberID uuid.UUID, principalZat int64) (uuid.UUID, bool, error) {
	id, err := r.q(ctx).InsertLoan(ctx, sqlcgen.InsertLoanParams{
		FundID: fundID, ProposalID: proposalID, BorrowerMemberID: borrowerMemberID, PrincipalZat: principalZat,
	})
	if db.IsNoRows(err) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("insert loan: %w", err)
	}
	return id, true, nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Loan, error) {
	row, err := r.q(ctx).GetLoan(ctx, id)
	if db.IsNoRows(err) {
		return domain.Loan{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Loan{}, fmt.Errorf("get loan: %w", err)
	}
	return toLoan(row), nil
}

func (r *Repository) List(ctx context.Context, fundID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Loan, error) {
	params := sqlcgen.ListLoansParams{FundID: fundID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListLoans(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list loans: %w", err)
	}
	out := make([]domain.Loan, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLoan(row))
	}
	return out, nil
}

func (r *Repository) LoanIDs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := r.q(ctx).ListLoanIDsByProposals(ctx, proposalIDs)
	if err != nil {
		return nil, fmt.Errorf("list loan ids by proposals: %w", err)
	}
	out := make(map[uuid.UUID]uuid.UUID, len(rows))
	for _, row := range rows {
		out[row.ProposalID] = row.ID
	}
	return out, nil
}

func (r *Repository) AddRepaid(ctx context.Context, id uuid.UUID, amountZat int64) (domain.Loan, error) {
	row, err := r.q(ctx).AddRepaid(ctx, sqlcgen.AddRepaidParams{ID: id, AmountZat: amountZat})
	if err != nil {
		return domain.Loan{}, fmt.Errorf("add repaid amount: %w", err)
	}
	return toLoan(row), nil
}

func (r *Repository) InsertRepayment(ctx context.Context, rep domain.Repayment) (domain.Repayment, error) {
	row, err := r.q(ctx).InsertRepayment(ctx, sqlcgen.InsertRepaymentParams{
		LoanID: rep.LoanID, FundID: rep.FundID, Txid: rep.TxID, OutputIndex: rep.OutputIndex,
		AmountZat: rep.AmountZat, RecordedByMemberID: rep.RecordedByMemberID,
	})
	if err != nil {
		return domain.Repayment{}, fmt.Errorf("insert loan repayment: %w", err)
	}
	return toRepayment(row), nil
}

func (r *Repository) Attributed(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (int64, error) {
	total, err := r.q(ctx).SumAttributedToDeposit(ctx, sqlcgen.SumAttributedToDepositParams{FundID: fundID, Txid: txid, OutputIndex: outputIndex})
	if err != nil {
		return 0, fmt.Errorf("sum attributed deposit: %w", err)
	}
	return total, nil
}

func (r *Repository) ListRepayments(ctx context.Context, loanID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Repayment, error) {
	params := sqlcgen.ListRepaymentsParams{LoanID: loanID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListRepayments(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list loan repayments: %w", err)
	}
	out := make([]domain.Repayment, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRepayment(row))
	}
	return out, nil
}

func toLoan(row sqlcgen.Loan) domain.Loan {
	return domain.Loan{
		ID: row.ID, FundID: row.FundID, ProposalID: row.ProposalID, BorrowerMemberID: row.BorrowerMemberID,
		PrincipalZat: row.PrincipalZat, RepaidZat: row.RepaidZat, Status: domain.Status(row.Status), CreatedAt: row.CreatedAt,
	}
}

func toRepayment(row sqlcgen.LoanRepayment) domain.Repayment {
	return domain.Repayment{
		ID: row.ID, LoanID: row.LoanID, FundID: row.FundID, TxID: row.Txid, OutputIndex: row.OutputIndex,
		AmountZat: row.AmountZat, RecordedByMemberID: row.RecordedByMemberID, CreatedAt: row.CreatedAt,
	}
}
