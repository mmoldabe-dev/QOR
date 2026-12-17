package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	splitsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/app"
	splits "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func toSplit(s splits.Split) api.Split {
	shares := make([]api.SplitShare, len(s.Shares))
	for i, sh := range s.Shares {
		shares[i] = api.SplitShare{MemberId: sh.MemberID, ShareZat: zat(sh.ShareZat)}
	}
	return api.Split{
		Id: s.ID, FundId: s.FundID, Title: s.Title, TotalZat: zat(s.TotalZat), PaidByMemberId: s.PaidByMemberID,
		CreatedByMemberId: s.CreatedByMemberID, Shares: shares, CreatedAt: s.CreatedAt,
	}
}

func (s *Server) ListSplits(ctx context.Context, request api.ListSplitsRequestObject) (api.ListSplitsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *splitsapp.Cursor
	if after != nil {
		cursor = &splitsapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Splits.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.SplitPage{Items: make([]api.Split, 0, len(page.Items))}
	for _, split := range page.Items {
		out.Items = append(out.Items, toSplit(split))
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListSplits200JSONResponse(out), nil
}

func (s *Server) CreateSplit(ctx context.Context, request api.CreateSplitRequestObject) (api.CreateSplitResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	total, err := parseZatoshi(body.TotalZat, splits.ErrInvalidSplit)
	if err != nil {
		return nil, err
	}
	in := splitsapp.CreateInput{Title: body.Title, TotalZat: total, PaidByMemberID: body.PaidByMemberId}
	if body.MemberIds != nil {
		in.MemberIDs = *body.MemberIds
	}
	if body.Shares != nil {
		in.Shares = make([]splits.Share, len(*body.Shares))
		for i, sh := range *body.Shares {
			value, err := parseZatoshi(sh.ShareZat, splits.ErrInvalidSplit)
			if err != nil {
				return nil, err
			}
			in.Shares[i] = splits.Share{MemberID: sh.MemberId, ShareZat: value}
		}
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createSplit:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.Split, error) {
			split, err := s.svc.Splits.Create(ctx, id, request.FundId, in)
			return toSplit(split), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateSplit201JSONResponse(created), nil
}

func (s *Server) GetDebts(ctx context.Context, request api.GetDebtsRequestObject) (api.GetDebtsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	summary, err := s.svc.Splits.Debts(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	out := api.DebtSummary{Balances: make([]api.MemberDebt, len(summary.Balances)), Transfers: make([]api.DebtTransfer, len(summary.Transfers))}
	for i, b := range summary.Balances {
		out.Balances[i] = api.MemberDebt{MemberId: b.MemberID, OwedZat: zat(b.Owed()), OwesZat: zat(b.Owes())}
	}
	for i, t := range summary.Transfers {
		out.Transfers[i] = api.DebtTransfer{FromMemberId: t.FromMemberID, ToMemberId: t.ToMemberID, AmountZat: zat(t.AmountZat)}
	}
	return api.GetDebts200JSONResponse(out), nil
}

func (s *Server) RecordDebtSettlement(ctx context.Context, request api.RecordDebtSettlementRequestObject) (api.RecordDebtSettlementResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	amount, err := parseZatoshi(body.AmountZat, apperr.Invalid("amount_zat must be a positive integer number of zatoshi"))
	if err != nil {
		return nil, err
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	settled, err := idempotency.Do(ctx, s.idem, id, "recordDebtSettlement:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.DebtSettlement, error) {
			st, err := s.svc.Splits.Settle(ctx, id, request.FundId, body.FromMemberId, amount)
			return toSettlement(st), err
		})
	if err != nil {
		return nil, err
	}
	return api.RecordDebtSettlement201JSONResponse(settled), nil
}

func toSettlement(st splits.Settlement) api.DebtSettlement {
	return api.DebtSettlement{
		Id: st.ID, FundId: st.FundID, FromMemberId: st.FromMemberID, ToMemberId: st.ToMemberID,
		AmountZat: zat(st.AmountZat), CreatedAt: st.CreatedAt,
	}
}
