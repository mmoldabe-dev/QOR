// Package app содержит сценарии займов: выдачу после подтверждения платежа сетью, учёт возвратов,
// гарантии и списание долга. Деньги двигаются под блокировкой строки фонда, поэтому параллельные
// операции выстраиваются в очередь, а победитель гонки определён однозначно.
package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	roleOwner      = "owner"
	roleAdmin      = "admin"
	roleRestricted = "restricted"
)

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type LoanPage struct {
	Items      []domain.Loan
	NextCursor *Cursor
}

type RepaymentPage struct {
	Items      []domain.Repayment
	NextCursor *Cursor
}

type Repository interface {
	// Insert возвращает false, если заём по этой заявке уже есть.
	Insert(ctx context.Context, fundID, proposalID, borrowerMemberID uuid.UUID, principalZat int64, dueAt *time.Time) (id uuid.UUID, created bool, err error)
	// Get возвращает apperr.ErrNotFound, если займа нет.
	Get(ctx context.Context, id uuid.UUID) (domain.Loan, error)
	List(ctx context.Context, fundID uuid.UUID, after *Cursor, limit int32) ([]domain.Loan, error)
	// LoanIDs возвращает id займа по id заявки; заявки без займа в результате нет.
	LoanIDs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	// AddRepaid увеличивает возвращённую сумму и закрывает заём, когда долг стал нулевым.
	AddRepaid(ctx context.Context, id uuid.UUID, amountZat int64) (domain.Loan, error)
	// WriteOff списывает весь остаток активного займа заявкой proposalID.
	WriteOff(ctx context.Context, id, proposalID uuid.UUID) (domain.Loan, error)
	InsertRepayment(ctx context.Context, r domain.Repayment) (domain.Repayment, error)
	// Attributed возвращает, сколько пополнения (txid, выход) уже засчитано во все займы фонда.
	Attributed(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (int64, error)
	ListRepayments(ctx context.Context, loanID uuid.UUID, after *Cursor, limit int32) ([]domain.Repayment, error)
	// DueLoans возвращает активные займы фонда со сроком возврата в [from, to).
	DueLoans(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]DueLoan, error)
	// HasActiveLoans сообщает, есть ли в фонде заём с остатком долга.
	HasActiveLoans(ctx context.Context, fundID uuid.UUID) (bool, error)
	// HasActiveGuarantees сообщает, есть ли в фонде действующая гарантия.
	HasActiveGuarantees(ctx context.Context, fundID uuid.UUID) (bool, error)

	InsertGuarantee(ctx context.Context, g domain.Guarantee) (domain.Guarantee, error)
	ListGuarantees(ctx context.Context, loanID uuid.UUID, after *Cursor, limit int32) ([]domain.Guarantee, error)
	// ActiveGuarantees возвращает активные гарантии займа в порядке выдачи.
	ActiveGuarantees(ctx context.Context, loanID uuid.UUID) ([]domain.Guarantee, error)
	// ActiveGuaranteeTotal суммирует активные гарантии займа.
	ActiveGuaranteeTotal(ctx context.Context, loanID uuid.UUID) (int64, error)
	// Pledged суммирует активные залоги участника по всем займам фонда.
	Pledged(ctx context.Context, fundID, memberID uuid.UUID) (int64, error)
	// CloseGuarantee закрывает активную гарантию: released без покрытия или called с покрытием.
	CloseGuarantee(ctx context.Context, id uuid.UUID, status domain.GuaranteeStatus, coveredZat int64) error
	// EquityFigures возвращает по участникам выданные займы и покрытие по гарантиям.
	EquityFigures(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]domain.MemberFigures, error)
}

type Member struct {
	ID   uuid.UUID
	Role string
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

// FundLocker берёт блокировку строки фонда до конца транзакции.
type FundLocker interface {
	LockFund(ctx context.Context, fundID uuid.UUID) error
}

// Ledger хранит дебиторку займа. Все операции идемпотентны по ключу.
type Ledger interface {
	// OpenLoanAccount открывает счёт дебиторки займа.
	OpenLoanAccount(ctx context.Context, fundID, loanID uuid.UUID) error
	// SettleToLoan списывает резерв source: сумма уходит в дебиторку займа, комиссия в расходы,
	// остаток резерва возвращается в source.
	SettleToLoan(ctx context.Context, fundID uuid.UUID, key, source string, loanID uuid.UUID, reservedZat, amountZat, feeZat int64) error
	// ApplyRepayment гасит дебиторку займа: деньги уже в свободном остатке, проводка лишь закрывает долг.
	ApplyRepayment(ctx context.Context, fundID uuid.UUID, key string, loanID uuid.UUID, amountZat int64) error
	// WriteOff списывает остаток долга по займу без поступления денег.
	WriteOff(ctx context.Context, fundID uuid.UUID, key string, loanID uuid.UUID, amountZat int64) error
	// OpenGuaranteeAccount открывает счёт блокировки под гарантию.
	OpenGuaranteeAccount(ctx context.Context, fundID, guaranteeID uuid.UUID) error
	// LockGuarantee переводит деньги из свободного остатка на счёт гарантии.
	LockGuarantee(ctx context.Context, fundID uuid.UUID, key string, guaranteeID uuid.UUID, amountZat int64) error
	// UnlockGuarantee возвращает деньги со счёта гарантии в свободный остаток.
	UnlockGuarantee(ctx context.Context, fundID uuid.UUID, key string, guaranteeID uuid.UUID, amountZat int64) error
	// FreeBalance возвращает свободный остаток фонда: деньги вне резервов, копилок и залогов.
	FreeBalance(ctx context.Context, fundID uuid.UUID) (int64, error)
}

type Deposit struct {
	AmountZat int64
	Confirmed bool
}

// Wallet ищет пополнения участника в цепочке.
type Wallet interface {
	// MemberDeposit возвращает domain.ErrDepositNotFound, если такого пополнения нет,
	// и domain.ErrDepositNotFromBorrower, если оно сделано не на адрес этого участника.
	MemberDeposit(ctx context.Context, fundID, memberID uuid.UUID, txid string, outputIndex int32) (Deposit, error)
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
	repo    Repository
	members Members
	funds   FundLocker
	ledger  Ledger
	wallet  Wallet
	equity  Equity
	audit   Auditor
	events  Events
	tx      Tx
}

func NewService(repo Repository, members Members, funds FundLocker, ledger Ledger, wallet Wallet, equity Equity, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, funds: funds, ledger: ledger, wallet: wallet, equity: equity, audit: audit, events: events, tx: tx}
}

type DisburseInput struct {
	FundID           uuid.UUID
	ProposalID       uuid.UUID
	BorrowerMemberID uuid.UUID
	// SourceAccount это счёт, с которого был взят резерв под заявку.
	SourceAccount string
	ReservedZat   int64
	AmountZat     int64
	FeeZat        int64
	// DueAt это срок возврата из заявки; nil, если не задан.
	DueAt *time.Time
}

func settleKey(proposalID uuid.UUID) string { return "proposal:" + proposalID.String() + ":settle" }

func repaymentKey(id uuid.UUID) string { return "loan-repayment:" + id.String() }

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func zat(value int64) string { return strconv.FormatInt(value, 10) }

// Disburse оформляет заём, когда сеть подтвердила платёж по заявке kind=loan: резерв
// списывается в дебиторку займа вместо внешнего счёта. Вызывается в транзакции подтверждения
// и идемпотентен по заявке: повтор ничего не проводит второй раз.
func (s *Service) Disburse(ctx context.Context, in DisburseInput) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, in.FundID); err != nil {
			return err
		}
		id, created, err := s.repo.Insert(ctx, in.FundID, in.ProposalID, in.BorrowerMemberID, in.AmountZat, in.DueAt)
		if err != nil || !created {
			return err
		}
		if err := s.ledger.OpenLoanAccount(ctx, in.FundID, id); err != nil {
			return fmt.Errorf("open account of loan %s: %w", id, err)
		}
		if err := s.ledger.SettleToLoan(ctx, in.FundID, settleKey(in.ProposalID), in.SourceAccount, id, in.ReservedZat, in.AmountZat, in.FeeZat); err != nil {
			return fmt.Errorf("settle proposal %s to loan %s: %w", in.ProposalID, id, err)
		}
		data := map[string]any{
			"loan_id": id, "proposal_id": in.ProposalID, "borrower_member_id": in.BorrowerMemberID, "principal_zat": zat(in.AmountZat),
		}
		if err := s.audit.Record(ctx, auditChain(in.FundID), &in.FundID, nil, "loan.created", data); err != nil {
			return err
		}
		return s.events.Publish(ctx, in.FundID, "loan.created", data, nil)
	})
}

// LoanIDs возвращает id займа по id заявки для заявок, у которых заём уже выдан.
func (s *Service) LoanIDs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	if len(proposalIDs) == 0 {
		return map[uuid.UUID]uuid.UUID{}, nil
	}
	return s.repo.LoanIDs(ctx, proposalIDs)
}

// load возвращает заём и участника фонда, который его запрашивает. Не участник получает 404,
// как если бы займа не было.
func (s *Service) load(ctx context.Context, actor, loanID uuid.UUID) (domain.Loan, Member, error) {
	loan, err := s.repo.Get(ctx, loanID)
	if err != nil {
		return domain.Loan{}, Member{}, err
	}
	member, err := s.members.Require(ctx, loan.FundID, actor)
	if err != nil {
		return domain.Loan{}, Member{}, err
	}
	return loan, member, nil
}

func (s *Service) Get(ctx context.Context, actor, loanID uuid.UUID) (domain.Loan, error) {
	loan, _, err := s.load(ctx, actor, loanID)
	return loan, err
}

func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (LoanPage, error) {
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
		return LoanPage{}, err
	}
	rows, err := s.repo.List(ctx, fundID, after, limit+1)
	if err != nil {
		return LoanPage{}, err
	}
	page := LoanPage{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

func (s *Service) ListRepayments(ctx context.Context, actor, loanID uuid.UUID, after *Cursor, limit int32) (RepaymentPage, error) {
	if _, _, err := s.load(ctx, actor, loanID); err != nil {
		return RepaymentPage{}, err
	}
	rows, err := s.repo.ListRepayments(ctx, loanID, after, limit+1)
	if err != nil {
		return RepaymentPage{}, err
	}
	page := RepaymentPage{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

type RepaymentInput struct {
	TxID        string
	OutputIndex int32
	AmountZat   int64
}

// canRecord: возврат засчитывают owner, admin и сам заёмщик, в том числе с ролью restricted.
func canRecord(member Member, loan domain.Loan) bool {
	return member.Role == roleOwner || member.Role == roleAdmin || member.ID == loan.BorrowerMemberID
}

// RecordRepayment засчитывает часть подтверждённого пополнения заёмщика в погашение займа.
// Одно пополнение можно засчитать не больше его суммы в целом по всем займам фонда.
func (s *Service) RecordRepayment(ctx context.Context, actor, loanID uuid.UUID, in RepaymentInput) (domain.Repayment, error) {
	loan, member, err := s.load(ctx, actor, loanID)
	if err != nil {
		return domain.Repayment{}, err
	}
	if !canRecord(member, loan) {
		return domain.Repayment{}, apperr.ErrForbidden
	}
	if err := domain.ValidateRepayment(in.TxID, in.OutputIndex, in.AmountZat); err != nil {
		return domain.Repayment{}, err
	}

	var repayment domain.Repayment
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, loan.FundID); err != nil {
			return err
		}
		// Пока ждали блокировку, заём мог быть погашен, а участник уйти или сменить роль.
		loan, member, err = s.load(ctx, actor, loanID)
		if err != nil {
			return err
		}
		if !canRecord(member, loan) {
			return apperr.ErrForbidden
		}
		if loan.Status == domain.Repaid {
			return domain.ErrLoanRepaid
		}
		if in.AmountZat > loan.Outstanding() {
			return domain.ErrRepaymentExceedsOutstanding
		}
		deposit, err := s.wallet.MemberDeposit(ctx, loan.FundID, loan.BorrowerMemberID, in.TxID, in.OutputIndex)
		if err != nil {
			return err
		}
		if !deposit.Confirmed {
			return domain.ErrDepositNotConfirmed
		}
		attributed, err := s.repo.Attributed(ctx, loan.FundID, in.TxID, in.OutputIndex)
		if err != nil {
			return err
		}
		if in.AmountZat > deposit.AmountZat-attributed {
			return domain.ErrDepositAlreadyAttributed
		}
		repayment, err = s.repo.InsertRepayment(ctx, domain.Repayment{
			LoanID: loan.ID, FundID: loan.FundID, TxID: in.TxID, OutputIndex: in.OutputIndex,
			AmountZat: in.AmountZat, RecordedByMemberID: member.ID,
		})
		if err != nil {
			return err
		}
		if err := s.ledger.ApplyRepayment(ctx, loan.FundID, repaymentKey(repayment.ID), loan.ID, in.AmountZat); err != nil {
			return fmt.Errorf("apply repayment %s: %w", repayment.ID, err)
		}
		updated, err := s.repo.AddRepaid(ctx, loan.ID, in.AmountZat)
		if err != nil {
			return err
		}
		// Долг погашен полностью: залоги по нему больше не нужны, деньги гарантов возвращаются в свободные.
		if updated.Status == domain.Repaid {
			if err := s.releaseGuarantees(ctx, updated); err != nil {
				return err
			}
		}
		fundID := loan.FundID
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "loan.repayment_recorded", map[string]any{
			"loan_id": loan.ID, "repayment_id": repayment.ID, "txid": in.TxID, "output_index": in.OutputIndex,
			"amount_zat": zat(in.AmountZat), "outstanding_zat": zat(updated.Outstanding()), "recorded_by_member_id": member.ID,
		}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "loan.repayment_recorded", map[string]any{
			"loan_id": loan.ID, "amount_zat": zat(in.AmountZat), "outstanding_zat": zat(updated.Outstanding()), "status": updated.Status,
		}, nil)
	})
	if err != nil {
		return domain.Repayment{}, err
	}
	return repayment, nil
}
