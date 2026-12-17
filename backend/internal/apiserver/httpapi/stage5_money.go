package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func toLoanGuarantee(g loans.Guarantee) api.LoanGuarantee {
	return api.LoanGuarantee{
		Id: g.ID, LoanId: g.LoanID, GuarantorMemberId: g.GuarantorMemberID, AmountZat: zat(g.AmountZat),
		Status: api.LoanGuaranteeStatus(g.Status), CoveredZat: zat(g.CoveredZat), CreatedAt: g.CreatedAt,
	}
}

func toContribution(c equityapp.Contribution) api.Contribution {
	return api.Contribution{
		MemberId: c.MemberID, DepositsZat: zat(c.DepositsZat), BorrowedZat: zat(c.BorrowedZat),
		CoverPaidZat: zat(c.CoverPaidZat), CoverReceivedZat: zat(c.CoverReceivedZat), NetZat: zat(c.NetZat),
	}
}

func (s *Server) ListLoanGuarantees(ctx context.Context, request api.ListLoanGuaranteesRequestObject) (api.ListLoanGuaranteesResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	cursor, err := loansCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := s.svc.Loans.ListGuarantees(ctx, id, request.LoanId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.LoanGuaranteePage{Items: make([]api.LoanGuarantee, 0, len(page.Items)), NextCursor: nextLoansCursor(page.NextCursor)}
	for _, g := range page.Items {
		out.Items = append(out.Items, toLoanGuarantee(g))
	}
	return api.ListLoanGuarantees200JSONResponse(out), nil
}

func (s *Server) CreateLoanGuarantee(ctx context.Context, request api.CreateLoanGuaranteeRequestObject) (api.CreateLoanGuaranteeResponseObject, error) {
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
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Loans.Get(ctx, id, request.LoanId)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createLoanGuarantee:"+request.LoanId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.LoanGuarantee, error) {
			g, err := s.svc.Loans.CreateGuarantee(ctx, id, request.LoanId, amount)
			return toLoanGuarantee(g), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateLoanGuarantee201JSONResponse(created), nil
}

func (s *Server) ListContributions(ctx context.Context, request api.ListContributionsRequestObject) (api.ListContributionsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.svc.Equity.List(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	out := api.ContributionList{Items: make([]api.Contribution, 0, len(rows))}
	for _, c := range rows {
		out.Items = append(out.Items, toContribution(c))
	}
	return api.ListContributions200JSONResponse(out), nil
}
