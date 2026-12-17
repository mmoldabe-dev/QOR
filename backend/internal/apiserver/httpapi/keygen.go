package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	keygenapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/app"
	keygen "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
)

func toKeygenSession(v keygen.View) api.KeygenSession {
	participants := make([]api.KeygenParticipant, 0, len(v.Participants))
	for _, p := range v.Participants {
		out := api.KeygenParticipant{MemberId: p.MemberID, Identifier: []byte{byte(p.Identifier)}}
		if len(p.Round1Package) > 0 {
			out.Round1Package = &p.Round1Package
		}
		if len(p.TransportPublicKey) > 0 {
			out.TransportPublicKey = &p.TransportPublicKey
		}
		participants = append(participants, out)
	}
	received := make([]api.InboundKeygenEnvelope, 0, len(v.MyReceived))
	for _, e := range v.MyReceived {
		received = append(received, api.InboundKeygenEnvelope{SenderMemberId: e.SenderMemberID, EncryptedPackage: e.EncryptedPackage})
	}
	return api.KeygenSession{
		Id: v.ID, FundId: v.FundID, Status: api.KeygenStatus(v.Status), Threshold: v.Threshold, Participants: participants,
		ExpiresAt: v.ExpiresAt, MyReceivedPackages: received,
		MyRound1Submitted: v.MyRound1Submitted, MyRound2Submitted: v.MyRound2Submitted, MyFinalized: v.MyFinalized,
	}
}

// authorizeKeygen пускает к сессии только её участников (403 остальным членам фонда, 404 посторонним).
func (s *Server) authorizeKeygen(userID, sessionID uuid.UUID) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := s.svc.Keygen.Get(ctx, userID, sessionID)
		return err
	}
}

func (s *Server) StartKeygen(ctx context.Context, request api.StartKeygenRequestObject) (api.StartKeygenResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	started, err := idempotency.Do(ctx, s.idem, id, "startKeygen:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.KeygenSession, error) {
			v, err := s.svc.Keygen.Start(ctx, id, request.FundId, body.MemberIds)
			return toKeygenSession(v), err
		})
	if err != nil {
		return nil, err
	}
	return api.StartKeygen201JSONResponse(started), nil
}

func (s *Server) GetKeygen(ctx context.Context, request api.GetKeygenRequestObject) (api.GetKeygenResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.svc.Keygen.Get(ctx, id, request.KeygenSessionId)
	if err != nil {
		return nil, err
	}
	return api.GetKeygen200JSONResponse(toKeygenSession(v)), nil
}

func (s *Server) SubmitKeygenRound1(ctx context.Context, request api.SubmitKeygenRound1RequestObject) (api.SubmitKeygenRound1ResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	in := keygenapp.Round1Input{PublicPackage: body.PublicPackage, TransportPublicKey: body.TransportPublicKey}
	submitted, err := idempotency.Do(ctx, s.idem, id, "submitKeygenRound1:"+request.KeygenSessionId.String(), request.Params.IdempotencyKey, body,
		s.authorizeKeygen(id, request.KeygenSessionId),
		func(ctx context.Context) (api.KeygenSession, error) {
			v, err := s.svc.Keygen.SubmitRound1(ctx, id, request.KeygenSessionId, in)
			return toKeygenSession(v), err
		})
	if err != nil {
		return nil, err
	}
	return api.SubmitKeygenRound1200JSONResponse(submitted), nil
}

func (s *Server) SubmitKeygenRound2(ctx context.Context, request api.SubmitKeygenRound2RequestObject) (api.SubmitKeygenRound2ResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	packages := make([]keygen.Envelope, len(body.Packages))
	for i, p := range body.Packages {
		packages[i] = keygen.Envelope{RecipientMemberID: p.RecipientMemberId, EncryptedPackage: p.EncryptedPackage}
	}
	submitted, err := idempotency.Do(ctx, s.idem, id, "submitKeygenRound2:"+request.KeygenSessionId.String(), request.Params.IdempotencyKey, body,
		s.authorizeKeygen(id, request.KeygenSessionId),
		func(ctx context.Context) (api.KeygenSession, error) {
			v, err := s.svc.Keygen.SubmitRound2(ctx, id, request.KeygenSessionId, packages)
			return toKeygenSession(v), err
		})
	if err != nil {
		return nil, err
	}
	return api.SubmitKeygenRound2200JSONResponse(submitted), nil
}

// finalizeOutcome это сохраняемый результат finalize: расхождение пакетов фиксирует провал церемонии,
// поэтому оно возвращается данными (повтор запроса даст тот же 409), а не ошибкой с откатом.
type finalizeOutcome struct {
	Session        api.KeygenSession `json:"session"`
	ResultConflict bool              `json:"result_conflict"`
}

func (s *Server) FinalizeKeygen(ctx context.Context, request api.FinalizeKeygenRequestObject) (api.FinalizeKeygenResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	outcome, err := idempotency.Do(ctx, s.idem, id, "finalizeKeygen:"+request.KeygenSessionId.String(), request.Params.IdempotencyKey, body,
		s.authorizeKeygen(id, request.KeygenSessionId),
		func(ctx context.Context) (finalizeOutcome, error) {
			res, err := s.svc.Keygen.Finalize(ctx, id, request.KeygenSessionId, body.GroupPublicPackage)
			return finalizeOutcome{Session: toKeygenSession(res.View), ResultConflict: res.ResultConflict}, err
		})
	if err != nil {
		return nil, err
	}
	if outcome.ResultConflict {
		return nil, keygen.ErrResultConflict
	}
	session := outcome.Session
	if session.Status == api.KeygenStatus(keygen.RegisteringWallet) {
		// Регистрация кошелька идёт после коммита finalize: провайдер не должен держать блокировку фонда.
		// Временный отказ не отменяет принятый finalize, регистрацию повторит фоновое задание.
		if err := s.svc.Keygen.Register(ctx, request.KeygenSessionId); err != nil {
			s.logger.WarnContext(ctx, "keygen wallet registration was not completed", "keygen_session_id", request.KeygenSessionId, "error", err)
		}
		v, err := s.svc.Keygen.Get(ctx, id, request.KeygenSessionId)
		if err != nil {
			return nil, err
		}
		session = toKeygenSession(v)
	}
	return api.FinalizeKeygen200JSONResponse(session), nil
}
