package services

import (
	"context"

	"github.com/google/uuid"

	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
)

// Адаптеры переводят порты модуля кошелька в вызовы соседних модулей.

type walletMembers struct{ members *membershipapp.Service }

func (a walletMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (walletapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return walletapp.Member{}, err
	}
	return walletapp.Member{ID: m.ID}, nil
}

type walletLedger struct{ ledger *ledgerapp.Service }

func (a walletLedger) Deposit(ctx context.Context, fundID uuid.UUID, key string, amountZat int64) error {
	return a.ledger.Deposit(ctx, fundID, key, ledgerdomain.Zatoshi(amountZat))
}

func (a walletLedger) Balances(ctx context.Context, fundID uuid.UUID) ([]walletapp.AccountBalance, error) {
	balances, err := a.ledger.Balances(ctx, fundID)
	if err != nil {
		return nil, err
	}
	out := make([]walletapp.AccountBalance, 0, len(balances))
	for _, b := range balances {
		out = append(out, walletapp.AccountBalance{Code: b.Code, Zat: int64(b.Balance)})
	}
	return out, nil
}
