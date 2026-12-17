// Package postgres хранит займы, возвраты и гарантии в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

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

func (r *Repository) Insert(ctx context.Context, fundID, proposalID, borrowerMemberID uuid.UUID, principalZat int64, dueAt *time.Time) (uuid.UUID, bool, error) {
	id, err := r.q(ctx).InsertLoan(ctx, sqlcgen.InsertLoanParams{
		FundID: fundID, ProposalID: proposalID, BorrowerMemberID: borrowerMemberID, PrincipalZat: principalZat, DueAt: dueAt,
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

func (r *Repository) WriteOff(ctx context.Context, id, proposalID uuid.UUID) (domain.Loan, error) {
	row, err := r.q(ctx).WriteOffLoan(ctx, sqlcgen.WriteOffLoanParams{ID: id, ProposalID: uuid.NullUUID{UUID: proposalID, Valid: true}})
	if err != nil {
		return domain.Loan{}, fmt.Errorf("write off loan: %w", err)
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

func (r *Repository) DueLoans(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]app.DueLoan, error) {
	rows, err := r.q(ctx).ListDueLoans(ctx, sqlcgen.ListDueLoansParams{FundID: fundID, FromAt: &from, ToAt: &to})
	if err != nil {
		return nil, fmt.Errorf("list due loans: %w", err)
	}
	out := make([]app.DueLoan, 0, len(rows))
	for _, row := range rows {
		// Выборка отсекает займы без срока, но sqlc не знает об этом и отдаёт указатель.
		if row.DueAt == nil {
			continue
		}
		out = append(out, app.DueLoan{LoanID: row.ID, BorrowerMemberID: row.BorrowerMemberID, DueAt: *row.DueAt, OutstandingZat: row.OutstandingZat})
	}
	return out, nil
}

func (r *Repository) InsertGuarantee(ctx context.Context, g domain.Guarantee) (domain.Guarantee, error) {
	row, err := r.q(ctx).InsertGuarantee(ctx, sqlcgen.InsertGuaranteeParams{
		LoanID: g.LoanID, FundID: g.FundID, GuarantorMemberID: g.GuarantorMemberID, AmountZat: g.AmountZat,
	})
	if err != nil {
		return domain.Guarantee{}, fmt.Errorf("insert loan guarantee: %w", err)
	}
	return toGuarantee(row), nil
}

func (r *Repository) ListGuarantees(ctx context.Context, loanID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Guarantee, error) {
	params := sqlcgen.ListGuaranteesParams{LoanID: loanID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListGuarantees(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list loan guarantees: %w", err)
	}
	return toGuarantees(rows), nil
}

func (r *Repository) ActiveGuarantees(ctx context.Context, loanID uuid.UUID) ([]domain.Guarantee, error) {
	rows, err := r.q(ctx).ListActiveGuarantees(ctx, loanID)
	if err != nil {
		return nil, fmt.Errorf("list active loan guarantees: %w", err)
	}
	return toGuarantees(rows), nil
}

func (r *Repository) ActiveGuaranteeTotal(ctx context.Context, loanID uuid.UUID) (int64, error) {
	total, err := r.q(ctx).SumActiveGuarantees(ctx, loanID)
	if err != nil {
		return 0, fmt.Errorf("sum active guarantees of loan: %w", err)
	}
	return total, nil
}

func (r *Repository) Pledged(ctx context.Context, fundID, memberID uuid.UUID) (int64, error) {
	total, err := r.q(ctx).SumPledgedByMember(ctx, sqlcgen.SumPledgedByMemberParams{FundID: fundID, MemberID: memberID})
	if err != nil {
		return 0, fmt.Errorf("sum pledged by member: %w", err)
	}
	return total, nil
}

func (r *Repository) CloseGuarantee(ctx context.Context, id uuid.UUID, status domain.GuaranteeStatus, coveredZat int64) error {
	n, err := r.q(ctx).CloseGuarantee(ctx, sqlcgen.CloseGuaranteeParams{ID: id, Status: string(status), CoveredZat: coveredZat})
	if err != nil {
		return fmt.Errorf("close loan guarantee: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("close loan guarantee %s: %w", id, domain.ErrLoanNotActive)
	}
	return nil
}

func (r *Repository) EquityFigures(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]domain.MemberFigures, error) {
	q := r.q(ctx)
	out := map[uuid.UUID]domain.MemberFigures{}
	borrowed, err := q.SumBorrowedByMember(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("sum borrowed by member: %w", err)
	}
	for _, row := range borrowed {
		f := out[row.MemberID]
		f.BorrowedZat = row.Total
		out[row.MemberID] = f
	}
	paid, err := q.SumCoverPaidByMember(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("sum cover paid by member: %w", err)
	}
	for _, row := range paid {
		f := out[row.MemberID]
		f.CoverPaidZat = row.Total
		out[row.MemberID] = f
	}
	received, err := q.SumCoverReceivedByMember(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("sum cover received by member: %w", err)
	}
	for _, row := range received {
		f := out[row.MemberID]
		f.CoverReceivedZat = row.Total
		out[row.MemberID] = f
	}
	return out, nil
}

func toLoan(row sqlcgen.Loan) domain.Loan {
	loan := domain.Loan{
		ID: row.ID, FundID: row.FundID, ProposalID: row.ProposalID, BorrowerMemberID: row.BorrowerMemberID,
		PrincipalZat: row.PrincipalZat, RepaidZat: row.RepaidZat, WrittenOffZat: row.WrittenOffZat,
		Status: domain.Status(row.Status), DueAt: row.DueAt, CreatedAt: row.CreatedAt,
	}
	if row.WriteoffProposalID.Valid {
		loan.WriteoffProposalID = &row.WriteoffProposalID.UUID
	}
	return loan
}

func toRepayment(row sqlcgen.LoanRepayment) domain.Repayment {
	return domain.Repayment{
		ID: row.ID, LoanID: row.LoanID, FundID: row.FundID, TxID: row.Txid, OutputIndex: row.OutputIndex,
		AmountZat: row.AmountZat, RecordedByMemberID: row.RecordedByMemberID, CreatedAt: row.CreatedAt,
	}
}

func toGuarantees(rows []sqlcgen.LoanGuarantee) []domain.Guarantee {
	out := make([]domain.Guarantee, 0, len(rows))
	for _, row := range rows {
		out = append(out, toGuarantee(row))
	}
	return out
}

func toGuarantee(row sqlcgen.LoanGuarantee) domain.Guarantee {
	return domain.Guarantee{
		ID: row.ID, LoanID: row.LoanID, FundID: row.FundID, GuarantorMemberID: row.GuarantorMemberID, AmountZat: row.AmountZat,
		Status: domain.GuaranteeStatus(row.Status), CoveredZat: row.CoveredZat, CreatedAt: row.CreatedAt, ClosedAt: row.ClosedAt,
	}
}

func (r *Repository) HasActiveLoans(ctx context.Context, fundID uuid.UUID) (bool, error) {
	active, err := r.q(ctx).HasActiveLoans(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check active loans: %w", err)
	}
	return active, nil
}

func (r *Repository) HasActiveGuarantees(ctx context.Context, fundID uuid.UUID) (bool, error) {
	active, err := r.q(ctx).HasActiveGuarantees(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check active guarantees: %w", err)
	}
	return active, nil
}
