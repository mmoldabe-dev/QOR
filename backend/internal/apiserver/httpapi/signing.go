package httpapi

import (
	"context"
	"strconv"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	signing "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
)

// toSigningIntent описывает платёж для подписанта: обычный получателем и суммой, выплата при закрытии выходами.
func toSigningIntent(recipient string, amountZat, maxFeeZat int64, outputs []signing.Output) api.SigningIntent {
	intent := api.SigningIntent{Network: api.SigningIntentNetworkTestnet, MaxFeeZat: strconv.FormatInt(maxFeeZat, 10)}
	if len(outputs) == 0 {
		intent.Recipient, intent.AmountZat = ptr(recipient), ptr(strconv.FormatInt(amountZat, 10))
		return intent
	}
	list := make([]api.ProposalOutput, 0, len(outputs))
	for _, o := range outputs {
		list = append(list, api.ProposalOutput{MemberId: o.MemberID, Address: o.Address, AmountZat: strconv.FormatInt(o.AmountZat, 10)})
	}
	intent.Outputs = &list
	return intent
}

func toSigningSession(v signingapp.View) api.SigningSession {
	return api.SigningSession{
		Id: v.ID, ProposalId: v.ProposalID, ProposalVersion: v.ProposalVersion, Status: api.SigningStatus(v.Status),
		SignerMemberIds: v.SignerIDs, Deadline: v.Deadline, Intent: toSigningIntent(v.Recipient, v.AmountZat, v.MaxFeeZat, v.Outputs),
		MyCommitmentSubmitted: v.MyCommitmentSubmitted, MyShareSubmitted: v.MyShareSubmitted,
	}
}

func (s *Server) GetSigningSession(ctx context.Context, request api.GetSigningSessionRequestObject) (api.GetSigningSessionResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.svc.Signing.Get(ctx, id, request.SigningSessionId)
	if err != nil {
		return nil, err
	}
	return api.GetSigningSession200JSONResponse(toSigningSession(view)), nil
}

func (s *Server) GetSigningPackage(ctx context.Context, request api.GetSigningPackageRequestObject) (api.GetSigningPackageResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	pkg, err := s.svc.Signing.GetPackage(ctx, id, request.SigningSessionId)
	if err != nil {
		return nil, err
	}
	return api.GetSigningPackage200JSONResponse{
		SessionId: pkg.SessionID, ProposalId: pkg.ProposalID, ProposalVersion: pkg.ProposalVersion, Deadline: pkg.Deadline,
		Intent: toSigningIntent(pkg.Recipient, pkg.AmountZat, pkg.MaxFeeZat, pkg.Outputs), FeeZat: strconv.FormatInt(pkg.FeeZat, 10),
		VerificationPayload: pkg.VerificationPayload, Package: pkg.Package,
	}, nil
}

func (s *Server) SubmitSigningCommitment(ctx context.Context, request api.SubmitSigningCommitmentRequestObject) (api.SubmitSigningCommitmentResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Signing.Get(ctx, id, request.SigningSessionId)
		return err
	}
	session, err := idempotency.Do(ctx, s.idem, id, "submitSigningCommitment:"+request.SigningSessionId.String(), request.Params.IdempotencyKey, request.Body, authorize,
		func(ctx context.Context) (api.SigningSession, error) {
			view, err := s.svc.Signing.SubmitCommitment(ctx, id, request.SigningSessionId, request.Body.Commitment)
			return toSigningSession(view), err
		})
	if err != nil {
		return nil, err
	}
	return api.SubmitSigningCommitment200JSONResponse(session), nil
}

func (s *Server) SubmitSignatureShare(ctx context.Context, request api.SubmitSignatureShareRequestObject) (api.SubmitSignatureShareResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Signing.Get(ctx, id, request.SigningSessionId)
		return err
	}
	session, err := idempotency.Do(ctx, s.idem, id, "submitSignatureShare:"+request.SigningSessionId.String(), request.Params.IdempotencyKey, request.Body, authorize,
		func(ctx context.Context) (api.SigningSession, error) {
			view, err := s.svc.Signing.SubmitShare(ctx, id, request.SigningSessionId, request.Body.SignatureShare)
			return toSigningSession(view), err
		})
	if err != nil {
		return nil, err
	}
	return api.SubmitSignatureShare200JSONResponse(session), nil
}
