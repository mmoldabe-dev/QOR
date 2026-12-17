package services

import (
	"context"
	"errors"

	"github.com/google/uuid"

	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
)

// Стыки заявок с копилками и займами, добавленные на этапе 4.

func (a proposalMembers) IsActive(ctx context.Context, fundID, memberID uuid.UUID) (bool, error) {
	active, err := a.members.ActiveByIDs(ctx, fundID, []uuid.UUID{memberID})
	return len(active) == 1, err
}

func (a proposalLedger) Transfer(ctx context.Context, fundID uuid.UUID, key string, potID uuid.UUID, direction proposals.Direction, amountZat int64) error {
	from, to := ledgerdomain.AccAvailable, ledgerdomain.PotAccount(potID)
	if direction == proposals.FromPot {
		from, to = to, from
	}
	err := a.ledger.Transfer(ctx, fundID, key, from, to, ledgerdomain.Zatoshi(amountZat))
	if errors.Is(err, ledgerdomain.ErrInsufficientFunds) {
		return proposalsapp.ErrInsufficientFunds
	}
	return err
}

// proposalPots и proposalLoans заполняются в NewServices после создания служб копилок и займов:
// те зависят от заявок, а заявки от них.
type proposalPots struct{ svc *potsapp.Service }

func (a *proposalPots) Require(ctx context.Context, fundID, potID uuid.UUID) (proposalsapp.Pot, error) {
	pot, err := a.svc.Require(ctx, fundID, potID)
	if err != nil {
		return proposalsapp.Pot{}, err
	}
	return proposalsapp.Pot{ID: pot.ID, Status: string(pot.Status)}, nil
}

type proposalLoans struct{ svc *loansapp.Service }

func (a *proposalLoans) LoanIDs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return a.svc.LoanIDs(ctx, proposalIDs)
}

// signingLoans передаёт подтверждённую заявку kind=loan модулю займов.
type signingLoans struct{ svc *loansapp.Service }

func (a *signingLoans) Disburse(ctx context.Context, in signingapp.Disbursement) error {
	return a.svc.Disburse(ctx, loansapp.DisburseInput{
		FundID: in.FundID, ProposalID: in.ProposalID, BorrowerMemberID: in.BorrowerMemberID, SourceAccount: in.SourceAccount,
		ReservedZat: in.ReservedZat, AmountZat: in.AmountZat, FeeZat: in.FeeZat, DueAt: in.DueAt,
	})
}

func (a *signingProposals) Payment(ctx context.Context, proposalID uuid.UUID) (signingapp.ProposalPayment, error) {
	p, err := a.svc.Payment(ctx, proposalID)
	if err != nil {
		return signingapp.ProposalPayment{}, err
	}
	payment := signingapp.ProposalPayment{Kind: signingapp.ProposalKind(p.Kind), SourceAccount: ledgerdomain.AccAvailable, DueAt: p.DueAt}
	if p.SourcePotID != nil {
		payment.SourceAccount = ledgerdomain.PotAccount(*p.SourcePotID)
	}
	if p.BorrowerMemberID != nil {
		payment.BorrowerMemberID = *p.BorrowerMemberID
	}
	return payment, nil
}
