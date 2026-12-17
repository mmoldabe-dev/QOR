package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	closingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	signing "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// Стыки модуля закрытия фонда. Копилки и займы подходят под его порты без переходника.

type closingFunds struct {
	repo  *fundspg.Repository
	funds *fundsapp.Service
}

func (a closingFunds) Lock(ctx context.Context, fundID uuid.UUID) (closingapp.Fund, error) {
	if _, err := a.repo.Lock(ctx, fundID); err != nil {
		return closingapp.Fund{}, err
	}
	return a.Info(ctx, fundID)
}

func (a closingFunds) Info(ctx context.Context, fundID uuid.UUID) (closingapp.Fund, error) {
	fund, err := a.repo.Get(ctx, fundID)
	if err != nil {
		return closingapp.Fund{}, err
	}
	return closingapp.Fund{Type: string(fund.Type), Status: fund.Status, EndsAt: fund.EndsAt}, nil
}

func (a closingFunds) BeginClosing(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID, initiatedBy string) error {
	return a.funds.BeginClosing(ctx, fundID, actor, initiatedBy)
}

func (a closingFunds) MarkClosed(ctx context.Context, fundID, payoutProposalID uuid.UUID) error {
	return a.funds.MarkClosed(ctx, fundID, payoutProposalID)
}

func (a closingFunds) CloseWithoutPayout(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID) error {
	return a.funds.CloseWithoutPayout(ctx, fundID, actor)
}

func (a closingFunds) Ended(ctx context.Context, after uuid.UUID, limit int32) ([]uuid.UUID, error) {
	return a.funds.Ended(ctx, after, limit)
}

type closingMembers struct{ members *membershipapp.Service }

func (a closingMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (closingapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return closingapp.Member{}, err
	}
	return closingapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

type closingEquity struct{ equity *equityapp.Service }

func (a closingEquity) Contributions(ctx context.Context, fundID uuid.UUID) ([]closingapp.Contribution, error) {
	rows, err := a.equity.Contributions(ctx, fundID)
	if err != nil {
		return nil, err
	}
	out := make([]closingapp.Contribution, len(rows))
	for i, c := range rows {
		out[i] = closingapp.Contribution{MemberID: c.MemberID, NetZat: c.NetZat}
	}
	return out, nil
}

type closingLedger struct{ ledger *ledgerapp.Service }

func (a closingLedger) Available(ctx context.Context, fundID uuid.UUID) (int64, error) {
	balance, err := a.ledger.Balance(ctx, fundID, ledgerdomain.AccAvailable)
	return int64(balance), err
}

// closingProposals передаёт модулю закрытия заявки. Отмена открытых заявок, проверки и метрики подходят
// под порт без переходника, нужно только создание выплаты.
type closingProposals struct{ *proposalsapp.Service }

func (a closingProposals) CreateClosing(ctx context.Context, actor, fundID uuid.UUID, in closingapp.ProposalInput) (uuid.UUID, error) {
	outputs := make([]proposals.Output, len(in.Outputs))
	for i, o := range in.Outputs {
		outputs[i] = proposals.Output{MemberID: o.MemberID, Address: o.Address, AmountZat: o.AmountZat}
	}
	p, err := a.Service.CreateClosing(ctx, actor, fundID, proposalsapp.ClosingInput{MaxFeeZat: in.MaxFeeZat, ExpiresAt: in.ExpiresAt, Outputs: outputs})
	return p.ID, err
}

type closingWallet struct{ provider walletdomain.PaymentProvider }

func (a closingWallet) ValidateAddress(ctx context.Context, address string) error {
	err := a.provider.ValidateAddress(ctx, address)
	if errors.Is(err, walletdomain.ErrInvalidAddress) {
		return closing.ErrInvalidAddress
	}
	if err != nil {
		return fmt.Errorf("payment provider: %w", err)
	}
	return nil
}

// Выплата при закрытии идёт в подпись несколькими выходами.

func signingOutputs(outputs []proposals.Output) []signing.Output {
	out := make([]signing.Output, len(outputs))
	for i, o := range outputs {
		out[i] = signing.Output{MemberID: o.MemberID, Address: o.Address, AmountZat: o.AmountZat}
	}
	return out
}

func providerOutputs(outputs []signing.Output) []walletdomain.Output {
	out := make([]walletdomain.Output, len(outputs))
	for i, o := range outputs {
		out[i] = walletdomain.Output{Address: o.Address, Amount: walletdomain.Zatoshi(o.AmountZat)}
	}
	return out
}

// signingCloser передаёт модулю закрытия подтверждённую выплату: он решает, закрывать ли фонд. Ссылка
// заполняется в NewServices, потому что служба закрытия создаётся после службы подписи.
type signingCloser struct{ svc *closingapp.Service }

func (a *signingCloser) MarkClosed(ctx context.Context, fundID, payoutProposalID uuid.UUID) error {
	return a.svc.FinishPayout(ctx, fundID, payoutProposalID)
}

var _ signingapp.FundCloser = (*signingCloser)(nil)
