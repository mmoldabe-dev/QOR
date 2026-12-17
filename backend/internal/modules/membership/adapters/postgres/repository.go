// Package postgres хранит участников и приглашения в PostgreSQL.
package postgres

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) AddMember(ctx context.Context, fundID, userID uuid.UUID, role domain.Role) (domain.Member, error) {
	row, err := r.q(ctx).AddMember(ctx, sqlcgen.AddMemberParams{FundID: fundID, UserID: userID, Role: string(role)})
	if db.IsUniqueViolation(err, "") {
		return domain.Member{}, domain.ErrMembershipConflict
	}
	if err != nil {
		return domain.Member{}, fmt.Errorf("add member: %w", err)
	}
	member := domain.Member{ID: row.ID, FundID: row.FundID, UserID: row.UserID, Role: domain.Role(row.Role), FrostIdentifier: row.FrostIdentifier, JoinedAt: row.JoinedAt}
	// Имя нужно ответу API и событию member.joined.
	if full, err := r.MemberByID(ctx, fundID, row.ID); err == nil {
		member.Name = full.Name
	}
	return member, nil
}

func (r *Repository) MemberByUser(ctx context.Context, fundID, userID uuid.UUID) (domain.Member, error) {
	row, err := r.q(ctx).GetActiveMemberByUser(ctx, sqlcgen.GetActiveMemberByUserParams{FundID: fundID, UserID: userID})
	if db.IsNoRows(err) {
		return domain.Member{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Member{}, fmt.Errorf("get member by user: %w", err)
	}
	return toMember(row.ID, row.FundID, row.UserID, row.Name, row.Role, row.FrostIdentifier, row.JoinedAt), nil
}

func (r *Repository) MemberByID(ctx context.Context, fundID, memberID uuid.UUID) (domain.Member, error) {
	row, err := r.q(ctx).GetActiveMember(ctx, sqlcgen.GetActiveMemberParams{FundID: fundID, ID: memberID})
	if db.IsNoRows(err) {
		return domain.Member{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Member{}, fmt.Errorf("get member: %w", err)
	}
	return toMember(row.ID, row.FundID, row.UserID, row.Name, row.Role, row.FrostIdentifier, row.JoinedAt), nil
}

func (r *Repository) List(ctx context.Context, fundID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Member, error) {
	params := sqlcgen.ListMembersParams{FundID: fundID, PageSize: limit}
	if after != nil {
		params.AfterJoinedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := r.q(ctx).ListMembers(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	out := make([]domain.Member, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMember(row.ID, row.FundID, row.UserID, row.Name, row.Role, row.FrostIdentifier, row.JoinedAt))
	}
	return out, nil
}

func (r *Repository) SetRole(ctx context.Context, memberID uuid.UUID, role domain.Role) error {
	if _, err := r.q(ctx).UpdateMemberRole(ctx, sqlcgen.UpdateMemberRoleParams{ID: memberID, Role: string(role)}); err != nil {
		return fmt.Errorf("update member role: %w", err)
	}
	return nil
}

func (r *Repository) Memberships(ctx context.Context, userID uuid.UUID) ([]app.Membership, error) {
	rows, err := r.q(ctx).ListActiveMembershipsOfUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}
	out := make([]app.Membership, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Membership{FundID: row.FundID, MemberID: row.MemberID})
	}
	return out, nil
}

func (r *Repository) CreateInvite(ctx context.Context, fundID uuid.UUID, role domain.Role, tokenHash []byte, createdBy uuid.UUID, expiresAt time.Time) (domain.Invite, error) {
	row, err := r.q(ctx).CreateInvite(ctx, sqlcgen.CreateInviteParams{FundID: fundID, Role: string(role), TokenHash: tokenHash, CreatedBy: createdBy, ExpiresAt: expiresAt})
	if err != nil {
		return domain.Invite{}, fmt.Errorf("create invite: %w", err)
	}
	return domain.Invite{ID: row.ID, FundID: row.FundID, Role: domain.Role(row.Role), CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt}, nil
}

func (r *Repository) InviteByTokenHash(ctx context.Context, tokenHash []byte) (app.InviteRecord, error) {
	row, err := r.q(ctx).GetInviteByTokenHash(ctx, tokenHash)
	if db.IsNoRows(err) {
		return app.InviteRecord{}, apperr.ErrNotFound
	}
	if err != nil {
		return app.InviteRecord{}, fmt.Errorf("get invite: %w", err)
	}
	record := app.InviteRecord{ID: row.ID, FundID: row.FundID, Role: domain.Role(row.Role), CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt}
	if row.UsedBy.Valid {
		record.UsedBy = &row.UsedBy.UUID
	}
	return record, nil
}

func (r *Repository) MarkInviteUsed(ctx context.Context, inviteID, userID uuid.UUID) error {
	if err := r.q(ctx).MarkInviteUsed(ctx, sqlcgen.MarkInviteUsedParams{ID: inviteID, UsedBy: uuid.NullUUID{UUID: userID, Valid: true}}); err != nil {
		return fmt.Errorf("mark invite used: %w", err)
	}
	return nil
}

func toMember(id, fundID, userID uuid.UUID, name, role string, frost *int32, joined time.Time) domain.Member {
	return domain.Member{ID: id, FundID: fundID, UserID: userID, Name: name, Role: domain.Role(role), FrostIdentifier: frost, JoinedAt: joined}
}

func (r *Repository) LockInviteKey(ctx context.Context, tokenHash []byte) error {
	if err := r.q(ctx).LockInviteKey(ctx, hex.EncodeToString(tokenHash)); err != nil {
		return fmt.Errorf("lock invite key: %w", err)
	}
	return nil
}

func (r *Repository) CountSigners(ctx context.Context, fundID uuid.UUID) (int32, error) {
	n, err := r.q(ctx).CountSigners(ctx, fundID)
	if err != nil {
		return 0, fmt.Errorf("count signers: %w", err)
	}
	return n, nil
}

func (r *Repository) ActiveByIDs(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]domain.Member, error) {
	rows, err := r.q(ctx).ListActiveMembersByIDs(ctx, sqlcgen.ListActiveMembersByIDsParams{FundID: fundID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("list members by ids: %w", err)
	}
	out := make([]domain.Member, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMember(row.ID, row.FundID, row.UserID, row.Name, row.Role, row.FrostIdentifier, row.JoinedAt))
	}
	return out, nil
}

func (r *Repository) SetFrostIdentifier(ctx context.Context, fundID, memberID uuid.UUID, identifier int32) error {
	n, err := r.q(ctx).SetMemberFrostIdentifier(ctx, sqlcgen.SetMemberFrostIdentifierParams{ID: memberID, FundID: fundID, FrostIdentifier: &identifier})
	if db.IsUniqueViolation(err, "") {
		return domain.ErrMembershipConflict
	}
	if err != nil {
		return fmt.Errorf("set frost identifier: %w", err)
	}
	if n == 0 {
		return domain.ErrMembershipConflict
	}
	return nil
}
