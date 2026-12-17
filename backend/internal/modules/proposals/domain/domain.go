// Package domain содержит заявку на расход, жизненный цикл голосования и подсчёт голосов.
// Суммы это целые zatoshi.
package domain

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Status string

const (
	Voting            Status = "voting"
	Approved          Status = "approved"
	InsufficientFunds Status = "insufficient_funds"
	Rejected          Status = "rejected"
	Cancelled         Status = "cancelled"
	Expired           Status = "expired"
	// Дальше статусы ветки подписи. Их выставляет только модуль подписи через Advance.
	Signing   Status = "signing"
	Broadcast Status = "broadcast"
	Confirmed Status = "confirmed"
	Failed    Status = "failed"
)

// Open: заявку ещё можно менять, отменять и голосовать за неё до одобрения.
func (s Status) Open() bool { return s == Voting || s == InsufficientFunds }

// Signable: заявка одобрена, и у неё есть сессия подписи, живая или завершённая.
func (s Status) Signable() bool {
	return s == Approved || s == Signing || s == Broadcast || s == Confirmed || s == Failed
}

// Kind это вид заявки. От него зависят набор полей и то, что происходит при одобрении.
type Kind string

const (
	KindSpend         Kind = "spend"
	KindPotTransfer   Kind = "pot_transfer"
	KindLoan          Kind = "loan"
	KindReimbursement Kind = "reimbursement"
	KindLoanWriteOff  Kind = "loan_writeoff"
	// KindClosing это выплата долей при закрытии фонда: один перевод с выходами по участникам. Создаётся
	// только модулем закрытия.
	KindClosing Kind = "closing"
)

func (k Kind) Valid() bool {
	return k == KindSpend || k == KindPotTransfer || k == KindLoan || k == KindReimbursement || k == KindLoanWriteOff || k == KindClosing
}

// Signed: деньги уходят из фонда в сеть, поэтому нужны резерв и подпись. Перенос в копилку и списание
// долга остаются внутри фонда и проводятся сразу при одобрении.
func (k Kind) Signed() bool { return k != KindPotTransfer && k != KindLoanWriteOff }

// Output это один выход выплаты при закрытии: доля участника и адрес, на который она уходит.
type Output struct {
	MemberID  uuid.UUID
	Address   string
	AmountZat int64
}

// Direction это направление переноса pot_transfer.
type Direction string

const (
	ToPot   Direction = "to_pot"
	FromPot Direction = "from_pot"
)

func (d Direction) Valid() bool { return d == ToPot || d == FromPot }

// CanAdvance перечисляет переходы ветки подписи. Одобрение в approved допустимо и из approved:
// так объявляется замена сессии подписи, когда заявка при просрочке остаётся одобренной.
func CanAdvance(from, to Status) bool {
	switch to {
	case Signing:
		return from == Approved
	case Approved:
		return from == Approved || from == Signing
	case Broadcast:
		return from == Signing
	case Confirmed:
		return from == Broadcast
	case Failed:
		return from == Approved || from == Signing || from == Broadcast
	}
	return false
}

type Decision string

const (
	Approve Decision = "approve"
	Reject  Decision = "reject"
)

func (d Decision) Valid() bool { return d == Approve || d == Reject }

const MaxPurposeLength = 500

type VoteSummary struct {
	Approvals  int32
	Rejections int32
	Eligible   int32
	Threshold  int32
	MyDecision *Decision
}

// SigningInfo это данные подписи, которые заявке отдаёт модуль подписи.
type SigningInfo struct {
	// SessionID виден только выбранному подписанту.
	SessionID *uuid.UUID
	ExpiresAt *time.Time
	Txid      *string
}

// Approval это голос за с commitment из голосования.
type Approval struct {
	MemberID   uuid.UUID
	Commitment []byte
}

type Proposal struct {
	ID             uuid.UUID
	FundID         uuid.UUID
	AuthorMemberID uuid.UUID
	Kind           Kind
	Version        int32
	Status         Status
	AmountZat      int64
	MaxFeeZat      int64
	Recipient      string
	Purpose        string
	ExpiresAt      time.Time
	CreatedAt      time.Time
	Votes          VoteSummary
	Signing        SigningInfo
	// Поля вида: см. Terms.
	PotID            *uuid.UUID
	Direction        Direction
	SourcePotID      *uuid.UUID
	BorrowerMemberID *uuid.UUID
	PayeeMemberID    *uuid.UUID
	// LoanID это заём, оформленный после подтверждения заявки kind=loan, или списываемый заём у loan_writeoff.
	LoanID *uuid.UUID
	// DueAt это срок возврата займа; задан только у заявок kind=loan, у которых он указан.
	DueAt *time.Time
	// Outputs это выходы заявки kind=closing; AmountZat равна их сумме, Recipient пуст.
	Outputs []Output
}

// Terms возвращает условия заявки в том виде, в каком они задавались при создании.
func (p Proposal) Terms() Terms {
	return Terms{
		Kind: p.Kind, AmountZat: p.AmountZat, MaxFeeZat: p.MaxFeeZat, Recipient: p.Recipient, Purpose: p.Purpose,
		PotID: p.PotID, Direction: p.Direction, SourcePotID: p.SourcePotID,
		BorrowerMemberID: p.BorrowerMemberID, PayeeMemberID: p.PayeeMemberID,
		LoanID: p.writeOffLoanID(), DueAt: p.DueAt,
	}
}

// writeOffLoanID возвращает заём только у списания: у займа LoanID это результат, а не условие.
func (p Proposal) writeOffLoanID() *uuid.UUID {
	if p.Kind == KindLoanWriteOff {
		return p.LoanID
	}
	return nil
}

// Reserved это сумма, которую нужно зарезервировать: платёж вместе с максимальной комиссией.
func (p Proposal) Reserved() int64 { return p.AmountZat + p.MaxFeeZat }

var (
	ErrProposalChanged  = apperr.New(apperr.Conflict, "proposal_changed", "the proposal was changed, reload it")
	ErrProposalState    = apperr.New(apperr.Conflict, "proposal_state_conflict", "the proposal state does not allow this operation")
	ErrFundState        = apperr.New(apperr.Conflict, "fund_state_conflict", "the fund is not active")
	ErrVoteAlreadyCast  = apperr.New(apperr.Conflict, "vote_already_cast", "this member already voted on this version")
	ErrInvalidAmount    = apperr.New(apperr.Unprocessable, "invalid_amount", "amount must be a positive integer number of zatoshi")
	ErrInvalidFeeLimit  = apperr.New(apperr.Unprocessable, "invalid_fee_limit", "fee limit is negative or amount plus fee overflows")
	ErrInvalidRecipient = apperr.New(apperr.Unprocessable, "invalid_recipient", "recipient is not a valid testnet address")
	ErrInvalidCommit    = apperr.New(apperr.Unprocessable, "invalid_commitment", "commitment is required for approve and forbidden for reject")
	ErrCommitmentReused = apperr.New(apperr.Unprocessable, "invalid_commitment", "this commitment was already used; create fresh nonces for every vote")
	ErrNotSigner        = apperr.New(apperr.Forbidden, "forbidden", "only key holders can vote")
	ErrNotAuthor        = apperr.New(apperr.Forbidden, "forbidden", "only the author can change the proposal")
	ErrPotClosed        = apperr.New(apperr.Conflict, "pot_closed", "the pot is closed")
	// Списать можно только остаток активного займа, и только одним голосованием за раз.
	ErrLoanNotWritable = apperr.New(apperr.Conflict, "proposal_state_conflict", "the loan has no outstanding debt to write off")
	ErrWriteOffOpen    = apperr.New(apperr.Conflict, "proposal_state_conflict", "a write-off of this loan is already being voted on")
	ErrWriteOffAmount  = apperr.New(apperr.Unprocessable, "invalid_amount", "amount_zat must equal the outstanding debt of the loan")
	// Выплата при закрытии одна за раз; выходы должны быть положительными и давать сумму заявки.
	ErrPayoutInProgress = apperr.New(apperr.Conflict, "payout_in_progress", "a closing payout is already being voted on or signed")
	ErrInvalidOutputs   = apperr.New(apperr.Unprocessable, "invalid_amount", "closing outputs must be positive and add up to the proposal amount")
)

// Terms это условия заявки, которые автор задаёт при создании. Менять после создания можно только
// сумму, комиссию, получателя и назначение; остальное определяет вид заявки и неизменно.
type Terms struct {
	// Kind пустой считается spend.
	Kind      Kind
	AmountZat int64
	MaxFeeZat int64
	Recipient string
	Purpose   string
	// PotID и Direction только у pot_transfer.
	PotID     *uuid.UUID
	Direction Direction
	// SourcePotID только у spend: резерв берётся из копилки, а не из свободного остатка.
	SourcePotID *uuid.UUID
	// BorrowerMemberID только у loan.
	BorrowerMemberID *uuid.UUID
	// PayeeMemberID только у reimbursement: получатель это автор.
	PayeeMemberID *uuid.UUID
	// LoanID только у loan_writeoff: заём, остаток долга которого списывается.
	LoanID *uuid.UUID
	// DueAt только у loan: срок возврата займа.
	DueAt *time.Time
}

// SameEditable сообщает, совпадают ли изменяемые поля условий. Сравнивать Terms целиком нельзя:
// в нём указатели.
func (t Terms) SameEditable(o Terms) bool {
	return t.AmountZat == o.AmountZat && t.MaxFeeZat == o.MaxFeeZat && t.Recipient == o.Recipient && t.Purpose == o.Purpose
}

// Validate проверяет, что заполнены ровно те поля, которых требует вид заявки.
func (t Terms) Validate() error {
	if !t.Kind.Valid() {
		return apperr.Invalid("unsupported proposal kind")
	}
	extra := func(name string, present bool) error {
		if present {
			return apperr.Invalid(name + " is not allowed for " + string(t.Kind))
		}
		return nil
	}
	missing := func(name string, absent bool) error {
		if absent {
			return apperr.Invalid(name + " is required for " + string(t.Kind))
		}
		return nil
	}
	var checks []error
	switch t.Kind {
	case KindSpend:
		checks = []error{
			missing("recipient", t.Recipient == ""),
			extra("pot_id", t.PotID != nil), extra("direction", t.Direction != ""),
			extra("borrower_member_id", t.BorrowerMemberID != nil), extra("payee_member_id", t.PayeeMemberID != nil),
		}
	case KindPotTransfer:
		checks = []error{
			missing("pot_id", t.PotID == nil), missing("direction", t.Direction == ""),
			extra("recipient", t.Recipient != ""), extra("max_fee_zat", t.MaxFeeZat != 0),
			extra("source_pot_id", t.SourcePotID != nil),
			extra("borrower_member_id", t.BorrowerMemberID != nil), extra("payee_member_id", t.PayeeMemberID != nil),
		}
		if t.Direction != "" && !t.Direction.Valid() {
			checks = append(checks, apperr.Invalid("direction must be to_pot or from_pot"))
		}
	case KindLoan:
		checks = []error{
			missing("recipient", t.Recipient == ""), missing("borrower_member_id", t.BorrowerMemberID == nil),
			extra("pot_id", t.PotID != nil), extra("direction", t.Direction != ""),
			extra("source_pot_id", t.SourcePotID != nil), extra("payee_member_id", t.PayeeMemberID != nil),
		}
	case KindReimbursement:
		checks = []error{
			missing("recipient", t.Recipient == ""),
			extra("pot_id", t.PotID != nil), extra("direction", t.Direction != ""),
			extra("source_pot_id", t.SourcePotID != nil), extra("borrower_member_id", t.BorrowerMemberID != nil),
		}
	case KindClosing:
		return apperr.Invalid("closing proposals are created only through POST /funds/{id}/closing/payout")
	case KindLoanWriteOff:
		checks = []error{
			missing("loan_id", t.LoanID == nil),
			extra("recipient", t.Recipient != ""), extra("max_fee_zat", t.MaxFeeZat != 0),
			extra("pot_id", t.PotID != nil), extra("direction", t.Direction != ""), extra("source_pot_id", t.SourcePotID != nil),
			extra("borrower_member_id", t.BorrowerMemberID != nil), extra("payee_member_id", t.PayeeMemberID != nil),
		}
	}
	if t.Kind != KindLoanWriteOff {
		checks = append(checks, extra("loan_id", t.LoanID != nil))
	}
	if t.Kind != KindLoan {
		checks = append(checks, extra("due_at", t.DueAt != nil))
	}
	for _, err := range checks {
		if err != nil {
			return err
		}
	}
	return nil
}

// NormalizePurpose обрезает пробелы и проверяет длину в символах.
func NormalizePurpose(raw string) (string, error) {
	purpose := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(purpose); n < 1 || n > MaxPurposeLength {
		return "", apperr.Invalid("purpose must be 1 to 500 characters")
	}
	return purpose, nil
}

// ValidateAmounts проверяет сумму и лимит комиссии. Сумма с комиссией должна помещаться в int64.
func ValidateAmounts(amount, maxFee int64) error {
	if amount <= 0 {
		return ErrInvalidAmount
	}
	if maxFee < 0 || amount > math.MaxInt64-maxFee {
		return ErrInvalidFeeLimit
	}
	return nil
}

// MaxAddressLength ограничивает адрес в выходе выплаты, как и в получателе заявки.
const MaxAddressLength = 512

// SumOutputs проверяет выходы выплаты при закрытии и возвращает их сумму: выход минимум один, у каждого
// заданы участник и адрес, сумма положительна, участник встречается один раз, итог помещается в int64.
func SumOutputs(outputs []Output) (int64, error) {
	if len(outputs) == 0 {
		return 0, ErrInvalidOutputs
	}
	seen := make(map[uuid.UUID]struct{}, len(outputs))
	var total int64
	for _, o := range outputs {
		if _, dup := seen[o.MemberID]; dup || o.MemberID == uuid.Nil || o.AmountZat <= 0 ||
			o.Address == "" || len(o.Address) > MaxAddressLength || total > math.MaxInt64-o.AmountZat {
			return 0, ErrInvalidOutputs
		}
		seen[o.MemberID] = struct{}{}
		total += o.AmountZat
	}
	return total, nil
}

// ValidateExpiry: срок голосования должен быть в будущем.
func ValidateExpiry(expiresAt, now time.Time) error {
	if !expiresAt.After(now) {
		return apperr.Invalid("expires_at must be in the future")
	}
	return nil
}

// ValidateDueAt: срок возврата займа, если задан, должен быть в будущем.
func ValidateDueAt(dueAt *time.Time, now time.Time) error {
	if dueAt != nil && !dueAt.After(now) {
		return apperr.Invalid("due_at must be in the future")
	}
	return nil
}

type Outcome int

const (
	Pending Outcome = iota
	// Reached: набран порог голосов за.
	Reached
	// Unreachable: порог набрать уже нельзя, даже если проголосуют все оставшиеся.
	Unreachable
)

// Tally решает судьбу заявки по текущим голосам. Голосов за достаточно: заявка проходит,
// даже если остальные ещё не голосовали.
func Tally(approvals, rejections, eligible, threshold int32) Outcome {
	switch {
	case approvals >= threshold:
		return Reached
	case eligible-rejections < threshold:
		return Unreachable
	}
	return Pending
}
