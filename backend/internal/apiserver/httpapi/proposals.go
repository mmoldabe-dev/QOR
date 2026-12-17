package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

// maxCommitment ограничивает commitment контрактом: base64 до 1 MiB.
const maxCommitment = 1 << 20

func toProposal(p proposals.Proposal) api.Proposal {
	votes := api.VoteSummary{Approvals: p.Votes.Approvals, Rejections: p.Votes.Rejections, Eligible: p.Votes.Eligible, Threshold: p.Votes.Threshold}
	if p.Votes.MyDecision != nil {
		decision := api.VoteDecision(*p.Votes.MyDecision)
		votes.MyDecision = &decision
	}
	out := api.Proposal{
		Id: p.ID, FundId: p.FundID, AuthorMemberId: p.AuthorMemberID, Kind: api.ProposalKind(p.Kind), Version: p.Version,
		Status: api.ProposalStatus(p.Status), AmountZat: strconv.FormatInt(p.AmountZat, 10),
		Purpose: p.Purpose, ExpiresAt: p.ExpiresAt, CreatedAt: p.CreatedAt, Votes: votes,
		SigningSessionId: p.Signing.SessionID, SigningExpiresAt: p.Signing.ExpiresAt, Txid: p.Signing.Txid,
		PotId: p.PotID, SourcePotId: p.SourcePotID, BorrowerMemberId: p.BorrowerMemberID, PayeeMemberId: p.PayeeMemberID, LoanId: p.LoanID, DueAt: p.DueAt,
	}
	// У заявок без платежа (перенос в копилку, списание долга) нет ни получателя, ни комиссии. У выплаты
	// при закрытии получатели лежат в выходах.
	if p.Kind.Signed() {
		out.MaxFeeZat = new(strconv.FormatInt(p.MaxFeeZat, 10))
	}
	if p.Kind.Signed() && p.Kind != proposals.KindClosing {
		out.Recipient = new(p.Recipient)
	}
	if p.Kind == proposals.KindClosing {
		outputs := make([]api.ProposalOutput, 0, len(p.Outputs))
		for _, o := range p.Outputs {
			outputs = append(outputs, api.ProposalOutput{MemberId: o.MemberID, Address: o.Address, AmountZat: strconv.FormatInt(o.AmountZat, 10)})
		}
		out.Outputs = &outputs
	}
	if p.Direction != "" {
		out.Direction = new(api.PotDirection(p.Direction))
	}
	return out
}

// createInput собирает условия заявки по её виду. Наличие max_fee_zat и recipient проверяется
// здесь: домен видит только значения и не отличит пропущенное поле от нуля. Остальные поля вида
// проверяет домен.
func createInput(body *api.CreateProposalRequest) (proposalsapp.CreateInput, error) {
	kind := proposals.KindSpend
	if body.Kind != nil {
		kind = proposals.Kind(*body.Kind)
	}
	if !kind.Valid() {
		return proposalsapp.CreateInput{}, apperr.Invalid("unsupported proposal kind")
	}
	amount, err := parseZatoshi(body.AmountZat, proposals.ErrInvalidAmount)
	if err != nil {
		return proposalsapp.CreateInput{}, err
	}
	terms := proposals.Terms{
		Kind: kind, AmountZat: amount, Purpose: body.Purpose,
		PotID: body.PotId, SourcePotID: body.SourcePotId, BorrowerMemberID: body.BorrowerMemberId, PayeeMemberID: body.PayeeMemberId,
		LoanID: body.LoanId, DueAt: body.DueAt,
	}
	if body.Direction != nil {
		terms.Direction = proposals.Direction(*body.Direction)
	}
	if kind.Signed() {
		if body.MaxFeeZat == nil || body.Recipient == nil {
			return proposalsapp.CreateInput{}, apperr.Invalid("max_fee_zat and recipient are required for " + string(kind))
		}
		if terms.MaxFeeZat, err = parseZatoshi(*body.MaxFeeZat, proposals.ErrInvalidFeeLimit); err != nil {
			return proposalsapp.CreateInput{}, err
		}
		terms.Recipient = *body.Recipient
	} else if body.MaxFeeZat != nil || body.Recipient != nil {
		return proposalsapp.CreateInput{}, apperr.Invalid("max_fee_zat and recipient are not allowed for " + string(kind))
	}
	return proposalsapp.CreateInput{Terms: terms, ExpiresAt: body.ExpiresAt}, nil
}

// parseZatoshi разбирает десятичную строку без знака, пробелов и ведущих нулей.
func parseZatoshi(raw string, errInvalid error) (int64, error) {
	if raw == "" || (len(raw) > 1 && raw[0] == '0') {
		return 0, errInvalid
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, errInvalid
		}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, errInvalid
	}
	return value, nil
}

func (s *Server) ListProposals(ctx context.Context, request api.ListProposalsRequestObject) (api.ListProposalsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	var cursor *proposalsapp.Cursor
	if after != nil {
		cursor = &proposalsapp.Cursor{At: after.At, ID: after.ID}
	}
	page, err := s.svc.Proposals.List(ctx, id, request.FundId, cursor, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ProposalPage{Items: make([]api.Proposal, 0, len(page.Items))}
	for _, p := range page.Items {
		out.Items = append(out.Items, toProposal(p))
	}
	if page.NextCursor != nil {
		next := pagination.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}.Encode()
		out.NextCursor = &next
	}
	return api.ListProposals200JSONResponse(out), nil
}

func (s *Server) CreateProposal(ctx context.Context, request api.CreateProposalRequestObject) (api.CreateProposalResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	in, err := createInput(body)
	if err != nil {
		return nil, err
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Members.Require(ctx, request.FundId, id)
		return err
	}
	created, err := idempotency.Do(ctx, s.idem, id, "createProposal:"+request.FundId.String(), request.Params.IdempotencyKey, body, authorize,
		func(ctx context.Context) (api.Proposal, error) {
			p, err := s.svc.Proposals.Create(ctx, id, request.FundId, in)
			return toProposal(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.CreateProposal201JSONResponse(created), nil
}

func (s *Server) GetProposal(ctx context.Context, request api.GetProposalRequestObject) (api.GetProposalResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.Proposals.Get(ctx, id, request.ProposalId)
	if err != nil {
		return nil, err
	}
	return api.GetProposal200JSONResponse(toProposal(p)), nil
}

func (s *Server) UpdateProposal(ctx context.Context, request api.UpdateProposalRequestObject) (api.UpdateProposalResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	if body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	in := proposalsapp.UpdateInput{Version: body.Version, Recipient: body.Recipient, Purpose: body.Purpose}
	if body.AmountZat != nil {
		amount, err := parseZatoshi(*body.AmountZat, proposals.ErrInvalidAmount)
		if err != nil {
			return nil, err
		}
		in.AmountZat = &amount
	}
	if body.MaxFeeZat != nil {
		fee, err := parseZatoshi(*body.MaxFeeZat, proposals.ErrInvalidFeeLimit)
		if err != nil {
			return nil, err
		}
		in.MaxFeeZat = &fee
	}
	p, err := s.svc.Proposals.Update(ctx, id, request.ProposalId, in)
	if err != nil {
		return nil, err
	}
	return api.UpdateProposal200JSONResponse(toProposal(p)), nil
}

func (s *Server) CancelProposal(ctx context.Context, request api.CancelProposalRequestObject) (api.CancelProposalResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Proposals.Get(ctx, id, request.ProposalId)
		return err
	}
	cancelled, err := idempotency.Do(ctx, s.idem, id, "cancelProposal:"+request.ProposalId.String(), request.Params.IdempotencyKey, request.Body, authorize,
		func(ctx context.Context) (api.Proposal, error) {
			p, err := s.svc.Proposals.Cancel(ctx, id, request.ProposalId, request.Body.Version)
			return toProposal(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.CancelProposal200JSONResponse(cancelled), nil
}

// voteBody это тело голоса в виде, пригодном для сравнения повторов: commitment base64-строкой.
type voteBody struct {
	ProposalVersion int32   `json:"proposal_version"`
	Decision        string  `json:"decision"`
	Commitment      *[]byte `json:"commitment,omitempty"`
}

func decodeVote(body *api.CastVoteRequest) (voteBody, error) {
	raw, err := body.MarshalJSON()
	if err != nil {
		return voteBody{}, apperr.Invalid("request body is malformed")
	}
	var vote voteBody
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&vote); err != nil || vote.ProposalVersion < 1 {
		return voteBody{}, apperr.Invalid("request body is malformed")
	}
	if vote.Commitment != nil && (len(*vote.Commitment) < 3 || len(*vote.Commitment) > maxCommitment) {
		return voteBody{}, proposals.ErrInvalidCommit
	}
	return vote, nil
}

func (s *Server) CastVote(ctx context.Context, request api.CastVoteRequestObject) (api.CastVoteResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, apperr.Invalid("request body is required")
	}
	vote, err := decodeVote(request.Body)
	if err != nil {
		return nil, err
	}
	decision := proposals.Decision(vote.Decision)
	if !decision.Valid() {
		return nil, apperr.Invalid("decision must be approve or reject")
	}
	in := proposalsapp.VoteInput{Version: vote.ProposalVersion, Decision: decision}
	if vote.Commitment != nil {
		in.Commitment = *vote.Commitment
	}
	authorize := func(ctx context.Context) error {
		_, err := s.svc.Proposals.Get(ctx, id, request.ProposalId)
		return err
	}
	voted, err := idempotency.Do(ctx, s.idem, id, "castVote:"+request.ProposalId.String(), request.Params.IdempotencyKey, vote, authorize,
		func(ctx context.Context) (api.Proposal, error) {
			p, err := s.svc.Proposals.Vote(ctx, id, request.ProposalId, in)
			return toProposal(p), err
		})
	if err != nil {
		return nil, err
	}
	return api.CastVote200JSONResponse(voted), nil
}

func ptr[T any](v T) *T { return &v }
