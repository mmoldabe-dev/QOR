package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Reconciliation это итог сверки одного фонда.
type Reconciliation struct {
	FundID uuid.UUID
	// LedgerZat это деньги фонда по ledger: свободные, резерв исходящих, копилки и гарантии.
	LedgerZat int64
	// HoldZat это резерв исходящих платежей (hold:outgoing).
	HoldZat int64
	// ChainZat это подтверждённый баланс кошелька плюс сдача исходящих транзакций в пути.
	ChainZat int64
	// DiffZat равен нулю, пока ChainZat лежит в допустимых пределах; иначе это расстояние до
	// ближайшей границы: больше нуля, если в цепочке денег больше, чем объясняет ledger, и
	// меньше нуля, если ledger обещает больше, чем есть в цепочке.
	DiffZat int64
}

// CheckFund сверяет ledger с блокчейном и ничего не исправляет.
//
// Ожидается ChainZat в диапазоне [LedgerZat - HoldZat, LedgerZat]:
//   - Пополнение попадает в ledger при подтверждении, а provider.Balance.Confirmed считает только
//     подтверждённые деньги, поэтому ожидаемые пополнения (PendingIncoming) в сверке не участвуют.
//   - Отправленная и ещё не подтверждённая транзакция уже вышла из Confirmed (её ноты потрачены,
//     сдача лежит в PendingChange), а ledger держит её сумму с комиссией в hold:outgoing до
//     подтверждения. Такая трата не превышает резерв, поэтому нижняя граница сдвинута на HoldZat.
//   - Границы не различают резерв, ещё не ушедший в сеть, и платёж в пути: расхождение меньше
//     резерва может быть скрыто, пока резерв существует. Это цена того, что сверка не зависит от
//     модуля подписи.
//
// Чтение ledger и провайдера не атомарно: пополнение, подтверждённое между ними, даёт краткое
// ложное расхождение, которое исчезает при следующей сверке. Алерт должен ждать несколько прогонов.
func (s *Service) CheckFund(ctx context.Context, fundID uuid.UUID) (Reconciliation, error) {
	accounts, err := s.Ledger.Balances(ctx, fundID)
	if err != nil {
		return Reconciliation{}, err
	}
	chain, err := s.Provider.Balance(ctx, fundID.String())
	if err != nil {
		return Reconciliation{}, fmt.Errorf("provider balance: %w", err)
	}
	result := Reconciliation{FundID: fundID, ChainZat: int64(chain.Confirmed + chain.PendingChange)}
	for _, account := range accounts {
		switch {
		case account.Code == accHold:
			result.HoldZat += account.Zat
			result.LedgerZat += account.Zat
		case account.Code == accAvailable,
			strings.HasPrefix(account.Code, accPotPrefix),
			strings.HasPrefix(account.Code, accGuaranteePrefix):
			result.LedgerZat += account.Zat
		}
	}
	switch low := result.LedgerZat - result.HoldZat; {
	case result.ChainZat < low:
		result.DiffZat = result.ChainZat - low
	case result.ChainZat > result.LedgerZat:
		result.DiffZat = result.ChainZat - result.LedgerZat
	}
	return result, nil
}

// Reconcile сверяет все фонды с кошельком. Сбой одного фонда не мешает остальным.
func (s *Service) Reconcile(ctx context.Context) error {
	funds, err := s.Repo.WalletFunds(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, fundID := range funds {
		result, err := s.CheckFund(ctx, fundID)
		if err != nil {
			errs = append(errs, fmt.Errorf("reconcile fund %s: %w", fundID, err))
			continue
		}
		if s.OnReconciled != nil {
			s.OnReconciled(fundID, result.DiffZat)
		}
		if result.DiffZat != 0 {
			s.Logger.WarnContext(ctx, "ledger and blockchain balances differ", "fund_id", fundID,
				"ledger_zat", result.LedgerZat, "hold_zat", result.HoldZat, "chain_zat", result.ChainZat, "diff_zat", result.DiffZat)
		}
	}
	return errors.Join(errs...)
}
