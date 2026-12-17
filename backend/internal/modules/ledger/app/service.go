// Package app содержит операции с деньгами фонда. Каждая операция идёт под блокировкой
// строки фонда и идемпотентна по ключу.
package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
)

type AccountBalance struct {
	Code    string
	Balance domain.Zatoshi
}

type Recorded struct {
	Kind     string
	Postings []domain.Posting
}

type Repository interface {
	OpenAccounts(ctx context.Context, fundID uuid.UUID) error
	Balance(ctx context.Context, fundID uuid.UUID, account string) (domain.Zatoshi, error)
	Balances(ctx context.Context, fundID uuid.UUID) ([]AccountBalance, error)
	// Find возвращает nil, если операции с таким ключом ещё не было.
	Find(ctx context.Context, fundID uuid.UUID, key string) (*Recorded, error)
	Post(ctx context.Context, fundID uuid.UUID, key, kind string, postings []domain.Posting) error
}

// FundLocker берёт блокировку строки фонда до конца транзакции.
type FundLocker interface {
	LockFund(ctx context.Context, fundID uuid.UUID) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo   Repository
	locker FundLocker
	tx     Tx
	// OnPosted вызывается после записи новой транзакции, для метрик.
	OnPosted func(kind string)
}

func NewService(repo Repository, locker FundLocker, tx Tx) *Service {
	return &Service{repo: repo, locker: locker, tx: tx}
}

const (
	KindDeposit = "deposit"
	KindReserve = "reserve"
	KindRelease = "release"
	KindSettle  = "settle"
)

// OpenAccounts создаёт стандартные счета фонда. Вызывать при создании фонда.
func (s *Service) OpenAccounts(ctx context.Context, fundID uuid.UUID) error {
	return s.repo.OpenAccounts(ctx, fundID)
}

func (s *Service) Deposit(ctx context.Context, fundID uuid.UUID, key string, amount domain.Zatoshi) error {
	postings, err := domain.Deposit(amount)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindDeposit, postings, 0)
}

func (s *Service) Reserve(ctx context.Context, fundID uuid.UUID, key string, reserved domain.Zatoshi) error {
	postings, err := domain.Reserve(reserved)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindReserve, postings, reserved)
}

func (s *Service) Release(ctx context.Context, fundID uuid.UUID, key string, reserved domain.Zatoshi) error {
	postings, err := domain.Release(reserved)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindRelease, postings, 0)
}

func (s *Service) Settle(ctx context.Context, fundID uuid.UUID, key string, reserved, amount, fee domain.Zatoshi) error {
	postings, err := domain.Settle(reserved, amount, fee)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindSettle, postings, 0)
}

func (s *Service) Balances(ctx context.Context, fundID uuid.UUID) ([]AccountBalance, error) {
	return s.repo.Balances(ctx, fundID)
}

// apply проводит операцию. needAvailable больше нуля, когда нужно проверить свободные деньги.
func (s *Service) apply(ctx context.Context, fundID uuid.UUID, key, kind string, postings []domain.Posting, needAvailable domain.Zatoshi) error {
	if key == "" {
		return fmt.Errorf("idempotency key is required: %w", domain.ErrInvalidAmount)
	}
	posted := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.locker.LockFund(ctx, fundID); err != nil {
			return err
		}
		existing, err := s.repo.Find(ctx, fundID, key)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.Kind != kind || !slices.Equal(domain.Normalize(existing.Postings), domain.Normalize(postings)) {
				return domain.ErrIdempotencyConflict
			}
			return nil
		}
		if needAvailable > 0 {
			available, err := s.repo.Balance(ctx, fundID, domain.AccAvailable)
			if err != nil {
				return err
			}
			if available < needAvailable {
				return domain.ErrInsufficientFunds
			}
		}
		if err := s.repo.Post(ctx, fundID, key, kind, postings); err != nil {
			return err
		}
		posted = true
		return nil
	})
	if err == nil && posted && s.OnPosted != nil {
		s.OnPosted(kind)
	}
	return err
}
