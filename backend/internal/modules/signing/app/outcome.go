package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

func amountString(amountZat int64) string { return strconv.FormatInt(amountZat, 10) }

// settledSession находит отправленную сессию по txid под блокировкой фонда. Блокировка берётся
// до поиска: так мы увидим результат транзакции, которая как раз записывает txid.
// found=false: транзакция не от заявки (например, чужой перевод) или txid ещё не записан;
// во втором случае исход подхватит сверка.
func (s *Service) settledSession(ctx context.Context, fundID uuid.UUID, txid string) (sess domain.Session, found bool, err error) {
	if err := s.funds.LockFund(ctx, fundID); err != nil {
		return domain.Session{}, false, err
	}
	id, err := s.repo.FindByTxid(ctx, fundID, txid)
	if errors.Is(err, apperr.ErrNotFound) {
		return domain.Session{}, false, nil
	}
	if err != nil {
		return domain.Session{}, false, err
	}
	sess, err = s.repo.Get(ctx, id)
	return sess, err == nil, err
}

// settle проводит подтверждённый платёж. Обычный платёж и выплата при закрытии уходят наружу, заём оседает
// в требовании к заёмщику; неиспользованная комиссия во всех случаях возвращается на счёт, откуда взят резерв.
func (s *Service) settle(ctx context.Context, sess domain.Session, pay ProposalPayment, amountZat, feeZat int64) error {
	if pay.Kind == ProposalKindLoan {
		err := s.loans.Disburse(ctx, Disbursement{
			FundID: sess.FundID, ProposalID: sess.ProposalID, BorrowerMemberID: pay.BorrowerMemberID, SourceAccount: pay.SourceAccount,
			ReservedZat: sess.Reserved(), AmountZat: amountZat, FeeZat: feeZat, DueAt: pay.DueAt,
		})
		if err != nil {
			return fmt.Errorf("disburse loan of proposal %s: %w", sess.ProposalID, err)
		}
		return nil
	}
	if err := s.ledger.Settle(ctx, sess.FundID, settleKey(sess.ProposalID), pay.SourceAccount, sess.Reserved(), amountZat, feeZat); err != nil {
		return fmt.Errorf("settle proposal %s: %w", sess.ProposalID, err)
	}
	return nil
}

// release возвращает резерв на счёт, откуда он был взят.
func (s *Service) release(ctx context.Context, fundID, proposalID uuid.UUID, reservedZat int64) error {
	pay, err := s.proposals.Payment(ctx, proposalID)
	if err != nil {
		return fmt.Errorf("load payment of proposal %s: %w", proposalID, err)
	}
	if err := s.ledger.Release(ctx, fundID, releaseKey(proposalID), pay.SourceAccount, reservedZat); err != nil {
		return fmt.Errorf("release reserve of proposal %s: %w", proposalID, err)
	}
	return nil
}

// OnTxConfirmed применяет подтверждение транзакции сетью: платёж и фактическая комиссия
// списываются из резерва, неиспользованный остаток комиссии возвращается. Вызывается в той же
// транзакции БД, что сохраняет событие цепочки. Повтор и неизвестный txid ничего не меняют.
func (s *Service) OnTxConfirmed(ctx context.Context, fundID uuid.UUID, txid string, amountZat, feeZat int64) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		sess, found, err := s.settledSession(ctx, fundID, txid)
		if err != nil || !found {
			return err
		}
		switch sess.Outcome {
		case domain.OutcomeConfirmed:
			return nil
		case domain.OutcomeFailed:
			// Резерв уже возвращён по отказу: подтверждение после отказа расходится с учётом.
			// Деньги не двигаем, оставляем след для разбора.
			return s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "signing.outcome_conflict",
				map[string]any{"session_id": sess.ID, "proposal_id": sess.ProposalID, "txid": txid, "late": "tx_confirmed"})
		}
		// Сумма и комиссия берутся из цепочки (источник правды о сумме блокчейн), но сначала
		// сверяются с заявкой: расхождение это окончательная ошибка, повтор события её не исправит.
		if amountZat != sess.AmountZat || feeZat < 0 || feeZat > sess.MaxFeeZat {
			return fmt.Errorf("%w: proposal %s expects amount %d and fee up to %d, chain reports amount %d and fee %d",
				domain.ErrOutcomeMismatch, sess.ProposalID, sess.AmountZat, sess.MaxFeeZat, amountZat, feeZat)
		}
		pay, err := s.proposals.Payment(ctx, sess.ProposalID)
		if err != nil {
			return fmt.Errorf("load payment of proposal %s: %w", sess.ProposalID, err)
		}
		if err := s.settle(ctx, sess, pay, amountZat, feeZat); err != nil {
			return err
		}
		if ok, err := s.repo.SetOutcome(ctx, sess.ID, domain.OutcomeConfirmed, s.now()); err != nil || !ok {
			return err
		}
		if err := s.proposals.Advance(ctx, sess.ProposalID, []ProposalStatus{ProposalBroadcast}, ProposalConfirmed); err != nil {
			return err
		}
		// Выплата подтверждена: фонд закрывается в той же транзакции, что и расчёт.
		if pay.Kind == ProposalKindClosing {
			if err := s.closer.MarkClosed(ctx, fundID, sess.ProposalID); err != nil {
				return fmt.Errorf("close fund %s after payout %s: %w", fundID, sess.ProposalID, err)
			}
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "signing.tx_confirmed",
			map[string]any{"session_id": sess.ID, "proposal_id": sess.ProposalID, "txid": txid,
				"amount_zat": amountString(amountZat), "fee_zat": amountString(feeZat)}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "tx.confirmed", map[string]any{
			"proposal_id": sess.ProposalID, "txid": txid, "amount_zat": amountString(amountZat),
		}, nil)
	})
}

// OnTxFailed применяет отказ сети: резерв возвращается в свободные деньги, заявка становится
// failed. reason это код провайдера (rejected_by_network или expired). Отказ после подтверждения
// и повтор игнорируются.
func (s *Service) OnTxFailed(ctx context.Context, fundID uuid.UUID, txid string, reason string) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		sess, found, err := s.settledSession(ctx, fundID, txid)
		if err != nil || !found || sess.Outcome != "" {
			return err
		}
		if err := s.release(ctx, fundID, sess.ProposalID, sess.Reserved()); err != nil {
			return err
		}
		if ok, err := s.repo.SetOutcome(ctx, sess.ID, domain.OutcomeFailed, s.now()); err != nil || !ok {
			return err
		}
		if err := s.proposals.Advance(ctx, sess.ProposalID, []ProposalStatus{ProposalBroadcast}, ProposalFailed); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "signing.tx_failed",
			map[string]any{"session_id": sess.ID, "proposal_id": sess.ProposalID, "txid": txid, "reason": reason}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "tx.failed", map[string]any{
			"proposal_id": sess.ProposalID, "reason": chainFailureReason(reason),
		}, nil)
	})
}

// chainFailureReason переводит код провайдера в код события. Незнакомая причина после отправки
// это отказ сети.
func chainFailureReason(reason string) string {
	if reason == domain.EventExpired {
		return domain.EventExpired
	}
	return domain.EventRejectedByNetwork
}
