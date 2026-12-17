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
	// ErrFeeLimitExceeded: комиссия транзакции больше max_fee заявки.
	ErrFeeLimitExceeded = errors.New("fee limit exceeded")
)

// PaymentProvider это единственная точка связи бизнес-логики с блокчейном.
// Все методы, меняющие состояние, идемпотентны по RequestID: повтор с теми же данными
// возвращает прежний результат и ничего не отправляет второй раз.
type PaymentProvider interface {
	RegisterFundWallet(ctx context.Context, req RegisterFundWalletRequest) (FundWallet, error)
	MemberAddress(ctx context.Context, fundID, memberID string) (string, error)
	Balance(ctx context.Context, fundID string) (Balance, error)
	// WatchTransactions отдаёт события по всем фондам, начиная после afterCursor (пусто: с начала
	// того, что провайдер ещё хранит). Канал закрывается при отмене ctx или обрыве потока.
	WatchTransactions(ctx context.Context, afterCursor string) (<-chan TransactionEvent, error)
	ValidateAddress(ctx context.Context, address string) error

	BuildSigningPackage(ctx context.Context, req BuildSigningPackageRequest) (SigningPackage, error)
	// CancelSigningPackage освобождает ноты пакета. Идемпотентна. Новый пакет для той же траты
	// можно собирать только после успешной отмены. ErrConflict, если пакет уже отправлен.
	CancelSigningPackage(ctx context.Context, fundID, packageID string) error
	AggregateAndBroadcast(ctx context.Context, req AggregateRequest) (AggregateResult, error)
	TransactionStatus(ctx context.Context, txid string) (TransactionStatus, error)
}

// FundSigner связывает участника фонда с его FROST-идентификатором.
type FundSigner struct {
	MemberID        string
	FrostIdentifier uint32
}

type RegisterFundWalletRequest struct {
	RequestID string
	FundID    string
	// GroupPublicPackage содержит ключ просмотра: не логировать.
	GroupPublicPackage []byte
	Threshold          uint32
	Signers            []FundSigner
	// BirthdayHeight пуст при первой регистрации, при повторе передаётся сохранённый.
	BirthdayHeight *uint32
}

type FundWallet struct {
	Address        string
	UFVK           string
	BirthdayHeight uint32
}

type Balance struct {
	Confirmed       Zatoshi
	PendingIncoming Zatoshi
	// PendingChange это сдача исходящей транзакции, которая ещё не подтверждена.
	PendingChange Zatoshi
	SyncedHeight  uint32
}

type EventKind string

const (
	EventDepositDetected  EventKind = "deposit_detected"
	EventDepositConfirmed EventKind = "deposit_confirmed"
	EventTxConfirmed      EventKind = "tx_confirmed"
	EventTxFailed         EventKind = "tx_failed"
)

type FailureReason string

const (
	FailureRejected FailureReason = "rejected_by_network"
	FailureExpired  FailureReason = "expired"
)

type TransactionEvent struct {
	// Cursor упорядочивает события; по нему поток продолжается после перезапуска.
	Cursor string
	Kind   EventKind
	FundID string
	TxID   string
	// OutputIndex различает несколько пополнений фонда в одной транзакции.
	OutputIndex uint32
	Address     string // адрес, на который пришло пополнение; пусто для исходящих
	// Amount исходящей транзакции не включает комиссию, она в Fee.
	Amount        Zatoshi
	Fee           Zatoshi
	Confirmations int
	FailureReason FailureReason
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
	// MaxFee это предел комиссии, под который резервируются деньги.
	MaxFee Zatoshi
}

type SigningPackage struct {
	PackageID string
	Data      []byte
	// VerificationPayload это транзакция в формате PCZT для проверки в браузере.
	VerificationPayload []byte
	Fee                 Zatoshi
	ExpiryHeight        uint32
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
	FailureReason FailureReason
}
