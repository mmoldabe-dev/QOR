// Package app считает чистые вклады участников. Своих таблиц у модуля нет: вклад складывается из
// пополнений (кошелёк) и движений по займам и гарантиям (займы).
package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/domain"
)

// Contribution это вклад одного участника фонда.
type Contribution struct {
	MemberID         uuid.UUID
	DepositsZat      int64
	BorrowedZat      int64
	CoverPaidZat     int64
	CoverReceivedZat int64
	// NetZat не меньше нуля: отрицательный вклад считается нулевым.
	NetZat int64
}

type Member struct{ ID uuid.UUID }

// Members это то, что нужно от модуля участников.
type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
	// ActiveMemberIDs возвращает всех действующих участников фонда в порядке вступления.
	ActiveMemberIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error)
}

// Deposits это то, что нужно от модуля кошелька.
type Deposits interface {
	// MemberDeposits возвращает суммы подтверждённых пополнений по участникам; без пополнений участника в ответе нет.
	MemberDeposits(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]int64, error)
}

// Figures это движения участника по займам и гарантиям.
type Figures struct {
	BorrowedZat      int64
	CoverPaidZat     int64
	CoverReceivedZat int64
}

// Loans это то, что нужно от модуля займов.
type Loans interface {
	// EquityFigures возвращает движения по участникам; без движений участника в ответе нет.
	EquityFigures(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]Figures, error)
	// ActivePledged возвращает сумму активных залогов участника по гарантиям.
	ActivePledged(ctx context.Context, fundID, memberID uuid.UUID) (int64, error)
}

type Service struct {
	members  Members
	deposits Deposits
	loans    Loans
}

func NewService(members Members, deposits Deposits, loans Loans) *Service {
	return &Service{members: members, deposits: deposits, loans: loans}
}

func contribution(memberID uuid.UUID, deposits int64, f Figures) Contribution {
	return Contribution{
		MemberID: memberID, DepositsZat: deposits, BorrowedZat: f.BorrowedZat,
		CoverPaidZat: f.CoverPaidZat, CoverReceivedZat: f.CoverReceivedZat,
		NetZat: domain.Net(deposits, f.BorrowedZat, f.CoverPaidZat, f.CoverReceivedZat),
	}
}

// Contributions возвращает вклады всех действующих участников фонда в порядке вступления; участники
// без движений тоже в списке. Права проверяет вызывающий. Для согласованного итога вызывать под блокировкой фонда.
func (s *Service) Contributions(ctx context.Context, fundID uuid.UUID) ([]Contribution, error) {
	ids, err := s.members.ActiveMemberIDs(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list active members: %w", err)
	}
	deposits, err := s.deposits.MemberDeposits(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("member deposits: %w", err)
	}
	figures, err := s.loans.EquityFigures(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("loan equity figures: %w", err)
	}
	out := make([]Contribution, 0, len(ids))
	for _, id := range ids {
		out = append(out, contribution(id, deposits[id], figures[id]))
	}
	return out, nil
}

// List возвращает вклады участников фонда запрашивающему участнику. Чужой и несуществующий фонд
// неразличимы: оба дают not found.
func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID) ([]Contribution, error) {
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
		return nil, err
	}
	return s.Contributions(ctx, fundID)
}

// FreeEquity возвращает свободную часть вклада участника: чистый вклад минус его активные залоги, не
// меньше нуля. Именно столько он ещё может отдать под новую гарантию.
func (s *Service) FreeEquity(ctx context.Context, fundID, memberID uuid.UUID) (int64, error) {
	deposits, err := s.deposits.MemberDeposits(ctx, fundID)
	if err != nil {
		return 0, fmt.Errorf("member deposits: %w", err)
	}
	figures, err := s.loans.EquityFigures(ctx, fundID)
	if err != nil {
		return 0, fmt.Errorf("loan equity figures: %w", err)
	}
	pledged, err := s.loans.ActivePledged(ctx, fundID, memberID)
	if err != nil {
		return 0, fmt.Errorf("active pledges: %w", err)
	}
	return max(contribution(memberID, deposits[memberID], figures[memberID]).NetZat-pledged, 0), nil
}
