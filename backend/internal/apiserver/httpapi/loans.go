package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func toLoan(l loans.Loan) api.Loan {
	return api.Loan{
		Id: l.ID, FundId: l.FundID, ProposalId: l.ProposalID, BorrowerMemberId: l.BorrowerMemberID,
		PrincipalZat: zat(l.PrincipalZat), RepaidZat: zat(l.RepaidZat), OutstandingZat: zat(l.Outstanding()),
		Status: api.LoanStatus(l.Status), DueAt: l.DueAt, CreatedAt: l.CreatedAt,
	}
}

func toLoanRepayment(r loans.Repayment) api.LoanRepayment {
	return api.LoanRepayment{
		Id: r.ID, LoanId: r.LoanID, Txid: r.TxID, OutputIndex: r.OutputIndex, AmountZat: zat(r.AmountZat), CreatedAt: r.CreatedAt,
	}
}

func loansCursor(value *string) (*loansapp.Cursor, error) {
	after, err := decodeCursor(value)
	if err != nil || after == nil {
		return nil, err
	}
	return &loansapp.Cursor{At: after.At, ID: after.ID}, nil
}

func nextLoansCursor(next *loansapp.Cursor) *string {
	if next == nil {
		return nil
	}
	encoded := pagination.Cursor{At: next.At, ID: next.ID}.Encode()
	return &encoded
}

func (s *Server) ListLoans(ctx context.Context, request api.ListLoansRequestObject) (api.ListLoansResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	cursor, err := loansCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := s.svc.Loans.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.LoanPage{Items: make([]api.Loan, 0, len(page.Items)), NextCursor: nextLoansCursor(page.NextCursor)}
	for _, l := range page.Items {
		out.Items = append(out.Items, toLoan(l))
	}
	return api.ListLoans200JSONResponse(out), nil
}

func (s *Server) GetLoan(ctx context.Context, request api.GetLoanRequestObject) (api.GetLoanResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	loan, err := s.svc.Loans.Get(ctx, id, request.LoanId)
	if err != nil {
		return nil, err
	}
	return api.GetLoan200JSONResponse(toLoan(loan)), nil
}

func (s *Server) ListLoanRepayments(ctx context.Context, request api.ListLoanRepaymentsRequestObject) (api.ListLoanRepaymentsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	cursor, err := loansCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := s.svc.Loans.ListRepayments(ctx, id, request.LoanId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.LoanRepaymentPage{Items: make([]api.LoanRepayment, 0, len(page.Items)), NextCursor: nextLoansCursor(page.NextCursor)}
	for _, r := range page.Items {
		out.Items = append(out.Items, toLoanRepayment(r))
	}
	return api.ListLoanRepayments200JSONResponse(out), nil
}

func (s *Server) RecordLoanRepayment(ctx context.Context, request api.RecordLoanRepaymentRequestObject) (api.RecordLoanRepaymentResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	amount, err := parseZatoshi(body.AmountZat, loans.ErrInvalidAmount)
	if err != nil {
		return nil, err
	}
	in := loansapp.RepaymentInput{TxID: body.Txid, AmountZat: amount}
	if body.OutputIndex != nil {
		in.OutputIndex = *body.OutputIndex
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Loans.Get(ctx, id, request.LoanId)
		return err
	}
	recorded, err := idempotency.Do(ctx, s.idem, id, "recordLoanRepayment:"+request.LoanId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.LoanRepayment, error) {
			r, err := s.svc.Loans.RecordRepayment(ctx, id, request.LoanId, in)
			return toLoanRepayment(r), err
		})
	if err != nil {
		return nil, err
	}
	return api.RecordLoanRepayment201JSONResponse(recorded), nil
}
