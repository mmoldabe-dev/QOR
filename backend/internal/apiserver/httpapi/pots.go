package httpapi

import (
	"context"
	"strconv"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	pots "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

var errInvalidTarget = apperr.Invalid("target_zat must be a positive integer decimal string")

func toPot(p pots.Pot) api.Pot {
	out := api.Pot{
		Id: p.ID, FundId: p.FundID, Name: p.Name, Status: api.PotStatus(p.Status),
		BalanceZat: strconv.FormatInt(p.BalanceZat, 10), CreatedAt: p.CreatedAt,
	}
	if p.TargetZat != nil {
		out.TargetZat = ptr(strconv.FormatInt(*p.TargetZat, 10))
	}
	return out
}

func parseTarget(raw *string) (*int64, error) {
	if raw == nil {
		return nil, nil
	}
	target, err := parseZatoshi(*raw, errInvalidTarget)
	if err != nil {
		return nil, err
	}
	return &target, nil
}

func (s *Server) ListPots(ctx context.Context, request api.ListPotsRequestObject) (api.ListPotsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *potsapp.Cursor
	if after != nil {
		cursor = &potsapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Pots.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.PotPage{Items: make([]api.Pot, 0, len(page.Items))}
	for _, p := range page.Items {
		out.Items = append(out.Items, toPot(p))
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListPots200JSONResponse(out), nil
}

func (s *Server) CreatePot(ctx context.Context, request api.CreatePotRequestObject) (api.CreatePotResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	target, err := parseTarget(body.TargetZat)
	if err != nil {
		return nil, err
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createPot:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.Pot, error) {
			p, err := s.svc.Pots.Create(ctx, id, request.FundId, potsapp.CreateInput{Name: body.Name, TargetZat: target})
			return toPot(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreatePot201JSONResponse(created), nil
}

func (s *Server) GetPot(ctx context.Context, request api.GetPotRequestObject) (api.GetPotResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.Pots.Get(ctx, id, request.PotId)
	if err != nil {
		return nil, err
	}
	return api.GetPot200JSONResponse(toPot(p)), nil
}

func (s *Server) UpdatePot(ctx context.Context, request api.UpdatePotRequestObject) (api.UpdatePotResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	target, err := parseTarget(body.TargetZat)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.Pots.Update(ctx, id, request.PotId, potsapp.UpdateInput{Name: body.Name, TargetZat: target})
	if err != nil {
		return nil, err
	}
	return api.UpdatePot200JSONResponse(toPot(p)), nil
}

func (s *Server) ClosePot(ctx context.Context, request api.ClosePotRequestObject) (api.ClosePotResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Pots.Get(ctx, id, request.PotId)
		return err
	}
	closed, err := idempotency.Do(ctx, s.idem, id, "closePot:"+request.PotId.String(), request.Params.IdempotencyKey, request.Body, authorize,
		func(ctx context.Context) (api.Pot, error) {
			p, err := s.svc.Pots.Close(ctx, id, request.PotId)
			return toPot(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.ClosePot200JSONResponse(closed), nil
}
