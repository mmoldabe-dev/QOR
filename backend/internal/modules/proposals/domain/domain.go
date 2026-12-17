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
)

func (k Kind) Valid() bool {
	return k == KindSpend || k == KindPotTransfer || k == KindLoan || k == KindReimbursement
}

// Signed: деньги уходят из фонда в сеть, поэтому нужны резерв и подпись. Перенос в копилку
// остаётся внутри фонда и проводится сразу при одобрении.
func (k Kind) Signed() bool { return k != KindPotTransfer }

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
	// LoanID это заём, оформленный после подтверждения заявки kind=loan.
	LoanID *uuid.UUID
}

// Terms возвращает условия заявки в том виде, в каком они задавались при создании.
func (p Proposal) Terms() Terms {
	return Terms{
		Kind: p.Kind, AmountZat: p.AmountZat, MaxFeeZat: p.MaxFeeZat, Recipient: p.Recipient, Purpose: p.Purpose,
		PotID: p.PotID, Direction: p.Direction, SourcePotID: p.SourcePotID,
		BorrowerMemberID: p.BorrowerMemberID, PayeeMemberID: p.PayeeMemberID,
	}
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

// ValidateExpiry: срок голосования должен быть в будущем.
func ValidateExpiry(expiresAt, now time.Time) error {
	if !expiresAt.After(now) {
		return apperr.Invalid("expires_at must be in the future")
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
