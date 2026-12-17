package services

import (
	"context"

	"github.com/google/uuid"

	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
)

// Стыки займов с гарантиями и списанием долга, добавленные на этапе 5.

func (a loansLedger) WriteOff(ctx context.Context, fundID uuid.UUID, key string, loanID uuid.UUID, amountZat int64) error {
	return a.ledger.WriteOff(ctx, fundID, key, ledgerdomain.LoanAccount(loanID), ledgerdomain.Zatoshi(amountZat))
}

func (a loansLedger) OpenGuaranteeAccount(ctx context.Context, fundID, guaranteeID uuid.UUID) error {
	return a.ledger.OpenAccount(ctx, fundID, ledgerdomain.GuaranteeAccount(guaranteeID))
}

func (a loansLedger) LockGuarantee(ctx context.Context, fundID uuid.UUID, key string, guaranteeID uuid.UUID, amountZat int64) error {
	return a.ledger.Transfer(ctx, fundID, key, ledgerdomain.AccAvailable, ledgerdomain.GuaranteeAccount(guaranteeID), ledgerdomain.Zatoshi(amountZat))
}

func (a loansLedger) UnlockGuarantee(ctx context.Context, fundID uuid.UUID, key string, guaranteeID uuid.UUID, amountZat int64) error {
	return a.ledger.Transfer(ctx, fundID, key, ledgerdomain.GuaranteeAccount(guaranteeID), ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(amountZat))
}

func (a loansLedger) FreeBalance(ctx context.Context, fundID uuid.UUID) (int64, error) {
	balance, err := a.ledger.Balance(ctx, fundID, ledgerdomain.AccAvailable)
	return int64(balance), err
}

// loansEquity заполняется в NewServices после создания службы вкладов: вклады считаются из данных
// займов, а займы спрашивают у вкладов свободную часть.
type loansEquity struct{ svc *equityapp.Service }

func (a *loansEquity) FreeEquity(ctx context.Context, fundID, memberID uuid.UUID) (int64, error) {
	return a.svc.FreeEquity(ctx, fundID, memberID)
}

// Info и WriteOff дополняют proposalLoans: списание долга решает голосование заявок.
func (a *proposalLoans) Info(ctx context.Context, fundID, loanID uuid.UUID) (proposalsapp.LoanInfo, error) {
	loan, err := a.svc.Find(ctx, fundID, loanID)
	if err != nil {
		return proposalsapp.LoanInfo{}, err
	}
	return proposalsapp.LoanInfo{Active: loan.Status == loans.Active, OutstandingZat: loan.Outstanding()}, nil
}

func (a *proposalLoans) WriteOff(ctx context.Context, fundID, proposalID, loanID uuid.UUID) error {
	return a.svc.WriteOff(ctx, loansapp.WriteOffInput{FundID: fundID, ProposalID: proposalID, LoanID: loanID})
}
