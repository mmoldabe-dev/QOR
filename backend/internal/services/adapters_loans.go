package services

import (
	"context"
	"errors"

	"github.com/google/uuid"

	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// Адаптеры переводят порты модуля займов в вызовы соседних модулей.

type loansMembers struct{ members *membershipapp.Service }

func (a loansMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (loansapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return loansapp.Member{}, err
	}
	return loansapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

// loansLedger знает имена счетов ledger: модуль займов оперирует только id займа.
type loansLedger struct{ ledger *ledgerapp.Service }

func (a loansLedger) OpenLoanAccount(ctx context.Context, fundID, loanID uuid.UUID) error {
	return a.ledger.OpenAccount(ctx, fundID, ledgerdomain.LoanAccount(loanID))
}

func (a loansLedger) SettleToLoan(ctx context.Context, fundID uuid.UUID, key, source string, loanID uuid.UUID, reservedZat, amountZat, feeZat int64) error {
	return a.ledger.SettleToAsset(ctx, fundID, key, source, ledgerdomain.LoanAccount(loanID),
		ledgerdomain.Zatoshi(reservedZat), ledgerdomain.Zatoshi(amountZat), ledgerdomain.Zatoshi(feeZat))
}

func (a loansLedger) ApplyRepayment(ctx context.Context, fundID uuid.UUID, key string, loanID uuid.UUID, amountZat int64) error {
	return a.ledger.ApplyRepayment(ctx, fundID, key, ledgerdomain.LoanAccount(loanID), ledgerdomain.Zatoshi(amountZat))
}

type loansWallet struct{ wallet *walletapp.Service }

func (a loansWallet) MemberDeposit(ctx context.Context, fundID, memberID uuid.UUID, txid string, outputIndex int32) (loansapp.Deposit, error) {
	// Индекс выхода проверен модулем займов: он не отрицательный.
	deposit, err := a.wallet.FindMemberDeposit(ctx, fundID, memberID, txid, uint32(outputIndex))
	switch {
	case errors.Is(err, apperr.ErrNotFound):
		return loansapp.Deposit{}, loans.ErrDepositNotFound
	case errors.Is(err, walletdomain.ErrDepositNotOwned):
		return loansapp.Deposit{}, loans.ErrDepositNotFromBorrower
	case err != nil:
		return loansapp.Deposit{}, err
	}
	return loansapp.Deposit{AmountZat: deposit.AmountZat, Confirmed: deposit.Confirmed}, nil
}
