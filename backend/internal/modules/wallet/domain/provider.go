// Package domain описывает порт платёжного провайдера. Бизнес-логика знает только
// этот интерфейс, а Zcash (zcash-svc по gRPC) скрыт за адаптером.
package domain

import (
	"context"
	"errors"
)

// Zatoshi это сумма в минимальных единицах: 1 ZEC = 100 000 000 zatoshi.
type Zatoshi int64

var (
	ErrInvalidAddress    = errors.New("invalid address")
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrNotFound          = errors.New("not found")
	// ErrConflict возвращается, когда повторный запрос с тем же RequestID отличается по содержимому.
	ErrConflict     = errors.New("request conflicts with an earlier one")
	ErrInvalidShare = errors.New("invalid signature shares")
	ErrInvalidInput = errors.New("invalid input")
)

// PaymentProvider это единственная точка связи бизнес-логики с блокчейном.
// Все методы, меняющие состояние, идемпотентны по RequestID: повтор с теми же данными
// возвращает прежний результат и ничего не отправляет второй раз.
type PaymentProvider interface {
	RegisterFundWallet(ctx context.Context, req RegisterFundWalletRequest) (FundWallet, error)
	MemberAddress(ctx context.Context, fundID, memberID string) (string, error)
	Balance(ctx context.Context, fundID string) (Balance, error)
	// WatchTransactions отдаёт события по всем фондам. Канал закрывается при отмене ctx.
	WatchTransactions(ctx context.Context) (<-chan TransactionEvent, error)
	ValidateAddress(ctx context.Context, address string) error

	BuildSigningPackage(ctx context.Context, req BuildSigningPackageRequest) (SigningPackage, error)
	AggregateAndBroadcast(ctx context.Context, req AggregateRequest) (AggregateResult, error)
	TransactionStatus(ctx context.Context, txid string) (TransactionStatus, error)
}

type RegisterFundWalletRequest struct {
	RequestID      string
	FundID         string
	GroupPublicKey []byte
}

type FundWallet struct {
	Address string
}

type Balance struct {
	Confirmed Zatoshi
	Pending   Zatoshi
}

type EventKind string

const (
	EventDepositDetected  EventKind = "deposit_detected"
	EventDepositConfirmed EventKind = "deposit_confirmed"
	EventTxConfirmed      EventKind = "tx_confirmed"
	EventTxFailed         EventKind = "tx_failed"
)

type TransactionEvent struct {
	Kind          EventKind
	FundID        string
	TxID          string
	Address       string // адрес, на который пришло пополнение; пусто для исходящих
	Amount        Zatoshi
	Confirmations int
}

type Output struct {
	Address string
	Amount  Zatoshi
}

// SignerCommitment это commitment одного подписанта; содержимое непрозрачно для api.
type SignerCommitment struct {
	MemberID string
	Data     []byte
}

type SignatureShare struct {
	MemberID string
	Data     []byte
}

type BuildSigningPackageRequest struct {
	RequestID   string
	FundID      string
	Outputs     []Output
	Commitments []SignerCommitment
}

type SigningPackage struct {
	PackageID  string
	Data       []byte
	Randomizer []byte
	Fee        Zatoshi
}

type AggregateRequest struct {
	RequestID string
	FundID    string
	PackageID string
	Shares    []SignatureShare
}

type AggregateResult struct {
	TxID string
}

type TxState string

const (
	TxBroadcast TxState = "broadcast"
	TxConfirmed TxState = "confirmed"
	TxFailed    TxState = "failed"
)

type TransactionStatus struct {
	State         TxState
	Confirmations int
}
