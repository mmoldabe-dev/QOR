// Package domain содержит правила займов из средств фонда. Суммы это целые zatoshi.
package domain

import (
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Status string

const (
	Active Status = "active"
	Repaid Status = "repaid"
	// WrittenOff: остаток долга списан решением голосования.
	WrittenOff Status = "written_off"
)

// Loan это заём участнику без процентов: principal лежит в дебиторке receivable:loan:{id}
// и уменьшается по мере возвратов и списания.
type Loan struct {
	ID               uuid.UUID
	FundID           uuid.UUID
	ProposalID       uuid.UUID
	BorrowerMemberID uuid.UUID
	PrincipalZat     int64
	RepaidZat        int64
	// WrittenOffZat это остаток долга, списанный решением голосования.
	WrittenOffZat int64
	Status        Status
	// DueAt это срок возврата; nil, если не задан.
	DueAt     *time.Time
	CreatedAt time.Time
	// WriteoffProposalID это заявка, которой списан долг; nil, пока заём не списан.
	WriteoffProposalID *uuid.UUID
}

func (l Loan) Outstanding() int64 { return l.PrincipalZat - l.RepaidZat - l.WrittenOffZat }

type GuaranteeStatus string

const (
	GuaranteeActive   GuaranteeStatus = "active"
	GuaranteeReleased GuaranteeStatus = "released"
	GuaranteeCalled   GuaranteeStatus = "called"
)

// Guarantee это залог участника по займу: AmountZat заблокирован в фонде на счёте гарантии.
// CoveredZat это часть, ушедшая на покрытие списанного долга.
type Guarantee struct {
	ID                uuid.UUID
	LoanID            uuid.UUID
	FundID            uuid.UUID
	GuarantorMemberID uuid.UUID
	AmountZat         int64
	Status            GuaranteeStatus
	CoveredZat        int64
	CreatedAt         time.Time
	ClosedAt          *time.Time
}

// MemberFigures это движения по займам и гарантиям одного участника, из которых складывается его чистый вклад.
type MemberFigures struct {
	BorrowedZat      int64
	CoverPaidZat     int64
	CoverReceivedZat int64
}

// Repayment это часть подтверждённого пополнения заёмщика, засчитанная в погашение.
type Repayment struct {
	ID                 uuid.UUID
	LoanID             uuid.UUID
	FundID             uuid.UUID
	TxID               string
	OutputIndex        int32
	AmountZat          int64
	RecordedByMemberID uuid.UUID
	CreatedAt          time.Time
}

// Ошибки займов. Коды совпадают с OpenAPI.
var (
	ErrInvalidTxID                 = apperr.Invalid("txid must be 64 lowercase hex characters")
	ErrInvalidOutputIndex          = apperr.Invalid("output_index must not be negative")
	ErrInvalidAmount               = apperr.Invalid("amount_zat must be a positive integer")
	ErrLoanRepaid                  = apperr.New(apperr.Conflict, "loan_repaid", "the loan is already repaid")
	ErrRepaymentExceedsOutstanding = apperr.New(apperr.Conflict, "repayment_exceeds_outstanding", "the repayment exceeds the outstanding debt")
	ErrDepositAlreadyAttributed    = apperr.New(apperr.Conflict, "deposit_already_attributed", "the deposit is already attributed to loan repayments")
	ErrDepositNotFound             = apperr.New(apperr.Unprocessable, "deposit_not_found", "no such incoming deposit")
	ErrDepositNotConfirmed         = apperr.New(apperr.Unprocessable, "deposit_not_confirmed", "the deposit is not confirmed yet")
	ErrDepositNotFromBorrower      = apperr.New(apperr.Unprocessable, "deposit_not_from_borrower", "the deposit was not made to the borrower's address")
	ErrLoanNotActive               = apperr.New(apperr.Conflict, "loan_not_active", "the loan is not active")
	ErrGuaranteeExceedsEquity      = apperr.New(apperr.Conflict, "guarantee_exceeds_equity", "the guarantee exceeds the guarantor's free equity")
	ErrGuaranteeExceedsOutstanding = apperr.New(apperr.Conflict, "guarantee_exceeds_outstanding", "the guarantees of the loan would exceed its outstanding debt")
	ErrInsufficientFunds           = apperr.New(apperr.Conflict, "insufficient_funds", "not enough free funds in the fund")
)

var txidPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidateRepayment проверяет вход возврата. Формат txid задан контрактом.
func ValidateRepayment(txid string, outputIndex int32, amountZat int64) error {
	switch {
	case !txidPattern.MatchString(txid):
		return ErrInvalidTxID
	case outputIndex < 0:
		return ErrInvalidOutputIndex
	case amountZat <= 0:
		return ErrInvalidAmount
	}
	return nil
}
