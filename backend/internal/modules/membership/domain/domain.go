// Package domain содержит роли и правила участия в фонде.
package domain

import (
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Role string

const (
	Owner      Role = "owner"
	Admin      Role = "admin"
	MemberRole Role = "member"
	Restricted Role = "restricted"
)

func (r Role) Valid() bool {
	return r == Owner || r == Admin || r == MemberRole || r == Restricted
}

// Assignable это роли, которые owner может назначить участнику.
func (r Role) Assignable() bool { return r == Admin || r == MemberRole || r == Restricted }

// Invitable это роли, с которыми можно пригласить.
func (r Role) Invitable() bool { return r == MemberRole || r == Restricted }

func (r Role) CanInvite() bool { return r == Owner || r == Admin }

type Member struct {
	ID              uuid.UUID
	FundID          uuid.UUID
	UserID          uuid.UUID
	Name            string
	Role            Role
	FrostIdentifier *int32
	JoinedAt        time.Time
}

// IsSigner: подписантом участник становится после создания ключа.
func (m Member) IsSigner() bool { return m.FrostIdentifier != nil }

type Invite struct {
	ID        uuid.UUID
	FundID    uuid.UUID
	Role      Role
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

var (
	ErrInviteExpired      = apperr.New(apperr.Gone, "invite_expired", "invite is expired or already used")
	ErrMembershipConflict = apperr.New(apperr.Conflict, "membership_conflict", "role or invite state does not allow this operation")
	ErrIdempotencyReused  = apperr.New(apperr.Conflict, "idempotency_key_reused", "idempotency key was used for a different request")
	ErrSignerRosterLocked = apperr.New(apperr.Conflict, "signer_roster_locked", "the signer roster is locked by a keygen ceremony or an existing key")
	ErrFundClosed         = apperr.New(apperr.Conflict, "fund_conflict", "the fund state does not allow this operation")
)
