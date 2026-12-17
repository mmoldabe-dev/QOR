package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// Equity это то, что нужно от модуля вкладов: гарантия не выше свободной части чистого вклада.
type Equity interface {
	// FreeEquity возвращает чистый вклад участника за вычетом его активных залогов; не меньше нуля.
	FreeEquity(ctx context.Context, fundID, memberID uuid.UUID) (int64, error)
}

// DueLoan это активный заём со сроком возврата.
type DueLoan struct {
	LoanID           uuid.UUID
	BorrowerMemberID uuid.UUID
	DueAt            time.Time
	OutstandingZat   int64
}

type GuaranteePage struct {
	Items      []domain.Guarantee
	NextCursor *Cursor
}

// EquityFigures это движения по займам и гарантиям участников фонда; участников без движений в нём нет.
type EquityFigures map[uuid.UUID]domain.MemberFigures

// Ключи ledger: блокировка и снятие залога проводятся по одному разу на гарантию.
func guaranteeLockKey(id uuid.UUID) string   { return "guarantee:" + id.String() + ":lock" }
func guaranteeUnlockKey(id uuid.UUID) string { return "guarantee:" + id.String() + ":unlock" }

// canGuarantee: залог даёт любой участник кроме ограниченного и самого заёмщика.
func canGuarantee(member Member, loan domain.Loan) bool {
	return member.Role != roleRestricted && member.ID != loan.BorrowerMemberID
}

// CreateGuarantee блокирует часть вклада участника в фонде как залог по активному займу. Проверки идут
// под блокировкой фонда: заём, вклад и свободные деньги не меняются между проверкой и проводкой.
func (s *Service) CreateGuarantee(ctx context.Context, actor, loanID uuid.UUID, amountZat int64) (domain.Guarantee, error) {
	if amountZat <= 0 {
		return domain.Guarantee{}, domain.ErrInvalidAmount
	}
	loan, member, err := s.load(ctx, actor, loanID)
	if err != nil {
		return domain.Guarantee{}, err
	}
	if !canGuarantee(member, loan) {
		return domain.Guarantee{}, apperr.ErrForbidden
	}

	var guarantee domain.Guarantee
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, loan.FundID); err != nil {
			return err
		}
		// Пока ждали блокировку, заём мог быть погашен или списан, а участник уйти или сменить роль.
		loan, member, err = s.load(ctx, actor, loanID)
		if err != nil {
			return err
		}
		if !canGuarantee(member, loan) {
			return apperr.ErrForbidden
		}
		if loan.Status != domain.Active {
			return domain.ErrLoanNotActive
		}
		pledged, err := s.repo.ActiveGuaranteeTotal(ctx, loan.ID)
		if err != nil {
			return err
		}
		// Залоги могли превысить остаток после частичного возврата: тогда свободного места нет.
		if amountZat > loan.Outstanding()-pledged {
			return domain.ErrGuaranteeExceedsOutstanding
		}
		free, err := s.equity.FreeEquity(ctx, loan.FundID, member.ID)
		if err != nil {
			return fmt.Errorf("free equity of member %s: %w", member.ID, err)
		}
		if amountZat > free {
			return domain.ErrGuaranteeExceedsEquity
		}
		available, err := s.ledger.FreeBalance(ctx, loan.FundID)
		if err != nil {
			return fmt.Errorf("free balance of fund %s: %w", loan.FundID, err)
		}
		if amountZat > available {
			return domain.ErrInsufficientFunds
		}
		guarantee, err = s.repo.InsertGuarantee(ctx, domain.Guarantee{
			LoanID: loan.ID, FundID: loan.FundID, GuarantorMemberID: member.ID, AmountZat: amountZat,
		})
		if err != nil {
			return err
		}
		if err := s.ledger.OpenGuaranteeAccount(ctx, loan.FundID, guarantee.ID); err != nil {
			return fmt.Errorf("open account of guarantee %s: %w", guarantee.ID, err)
		}
		if err := s.ledger.LockGuarantee(ctx, loan.FundID, guaranteeLockKey(guarantee.ID), guarantee.ID, amountZat); err != nil {
			return fmt.Errorf("lock guarantee %s: %w", guarantee.ID, err)
		}
		fundID := loan.FundID
		data := map[string]any{
			"guarantee_id": guarantee.ID, "loan_id": loan.ID, "guarantor_member_id": member.ID, "amount_zat": zat(amountZat),
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "guarantee.created", data); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "guarantee.created", data, nil)
	})
	if err != nil {
		return domain.Guarantee{}, err
	}
	return guarantee, nil
}

// ListGuarantees возвращает гарантии займа от новых к старым. Читать их могут все участники фонда.
func (s *Service) ListGuarantees(ctx context.Context, actor, loanID uuid.UUID, after *Cursor, limit int32) (GuaranteePage, error) {
	if _, _, err := s.load(ctx, actor, loanID); err != nil {
		return GuaranteePage{}, err
	}
	rows, err := s.repo.ListGuarantees(ctx, loanID, after, limit+1)
	if err != nil {
		return GuaranteePage{}, err
	}
	page := GuaranteePage{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

// closeGuarantee снимает блокировку под гарантией и закрывает её: released, если покрытия нет, иначе
// called. Блокировка снимается целиком: непокрытая часть возвращается гаранту в свободные деньги, покрытие
// отражается только во вкладах.
func (s *Service) closeGuarantee(ctx context.Context, g domain.Guarantee, coveredZat int64) error {
	if err := s.ledger.UnlockGuarantee(ctx, g.FundID, guaranteeUnlockKey(g.ID), g.ID, g.AmountZat); err != nil {
		return fmt.Errorf("unlock guarantee %s: %w", g.ID, err)
	}
	status, action := domain.GuaranteeReleased, "guarantee.released"
	if coveredZat > 0 {
		status, action = domain.GuaranteeCalled, "guarantee.called"
	}
	if err := s.repo.CloseGuarantee(ctx, g.ID, status, coveredZat); err != nil {
		return err
	}
	fundID := g.FundID
	return s.audit.Record(ctx, auditChain(fundID), &fundID, nil, action, map[string]any{
		"guarantee_id": g.ID, "loan_id": g.LoanID, "guarantor_member_id": g.GuarantorMemberID,
		"amount_zat": zat(g.AmountZat), "covered_zat": zat(coveredZat),
	})
}

// releaseGuarantees снимает все активные залоги погашенного займа. Вызывается под блокировкой фонда.
func (s *Service) releaseGuarantees(ctx context.Context, loan domain.Loan) error {
	active, err := s.repo.ActiveGuarantees(ctx, loan.ID)
	if err != nil {
		return err
	}
	for _, g := range active {
		if err := s.closeGuarantee(ctx, g, 0); err != nil {
			return err
		}
	}
	return nil
}

// ActivePledged возвращает сумму активных залогов участника по всем займам фонда.
func (s *Service) ActivePledged(ctx context.Context, fundID, memberID uuid.UUID) (int64, error) {
	return s.repo.Pledged(ctx, fundID, memberID)
}

// EquityFigures возвращает, сколько участники заняли и какое покрытие по гарантиям заплатили и получили.
func (s *Service) EquityFigures(ctx context.Context, fundID uuid.UUID) (EquityFigures, error) {
	return s.repo.EquityFigures(ctx, fundID)
}

// DueLoans возвращает активные займы фонда со сроком возврата в [from, to). Права проверяет вызывающий.
func (s *Service) DueLoans(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]DueLoan, error) {
	return s.repo.DueLoans(ctx, fundID, from, to)
}
