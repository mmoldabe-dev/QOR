package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// closingPurpose это назначение выплаты при закрытии: автор его не задаёт.
const closingPurpose = "Закрытие фонда"

// cancelFundClosing это причина, по которой закрытие фонда отменило открытую заявку.
const cancelFundClosing = "fund_closing"

// ClosingInput это выплата при закрытии фонда. Выходы посчитаны модулем закрытия под блокировкой фонда и
// дальше не меняются; сумма заявки равна их сумме.
type ClosingInput struct {
	MaxFeeZat int64
	ExpiresAt time.Time
	Outputs   []domain.Output
}

// acceptsKind: пока фонд активен, работают заявки любого вида. Закрывающийся фонд принимает выплату и списание
// долга. Списание запасной ход: заём, ставший активным уже после начала закрытия, иначе нечем погасить кроме возврата.
func acceptsKind(fundStatus string, kind domain.Kind) bool {
	return fundStatus == StatusFundActive ||
		(fundStatus == StatusFundClosing && (kind == domain.KindClosing || kind == domain.KindLoanWriteOff))
}

// CreateClosing создаёт заявку kind=closing от имени владельца. Права и препятствия проверяет модуль закрытия
// в той же транзакции; здесь проверяются только инварианты самой заявки: фонд закрывается, выплата одна, выходы
// корректны. Адреса выходов проверены при сохранении адреса выплаты, внешний вызов под блокировкой не нужен.
func (s *Service) CreateClosing(ctx context.Context, actor, fundID uuid.UUID, in ClosingInput) (domain.Proposal, error) {
	amount, err := domain.SumOutputs(in.Outputs)
	if err != nil {
		return domain.Proposal{}, err
	}
	if err := domain.ValidateAmounts(amount, in.MaxFeeZat); err != nil {
		return domain.Proposal{}, err
	}
	if err := domain.ValidateExpiry(in.ExpiresAt, s.now()); err != nil {
		return domain.Proposal{}, err
	}

	var id uuid.UUID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if fund.Status != StatusFundClosing {
			return domain.ErrFundState
		}
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		open, err := s.repo.HasOpenClosing(ctx, fundID)
		if err != nil {
			return err
		}
		if open {
			return domain.ErrPayoutInProgress
		}
		terms := domain.Terms{Kind: domain.KindClosing, AmountZat: amount, MaxFeeZat: in.MaxFeeZat, Purpose: closingPurpose}
		if id, err = s.repo.Insert(ctx, fundID, member.ID, terms, in.ExpiresAt); err != nil {
			return err
		}
		if err := s.repo.InsertOutputs(ctx, id, fundID, in.Outputs); err != nil {
			return err
		}
		p, err := s.repo.Get(ctx, id, &member.ID)
		if err != nil {
			return err
		}
		p.Outputs = in.Outputs
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "proposal.created", auditTerms(p)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "proposal.created", map[string]any{
			"proposal_id": p.ID, "version": p.Version, "amount_zat": strconv.FormatInt(p.AmountZat, 10),
			"purpose": p.Purpose, "author_member_id": p.AuthorMemberID,
		}, nil)
	})
	if err != nil {
		return domain.Proposal{}, err
	}
	s.notify(domain.Voting)
	return s.Get(ctx, actor, id)
}

// CancelOpenForClosing отменяет заявки на голосовании и ждущие денег: фонд начинает закрываться. Вызывается
// в транзакции начала закрытия под блокировкой фонда; отмена идёт от имени системы, причина в аудите.
// Возвращает число отменённых заявок. Заявки в полёте (одобрены, в подписи, отправлены) не трогаются.
func (s *Service) CancelOpenForClosing(ctx context.Context, fundID uuid.UUID) (int, error) {
	ids, err := s.repo.OpenIDs(ctx, fundID)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		p, err := s.repo.Get(ctx, id, nil)
		if err != nil {
			return 0, err
		}
		if err := s.cancelStale(ctx, p, nil, cancelFundClosing); err != nil {
			return 0, fmt.Errorf("cancel proposal %s for fund closing: %w", id, err)
		}
	}
	return len(ids), nil
}

// HasInFlight сообщает, есть ли заявка в статусе approved, signing или broadcast (кроме выплаты при закрытии).
func (s *Service) HasInFlight(ctx context.Context, fundID uuid.UUID) (bool, error) {
	return s.repo.HasInFlight(ctx, fundID)
}

// HasInFlightLoan сообщает, есть ли заём в полёте: заявка kind=loan в статусе approved, signing или broadcast.
func (s *Service) HasInFlightLoan(ctx context.Context, fundID uuid.UUID) (bool, error) {
	return s.repo.HasInFlightLoan(ctx, fundID)
}

// HasOpenClosing сообщает, не завершена ли выплата при закрытии.
func (s *Service) HasOpenClosing(ctx context.Context, fundID uuid.UUID) (bool, error) {
	return s.repo.HasOpenClosing(ctx, fundID)
}

// NotifyCancelled передаёт метрике n отмен, сделанных CancelOpenForClosing, после фиксации транзакции.
func (s *Service) NotifyCancelled(n int) {
	for range n {
		s.notify(domain.Cancelled)
	}
}

// fillOutputs дополняет заявки kind=closing выходами.
func (s *Service) fillOutputs(ctx context.Context, items []domain.Proposal) error {
	var ids []uuid.UUID
	for _, p := range items {
		if p.Kind == domain.KindClosing {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	outputs, err := s.repo.Outputs(ctx, ids)
	if err != nil {
		return fmt.Errorf("proposal outputs: %w", err)
	}
	for i := range items {
		if items[i].Kind == domain.KindClosing {
			items[i].Outputs = outputs[items[i].ID]
		}
	}
	return nil
}
