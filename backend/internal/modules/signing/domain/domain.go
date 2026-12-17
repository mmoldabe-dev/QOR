// Package domain содержит сессию подписи: сбор commitments и долей подписи под одобренную
// заявку. Суммы это целые zatoshi.
package domain

import (
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Status string

const (
	CollectingCommitments Status = "collecting_commitments"
	PreparingPackage      Status = "preparing_package"
	CollectingShares      Status = "collecting_shares"
	Broadcasting          Status = "broadcasting"
	Broadcast             Status = "broadcast"
	Expired               Status = "expired"
	Failed                Status = "failed"
)

// BeforeBroadcast: попытки отправки в сеть ещё не было. Такую сессию можно отменить по сроку:
// деньги из кошелька не уходили.
func (s Status) BeforeBroadcast() bool {
	return s == CollectingCommitments || s == PreparingPackage || s == CollectingShares
}

// Outcome это исход транзакции после отправки.
type Outcome string

const (
	OutcomeConfirmed Outcome = "confirmed"
	OutcomeFailed    Outcome = "failed"
)

// Причины закрытия сессии. Хранятся в сессии и аудите.
const (
	ReasonDeadline       = "deadline"
	ReasonFeeLimit       = "fee_limit_exceeded"
	ReasonInsufficient   = "insufficient_funds"
	ReasonInvalidAddress = "invalid_address"
	ReasonInvalidInput   = "invalid_input"
	ReasonInvalidShare   = "invalid_signature_share"
)

// Причины из схемы события tx.failed.
const (
	EventRejectedByNetwork = "rejected_by_network"
	EventExpired           = "expired"
	EventSigningFailed     = "signing_failed"
)

// EventReason переводит причину закрытия сессии в машинный код события tx.failed.
func EventReason(reason string) string {
	if reason == ReasonDeadline {
		return EventExpired
	}
	return EventSigningFailed
}

// MaxPayloadBytes ограничивает commitment и долю подписи контрактом: base64 до 1 MiB знаков,
// то есть до 786 432 исходных байт.
const MaxPayloadBytes = (1 << 20) / 4 * 3

var (
	ErrSessionClosed       = apperr.New(apperr.Conflict, "signing_session_closed", "the signing session is closed or expired")
	ErrRoundNotReady       = apperr.New(apperr.Conflict, "signing_round_not_ready", "this round of the signing session is not ready yet")
	ErrCommitmentSubmitted = apperr.New(apperr.Conflict, "commitment_already_submitted", "a different commitment was already accepted for this signer")
	ErrShareSubmitted      = apperr.New(apperr.Conflict, "share_already_submitted", "a different signature share was already accepted for this signer")
	ErrInvalidCommitment   = apperr.New(apperr.Unprocessable, "invalid_commitment", "commitment is empty, too large or was used before")
	ErrInvalidShare        = apperr.New(apperr.Unprocessable, "invalid_signature_share", "signature share is empty or too large")
	ErrNotSigner           = apperr.New(apperr.Forbidden, "forbidden", "only the chosen signers can use this signing session")
	// ErrOutcomeMismatch: цепочка сообщила сумму или комиссию, не совпадающие с одобренной заявкой.
	// Повтор события не поможет, поэтому это окончательная ошибка (Conflict), а не сбой для повтора.
	ErrOutcomeMismatch = apperr.New(apperr.Conflict, "tx_outcome_mismatch", "the transaction amount or fee does not match the approved proposal")
)

// ValidateCommitment проверяет размер commitment. Содержимое непрозрачно: его проверяет провайдер.
func ValidateCommitment(data []byte) error {
	if len(data) == 0 || len(data) > MaxPayloadBytes {
		return ErrInvalidCommitment
	}
	return nil
}

// ValidateShare проверяет размер доли подписи.
func ValidateShare(data []byte) error {
	if len(data) == 0 || len(data) > MaxPayloadBytes {
		return ErrInvalidShare
	}
	return nil
}

type Signer struct {
	MemberID   uuid.UUID
	Commitment []byte // пусто, пока не принят
	Share      []byte // пусто, пока не принята
}

// Package это собранная провайдером транзакция, которую подписывают участники.
type Package struct {
	ID                  string
	Data                []byte
	VerificationPayload []byte
	FeeZat              int64
	ExpiryHeight        uint32
}

// Output это один выход платежа с несколькими получателями (выплата при закрытии фонда).
type Output struct {
	MemberID  uuid.UUID
	Address   string
	AmountZat int64
}

type Session struct {
	ID              uuid.UUID
	FundID          uuid.UUID
	ProposalID      uuid.UUID
	ProposalVersion int32
	// Attempt: 1 для первой сессии, дальше растёт с каждой заменой.
	Attempt int32
	Status  Status
	// Recipient пуст у платежа с несколькими выходами: тогда адреса и суммы лежат в Outputs, а AmountZat равна их сумме.
	Recipient   string
	AmountZat   int64
	MaxFeeZat   int64
	Outputs     []Output
	Deadline    time.Time
	Package     *Package
	Txid        string
	BroadcastAt *time.Time
	Outcome     Outcome
	// RetireFrom заполнено у просроченной сессии, пока пакет у провайдера не отменён: статус до просрочки.
	RetireFrom Status
	Signers    []Signer
}

// PaymentOutputs возвращает выходы платежа: у обычного платежа это один выход на получателя.
func (s Session) PaymentOutputs() []Output {
	if s.Multi() {
		return s.Outputs
	}
	return []Output{{Address: s.Recipient, AmountZat: s.AmountZat}}
}

// Multi сообщает, что сессия подписывает платёж с несколькими выходами.
func (s Session) Multi() bool { return len(s.Outputs) > 0 }

// Reserved это сумма, которую заявка удерживает в ledger: платёж и предел комиссии.
func (s Session) Reserved() int64 { return s.AmountZat + s.MaxFeeZat }

// Signer возвращает подписанта сессии по участнику фонда.
func (s Session) Signer(memberID uuid.UUID) (Signer, bool) {
	i := slices.IndexFunc(s.Signers, func(g Signer) bool { return g.MemberID == memberID })
	if i < 0 {
		return Signer{}, false
	}
	return s.Signers[i], true
}

func (s Session) SignerIDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(s.Signers))
	for _, g := range s.Signers {
		ids = append(ids, g.MemberID)
	}
	return ids
}

// EffectiveStatus показывает просроченную сессию как expired, не дожидаясь фонового задания:
// после срока подписи уже не принимаются, а пакет ещё может быть не отменён.
func (s Session) EffectiveStatus(now time.Time) Status {
	if s.Status.BeforeBroadcast() && !now.Before(s.Deadline) {
		return Expired
	}
	return s.Status
}
