// Package app содержит сценарии участия: приглашения, вступление, роли.
// Права проверяются здесь, а не только в HTTP-слое.
package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	InviteTTL = 7 * 24 * time.Hour
)

type InviteRecord struct {
	ID        uuid.UUID
	FundID    uuid.UUID
	Role      domain.Role
	CreatedBy uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedBy    *uuid.UUID
}

type Page struct {
	Items      []domain.Member
	NextCursor *Cursor
}

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Repository interface {
	AddMember(ctx context.Context, fundID, userID uuid.UUID, role domain.Role) (domain.Member, error)
	// MemberByUser и MemberByID возвращают apperr.ErrNotFound, если действующего участника нет.
	MemberByUser(ctx context.Context, fundID, userID uuid.UUID) (domain.Member, error)
	MemberByID(ctx context.Context, fundID, memberID uuid.UUID) (domain.Member, error)
	List(ctx context.Context, fundID uuid.UUID, after *Cursor, limit int32) ([]domain.Member, error)
	SetRole(ctx context.Context, memberID uuid.UUID, role domain.Role) error
	Memberships(ctx context.Context, userID uuid.UUID) ([]Membership, error)
	// CountSigners возвращает число действующих участников с долей ключа.
	CountSigners(ctx context.Context, fundID uuid.UUID) (int32, error)
	// ActiveByIDs возвращает действующих участников фонда из списка; выбывшие в ответ не попадают.
	ActiveByIDs(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]domain.Member, error)
	// SetFrostIdentifier выдаёт идентификатор действующему участнику без ключа, иначе domain.ErrMembershipConflict.
	SetFrostIdentifier(ctx context.Context, fundID, memberID uuid.UUID, identifier int32) error

	CreateInvite(ctx context.Context, fundID uuid.UUID, role domain.Role, tokenHash []byte, createdBy uuid.UUID, expiresAt time.Time) (domain.Invite, error)
	// InviteByTokenHash блокирует строку приглашения; apperr.ErrNotFound, если токена нет.
	InviteByTokenHash(ctx context.Context, tokenHash []byte) (InviteRecord, error)
	MarkInviteUsed(ctx context.Context, inviteID, userID uuid.UUID) error
	// LockInviteKey сериализует параллельные запросы с одним ключом идемпотентности.
	LockInviteKey(ctx context.Context, tokenHash []byte) error
}

type Membership struct {
	FundID   uuid.UUID
	MemberID uuid.UUID
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Events interface {
	Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error
}

// FundState сообщает состояние фонда и блокирует его строку; реализует модуль funds.
type FundState interface {
	Status(ctx context.Context, fundID uuid.UUID) (string, error)
	// Lock берёт блокировку строки фонда до конца транзакции и возвращает статус.
	Lock(ctx context.Context, fundID uuid.UUID) (string, error)
}

// SignerRoster сообщает, закреплён ли участник за идущей церемонией создания ключа; реализует модуль keygen.
type SignerRoster interface {
	InLiveCeremony(ctx context.Context, memberID uuid.UUID) (bool, error)
}

type Service struct {
	repo   Repository
	tx     Tx
	audit  Auditor
	events Events
	funds  FundState
	roster SignerRoster
	secret []byte
	now    func() time.Time
}

// NewService: secret нужен для токенов приглашений, их нельзя подобрать без него.
func NewService(repo Repository, tx Tx, audit Auditor, events Events, funds FundState, roster SignerRoster, secret []byte) *Service {
	return &Service{repo: repo, tx: tx, audit: audit, events: events, funds: funds, roster: roster, secret: secret, now: time.Now}
}

// Require возвращает участника или 404: чужой и несуществующий фонд неразличимы.
func (s *Service) Require(ctx context.Context, fundID, userID uuid.UUID) (domain.Member, error) {
	return s.repo.MemberByUser(ctx, fundID, userID)
}

// AddOwner делает создателя владельцем. Вызывается из транзакции создания фонда.
func (s *Service) AddOwner(ctx context.Context, fundID, userID uuid.UUID) (domain.Member, error) {
	return s.repo.AddMember(ctx, fundID, userID, domain.Owner)
}

func (s *Service) Memberships(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	return s.repo.Memberships(ctx, userID)
}

// SignerCount возвращает число голосующих участников фонда: тех, у кого есть доля ключа.
func (s *Service) SignerCount(ctx context.Context, fundID uuid.UUID) (int32, error) {
	return s.repo.CountSigners(ctx, fundID)
}

// ActiveByIDs возвращает действующих участников фонда из списка.
func (s *Service) ActiveByIDs(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]domain.Member, error) {
	return s.repo.ActiveByIDs(ctx, fundID, ids)
}

// SignerAssignment связывает участника с его FROST-идентификатором.
type SignerAssignment struct {
	MemberID   uuid.UUID
	Identifier int32
}

// AssignSigners делает участников подписантами по итогам создания ключа. Все или никто.
func (s *Service) AssignSigners(ctx context.Context, fundID uuid.UUID, signers []SignerAssignment) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		for _, signer := range signers {
			if err := s.repo.SetFrostIdentifier(ctx, fundID, signer.MemberID, signer.Identifier); err != nil {
				return err
			}
		}
		return nil
	})
}

// CreateInvite создаёт приглашение. Токен выводится из ключа идемпотентности и секрета сервера:
// повтор запроса возвращает то же приглашение, а в БД лежит только хеш токена.
func (s *Service) CreateInvite(ctx context.Context, actor, fundID uuid.UUID, role domain.Role, idempotencyKey string) (domain.Invite, error) {
	if err := s.AuthorizeInvite(ctx, actor, fundID); err != nil {
		return domain.Invite{}, err
	}
	if !role.Invitable() {
		return domain.Invite{}, apperr.Invalid("invite role must be member or restricted")
	}
	if idempotencyKey == "" {
		return domain.Invite{}, apperr.Invalid("idempotency key is required")
	}
	token := s.deriveToken(actor, fundID, idempotencyKey)
	hash := hashToken(token)

	var invite domain.Invite
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockInviteKey(ctx, hash); err != nil {
			return err
		}
		if existing, err := s.repo.InviteByTokenHash(ctx, hash); err == nil {
			if existing.Role != role || existing.CreatedBy != actor || existing.FundID != fundID {
				return domain.ErrIdempotencyReused
			}
			invite = domain.Invite{ID: existing.ID, FundID: fundID, Role: existing.Role, CreatedAt: existing.CreatedAt, ExpiresAt: existing.ExpiresAt}
			return nil
		}
		status, err := s.funds.Status(ctx, fundID)
		if err != nil {
			return err
		}
		if status == "closing" || status == "closed" {
			return domain.ErrFundClosed
		}
		if invite, err = s.repo.CreateInvite(ctx, fundID, role, hash, actor, s.now().Add(InviteTTL)); err != nil {
			return err
		}
		return s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "invite.created", map[string]string{"invite_id": invite.ID.String(), "role": string(role)})
	})
	if err != nil {
		return domain.Invite{}, err
	}
	invite.Token = token
	return invite, nil
}

// AuthorizeInvite проверяет, что пользователь вправе приглашать в этот фонд.
func (s *Service) AuthorizeInvite(ctx context.Context, actor, fundID uuid.UUID) error {
	member, err := s.repo.MemberByUser(ctx, fundID, actor)
	if err != nil {
		return err
	}
	if !member.Role.CanInvite() {
		return apperr.ErrForbidden
	}
	return nil
}

func (s *Service) deriveToken(actor, fundID uuid.UUID, key string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("invite\x00" + actor.String() + "\x00" + fundID.String() + "\x00" + key))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Accept принимает приглашение. Повторное принятие тем же пользователем возвращает его членство.
func (s *Service) Accept(ctx context.Context, userID uuid.UUID, token string) (domain.Member, error) {
	var member domain.Member
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		invite, err := s.repo.InviteByTokenHash(ctx, hashToken(token))
		if err != nil {
			return err
		}
		if existing, err := s.repo.MemberByUser(ctx, invite.FundID, userID); err == nil {
			member = existing // роль существующего участника не меняется
			return nil
		}
		if invite.UsedBy != nil || !invite.ExpiresAt.After(s.now()) {
			return domain.ErrInviteExpired
		}
		status, err := s.funds.Status(ctx, invite.FundID)
		if err != nil {
			return err
		}
		if status == "closing" || status == "closed" {
			return domain.ErrFundClosed
		}
		if member, err = s.repo.AddMember(ctx, invite.FundID, userID, invite.Role); err != nil {
			return err
		}
		if err := s.repo.MarkInviteUsed(ctx, invite.ID, userID); err != nil {
			return err
		}
		fundID := invite.FundID
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &userID, "member.joined", map[string]string{"member_id": member.ID.String(), "role": string(member.Role)}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "member.joined", map[string]string{
			"member_id": member.ID.String(), "user_id": userID.String(), "name": member.Name, "role": string(member.Role),
		}, nil)
	})
	return member, err
}

func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (Page, error) {
	if _, err := s.repo.MemberByUser(ctx, fundID, actor); err != nil {
		return Page{}, err
	}
	rows, err := s.repo.List(ctx, fundID, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.JoinedAt, ID: last.ID}
	}
	return page, nil
}

// UpdateRole меняет роль участника. Только owner, роль owner не меняется. Состав подписантов
// закреплён: участнику идущей церемонии ключа роль не меняется, а у держателя доли нельзя
// отнять право подписи (restricted).
func (s *Service) UpdateRole(ctx context.Context, actor, fundID, memberID uuid.UUID, role domain.Role) (domain.Member, error) {
	me, err := s.repo.MemberByUser(ctx, fundID, actor)
	if err != nil {
		return domain.Member{}, err
	}
	if me.Role != domain.Owner {
		return domain.Member{}, apperr.ErrForbidden
	}
	if !role.Assignable() {
		return domain.Member{}, apperr.Invalid("role must be admin, member or restricted")
	}
	var updated domain.Member
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		// Блокировка фонда ставит смену роли в очередь с шагами церемонии ключа.
		status, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if status == "closing" || status == "closed" {
			return domain.ErrFundClosed
		}
		target, err := s.repo.MemberByID(ctx, fundID, memberID)
		if err != nil {
			return err
		}
		if target.Role == domain.Owner {
			return domain.ErrMembershipConflict
		}
		if target.IsSigner() && role == domain.Restricted {
			return domain.ErrSignerRosterLocked
		}
		if live, err := s.roster.InLiveCeremony(ctx, memberID); err != nil {
			return err
		} else if live {
			return domain.ErrSignerRosterLocked
		}
		if err := s.repo.SetRole(ctx, memberID, role); err != nil {
			return err
		}
		updated = target
		updated.Role = role
		return s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "member.role_changed",
			map[string]string{"member_id": memberID.String(), "from": string(target.Role), "to": string(role)})
	})
	return updated, err
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
