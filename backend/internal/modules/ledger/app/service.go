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
	// OpenAccount создаёт счёт, если его ещё нет.
	OpenAccount(ctx context.Context, fundID uuid.UUID, code string) error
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
	KindDeposit   = "deposit"
	KindReserve   = "reserve"
	KindRelease   = "release"
	KindSettle    = "settle"
	KindDisburse  = "disburse"
	KindTransfer  = "transfer"
	KindRepayment = "repayment"
	KindWriteOff  = "writeoff"
)

// OpenAccounts создаёт стандартные счета фонда. Вызывать при создании фонда.
func (s *Service) OpenAccounts(ctx context.Context, fundID uuid.UUID) error {
	return s.repo.OpenAccounts(ctx, fundID)
}

// OpenAccount открывает счёт копилки (pot:<id>), займа (receivable:loan:<id>) или гарантии
// (hold:guarantee:<id>). Повтор безопасен.
// Такие счета не уходят в минус.
func (s *Service) OpenAccount(ctx context.Context, fundID uuid.UUID, code string) error {
	if !domain.Openable(code) {
		return fmt.Errorf("open account %q: %w", code, domain.ErrInvalidAccount)
	}
	return s.repo.OpenAccount(ctx, fundID, code)
}

// Balance возвращает баланс счёта; у счёта без проводок он нулевой.
func (s *Service) Balance(ctx context.Context, fundID uuid.UUID, account string) (domain.Zatoshi, error) {
	return s.repo.Balance(ctx, fundID, account)
}

func (s *Service) Deposit(ctx context.Context, fundID uuid.UUID, key string, amount domain.Zatoshi) error {
	postings, err := domain.Deposit(amount)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindDeposit, postings, need{})
}

// Reserve переводит сумму со счёта source (свободные деньги или копилка) в резерв исходящих.
func (s *Service) Reserve(ctx context.Context, fundID uuid.UUID, key, source string, reserved domain.Zatoshi) error {
	postings, err := domain.Reserve(source, reserved)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindReserve, postings, need{source, reserved})
}

// Release возвращает резерв на счёт source.
func (s *Service) Release(ctx context.Context, fundID uuid.UUID, key, source string, reserved domain.Zatoshi) error {
	postings, err := domain.Release(source, reserved)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindRelease, postings, need{})
}

// Settle списывает платёж и комиссию из резерва; неиспользованный остаток возвращается на source.
func (s *Service) Settle(ctx context.Context, fundID uuid.UUID, key, source string, reserved, amount, fee domain.Zatoshi) error {
	postings, err := domain.Settle(source, reserved, amount, fee)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindSettle, postings, need{})
}

// SettleToAsset как Settle, но платёж записывается на счёт требования asset, а не наружу.
func (s *Service) SettleToAsset(ctx context.Context, fundID uuid.UUID, key, source, asset string, reserved, amount, fee domain.Zatoshi) error {
	postings, err := domain.SettleToAsset(source, asset, reserved, amount, fee)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindDisburse, postings, need{})
}

// Transfer переносит деньги между свободным остатком и копилкой или счётом гарантии. Нехватка на from
// даёт domain.ErrInsufficientFunds.
func (s *Service) Transfer(ctx context.Context, fundID uuid.UUID, key, from, to string, amount domain.Zatoshi) error {
	postings, err := domain.Transfer(from, to, amount)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindTransfer, postings, need{from, amount})
}

// ApplyRepayment гасит требование asset на amount. Требование не уходит в минус: превышение
// остатка даёт domain.ErrInsufficientFunds.
func (s *Service) ApplyRepayment(ctx context.Context, fundID uuid.UUID, key, asset string, amount domain.Zatoshi) error {
	postings, err := domain.Repayment(asset, amount)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindRepayment, postings, need{asset, amount})
}

// WriteOff списывает остаток долга asset на amount. Как и возврат, не уводит требование в минус.
func (s *Service) WriteOff(ctx context.Context, fundID uuid.UUID, key, asset string, amount domain.Zatoshi) error {
	postings, err := domain.WriteOff(asset, amount)
	if err != nil {
		return err
	}
	return s.apply(ctx, fundID, key, KindWriteOff, postings, need{asset, amount})
}

func (s *Service) Balances(ctx context.Context, fundID uuid.UUID) ([]AccountBalance, error) {
	return s.repo.Balances(ctx, fundID)
}

// need это минимальный баланс счёта, который должен быть до проводки. Нулевое значение
// проверки не требует.
type need struct {
	account string
	amount  domain.Zatoshi
}

// apply проводит операцию. Нехватку денег на счёте из need ловим заранее, не доводя до отказа БД.
func (s *Service) apply(ctx context.Context, fundID uuid.UUID, key, kind string, postings []domain.Posting, required need) error {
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
		if required.amount > 0 {
			balance, err := s.repo.Balance(ctx, fundID, required.account)
			if err != nil {
				return err
			}
			if balance < required.amount {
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
