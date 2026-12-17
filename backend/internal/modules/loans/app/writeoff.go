package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// WriteOffInput это решение голосования о списании долга: заявка kind=loan_writeoff по займу фонда.
type WriteOffInput struct {
	FundID     uuid.UUID
	ProposalID uuid.UUID
	LoanID     uuid.UUID
}

func writeOffKey(proposalID uuid.UUID) string { return "loan-writeoff:" + proposalID.String() }

// Find возвращает заём фонда без проверки прав: для соседних модулей, которые проверили права сами.
// Заём другого фонда неотличим от отсутствующего.
func (s *Service) Find(ctx context.Context, fundID, loanID uuid.UUID) (domain.Loan, error) {
	loan, err := s.repo.Get(ctx, loanID)
	if err != nil {
		return domain.Loan{}, err
	}
	if loan.FundID != fundID {
		return domain.Loan{}, apperr.ErrNotFound
	}
	return loan, nil
}

// WriteOff списывает остаток долга по решению голосования и покрывает потерю гарантиями. Вызывается в
// транзакции одобрения заявки и идемпотентен по ней: повтор той же заявки ничего не проводит.
//
// Покрытие берётся с гарантий в порядке выдачи, пока не покрыт остаток. Блокировка каждой гарантии
// снимается целиком: непокрытая часть возвращается гаранту в свободные деньги, покрытая часть остаётся
// в фонде и отражается как покрытие во вкладах (гарант платит, заёмщик получает ту же сумму).
func (s *Service) WriteOff(ctx context.Context, in WriteOffInput) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, in.FundID); err != nil {
			return err
		}
		loan, err := s.Find(ctx, in.FundID, in.LoanID)
		if err != nil {
			return err
		}
		if loan.WriteoffProposalID != nil && *loan.WriteoffProposalID == in.ProposalID {
			return nil
		}
		if loan.Status != domain.Active {
			return domain.ErrLoanNotActive
		}
		outstanding := loan.Outstanding()
		active, err := s.repo.ActiveGuarantees(ctx, loan.ID)
		if err != nil {
			return err
		}
		remaining, covered := outstanding, int64(0)
		for _, g := range active {
			cover := min(g.AmountZat, remaining)
			remaining -= cover
			covered += cover
			if err := s.closeGuarantee(ctx, g, cover); err != nil {
				return err
			}
		}
		if err := s.ledger.WriteOff(ctx, in.FundID, writeOffKey(in.ProposalID), loan.ID, outstanding); err != nil {
			return fmt.Errorf("write off loan %s: %w", loan.ID, err)
		}
		if _, err := s.repo.WriteOff(ctx, loan.ID, in.ProposalID); err != nil {
			return err
		}
		fundID := in.FundID
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "loan.written_off", map[string]any{
			"loan_id": loan.ID, "proposal_id": in.ProposalID, "written_off_zat": zat(outstanding), "covered_zat": zat(covered),
		}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "loan.written_off", map[string]any{
			"loan_id": loan.ID, "written_off_zat": zat(outstanding), "covered_zat": zat(covered),
		}, nil)
	})
}
