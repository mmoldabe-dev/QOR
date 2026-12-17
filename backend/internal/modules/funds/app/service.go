// Package app содержит сценарии фондов. Создание фонда, владелец, счета учёта и запись
// аудита выполняются одной транзакцией.
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type CreateInput struct {
	Name      string
	Type      domain.Type
	Threshold int32
	EndsAt    *time.Time
}

type UpdateInput struct {
	Name   *string
	EndsAt *time.Time
}

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Page struct {
	Items      []domain.Fund
	NextCursor *Cursor
}

type Repository interface {
	Create(ctx context.Context, creator uuid.UUID, in CreateInput) (domain.Fund, error)
	Get(ctx context.Context, fundID uuid.UUID) (domain.Fund, error)
	Lock(ctx context.Context, fundID uuid.UUID) (status string, err error)
	Update(ctx context.Context, fundID uuid.UUID, in UpdateInput) (domain.Fund, error)
	ListForUser(ctx context.Context, userID uuid.UUID, after *Cursor, limit int32) ([]domain.Fund, error)
	// BeginClosing и MarkClosed возвращают domain.ErrFundConflict, если фонд не в том статусе (или не временный).
	BeginClosing(ctx context.Context, fundID uuid.UUID) error
	MarkClosed(ctx context.Context, fundID uuid.UUID) error
	// ListEnded возвращает временные активные фонды с наступившим ends_at по возрастанию id после after.
	ListEnded(ctx context.Context, now time.Time, after uuid.UUID, limit int32) ([]uuid.UUID, error)
}

// Members это то, что нужно от модуля участников.
type Members interface {
	Require(ctx context.Context, fundID, userID uuid.UUID) (membership.Member, error)
	AddOwner(ctx context.Context, fundID, userID uuid.UUID) (membership.Member, error)
}

type Ledger interface {
	OpenAccounts(ctx context.Context, fundID uuid.UUID) error
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Events interface {
	Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo    Repository
	members Members
	ledger  Ledger
	audit   Auditor
	events  Events
	tx      Tx
	now     func() time.Time
}

func NewService(repo Repository, members Members, ledger Ledger, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, ledger: ledger, audit: audit, events: events, tx: tx, now: time.Now}
}

func (s *Service) Create(ctx context.Context, actor uuid.UUID, in CreateInput) (domain.Fund, error) {
	name, err := domain.NormalizeName(in.Name)
	if err != nil {
		return domain.Fund{}, err
	}
	if in.Type == "" {
		in.Type = domain.Permanent
	}
	if err := domain.ValidateParams(in.Type, in.Threshold, in.EndsAt, s.now()); err != nil {
		return domain.Fund{}, err
	}
	in.Name = name

	var fund domain.Fund
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if fund, err = s.repo.Create(ctx, actor, in); err != nil {
			return err
		}
		if _, err = s.members.AddOwner(ctx, fund.ID, actor); err != nil {
			return err
		}
		if err = s.ledger.OpenAccounts(ctx, fund.ID); err != nil {
			return err
		}
		fund.MyRole = string(membership.Owner)
		return s.audit.Record(ctx, "fund:"+fund.ID.String(), &fund.ID, &actor, "fund.created",
			map[string]any{"name": fund.Name, "type": fund.Type, "threshold": fund.Threshold})
	})
	return fund, err
}

func (s *Service) Get(ctx context.Context, actor, fundID uuid.UUID) (domain.Fund, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Fund{}, err
	}
	fund, err := s.repo.Get(ctx, fundID)
	if err != nil {
		return domain.Fund{}, err
	}
	fund.MyRole = string(member.Role)
	return fund, nil
}

func (s *Service) List(ctx context.Context, actor uuid.UUID, after *Cursor, limit int32) (Page, error) {
	rows, err := s.repo.ListForUser(ctx, actor, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

// Update меняет название и дату окончания. Только owner.
func (s *Service) Update(ctx context.Context, actor, fundID uuid.UUID, in UpdateInput) (domain.Fund, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Fund{}, err
	}
	if member.Role != membership.Owner {
		return domain.Fund{}, apperr.ErrForbidden
	}
	if in.Name == nil && in.EndsAt == nil {
		return domain.Fund{}, apperr.Invalid("nothing to update")
	}
	if in.Name != nil {
		name, err := domain.NormalizeName(*in.Name)
		if err != nil {
			return domain.Fund{}, err
		}
		in.Name = &name
	}

	var fund domain.Fund
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		status, err := s.repo.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if status == domain.StatusClosing || status == domain.StatusClosed {
			return domain.ErrFundConflict
		}
		current, err := s.repo.Get(ctx, fundID)
		if err != nil {
			return err
		}
		if err := domain.ValidateEndsAt(current.Type, in.EndsAt, s.now(), false); err != nil {
			return err
		}
		if fund, err = s.repo.Update(ctx, fundID, in); err != nil {
			return err
		}
		fund.MyRole = string(member.Role)
		return s.audit.Record(ctx, "fund:"+fundID.String(), &fundID, &actor, "fund.updated", map[string]any{"name": in.Name, "ends_at": in.EndsAt})
	})
	return fund, err
}
