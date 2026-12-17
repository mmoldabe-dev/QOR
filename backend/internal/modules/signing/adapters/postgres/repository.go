// Package postgres хранит сессии подписи и подписантов в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Insert(ctx context.Context, s app.NewSession, now time.Time) (uuid.UUID, error) {
	q := r.q(ctx)
	id, err := q.InsertSession(ctx, sqlcgen.InsertSessionParams{
		FundID: s.FundID, ProposalID: s.ProposalID, ProposalVersion: s.ProposalVersion, Attempt: s.Attempt,
		Status: string(s.Status), Recipient: s.Recipient, AmountZat: s.AmountZat, MaxFeeZat: s.MaxFeeZat,
		TtlSeconds: s.TTL.Seconds(), Now: now,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert signing session: %w", err)
	}
	for i, o := range s.Outputs {
		err := q.InsertSessionOutput(ctx, sqlcgen.InsertSessionOutputParams{
			SessionID: id, Idx: int32(i), MemberID: o.MemberID, Address: o.Address, AmountZat: o.AmountZat,
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("insert signing output: %w", err)
		}
	}
	for _, signer := range s.Signers {
		params := sqlcgen.InsertSignerParams{SessionID: id, MemberID: signer.MemberID}
		if len(signer.Commitment) > 0 {
			params.Commitment, params.CommitmentAt = signer.Commitment, &now
		}
		if err := q.InsertSigner(ctx, params); err != nil {
			return uuid.Nil, fmt.Errorf("insert signing signer: %w", err)
		}
	}
	return id, nil
}

func (r *Repository) FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	fundID, err := r.q(ctx).GetSessionFund(ctx, id)
	if db.IsNoRows(err) {
		return uuid.Nil, apperr.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("get signing session fund: %w", err)
	}
	return fundID, nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Session, error) {
	q := r.q(ctx)
	row, err := q.GetSession(ctx, id)
	if db.IsNoRows(err) {
		return domain.Session{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("get signing session: %w", err)
	}
	signers, err := q.ListSigners(ctx, id)
	if err != nil {
		return domain.Session{}, fmt.Errorf("list signing signers: %w", err)
	}
	session := toSession(row, signers)
	// Пустой получатель отличает платёж с несколькими выходами: только ему нужен запрос выходов.
	if row.Recipient == "" {
		outputs, err := q.ListSessionOutputs(ctx, id)
		if err != nil {
			return domain.Session{}, fmt.Errorf("list signing outputs: %w", err)
		}
		for _, o := range outputs {
			session.Outputs = append(session.Outputs, domain.Output{MemberID: o.MemberID, Address: o.Address, AmountZat: o.AmountZat})
		}
	}
	return session, nil
}

func (r *Repository) FindByTxid(ctx context.Context, fundID uuid.UUID, txid string) (uuid.UUID, error) {
	id, err := r.q(ctx).FindSessionByTxid(ctx, sqlcgen.FindSessionByTxidParams{FundID: fundID, Txid: txid})
	if db.IsNoRows(err) {
		return uuid.Nil, apperr.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find signing session by txid: %w", err)
	}
	return id, nil
}

func (r *Repository) SetCommitment(ctx context.Context, sessionID, memberID uuid.UUID, data []byte, now time.Time) (bool, error) {
	n, err := r.q(ctx).SetCommitment(ctx, sqlcgen.SetCommitmentParams{Commitment: data, At: now, SessionID: sessionID, MemberID: memberID})
	if err != nil {
		return false, fmt.Errorf("set signing commitment: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) SetShare(ctx context.Context, sessionID, memberID uuid.UUID, data []byte, now time.Time) (bool, error) {
	n, err := r.q(ctx).SetShare(ctx, sqlcgen.SetShareParams{Share: data, At: now, SessionID: sessionID, MemberID: memberID})
	if err != nil {
		return false, fmt.Errorf("set signature share: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) CommitmentUsedElsewhere(ctx context.Context, sessionID, memberID uuid.UUID, data []byte) (bool, error) {
	used, err := r.q(ctx).CommitmentUsedElsewhere(ctx, sqlcgen.CommitmentUsedElsewhereParams{MemberID: memberID, SessionID: sessionID, Commitment: data})
	if err != nil {
		return false, fmt.Errorf("check commitment reuse: %w", err)
	}
	return used, nil
}

func (r *Repository) Missing(ctx context.Context, sessionID uuid.UUID) (int32, int32, error) {
	row, err := r.q(ctx).CountMissing(ctx, sessionID)
	if err != nil {
		return 0, 0, fmt.Errorf("count missing signing inputs: %w", err)
	}
	return row.Commitments, row.Shares, nil
}

func (r *Repository) Move(ctx context.Context, id uuid.UUID, from []domain.Status, to domain.Status, reason string, now time.Time) (bool, error) {
	statuses := make([]string, 0, len(from))
	for _, status := range from {
		statuses = append(statuses, string(status))
	}
	var failure *string
	if reason != "" {
		failure = &reason
	}
	n, err := r.q(ctx).MoveSession(ctx, sqlcgen.MoveSessionParams{ToStatus: string(to), FailureReason: failure, Now: now, ID: id, FromStatuses: statuses})
	if err != nil {
		return false, fmt.Errorf("move signing session: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) StorePackage(ctx context.Context, id uuid.UUID, pkg domain.Package, now time.Time) (bool, error) {
	n, err := r.q(ctx).StorePackage(ctx, sqlcgen.StorePackageParams{
		PackageID: &pkg.ID, Package: pkg.Data, VerificationPayload: pkg.VerificationPayload,
		FeeZat: pkg.FeeZat, ExpiryHeight: int64(pkg.ExpiryHeight), Now: now, ID: id,
	})
	if err != nil {
		return false, fmt.Errorf("store signing package: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) StoreBroadcast(ctx context.Context, id uuid.UUID, txid string, now time.Time) (bool, error) {
	n, err := r.q(ctx).StoreBroadcast(ctx, sqlcgen.StoreBroadcastParams{Txid: txid, Now: now, ID: id})
	if err != nil {
		return false, fmt.Errorf("store broadcast: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) SetOutcome(ctx context.Context, id uuid.UUID, outcome domain.Outcome, now time.Time) (bool, error) {
	n, err := r.q(ctx).SetOutcome(ctx, sqlcgen.SetOutcomeParams{Outcome: string(outcome), Now: now, ID: id})
	if err != nil {
		return false, fmt.Errorf("set signing outcome: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) TouchChecked(ctx context.Context, id uuid.UUID) error {
	if err := r.q(ctx).TouchChecked(ctx, id); err != nil {
		return fmt.Errorf("touch signing session: %w", err)
	}
	return nil
}

func (r *Repository) DBNow(ctx context.Context) (time.Time, error) {
	now, err := r.q(ctx).DBNow(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("read database time: %w", err)
	}
	return now, nil
}

func (r *Repository) Expire(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	n, err := r.q(ctx).ExpireSession(ctx, sqlcgen.ExpireSessionParams{Now: now, ID: id})
	if err != nil {
		return false, fmt.Errorf("expire signing session: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) FinishRetire(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	n, err := r.q(ctx).FinishRetire(ctx, sqlcgen.FinishRetireParams{Now: now, ID: id})
	if err != nil {
		return false, fmt.Errorf("finish signing session retirement: %w", err)
	}
	return n == 1, nil
}

func refs[T any](rows []T, to func(T) app.Ref) []app.Ref {
	out := make([]app.Ref, 0, len(rows))
	for _, row := range rows {
		out = append(out, to(row))
	}
	return out
}

func (r *Repository) ListPreparing(ctx context.Context, limit int32) ([]app.Ref, error) {
	rows, err := r.q(ctx).ListPreparing(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list preparing signing sessions: %w", err)
	}
	return refs(rows, func(row sqlcgen.ListPreparingRow) app.Ref { return app.Ref{ID: row.ID, FundID: row.FundID} }), nil
}

func (r *Repository) ListBroadcasting(ctx context.Context, limit int32) ([]app.Ref, error) {
	rows, err := r.q(ctx).ListBroadcasting(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list broadcasting signing sessions: %w", err)
	}
	return refs(rows, func(row sqlcgen.ListBroadcastingRow) app.Ref { return app.Ref{ID: row.ID, FundID: row.FundID} }), nil
}

func (r *Repository) ListExpired(ctx context.Context, limit int32) ([]app.Ref, error) {
	rows, err := r.q(ctx).ListExpired(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list expired signing sessions: %w", err)
	}
	return refs(rows, func(row sqlcgen.ListExpiredRow) app.Ref { return app.Ref{ID: row.ID, FundID: row.FundID} }), nil
}

func (r *Repository) ListUnsettled(ctx context.Context, after time.Duration, limit int32) ([]app.Ref, error) {
	rows, err := r.q(ctx).ListUnsettled(ctx, sqlcgen.ListUnsettledParams{AfterSeconds: after.Seconds(), PageSize: limit})
	if err != nil {
		return nil, fmt.Errorf("list unsettled signing sessions: %w", err)
	}
	return refs(rows, func(row sqlcgen.ListUnsettledRow) app.Ref { return app.Ref{ID: row.ID, FundID: row.FundID} }), nil
}

func (r *Repository) RecordFailure(ctx context.Context, id uuid.UUID, f app.Failure) (int32, bool, error) {
	var count int32
	var escalated bool
	err := r.db.Do(ctx, func(ctx context.Context) error {
		q := r.q(ctx)
		before, err := q.LockAttention(ctx, id)
		if err != nil {
			return err
		}
		row, err := q.RecordFailure(ctx, sqlcgen.RecordFailureParams{
			Escalate: f.Escalate, MaxBackoffSeconds: f.Max.Seconds(), BaseBackoffSeconds: f.Base.Seconds(),
			Threshold: f.Threshold, Reason: f.Reason, ID: id,
		})
		if err != nil {
			return err
		}
		count, escalated = row.FailCount, before == nil && row.AttentionAt != nil
		return nil
	})
	if err != nil {
		return 0, false, fmt.Errorf("record signing failure: %w", err)
	}
	return count, escalated, nil
}

func (r *Repository) CountStuck(ctx context.Context) (int, error) {
	n, err := r.q(ctx).CountStuck(ctx)
	if err != nil {
		return 0, fmt.Errorf("count stuck signing sessions: %w", err)
	}
	return int(n), nil
}

func (r *Repository) LatestSessions(ctx context.Context, memberID uuid.UUID, proposalIDs []uuid.UUID) ([]app.Latest, error) {
	rows, err := r.q(ctx).LatestSessions(ctx, sqlcgen.LatestSessionsParams{MemberID: memberID, ProposalIds: proposalIDs})
	if err != nil {
		return nil, fmt.Errorf("list latest signing sessions: %w", err)
	}
	out := make([]app.Latest, 0, len(rows))
	for _, row := range rows {
		latest := app.Latest{ProposalID: row.ProposalID, SessionID: row.ID, Status: domain.Status(row.Status), Deadline: row.Deadline, IsSigner: row.IsSigner}
		if row.Txid != nil {
			latest.Txid = *row.Txid
		}
		out = append(out, latest)
	}
	return out, nil
}

func toSession(row sqlcgen.SigningSession, signers []sqlcgen.ListSignersRow) domain.Session {
	s := domain.Session{
		ID: row.ID, FundID: row.FundID, ProposalID: row.ProposalID, ProposalVersion: row.ProposalVersion, Attempt: row.Attempt,
		Status: domain.Status(row.Status), Recipient: row.Recipient, AmountZat: row.AmountZat, MaxFeeZat: row.MaxFeeZat,
		Deadline: row.Deadline, BroadcastAt: row.BroadcastAt,
	}
	if row.PackageID != nil {
		s.Package = &domain.Package{
			ID: *row.PackageID, Data: row.Package, VerificationPayload: row.VerificationPayload,
			FeeZat: row.FeeZat, ExpiryHeight: uint32(row.ExpiryHeight),
		}
	}
	if row.Txid != nil {
		s.Txid = *row.Txid
	}
	if row.Outcome != nil {
		s.Outcome = domain.Outcome(*row.Outcome)
	}
	if row.RetireFrom != nil {
		s.RetireFrom = domain.Status(*row.RetireFrom)
	}
	s.Signers = make([]domain.Signer, 0, len(signers))
	for _, signer := range signers {
		s.Signers = append(s.Signers, domain.Signer{MemberID: signer.MemberID, Commitment: signer.Commitment, Share: signer.Share})
	}
	return s
}
