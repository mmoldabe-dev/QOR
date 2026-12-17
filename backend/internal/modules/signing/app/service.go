// Package app содержит сценарии подписи: сессия создаётся при одобрении заявки, участники
// присылают commitments и доли подписи, а фоновая обработка собирает пакет, отправляет
// транзакцию в сеть и применяет исход к ledger и заявке.
//
// Любое изменение состояния идёт под блокировкой строки фонда. Вызовы провайдера
// (сборка пакета, отправка, отмена) выполняются вне транзакций и блокировок: они идемпотентны
// по RequestID, поэтому повтор после сбоя или гонки двух обработчиков безопасен, а итог
// фиксируется отдельной короткой транзакцией с проверкой статуса.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
)

const (
	// DefaultSessionTTL это срок сбора подписей: от одобрения или от начала замены.
	DefaultSessionTTL = 15 * time.Minute
	// DefaultMaxAttempts это число сессий на заявку: первая и две замены после просрочки.
	// Исчерпав попытки, заявка становится failed, а резерв возвращается.
	DefaultMaxAttempts = 3
	// DefaultReconcileAfter: если исход отправленной транзакции не пришёл из потока событий
	// за это время, статус запрашивается у провайдера. Событие, пришедшее раньше, чем записан
	// txid, пропускается как неизвестное, и только эта сверка его подхватывает.
	DefaultReconcileAfter = 2 * time.Minute
	// DefaultCallTimeout ограничивает один вызов провайдера целиком. Адаптер сам ограничивает
	// каждую попытку (60 с) и повторяет вызов до трёх раз, поэтому внешний предел с запасом
	// больше: он нужен только для того, чтобы зависший провайдер не держал воркер вечно.
	DefaultCallTimeout = 5 * time.Minute
	// DefaultFailureThreshold: после стольких сбоев подряд сессия помечается для ручного разбора.
	DefaultFailureThreshold = 5
	// Пауза после сбоя растёт вдвое от базовой до предельной и не даёт больной сессии занимать очередь.
	DefaultBaseBackoff = 2 * time.Second
	DefaultMaxBackoff  = 15 * time.Minute

	batchSize = 100
)

// Options настраивает сроки сессий. Нулевые поля заменяются значениями по умолчанию.
type Options struct {
	SessionTTL       time.Duration
	MaxAttempts      int32
	ReconcileAfter   time.Duration
	CallTimeout      time.Duration
	FailureThreshold int32
	BaseBackoff      time.Duration
	MaxBackoff       time.Duration
}

func (o Options) withDefaults() Options {
	if o.SessionTTL <= 0 {
		o.SessionTTL = DefaultSessionTTL
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultMaxAttempts
	}
	if o.ReconcileAfter <= 0 {
		o.ReconcileAfter = DefaultReconcileAfter
	}
	if o.CallTimeout <= 0 {
		o.CallTimeout = DefaultCallTimeout
	}
	if o.FailureThreshold <= 0 {
		o.FailureThreshold = DefaultFailureThreshold
	}
	if o.BaseBackoff <= 0 {
		o.BaseBackoff = DefaultBaseBackoff
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = DefaultMaxBackoff
	}
	return o
}

// Ошибки провайдера. Стык в services переводит в них ошибки порта PaymentProvider. Всё
// остальное (таймаут, недоступность) считается временным: вызов повторяют с тем же RequestID.
var (
	ErrFeeLimitExceeded  = errors.New("fee limit exceeded")
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrInvalidAddress    = errors.New("invalid address")
	ErrInvalidInput      = errors.New("invalid input")
	ErrInvalidShare      = errors.New("invalid signature shares")
	ErrNotFound          = errors.New("not found")
	ErrConflict          = errors.New("request conflicts with an earlier one")
)

// Participant это commitment или доля подписи одного участника; содержимое непрозрачно.
type Participant struct {
	MemberID string
	Data     []byte
}

type BuildRequest struct {
	RequestID string
	FundID    string
	// Outputs это все выходы транзакции: у обычного платежа один.
	Outputs     []domain.Output
	MaxFeeZat   int64
	Commitments []Participant
}

type AggregateRequest struct {
	RequestID string
	FundID    string
	PackageID string
	Shares    []Participant
}

type TxState string

const (
	TxBroadcast TxState = "broadcast"
	TxConfirmed TxState = "confirmed"
	TxFailed    TxState = "failed"
)

type TxStatus struct {
	State TxState
	// FailureReason это код провайдера: rejected_by_network или expired.
	FailureReason string
}

// Provider это то, что нужно от платёжного провайдера.
type Provider interface {
	BuildSigningPackage(ctx context.Context, req BuildRequest) (domain.Package, error)
	// CancelSigningPackage освобождает ноты пакета. ErrNotFound: пакета уже нет.
	// ErrConflict: пакет уже отправлен в сеть.
	CancelSigningPackage(ctx context.Context, fundID, packageID string) error
	AggregateAndBroadcast(ctx context.Context, req AggregateRequest) (txid string, err error)
	TransactionStatus(ctx context.Context, txid string) (TxStatus, error)
}

type Ref struct {
	ID     uuid.UUID
	FundID uuid.UUID
}

type NewSession struct {
	FundID          uuid.UUID
	ProposalID      uuid.UUID
	ProposalVersion int32
	Attempt         int32
	Status          domain.Status
	Recipient       string
	AmountZat       int64
	MaxFeeZat       int64
	// Outputs задан у платежа с несколькими выходами вместо Recipient.
	Outputs []domain.Output
	// TTL это срок сессии; дедлайн считает БД по своим часам.
	TTL     time.Duration
	Signers []domain.Signer
}

// Latest это последняя сессия заявки.
type Latest struct {
	ProposalID uuid.UUID
	SessionID  uuid.UUID
	Status     domain.Status
	Deadline   time.Time
	Txid       string
	IsSigner   bool
}

type Repository interface {
	Insert(ctx context.Context, s NewSession, now time.Time) (uuid.UUID, error)
	// DBNow возвращает время БД: решения о сроке принимаются по нему под блокировкой фонда,
	// чтобы часы экземпляров приложения не расходились с часами БД.
	DBNow(ctx context.Context) (time.Time, error)
	// FundID возвращает apperr.ErrNotFound, если сессии нет.
	FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	// Get возвращает сессию с подписантами, отсортированными по участнику.
	Get(ctx context.Context, id uuid.UUID) (domain.Session, error)
	// FindByTxid возвращает apperr.ErrNotFound, если транзакции с таким txid нет.
	FindByTxid(ctx context.Context, fundID uuid.UUID, txid string) (uuid.UUID, error)
	// SetCommitment и SetShare возвращают false, если значение уже принято.
	SetCommitment(ctx context.Context, sessionID, memberID uuid.UUID, data []byte, now time.Time) (bool, error)
	SetShare(ctx context.Context, sessionID, memberID uuid.UUID, data []byte, now time.Time) (bool, error)
	CommitmentUsedElsewhere(ctx context.Context, sessionID, memberID uuid.UUID, data []byte) (bool, error)
	// Missing возвращает число подписантов без commitment и без доли подписи.
	Missing(ctx context.Context, sessionID uuid.UUID) (commitments, shares int32, err error)
	// Move возвращает false, если сессия уже не в одном из статусов from.
	Move(ctx context.Context, id uuid.UUID, from []domain.Status, to domain.Status, reason string, now time.Time) (bool, error)
	// Expire закрывает просроченную по часам БД сессию до попытки отправки и запоминает, в каком
	// статусе она была: отмена пакета и замена ещё впереди. false: срок не вышел или статус другой.
	Expire(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
	// FinishRetire снимает отметку незавершённой отмены; false, если её уже нет.
	FinishRetire(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
	StorePackage(ctx context.Context, id uuid.UUID, pkg domain.Package, now time.Time) (bool, error)
	StoreBroadcast(ctx context.Context, id uuid.UUID, txid string, now time.Time) (bool, error)
	SetOutcome(ctx context.Context, id uuid.UUID, outcome domain.Outcome, now time.Time) (bool, error)
	TouchChecked(ctx context.Context, id uuid.UUID) error
	ListPreparing(ctx context.Context, limit int32) ([]Ref, error)
	ListBroadcasting(ctx context.Context, limit int32) ([]Ref, error)
	ListExpired(ctx context.Context, limit int32) ([]Ref, error)
	ListUnsettled(ctx context.Context, after time.Duration, limit int32) ([]Ref, error)
	// RecordFailure увеличивает счётчик сбоев и отодвигает следующую попытку. escalated=true,
	// если этим вызовом сессия впервые помечена для ручного разбора.
	RecordFailure(ctx context.Context, id uuid.UUID, f Failure) (count int32, escalated bool, err error)
	CountStuck(ctx context.Context) (int, error)
	LatestSessions(ctx context.Context, memberID uuid.UUID, proposalIDs []uuid.UUID) ([]Latest, error)
}

type Member struct {
	ID uuid.UUID
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

type Funds interface {
	// LockFund берёт блокировку строки фонда до конца транзакции.
	LockFund(ctx context.Context, fundID uuid.UUID) error
}

type Ledger interface {
	// Release возвращает резерв на счёт source, откуда он взят; идемпотентен по ключу.
	Release(ctx context.Context, fundID uuid.UUID, key, source string, reservedZat int64) error
	// Settle списывает платёж и комиссию из резерва, остаток комиссии возвращается на source; идемпотентен по ключу.
	Settle(ctx context.Context, fundID uuid.UUID, key, source string, reservedZat, amountZat, feeZat int64) error
}

type ProposalStatus string

const (
	ProposalApproved  ProposalStatus = "approved"
	ProposalSigning   ProposalStatus = "signing"
	ProposalBroadcast ProposalStatus = "broadcast"
	ProposalConfirmed ProposalStatus = "confirmed"
	ProposalFailed    ProposalStatus = "failed"
)

// ProposalKind это вид заявки; модулю подписи важно только отличить заём.
type ProposalKind string

const (
	ProposalKindLoan    ProposalKind = "loan"
	ProposalKindClosing ProposalKind = "closing"
)

// ProposalPayment говорит, откуда взят резерв под заявку и чем завершать платёж.
type ProposalPayment struct {
	Kind ProposalKind
	// SourceAccount это счёт ledger, с которого взят резерв: на него возвращаются резерв и
	// неиспользованная комиссия.
	SourceAccount string
	// BorrowerMemberID задан у заявок kind=loan.
	BorrowerMemberID uuid.UUID
	// DueAt это срок возврата займа из заявки kind=loan; nil, если не задан.
	DueAt *time.Time
}

// Proposals переводит заявку по ветке подписи. Вызывается под блокировкой фонда.
type Proposals interface {
	// Advance меняет статус заявки с одного из from на to и возвращает ошибку, если статус другой.
	Advance(ctx context.Context, proposalID uuid.UUID, from []ProposalStatus, to ProposalStatus) error
	// CommitmentVoted сообщает, использовал ли участник эти байты commitment в каком-либо голосе.
	CommitmentVoted(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error)
	// Payment возвращает вид заявки и источник резерва.
	Payment(ctx context.Context, proposalID uuid.UUID) (ProposalPayment, error)
}

// Disbursement это подтверждённая сетью заявка kind=loan: платёж становится займом.
type Disbursement struct {
	FundID           uuid.UUID
	ProposalID       uuid.UUID
	BorrowerMemberID uuid.UUID
	SourceAccount    string
	ReservedZat      int64
	AmountZat        int64
	FeeZat           int64
	// DueAt это срок возврата займа из заявки; nil, если не задан.
	DueAt *time.Time
}

// FundCloser получает подтверждённую выплату при закрытии и решает, закрывать ли фонд: пополнение, пришедшее во время
// выплаты, оставляет его в closing. Вызывается в транзакции подтверждения под блокировкой фонда.
type FundCloser interface {
	MarkClosed(ctx context.Context, fundID, payoutProposalID uuid.UUID) error
}

// Loans оформляет заём. Вызывается в транзакции подтверждения под блокировкой фонда.
type Loans interface {
	// Disburse создаёт заём и проводит платёж из резерва в требование по займу вместо внешнего счёта.
	// Идемпотентен по заявке: повтор ничего не проводит второй раз.
	Disburse(ctx context.Context, in Disbursement) error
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
	provider  Provider
	proposals Proposals
	loans     Loans
	closer    FundCloser
	audit     Auditor
	events    Events
	tx        Tx
	opts      Options
	now       func() time.Time
	// OnStuck получает число сессий, ждущих ручного разбора, после каждого прохода Process.
	// Для метрики signing_sessions_stuck.
	OnStuck func(count int)
}

func NewService(repo Repository, members Members, funds Funds, ledger Ledger, provider Provider, proposals Proposals, loans Loans,
	closer FundCloser, audit Auditor, events Events, tx Tx, opts Options) *Service {
	return &Service{
		repo: repo, members: members, funds: funds, ledger: ledger, provider: provider, proposals: proposals, loans: loans, closer: closer,
		audit: audit, events: events, tx: tx, opts: opts.withDefaults(), now: time.Now,
	}
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func releaseKey(proposalID uuid.UUID) string { return "proposal:" + proposalID.String() + ":release" }
func settleKey(proposalID uuid.UUID) string  { return "proposal:" + proposalID.String() + ":settle" }

// Идентификаторы запросов к провайдеру выводятся из сессии: повтор после сбоя шлёт тот же запрос.
func buildRequestID(sessionID uuid.UUID) string { return "signing:" + sessionID.String() + ":build" }
func aggregateRequestID(sessionID uuid.UUID) string {
	return "signing:" + sessionID.String() + ":aggregate"
}
