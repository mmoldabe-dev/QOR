// Package postgres хранит церемонии DKG, участников и пакеты в PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Insert(ctx context.Context, fundID, creator uuid.UUID, threshold int32, expiresAt time.Time, memberIDs []uuid.UUID) (uuid.UUID, error) {
	id, err := r.q(ctx).InsertSession(ctx, sqlcgen.InsertSessionParams{FundID: fundID, Threshold: threshold, CreatedBy: creator, ExpiresAt: expiresAt})
	if db.IsUniqueViolation(err, "") {
		return uuid.Nil, domain.ErrRoundClosed
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert keygen session: %w", err)
	}
	if err := r.q(ctx).InsertParticipants(ctx, sqlcgen.InsertParticipantsParams{SessionID: id, MemberIds: memberIDs}); err != nil {
		return uuid.Nil, fmt.Errorf("insert keygen participants: %w", err)
	}
	return id, nil
}

func (r *Repository) FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	fundID, err := r.q(ctx).GetSessionFund(ctx, id)
	if db.IsNoRows(err) {
		return uuid.Nil, apperr.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("get keygen session fund: %w", err)
	}
	return fundID, nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Session, error) {
	row, err := r.q(ctx).GetSession(ctx, id)
	if db.IsNoRows(err) {
		return domain.Session{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("get keygen session: %w", err)
	}
	return r.withParticipants(ctx, toSession(row.ID, row.FundID, row.Status, row.Threshold, row.CreatedBy, row.ExpiresAt, row.CreatedAt))
}

func (r *Repository) Live(ctx context.Context, fundID uuid.UUID) (domain.Session, error) {
	row, err := r.q(ctx).GetLiveSessionByFund(ctx, fundID)
	if db.IsNoRows(err) {
		return domain.Session{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("get live keygen session: %w", err)
	}
	return r.withParticipants(ctx, toSession(row.ID, row.FundID, row.Status, row.Threshold, row.CreatedBy, row.ExpiresAt, row.CreatedAt))
}

func (r *Repository) withParticipants(ctx context.Context, session domain.Session) (domain.Session, error) {
	rows, err := r.q(ctx).ListParticipants(ctx, session.ID)
	if err != nil {
		return domain.Session{}, fmt.Errorf("list keygen participants: %w", err)
	}
	session.Participants = make([]domain.Participant, 0, len(rows))
	for _, row := range rows {
		session.Participants = append(session.Participants, domain.Participant{
			MemberID: row.MemberID, Identifier: row.FrostIdentifier, Round1Package: row.Round1Package, TransportPublicKey: row.TransportPublicKey,
			Round1Submitted: row.Round1Submitted, Round2Submitted: row.Round2Submitted, Finalized: row.Finalized,
		})
	}
	return session, nil
}

func (r *Repository) Received(ctx context.Context, sessionID, recipient uuid.UUID) ([]domain.Envelope, error) {
	rows, err := r.q(ctx).ListReceivedPackages(ctx, sqlcgen.ListReceivedPackagesParams{SessionID: sessionID, RecipientMemberID: recipient})
	if err != nil {
		return nil, fmt.Errorf("list received keygen packages: %w", err)
	}
	out := make([]domain.Envelope, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Envelope{SenderMemberID: row.SenderMemberID, RecipientMemberID: row.RecipientMemberID, EncryptedPackage: row.EncryptedPackage})
	}
	return out, nil
}

func (r *Repository) SubmitRound1(ctx context.Context, sessionID, memberID uuid.UUID, publicPackage, transportKey []byte) error {
	n, err := r.q(ctx).SubmitRound1(ctx, sqlcgen.SubmitRound1Params{
		Round1Package: publicPackage, TransportPublicKey: transportKey, SessionID: sessionID, MemberID: memberID,
	})
	if err != nil {
		return fmt.Errorf("submit keygen round1: %w", err)
	}
	if n == 0 {
		return domain.ErrRoundClosed
	}
	return nil
}

func (r *Repository) SubmitRound2(ctx context.Context, sessionID, sender uuid.UUID, packages []domain.Envelope) error {
	n, err := r.q(ctx).MarkRound2(ctx, sqlcgen.MarkRound2Params{SessionID: sessionID, MemberID: sender})
	if err != nil {
		return fmt.Errorf("mark keygen round2: %w", err)
	}
	if n == 0 {
		return domain.ErrRoundClosed
	}
	recipients := make([]uuid.UUID, len(packages))
	payloads := make([][]byte, len(packages))
	for i, p := range packages {
		recipients[i], payloads[i] = p.RecipientMemberID, p.EncryptedPackage
	}
	err = r.q(ctx).InsertRound2Packages(ctx, sqlcgen.InsertRound2PackagesParams{
		SessionID: sessionID, SenderMemberID: sender, Recipients: recipients, Packages: payloads,
	})
	if err != nil {
		return fmt.Errorf("insert keygen round2 packages: %w", err)
	}
	return nil
}

func (r *Repository) SubmitFinalize(ctx context.Context, sessionID, memberID uuid.UUID, groupPackage []byte) error {
	n, err := r.q(ctx).SubmitFinalize(ctx, sqlcgen.SubmitFinalizeParams{GroupPublicPackage: groupPackage, SessionID: sessionID, MemberID: memberID})
	if err != nil {
		return fmt.Errorf("submit keygen finalize: %w", err)
	}
	if n == 0 {
		return domain.ErrRoundClosed
	}
	return nil
}

func (r *Repository) AgreedPackage(ctx context.Context, sessionID uuid.UUID) ([]byte, error) {
	pkg, err := r.q(ctx).GetAgreedGroupPackage(ctx, sessionID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get agreed keygen package: %w", err)
	}
	return pkg, nil
}

func (r *Repository) GroupPackage(ctx context.Context, sessionID uuid.UUID) ([]byte, error) {
	pkg, err := r.q(ctx).GetSessionGroupPackage(ctx, sessionID)
	if db.IsNoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get keygen group package: %w", err)
	}
	return pkg, nil
}

func (r *Repository) Transition(ctx context.Context, id uuid.UUID, from, to domain.Status, groupPackage []byte) error {
	n, err := r.q(ctx).SetSessionStatus(ctx, sqlcgen.SetSessionStatusParams{ID: id, FromStatus: string(from), Status: string(to), GroupPublicPackage: groupPackage})
	if err != nil {
		return fmt.Errorf("set keygen status: %w", err)
	}
	if n == 0 {
		return domain.ErrRoundClosed
	}
	return nil
}

func (r *Repository) ListDue(ctx context.Context, now time.Time, limit int32) ([]app.Due, error) {
	rows, err := r.q(ctx).ListDueSessions(ctx, sqlcgen.ListDueSessionsParams{Now: now, PageSize: limit})
	if err != nil {
		return nil, fmt.Errorf("list due keygen sessions: %w", err)
	}
	out := make([]app.Due, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Due{ID: row.ID, FundID: row.FundID})
	}
	return out, nil
}

func (r *Repository) ListRegistering(ctx context.Context, limit int32) ([]app.Due, error) {
	rows, err := r.q(ctx).ListRegisteringSessions(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list registering keygen sessions: %w", err)
	}
	out := make([]app.Due, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Due{ID: row.ID, FundID: row.FundID})
	}
	return out, nil
}

// InLiveCeremony сообщает, что участник состоит в действующей церемонии. Нужен модулю участников,
// чтобы не менять роль того, кто уже закреплён за ключом.
func (r *Repository) InLiveCeremony(ctx context.Context, memberID uuid.UUID) (bool, error) {
	live, err := r.q(ctx).IsLiveParticipant(ctx, memberID)
	if err != nil {
		return false, fmt.Errorf("check live keygen participant: %w", err)
	}
	return live, nil
}

func toSession(id, fundID uuid.UUID, status string, threshold int32, createdBy uuid.UUID, expiresAt, createdAt time.Time) domain.Session {
	return domain.Session{ID: id, FundID: fundID, Status: domain.Status(status), Threshold: threshold, CreatedBy: createdBy, ExpiresAt: expiresAt, CreatedAt: createdAt}
}
