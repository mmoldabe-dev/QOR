package services

import (
	"context"

	"github.com/google/uuid"

	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	keygenpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/adapters/postgres"
	keygenapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
)

// NewKeygen собирает сценарии создания ключа. Кошелёк передаётся снаружи, чтобы тесты
// могли подменить провайдера регистрации.
func NewKeygen(s *Services, wallets keygenapp.Wallets) *keygenapp.Service {
	return keygenapp.NewService(keygenpg.NewRepository(s.DB), keygenMembers{s.Members}, keygenFunds{fundspg.NewRepository(s.DB)}, wallets, s.Audit, s.Outbox, s.DB)
}

type keygenMembers struct{ members *membershipapp.Service }

func (a keygenMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (keygenapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return keygenapp.Member{}, err
	}
	return keygenapp.Member{ID: m.ID, Role: string(m.Role)}, nil
}

func (a keygenMembers) Active(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]keygenapp.Member, error) {
	rows, err := a.members.ActiveByIDs(ctx, fundID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]keygenapp.Member, 0, len(rows))
	for _, m := range rows {
		out = append(out, keygenapp.Member{ID: m.ID, Role: string(m.Role)})
	}
	return out, nil
}

func (a keygenMembers) AssignSigners(ctx context.Context, fundID uuid.UUID, signers []keygenapp.Signer) error {
	assignments := make([]membershipapp.SignerAssignment, len(signers))
	for i, s := range signers {
		assignments[i] = membershipapp.SignerAssignment{MemberID: s.MemberID, Identifier: int32(s.FrostIdentifier)}
	}
	return a.members.AssignSigners(ctx, fundID, assignments)
}

type keygenFunds struct{ repo *fundspg.Repository }

func (a keygenFunds) Lock(ctx context.Context, fundID uuid.UUID) (keygenapp.Fund, error) {
	if _, err := a.repo.Lock(ctx, fundID); err != nil {
		return keygenapp.Fund{}, err
	}
	fund, err := a.repo.Get(ctx, fundID)
	if err != nil {
		return keygenapp.Fund{}, err
	}
	return keygenapp.Fund{Status: fund.Status, Threshold: fund.Threshold}, nil
}

func (a keygenFunds) Activate(ctx context.Context, fundID uuid.UUID) error {
	return a.repo.Activate(ctx, fundID)
}

// keygenWallets подключает регистрацию кошелька из модуля wallet к церемонии ключа.
type keygenWallets struct{ Wallet *walletapp.Service }

func (a keygenWallets) RegisterFundWallet(ctx context.Context, in keygenapp.RegisterWalletInput) error {
	signers := make([]walletapp.Signer, len(in.Signers))
	for i, s := range in.Signers {
		signers[i] = walletapp.Signer{MemberID: s.MemberID, FrostIdentifier: s.FrostIdentifier}
	}
	return a.Wallet.RegisterFundWallet(ctx, walletapp.RegisterWalletInput{
		FundID: in.FundID, GroupPublicPackage: in.GroupPublicPackage, Threshold: in.Threshold, Signers: signers,
	})
}
