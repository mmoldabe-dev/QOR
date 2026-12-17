// Package app содержит сценарии кошелька фонда: регистрацию в провайдере, адреса пополнения,
// баланс и историю операций, наблюдение за блокчейном и сверку с ledger.
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	DirectionIncoming = "incoming"
	DirectionOutgoing = "outgoing"

	StatusPending   = "pending"
	StatusConfirmed = "confirmed"
	StatusFailed    = "failed"

	// Префиксы счетов ledger, которые входят в баланс фонда. Остальные счета (external, fees,
	// receivable:...) деньгами кошелька не являются.
	accAvailable       = "fund:available"
	accHold            = "hold:outgoing"
	accPotPrefix       = "pot:"
	accGuaranteePrefix = "hold:guarantee:"

	// Статусы фонда, в которых новые адреса пополнения не выдаются.
	fundClosing = "closing"
	fundClosed  = "closed"
)

// Wallet это кошелёк фонда в провайдере. UFVK это ключ просмотра: наружу не отдаётся и не логируется.
type Wallet struct {
	FundID         uuid.UUID
	Address        string
	UFVK           string
	BirthdayHeight uint32
	PackageHash    []byte
}

// Transaction это одна запись истории: все выходы фонда одного txid.
type Transaction struct {
	TxID          string
	Direction     string
	AmountZat     int64
	FeeZat        int64
	Confirmations int32
	Status        string
	DetectedAt    time.Time
	// MyDepositZat это часть пополнения на адрес запрашивающего участника.
	MyDepositZat int64
}

type Cursor struct {
	At   time.Time
	TxID string
}

type TxPage struct {
	Items      []Transaction
	NextCursor *Cursor
}

// ChainRow это то, что нужно знать о строке chain_transactions при обработке повтора события.
type ChainRow struct {
	ID            int64
	Status        string
	Confirmations int32
}

type IncomingRow struct {
	FundID        uuid.UUID
	TxID          string
	OutputIndex   int32
	AmountZat     int64
	Address       string
	MemberID      *uuid.UUID
	Status        string
	Confirmations int32
}

type OutgoingRow struct {
	FundID        uuid.UUID
	TxID          string
	OutputIndex   int32
	AmountZat     int64
	FeeZat        int64
	Status        string
	Confirmations int32
}

// ParkedEvent это событие провайдера, которое нельзя применить: см. Watcher.
type ParkedEvent struct {
	Cursor    string
	FundID    string
	TxID      string
	Kind      string
	ErrorCode string
	// Payload это JSON без секретов: тип, суммы, подтверждения.
	Payload []byte
}

type Repository interface {
	// Wallet возвращает nil, если кошелёк фонда ещё не зарегистрирован.
	Wallet(ctx context.Context, fundID uuid.UUID) (*Wallet, error)
	// InsertWallet возвращает false, если кошелёк фонда уже есть.
	InsertWallet(ctx context.Context, w Wallet) (bool, error)
	WalletFunds(ctx context.Context) ([]uuid.UUID, error)

	// MemberAddress возвращает пустую строку, если адрес ещё не выдан.
	MemberAddress(ctx context.Context, fundID, memberID uuid.UUID) (string, error)
	// InsertMemberAddress ничего не делает, если адрес участника уже сохранён.
	InsertMemberAddress(ctx context.Context, fundID, memberID uuid.UUID, address string) error
	// MemberByAddress возвращает nil, если адрес не привязан к участнику.
	MemberByAddress(ctx context.Context, fundID uuid.UUID, address string) (*uuid.UUID, error)

	PendingIncoming(ctx context.Context, fundID uuid.UUID) (int64, error)
	ListTransactions(ctx context.Context, fundID, viewer uuid.UUID, after *Cursor, limit int32) ([]Transaction, error)
	// MemberDepositsBetween суммирует подтверждённые входящие по участникам за [from, to) по времени подтверждения.
	MemberDepositsBetween(ctx context.Context, fundID uuid.UUID, from, to time.Time) (map[uuid.UUID]int64, error)
	// MemberDeposits суммирует подтверждённые входящие по участникам за всё время.
	MemberDeposits(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]int64, error)

	// IncomingRow возвращает nil, если входящего выхода (txid, индекс) нет.
	IncomingRow(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (*IncomingRow, error)
	// ChainRow возвращает nil, если такого выхода транзакции ещё не было.
	ChainRow(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (*ChainRow, error)
	InsertIncoming(ctx context.Context, row IncomingRow) error
	ConfirmIncoming(ctx context.Context, id, amountZat int64, confirmations int32) error
	SetConfirmations(ctx context.Context, id int64, confirmations int32) error
	UpsertOutgoing(ctx context.Context, row OutgoingRow) error

	// Cursor возвращает пустую строку, если поток ещё не читали.
	Cursor(ctx context.Context, name string) (string, error)
	SaveCursor(ctx context.Context, name, cursor string) error
	// InsertParkedEvent ничего не делает, если событие с таким cursor уже отложено.
	InsertParkedEvent(ctx context.Context, e ParkedEvent) error
}

type Member struct{ ID uuid.UUID }

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

// FundLocker берёт блокировку строки фонда до конца транзакции. Возвращает apperr.ErrNotFound,
// если фонда нет.
type FundLocker interface {
	LockFund(ctx context.Context, fundID uuid.UUID) error
	// Status возвращает статус фонда.
	Status(ctx context.Context, fundID uuid.UUID) (string, error)
}

type AccountBalance struct {
	Code string
	Zat  int64
}

type Ledger interface {
	// Deposit идемпотентен по ключу.
	Deposit(ctx context.Context, fundID uuid.UUID, key string, amountZat int64) error
	Balances(ctx context.Context, fundID uuid.UUID) ([]AccountBalance, error)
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

// Deps это общие зависимости сервиса и наблюдателя.
type Deps struct {
	Repo     Repository
	Members  Members
	Funds    FundLocker
	Ledger   Ledger
	Provider domain.PaymentProvider
	Audit    Auditor
	Events   Events
	Tx       Tx
}

type Service struct {
	Deps
	// Logger пишет предупреждения сверки. По умолчанию slog.Default().
	Logger *slog.Logger
	// OnReconciled вызывается после сверки каждого фонда: diffZat равен нулю, если расхождения нет.
	OnReconciled func(fundID uuid.UUID, diffZat int64)
}

func NewService(deps Deps) *Service {
	return &Service{Deps: deps, Logger: slog.Default()}
}

type Signer struct {
	MemberID        uuid.UUID
	FrostIdentifier uint32
}

type RegisterWalletInput struct {
	FundID uuid.UUID
	// GroupPublicPackage содержит ключ просмотра: не логировать.
	GroupPublicPackage []byte
	Threshold          int32
	Signers            []Signer
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func unavailable(op string, err error) error {
	return fmt.Errorf("%s: %w: %w", op, domain.ErrUnavailable, err)
}

// RegisterFundWallet регистрирует кошелёк фонда в провайдере и запоминает его. Повтор с тем же
// пакетом ничего не меняет, с другим пакетом это domain.ErrResultConflict.
func (s *Service) RegisterFundWallet(ctx context.Context, in RegisterWalletInput) error {
	if len(in.GroupPublicPackage) == 0 || in.Threshold < 1 || len(in.Signers) == 0 {
		return apperr.Invalid("group public package, threshold and signers are required")
	}
	hash := sha256.Sum256(in.GroupPublicPackage)
	existing, err := s.Repo.Wallet(ctx, in.FundID)
	if err != nil {
		return err
	}
	if existing != nil {
		return sameGroup(existing, hash[:])
	}

	signers := make([]domain.FundSigner, 0, len(in.Signers))
	for _, signer := range in.Signers {
		signers = append(signers, domain.FundSigner{MemberID: signer.MemberID.String(), FrostIdentifier: signer.FrostIdentifier})
	}
	// Провайдер вызывается вне транзакции: он идемпотентен по request_id, а сетевой вызов
	// не должен держать соединение с БД. Если запись ниже не удалась, повтор вернёт тот же кошелёк.
	registered, err := s.Provider.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{
		RequestID: in.FundID.String(), FundID: in.FundID.String(), GroupPublicPackage: in.GroupPublicPackage,
		Threshold: uint32(in.Threshold), Signers: signers,
	})
	switch {
	case errors.Is(err, domain.ErrConflict):
		return domain.ErrResultConflict
	case errors.Is(err, domain.ErrInvalidInput):
		return apperr.Invalid("the payment provider rejected the group public package")
	case err != nil:
		return unavailable("register fund wallet", err)
	}

	wallet := Wallet{FundID: in.FundID, Address: registered.Address, UFVK: registered.UFVK, BirthdayHeight: registered.BirthdayHeight, PackageHash: hash[:]}
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		inserted, err := s.Repo.InsertWallet(ctx, wallet)
		if err != nil {
			return err
		}
		if !inserted {
			// Параллельная регистрация успела раньше.
			stored, err := s.Repo.Wallet(ctx, in.FundID)
			if err != nil {
				return err
			}
			if stored == nil {
				return fmt.Errorf("wallet of fund %s disappeared after conflict", in.FundID)
			}
			return sameGroup(stored, hash[:])
		}
		return s.Audit.Record(ctx, auditChain(in.FundID), &in.FundID, nil, "wallet.registered",
			map[string]any{"address": wallet.Address, "birthday_height": wallet.BirthdayHeight, "threshold": in.Threshold})
	})
}

func sameGroup(stored *Wallet, hash []byte) error {
	if !bytes.Equal(stored.PackageHash, hash) {
		return domain.ErrResultConflict
	}
	return nil
}

// requireWallet проверяет, что запрашивающий состоит в фонде и кошелёк фонда зарегистрирован.
func (s *Service) requireWallet(ctx context.Context, actor, fundID uuid.UUID) (Member, error) {
	member, err := s.Members.Require(ctx, fundID, actor)
	if err != nil {
		return Member{}, err
	}
	wallet, err := s.Repo.Wallet(ctx, fundID)
	if err != nil {
		return Member{}, err
	}
	if wallet == nil {
		return Member{}, domain.ErrWalletNotReady
	}
	return member, nil
}

// DepositAddress возвращает адрес пополнения участника. Адрес выводится провайдером один раз и
// дальше берётся из БД: параллельные запросы сходятся на одном сохранённом адресе.
func (s *Service) DepositAddress(ctx context.Context, actor, fundID uuid.UUID) (string, error) {
	member, err := s.requireWallet(ctx, actor, fundID)
	if err != nil {
		return "", err
	}
	// Пополнения на уже выданные адреса зачисляются и после закрытия, но новые адреса закрывающийся фонд не выдаёт.
	if status, err := s.Funds.Status(ctx, fundID); err != nil {
		return "", err
	} else if status == fundClosing || status == fundClosed {
		return "", domain.ErrFundClosing
	}
	address, err := s.Repo.MemberAddress(ctx, fundID, member.ID)
	if err != nil || address != "" {
		return address, err
	}
	derived, err := s.Provider.MemberAddress(ctx, fundID.String(), member.ID.String())
	if err != nil {
		return "", unavailable("derive member address", err)
	}
	if err := s.Repo.InsertMemberAddress(ctx, fundID, member.ID, derived); err != nil {
		return "", err
	}
	if address, err = s.Repo.MemberAddress(ctx, fundID, member.ID); err != nil {
		return "", err
	}
	if address == "" {
		return "", fmt.Errorf("member address of fund %s was not stored", fundID)
	}
	return address, nil
}

type Balance struct {
	AvailableZat       int64
	PotsZat            int64
	OutgoingHoldZat    int64
	GuaranteeHoldZat   int64
	PendingIncomingZat int64
}

// PendingIncoming возвращает сумму обнаруженных, но не подтверждённых пополнений фонда. Права проверяет вызывающий.
func (s *Service) PendingIncoming(ctx context.Context, fundID uuid.UUID) (int64, error) {
	pending, err := s.Repo.PendingIncoming(ctx, fundID)
	return max(pending, 0), err
}

// Balance возвращает разложение денег фонда по ledger и ожидаемые пополнения.
func (s *Service) Balance(ctx context.Context, actor, fundID uuid.UUID) (Balance, error) {
	if _, err := s.requireWallet(ctx, actor, fundID); err != nil {
		return Balance{}, err
	}
	// Сначала ledger, потом ожидаемые пополнения: пополнение, подтвердившееся между чтениями,
	// на мгновение пропадёт из суммы, но не будет посчитано дважды.
	accounts, err := s.Ledger.Balances(ctx, fundID)
	if err != nil {
		return Balance{}, err
	}
	pending, err := s.Repo.PendingIncoming(ctx, fundID)
	if err != nil {
		return Balance{}, err
	}
	balance := Balance{PendingIncomingZat: max(pending, 0)}
	for _, account := range accounts {
		amount := max(account.Zat, 0)
		switch {
		case account.Code == accAvailable:
			balance.AvailableZat += amount
		case account.Code == accHold:
			balance.OutgoingHoldZat += amount
		case strings.HasPrefix(account.Code, accPotPrefix):
			balance.PotsZat += amount
		case strings.HasPrefix(account.Code, accGuaranteePrefix):
			balance.GuaranteeHoldZat += amount
		}
	}
	return balance, nil
}

// Transactions возвращает историю операций кошелька от новых к старым.
func (s *Service) Transactions(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (TxPage, error) {
	member, err := s.requireWallet(ctx, actor, fundID)
	if err != nil {
		return TxPage{}, err
	}
	rows, err := s.Repo.ListTransactions(ctx, fundID, member.ID, after, limit+1)
	if err != nil {
		return TxPage{}, err
	}
	page := TxPage{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.DetectedAt, TxID: last.TxID}
	}
	return page, nil
}
