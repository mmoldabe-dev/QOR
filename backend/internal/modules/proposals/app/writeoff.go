package app

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// Причины, по которым одобренная заявка о списании отменяется вместо исполнения.
const (
	cancelLoanNotActive      = "loan_not_active"
	cancelOutstandingChanged = "outstanding_changed"
)

// checkWriteOff проверяет, что долг займа можно списать: заём есть в этом фонде, активен, сумма заявки
// равна текущему остатку и другого голосования о списании по нему нет. Вызывается под блокировкой фонда.
func (s *Service) checkWriteOff(ctx context.Context, fundID uuid.UUID, t domain.Terms) error {
	loan, err := s.loans.Info(ctx, fundID, *t.LoanID)
	if err != nil {
		return err
	}
	if !loan.Active || loan.OutstandingZat <= 0 {
		return domain.ErrLoanNotWritable
	}
	if t.AmountZat != loan.OutstandingZat {
		return domain.ErrWriteOffAmount
	}
	open, err := s.repo.HasOpenLoanWriteOff(ctx, fundID, *t.LoanID)
	if err != nil {
		return err
	}
	if open {
		return domain.ErrWriteOffOpen
	}
	return nil
}

// writeOff исполняет одобренное списание: подписи нет, деньги не покидают фонд, поэтому заявка сразу
// confirmed, как у переноса в копилку. Между созданием заявки и порогом голосов долг мог измениться
// (возврат) или заём мог закрыться: за другую сумму никто не голосовал, поэтому заявка отменяется с
// причиной в аудите, а голосующие получают её в ответе. Ошибкой голос не отклоняется.
func (s *Service) writeOff(ctx context.Context, p domain.Proposal, actor *uuid.UUID) (domain.Status, error) {
	loan, err := s.loans.Info(ctx, p.FundID, *p.LoanID)
	if err != nil {
		return "", fmt.Errorf("load loan %s of proposal %s: %w", *p.LoanID, p.ID, err)
	}
	switch {
	case !loan.Active:
		return domain.Cancelled, s.cancelStale(ctx, p, actor, cancelLoanNotActive)
	case loan.OutstandingZat != p.AmountZat:
		return domain.Cancelled, s.cancelStale(ctx, p, actor, cancelOutstandingChanged)
	}
	if err := s.loans.WriteOff(ctx, p.FundID, p.ID, *p.LoanID); err != nil {
		return "", fmt.Errorf("write off loan %s for proposal %s: %w", *p.LoanID, p.ID, err)
	}
	return domain.Confirmed, s.transition(ctx, p, domain.Confirmed, actor, "proposal.approved", "proposal.approved")
}

// cancelStale отменяет заявку, которая потеряла смысл, и оставляет причину в аудите.
func (s *Service) cancelStale(ctx context.Context, p domain.Proposal, actor *uuid.UUID, reason string) error {
	if err := s.repo.SetStatus(ctx, p.ID, domain.Cancelled); err != nil {
		return err
	}
	fundID := p.FundID
	if err := s.audit.Record(ctx, auditChain(fundID), &fundID, actor, "proposal.cancelled",
		map[string]any{"proposal_id": p.ID, "version": p.Version, "reason": reason}); err != nil {
		return err
	}
	return s.events.Publish(ctx, fundID, "proposal.cancelled", map[string]any{
		"proposal_id": p.ID, "amount_zat": strconv.FormatInt(p.AmountZat, 10), "purpose": p.Purpose,
	}, nil)
}
