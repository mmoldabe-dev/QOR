// Package app содержит сценарии копилок. Изменения идут под блокировкой строки фонда:
// закрытие копилки не должно разминуться с переводом денег в неё.
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const statusFundActive = "active"

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Page struct {
	Items      []domain.Pot
	NextCursor *Cursor
}

type Repository interface {
	// Insert возвращает domain.ErrNameTaken, если активная копилка с таким названием уже есть.
	Insert(ctx context.Context, fundID, memberID uuid.UUID, name string, target *int64) (domain.Pot, error)
	// Get возвращает apperr.ErrNotFound, если копилки нет.
	Get(ctx context.Context, id uuid.UUID) (domain.Pot, error)
	List(ctx context.Context, fundID uuid.UUID, after *Cursor, limit int32) ([]domain.Pot, error)
	// Update: nil-поля не меняются.
	Update(ctx context.Context, id uuid.UUID, name *string, target *int64) (domain.Pot, error)
	Close(ctx context.Context, id uuid.UUID) (domain.Pot, error)
	// HasOpen сообщает, есть ли в фонде копилка, которая ещё не закрыта.
	HasOpen(ctx context.Context, fundID uuid.UUID) (bool, error)
}

type Member struct {
	ID   uuid.UUID
	Role string
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

type Funds interface {
	// Lock берёт блокировку строки фонда до конца транзакции и возвращает его статус.
	Lock(ctx context.Context, fundID uuid.UUID) (status string, err error)
}

// Ledger работает со счетами по коду, например pot:<id>.
type Ledger interface {
	OpenAccount(ctx context.Context, fundID uuid.UUID, code string) error
	Balance(ctx context.Context, fundID uuid.UUID, code string) (int64, error)
	// Balances возвращает остатки всех счетов фонда по коду.
	Balances(ctx context.Context, fundID uuid.UUID) (map[string]int64, error)
}

type Proposals interface {
	// HasOpenForPot сообщает, есть ли незавершённая заявка, связанная с копилкой.
	HasOpenForPot(ctx context.Context, fundID, potID uuid.UUID) (bool, error)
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
	repo      Repository
	members   Members
	funds     Funds
	ledger    Ledger
	proposals Proposals
	audit     Auditor
	events    Events
	tx        Tx
}

func NewService(repo Repository, members Members, funds Funds, ledger Ledger, proposals Proposals, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, funds: funds, ledger: ledger, proposals: proposals, audit: audit, events: events, tx: tx}
}

type CreateInput struct {
	Name      string
	TargetZat *int64
}

// UpdateInput: пустые поля не меняются.
type UpdateInput struct {
	Name      *string
	TargetZat *int64
}

func potAccount(id uuid.UUID) string { return "pot:" + id.String() }

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func canManage(role string) bool { return role == "owner" || role == "admin" }

// manager проверяет, что пользователь owner или admin фонда.
func (s *Service) manager(ctx context.Context, fundID, actor uuid.UUID) (Member, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return Member{}, err
	}
	if !canManage(member.Role) {
		return Member{}, apperr.ErrForbidden
	}
	return member, nil
}

func (s *Service) Create(ctx context.Context, actor, fundID uuid.UUID, in CreateInput) (domain.Pot, error) {
	if _, err := s.manager(ctx, fundID, actor); err != nil {
		return domain.Pot{}, err
	}
	name, err := domain.NormalizeName(in.Name)
	if err != nil {
		return domain.Pot{}, err
	}
	if err := domain.ValidateTarget(in.TargetZat); err != nil {
		return domain.Pot{}, err
	}
	var pot domain.Pot
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		status, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if status != statusFundActive {
			return domain.ErrFundState
		}
		// Роль могла измениться, пока ждали блокировку.
		member, err := s.manager(ctx, fundID, actor)
		if err != nil {
			return err
		}
		if pot, err = s.repo.Insert(ctx, fundID, member.ID, name, in.TargetZat); err != nil {
			return err
		}
		if err := s.ledger.OpenAccount(ctx, fundID, potAccount(pot.ID)); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "pot.created", auditPot(pot)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "pot.created", map[string]any{"pot_id": pot.ID, "name": pot.Name}, nil)
	})
	return pot, err
}

func (s *Service) Get(ctx context.Context, actor, id uuid.UUID) (domain.Pot, error) {
	pot, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Pot{}, err
	}
	if _, err := s.members.Require(ctx, pot.FundID, actor); err != nil {
		return domain.Pot{}, err
	}
	return s.withBalance(ctx, pot)
}

func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (Page, error) {
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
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
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	if len(page.Items) == 0 {
		return page, nil
	}
	balances, err := s.ledger.Balances(ctx, fundID)
	if err != nil {
		return Page{}, err
	}
	for i := range page.Items {
		page.Items[i].BalanceZat = balances[potAccount(page.Items[i].ID)]
	}
	return page, nil
}

func (s *Service) Update(ctx context.Context, actor, id uuid.UUID, in UpdateInput) (domain.Pot, error) {
	if in.Name == nil && in.TargetZat == nil {
		return domain.Pot{}, apperr.Invalid("nothing to update")
	}
	if in.Name != nil {
		name, err := domain.NormalizeName(*in.Name)
		if err != nil {
			return domain.Pot{}, err
		}
		in.Name = &name
	}
	if err := domain.ValidateTarget(in.TargetZat); err != nil {
		return domain.Pot{}, err
	}
	pot, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Pot{}, err
	}
	fundID := pot.FundID
	if _, err := s.manager(ctx, fundID, actor); err != nil {
		return domain.Pot{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		if _, err := s.manager(ctx, fundID, actor); err != nil {
			return err
		}
		current, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if current.Status == domain.Closed {
			return domain.ErrClosed
		}
		if pot, err = s.repo.Update(ctx, id, in.Name, in.TargetZat); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "pot.updated", auditPot(pot)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "pot.updated", map[string]any{"pot_id": pot.ID, "status": string(pot.Status)}, nil)
	})
	if err != nil {
		return domain.Pot{}, err
	}
	return s.withBalance(ctx, pot)
}

// Close закрывает пустую копилку без незавершённых заявок. Проверка и закрытие под одной
// блокировкой фонда: перевод денег в копилку не проскочит между ними.
func (s *Service) Close(ctx context.Context, actor, id uuid.UUID) (domain.Pot, error) {
	pot, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Pot{}, err
	}
	fundID := pot.FundID
	if _, err := s.manager(ctx, fundID, actor); err != nil {
		return domain.Pot{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		if _, err := s.manager(ctx, fundID, actor); err != nil {
			return err
		}
		current, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if current.Status == domain.Closed {
			return domain.ErrClosed
		}
		balance, err := s.ledger.Balance(ctx, fundID, potAccount(id))
		if err != nil {
			return err
		}
		if balance != 0 {
			return domain.ErrNotEmpty
		}
		open, err := s.proposals.HasOpenForPot(ctx, fundID, id)
		if err != nil {
			return err
		}
		if open {
			return domain.ErrNotEmpty
		}
		if pot, err = s.repo.Close(ctx, id); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "pot.closed", auditPot(pot)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "pot.updated", map[string]any{"pot_id": pot.ID, "status": string(pot.Status)}, nil)
	})
	if err != nil {
		return domain.Pot{}, err
	}
	return pot, nil
}

// Require возвращает копилку фонда; чужая или несуществующая даёт apperr.ErrNotFound.
func (s *Service) Require(ctx context.Context, fundID, potID uuid.UUID) (domain.Pot, error) {
	pot, err := s.repo.Get(ctx, potID)
	if err != nil {
		return domain.Pot{}, err
	}
	if pot.FundID != fundID {
		return domain.Pot{}, apperr.ErrNotFound
	}
	return pot, nil
}

func (s *Service) withBalance(ctx context.Context, pot domain.Pot) (domain.Pot, error) {
	balance, err := s.ledger.Balance(ctx, pot.FundID, potAccount(pot.ID))
	if err != nil {
		return domain.Pot{}, err
	}
	pot.BalanceZat = balance
	return pot, nil
}

func auditPot(p domain.Pot) map[string]any {
	payload := map[string]any{"pot_id": p.ID, "name": p.Name, "status": string(p.Status)}
	if p.TargetZat != nil {
		payload["target_zat"] = *p.TargetZat
	}
	return payload
}
