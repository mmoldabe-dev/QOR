// Package app содержит сценарии разделения расходов и расчёта долгов между участниками.
// Это учёт вне ledger. Расчёты считаются по сальдо, поэтому и запись расхода, и запись
// расчёта идут под одной блокировкой фонда: два параллельных расчёта не превысят долг вместе.
package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Page struct {
	Items      []domain.Split
	NextCursor *Cursor
}

// Summary это взаиморасчёты фонда. Balances содержит каждого, кто участвовал хотя бы в одном
// расходе или расчёте (в том числе с нулевым сальдо), по возрастанию идентификатора.
type Summary struct {
	Balances  []domain.Balance
	Transfers []domain.Transfer
}

type Repository interface {
	// LockDebts берёт блокировку долгов фонда до конца транзакции.
	LockDebts(ctx context.Context, fundID uuid.UUID) error
	InsertSplit(ctx context.Context, split domain.Split) (domain.Split, error)
	List(ctx context.Context, fundID uuid.UUID, after *Cursor, limit int32) ([]domain.Split, error)
	// Balances возвращает сальдо участников расходов и расчётов фонда по возрастанию идентификатора.
	Balances(ctx context.Context, fundID uuid.UUID) ([]domain.Balance, error)
	InsertSettlement(ctx context.Context, s domain.Settlement) (domain.Settlement, error)
}

type Member struct {
	ID   uuid.UUID
	Role string
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
	// ActiveIDs возвращает идентификаторы действующих участников фонда из списка.
	ActiveIDs(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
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
	audit   Auditor
	events  Events
	tx      Tx
}

func NewService(repo Repository, members Members, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, audit: audit, events: events, tx: tx}
}

// CreateInput: ровно одно из MemberIDs (равное деление) и Shares (явные доли).
type CreateInput struct {
	Title          string
	TotalZat       int64
	PaidByMemberID uuid.UUID
	MemberIDs      []uuid.UUID
	Shares         []domain.Share
}

func canCreate(role string) bool { return role == "owner" || role == "admin" || role == "member" }

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func (s *Service) Create(ctx context.Context, actor, fundID uuid.UUID, in CreateInput) (domain.Split, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Split{}, err
	}
	if !canCreate(member.Role) {
		return domain.Split{}, apperr.ErrForbidden
	}
	if (len(in.MemberIDs) == 0) == (len(in.Shares) == 0) {
		return domain.Split{}, domain.ErrInvalidSplit
	}
	shares := in.Shares
	if len(in.MemberIDs) > 0 {
		if len(in.MemberIDs) > domain.MaxShares {
			return domain.Split{}, domain.ErrInvalidSplit
		}
		shares = domain.EqualShares(in.TotalZat, in.MemberIDs)
	}
	in.Title = strings.TrimSpace(in.Title)
	if err := domain.ValidateSplit(in.Title, in.TotalZat, shares); err != nil {
		return domain.Split{}, err
	}

	var created domain.Split
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockDebts(ctx, fundID); err != nil {
			return err
		}
		// Автор мог выйти из фонда, пока шла проверка.
		if member, err = s.members.Require(ctx, fundID, actor); err != nil {
			return err
		}
		if !canCreate(member.Role) {
			return apperr.ErrForbidden
		}
		referenced := domain.Referenced(in.PaidByMemberID, shares)
		active, err := s.members.ActiveIDs(ctx, fundID, referenced)
		if err != nil {
			return err
		}
		if len(active) != len(referenced) {
			return domain.ErrInvalidSplit
		}
		created, err = s.repo.InsertSplit(ctx, domain.Split{
			FundID: fundID, Title: in.Title, TotalZat: in.TotalZat, PaidByMemberID: in.PaidByMemberID,
			CreatedByMemberID: member.ID, Shares: shares,
		})
		if err != nil {
			return err
		}
		payload := map[string]any{
			"split_id": created.ID, "title": created.Title, "total_zat": strconv.FormatInt(created.TotalZat, 10),
			"paid_by_member_id": created.PaidByMemberID,
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "split.created", payload); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "split.created", payload, nil)
	})
	if err != nil {
		return domain.Split{}, err
	}
	return created, nil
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
	return page, nil
}

func (s *Service) Debts(ctx context.Context, actor, fundID uuid.UUID) (Summary, error) {
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
		return Summary{}, err
	}
	balances, err := s.repo.Balances(ctx, fundID)
	if err != nil {
		return Summary{}, err
	}
	return Summary{Balances: balances, Transfers: domain.Simplify(balances)}, nil
}

// Settle записывает, что должник from вернул актору (кредитору) amount вне фонда.
func (s *Service) Settle(ctx context.Context, actor, fundID, from uuid.UUID, amountZat int64) (domain.Settlement, error) {
	creditor, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Settlement{}, err
	}
	if !canCreate(creditor.Role) {
		return domain.Settlement{}, apperr.ErrForbidden
	}
	if from == creditor.ID {
		return domain.Settlement{}, domain.ErrSelfSettlement
	}

	var settled domain.Settlement
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockDebts(ctx, fundID); err != nil {
			return err
		}
		if creditor, err = s.members.Require(ctx, fundID, actor); err != nil {
			return err
		}
		if !canCreate(creditor.Role) {
			return apperr.ErrForbidden
		}
		balances, err := s.repo.Balances(ctx, fundID)
		if err != nil {
			return err
		}
		if err := domain.CheckSettlement(balances, from, creditor.ID, amountZat); err != nil {
			return err
		}
		settled, err = s.repo.InsertSettlement(ctx, domain.Settlement{FundID: fundID, FromMemberID: from, ToMemberID: creditor.ID, AmountZat: amountZat})
		if err != nil {
			return err
		}
		payload := map[string]any{
			"settlement_id": settled.ID, "from_member_id": settled.FromMemberID, "to_member_id": settled.ToMemberID,
			"amount_zat": strconv.FormatInt(settled.AmountZat, 10),
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "debt.settled", payload); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "debt.settled", payload, nil)
	})
	if err != nil {
		return domain.Settlement{}, err
	}
	return settled, nil
}
