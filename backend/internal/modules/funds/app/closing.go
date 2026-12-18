package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
)

// Кто начал закрытие; значения совпадают со схемой события fund.closing.
const (
	ClosingByOwner    = "owner"
	ClosingBySchedule = "schedule"
)

// BeginClosing переводит активный фонд в closing. Права и препятствия проверяет вызывающий
// (модуль закрытия) под блокировкой фонда и в той же транзакции. actor пуст, если закрытие начато по расписанию.
func (s *Service) BeginClosing(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID, initiatedBy string) error {
	if initiatedBy != ClosingByOwner && initiatedBy != ClosingBySchedule {
		return fmt.Errorf("begin closing of fund %s: unknown initiator %q", fundID, initiatedBy)
	}
	if initiatedBy == ClosingBySchedule {
		fund, err := s.repo.Get(ctx, fundID)
		if err != nil {
			return err
		}
		if fund.Type != domain.Temporary {
			return domain.ErrClosingNotAllowed
		}
	}
	if err := s.repo.BeginClosing(ctx, fundID); err != nil {
		return err
	}
	data := map[string]any{"initiated_by": initiatedBy}
	if err := s.audit.Record(ctx, "fund:"+fundID.String(), &fundID, actor, "fund.closing", data); err != nil {
		return err
	}
	return s.events.Publish(ctx, fundID, "fund.closing", data, nil)
}

// MarkClosed закрывает фонд после подтверждённой выплаты. Вызывается в транзакции подтверждения под
// блокировкой фонда: расчёт выплаты и статус фонда меняются вместе.
func (s *Service) MarkClosed(ctx context.Context, fundID, payoutProposalID uuid.UUID) error {
	return s.markClosed(ctx, fundID, nil, map[string]any{"payout_proposal_id": payoutProposalID}, map[string]any{"payout_proposal_id": payoutProposalID})
}

// CloseWithoutPayout закрывает фонд, когда платить нечего: свободный остаток не больше комиссии, выплаты нет.
// Вызывается под блокировкой фонда после проверки препятствий. actor пуст, если закрытие начато по расписанию.
// В событии нет payout_proposal_id: схема объявляет его необязательным именно для этого случая.
func (s *Service) CloseWithoutPayout(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID) error {
	return s.markClosed(ctx, fundID, actor, map[string]any{"reason": "nothing_payable"}, map[string]any{})
}

func (s *Service) markClosed(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID, auditData, eventData map[string]any) error {
	if err := s.repo.MarkClosed(ctx, fundID); err != nil {
		return err
	}
	if err := s.audit.Record(ctx, "fund:"+fundID.String(), &fundID, actor, "fund.closed", auditData); err != nil {
		return err
	}
	return s.events.Publish(ctx, fundID, "fund.closed", eventData, nil)
}

// Ended возвращает страницу временных активных фондов, у которых наступил ends_at, по возрастанию id после after.
func (s *Service) Ended(ctx context.Context, after uuid.UUID, limit int32) ([]uuid.UUID, error) {
	return s.repo.ListEnded(ctx, s.now(), after, limit)
}
