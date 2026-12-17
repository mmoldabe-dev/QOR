package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// Адаптеры переводят порты модуля заявок в вызовы соседних модулей. Модули друг друга
// не импортируют, поэтому стыки собраны здесь.

type proposalMembers struct{ members *membershipapp.Service }

func (a proposalMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (proposalsapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return proposalsapp.Member{}, err
	}
	return proposalsapp.Member{ID: m.ID, Role: string(m.Role), IsSigner: m.IsSigner()}, nil
}

func (a proposalMembers) SignerCount(ctx context.Context, fundID uuid.UUID) (int32, error) {
	return a.members.SignerCount(ctx, fundID)
}

type proposalFunds struct{ repo *fundspg.Repository }

func (a proposalFunds) Info(ctx context.Context, fundID uuid.UUID) (proposalsapp.Fund, error) {
	fund, err := a.repo.Get(ctx, fundID)
	if err != nil {
		return proposalsapp.Fund{}, err
	}
	return proposalsapp.Fund{Status: fund.Status, Threshold: fund.Threshold}, nil
}

func (a proposalFunds) Lock(ctx context.Context, fundID uuid.UUID) (proposalsapp.Fund, error) {
	if _, err := a.repo.Lock(ctx, fundID); err != nil {
		return proposalsapp.Fund{}, err
	}
	return a.Info(ctx, fundID)
}

type proposalLedger struct{ ledger *ledgerapp.Service }

func (a proposalLedger) Reserve(ctx context.Context, fundID uuid.UUID, key string, potID *uuid.UUID, amountZat int64) error {
	source := ledgerdomain.AccAvailable
	if potID != nil {
		source = ledgerdomain.PotAccount(*potID)
	}
	err := a.ledger.Reserve(ctx, fundID, key, source, ledgerdomain.Zatoshi(amountZat))
	if errors.Is(err, ledgerdomain.ErrInsufficientFunds) {
		return proposalsapp.ErrInsufficientFunds
	}
	return err
}

type proposalWallet struct{ provider walletdomain.PaymentProvider }

func (a proposalWallet) ValidateAddress(ctx context.Context, address string) error {
	err := a.provider.ValidateAddress(ctx, address)
	if errors.Is(err, walletdomain.ErrInvalidAddress) {
		return proposals.ErrInvalidRecipient
	}
	if err != nil {
		return fmt.Errorf("payment provider: %w", err)
	}
	return nil
}
