package httpapi

import (
	"context"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	closingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
)

func toFundClosing(v closingapp.View) api.FundClosing {
	out := api.FundClosing{
		Status: api.FundStatus(v.Status), Blockers: make([]api.FundClosingBlockers, 0, len(v.Blockers)),
		PoolZat: zat(v.PoolZat), MaxFeeZat: zat(v.MaxFeeZat), Payouts: make([]api.ClosingPayout, 0, len(v.Payouts)),
	}
	for _, b := range v.Blockers {
		out.Blockers = append(out.Blockers, api.FundClosingBlockers(b))
	}
	for _, p := range v.Payouts {
		payout := api.ClosingPayout{MemberId: p.MemberID, NetZat: zat(p.NetZat), PayoutZat: zat(p.PayoutZat)}
		if p.Address != "" {
			payout.Address = ptr(p.Address)
		}
		out.Payouts = append(out.Payouts, payout)
	}
	return out
}

func (s *Server) GetFundClosing(ctx context.Context, request api.GetFundClosingRequestObject) (api.GetFundClosingResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.svc.Closing.Get(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	return api.GetFundClosing200JSONResponse(toFundClosing(view)), nil
}

func (s *Server) StartFundClosing(ctx context.Context, request api.StartFundClosingRequestObject) (api.StartFundClosingResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	started, err := idempotency.Do(ctx, s.idem, id, "startFundClosing:"+request.FundId.String(), request.Params.IdempotencyKey, request.Body, authorize,
		func(ctx context.Context) (api.FundClosing, error) {
			view, err := s.svc.Closing.Start(ctx, id, request.FundId)
			return toFundClosing(view), err
		})
	if err != nil {
		return nil, err
	}
	return api.StartFundClosing200JSONResponse(started), nil
}

func (s *Server) CreateClosingPayout(ctx context.Context, request api.CreateClosingPayoutRequestObject) (api.CreateClosingPayoutResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	maxFee, err := parseZatoshi(body.MaxFeeZat, proposals.ErrInvalidFeeLimit)
	if err != nil {
		return nil, err
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createClosingPayout:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.Proposal, error) {
			proposalID, err := s.svc.Closing.CreatePayout(ctx, id, request.FundId, closingapp.PayoutInput{MaxFeeZat: maxFee, ExpiresAt: body.ExpiresAt})
			if err != nil {
				return api.Proposal{}, err
			}
			p, err := s.svc.Proposals.Get(ctx, id, proposalID)
			return toProposal(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateClosingPayout201JSONResponse(created), nil
}

func (s *Server) GetPayoutAddress(ctx context.Context, request api.GetPayoutAddressRequestObject) (api.GetPayoutAddressResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	address, err := s.svc.Closing.GetPayoutAddress(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	return api.GetPayoutAddress200JSONResponse{Address: address}, nil
}

func (s *Server) SetPayoutAddress(ctx context.Context, request api.SetPayoutAddressRequestObject) (api.SetPayoutAddressResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	if err := s.svc.Closing.SetPayoutAddress(ctx, id, request.FundId, request.Body.Address); err != nil {
		return nil, err
	}
	return api.SetPayoutAddress200JSONResponse{Address: request.Body.Address}, nil
}
