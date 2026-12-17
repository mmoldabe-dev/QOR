// Package postgres хранит заявки и голоса в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Insert(ctx context.Context, fundID, authorMemberID uuid.UUID, terms domain.Terms, expiresAt time.Time) (uuid.UUID, error) {
	params := sqlcgen.InsertProposalParams{
		FundID: fundID, AuthorMemberID: authorMemberID, Kind: string(terms.Kind), AmountZat: terms.AmountZat, MaxFeeZat: terms.MaxFeeZat,
		Recipient: terms.Recipient, Purpose: terms.Purpose, ExpiresAt: expiresAt,
		PotID: nullUUID(terms.PotID), SourcePotID: nullUUID(terms.SourcePotID),
		BorrowerMemberID: nullUUID(terms.BorrowerMemberID), PayeeMemberID: nullUUID(terms.PayeeMemberID),
		LoanID: nullUUID(terms.LoanID), DueAt: terms.DueAt,
	}
	if terms.Direction != "" {
		direction := string(terms.Direction)
		params.Direction = &direction
	}
	id, err := r.q(ctx).InsertProposal(ctx, params)
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert proposal: %w", err)
	}
	return id, nil
}

func (r *Repository) HasOpenForPot(ctx context.Context, fundID, potID uuid.UUID) (bool, error) {
	open, err := r.q(ctx).HasOpenProposalsForPot(ctx, sqlcgen.HasOpenProposalsForPotParams{FundID: fundID, PotID: nullUUID(&potID)})
	if err != nil {
		return false, fmt.Errorf("check open proposals of pot: %w", err)
	}
	return open, nil
}

func (r *Repository) HasOpenLoanWriteOff(ctx context.Context, fundID, loanID uuid.UUID) (bool, error) {
	open, err := r.q(ctx).HasOpenLoanWriteoff(ctx, sqlcgen.HasOpenLoanWriteoffParams{FundID: fundID, LoanID: nullUUID(&loanID)})
	if err != nil {
		return false, fmt.Errorf("check open loan write-off: %w", err)
	}
	return open, nil
}

func (r *Repository) FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	fundID, err := r.q(ctx).GetProposalFund(ctx, id)
	if db.IsNoRows(err) {
		return uuid.Nil, apperr.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("get proposal fund: %w", err)
	}
	return fundID, nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID, viewer *uuid.UUID) (domain.Proposal, error) {
	row, err := r.q(ctx).GetProposal(ctx, sqlcgen.GetProposalParams{ID: id, MemberID: nullUUID(viewer)})
	if db.IsNoRows(err) {
		return domain.Proposal{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Proposal{}, fmt.Errorf("get proposal: %w", err)
	}
	return toProposal(row.Proposal, row.Approvals, row.Rejections, row.MyDecision), nil
}

func (r *Repository) List(ctx context.Context, fundID, viewer uuid.UUID, after *app.Cursor, limit int32) ([]domain.Proposal, error) {
	params := sqlcgen.ListProposalsParams{FundID: fundID, MemberID: nullUUID(&viewer), PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListProposals(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	out := make([]domain.Proposal, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProposal(row.Proposal, row.Approvals, row.Rejections, row.MyDecision))
	}
	return out, nil
}

func (r *Repository) SetStatus(ctx context.Context, id uuid.UUID, status domain.Status) error {
	if err := r.q(ctx).SetProposalStatus(ctx, sqlcgen.SetProposalStatusParams{ID: id, Status: string(status)}); err != nil {
		return fmt.Errorf("set proposal status: %w", err)
	}
	return nil
}

func (r *Repository) UpdateTerms(ctx context.Context, id uuid.UUID, terms domain.Terms) error {
	err := r.q(ctx).UpdateProposalTerms(ctx, sqlcgen.UpdateProposalTermsParams{
		ID: id, AmountZat: terms.AmountZat, MaxFeeZat: terms.MaxFeeZat, Recipient: terms.Recipient, Purpose: terms.Purpose,
	})
	if err != nil {
		return fmt.Errorf("update proposal terms: %w", err)
	}
	return nil
}

func (r *Repository) InsertVote(ctx context.Context, proposalID uuid.UUID, version int32, memberID uuid.UUID, decision domain.Decision, commitment []byte) error {
	err := r.q(ctx).InsertVote(ctx, sqlcgen.InsertVoteParams{
		ProposalID: proposalID, ProposalVersion: version, MemberID: memberID, Decision: string(decision), Commitment: commitment,
	})
	if db.IsUniqueViolation(err, "proposal_votes_commitment_idx") {
		return domain.ErrCommitmentReused
	}
	if db.IsUniqueViolation(err, "") {
		return domain.ErrVoteAlreadyCast
	}
	if err != nil {
		return fmt.Errorf("insert vote: %w", err)
	}
	return nil
}

func (r *Repository) CommitmentVoted(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error) {
	used, err := r.q(ctx).CommitmentVoted(ctx, sqlcgen.CommitmentVotedParams{MemberID: memberID, Commitment: commitment})
	if err != nil {
		return false, fmt.Errorf("check voted commitment: %w", err)
	}
	return used, nil
}

func (r *Repository) Approvals(ctx context.Context, proposalID uuid.UUID, version int32) ([]domain.Approval, error) {
	rows, err := r.q(ctx).ListApprovals(ctx, sqlcgen.ListApprovalsParams{ProposalID: proposalID, ProposalVersion: version})
	if err != nil {
		return nil, fmt.Errorf("list approvals: %w", err)
	}
	out := make([]domain.Approval, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Approval{MemberID: row.MemberID, Commitment: row.Commitment})
	}
	return out, nil
}

func (r *Repository) ListDue(ctx context.Context, limit int32) ([]app.Due, error) {
	rows, err := r.q(ctx).ListDueProposals(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list due proposals: %w", err)
	}
	out := make([]app.Due, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Due{ID: row.ID, FundID: row.FundID})
	}
	return out, nil
}

func (r *Repository) FundsWithInsufficient(ctx context.Context) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListFundsWithInsufficient(ctx)
	if err != nil {
		return nil, fmt.Errorf("list funds with insufficient proposals: %w", err)
	}
	return ids, nil
}

func (r *Repository) InsufficientIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListInsufficientProposals(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list insufficient proposals: %w", err)
	}
	return ids, nil
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func toProposal(p sqlcgen.Proposal, approvals, rejections int32, myDecision *string) domain.Proposal {
	out := domain.Proposal{
		ID: p.ID, FundID: p.FundID, AuthorMemberID: p.AuthorMemberID, Kind: domain.Kind(p.Kind), Version: p.Version, Status: domain.Status(p.Status),
		AmountZat: p.AmountZat, MaxFeeZat: p.MaxFeeZat, Recipient: p.Recipient, Purpose: p.Purpose,
		ExpiresAt: p.ExpiresAt, CreatedAt: p.CreatedAt,
		Votes: domain.VoteSummary{Approvals: approvals, Rejections: rejections},
		PotID: uuidPtr(p.PotID), SourcePotID: uuidPtr(p.SourcePotID),
		BorrowerMemberID: uuidPtr(p.BorrowerMemberID), PayeeMemberID: uuidPtr(p.PayeeMemberID),
		LoanID: uuidPtr(p.LoanID), DueAt: p.DueAt,
	}
	if p.Direction != nil {
		out.Direction = domain.Direction(*p.Direction)
	}
	if myDecision != nil {
		decision := domain.Decision(*myDecision)
		out.Votes.MyDecision = &decision
	}
	return out
}

func uuidPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}

func (r *Repository) InsertOutputs(ctx context.Context, proposalID, fundID uuid.UUID, outputs []domain.Output) error {
	q := r.q(ctx)
	for i, o := range outputs {
		err := q.InsertProposalOutput(ctx, sqlcgen.InsertProposalOutputParams{
			ProposalID: proposalID, FundID: fundID, Idx: int32(i), MemberID: o.MemberID, Address: o.Address, AmountZat: o.AmountZat,
		})
		if err != nil {
			return fmt.Errorf("insert proposal output: %w", err)
		}
	}
	return nil
}

func (r *Repository) Outputs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID][]domain.Output, error) {
	rows, err := r.q(ctx).ListProposalOutputs(ctx, proposalIDs)
	if err != nil {
		return nil, fmt.Errorf("list proposal outputs: %w", err)
	}
	out := make(map[uuid.UUID][]domain.Output, len(proposalIDs))
	for _, row := range rows {
		out[row.ProposalID] = append(out[row.ProposalID], domain.Output{MemberID: row.MemberID, Address: row.Address, AmountZat: row.AmountZat})
	}
	return out, nil
}

func (r *Repository) HasOpenClosing(ctx context.Context, fundID uuid.UUID) (bool, error) {
	open, err := r.q(ctx).HasOpenClosingProposal(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check open closing proposal: %w", err)
	}
	return open, nil
}

func (r *Repository) HasInFlight(ctx context.Context, fundID uuid.UUID) (bool, error) {
	inFlight, err := r.q(ctx).HasInFlightProposals(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check in-flight proposals: %w", err)
	}
	return inFlight, nil
}

func (r *Repository) OpenIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListOpenProposalIDs(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list open proposals: %w", err)
	}
	return ids, nil
}

func (r *Repository) HasInFlightLoan(ctx context.Context, fundID uuid.UUID) (bool, error) {
	inFlight, err := r.q(ctx).HasInFlightLoanProposals(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("check in-flight loan proposals: %w", err)
	}
	return inFlight, nil
}
