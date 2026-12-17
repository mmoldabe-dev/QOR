package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	signing "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// Адаптеры стыка заявок и подписи: модули друг друга не импортируют.

type signingMembers struct{ members *membershipapp.Service }

func (a signingMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (signingapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return signingapp.Member{}, err
	}
	return signingapp.Member{ID: m.ID}, nil
}

type signingLedger struct{ ledger *ledgerapp.Service }

func (a signingLedger) Release(ctx context.Context, fundID uuid.UUID, key, source string, reservedZat int64) error {
	return a.ledger.Release(ctx, fundID, key, source, ledgerdomain.Zatoshi(reservedZat))
}

func (a signingLedger) Settle(ctx context.Context, fundID uuid.UUID, key, source string, reservedZat, amountZat, feeZat int64) error {
	return a.ledger.Settle(ctx, fundID, key, source, ledgerdomain.Zatoshi(reservedZat), ledgerdomain.Zatoshi(amountZat), ledgerdomain.Zatoshi(feeZat))
}

// signingProposals двигает статус заявки. Служба заявок появляется после службы подписи
// (они ссылаются друг на друга), поэтому ссылка заполняется в NewServices.
type signingProposals struct{ svc *proposalsapp.Service }

func (a *signingProposals) Advance(ctx context.Context, proposalID uuid.UUID, from []signingapp.ProposalStatus, to signingapp.ProposalStatus) error {
	statuses := make([]proposals.Status, 0, len(from))
	for _, status := range from {
		statuses = append(statuses, proposals.Status(status))
	}
	return a.svc.Advance(ctx, proposalID, statuses, proposals.Status(to))
}

func (a *signingProposals) CommitmentVoted(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error) {
	return a.svc.CommitmentVoted(ctx, memberID, commitment)
}

// proposalSigning передаёт заявкам сессии подписи.
type proposalSigning struct{ signing *signingapp.Service }

func (a proposalSigning) Start(ctx context.Context, in proposalsapp.SigningStart) error {
	signers := make([]signingapp.SignerInput, 0, len(in.Signers))
	for _, s := range in.Signers {
		signers = append(signers, signingapp.SignerInput{MemberID: s.MemberID, Commitment: s.Commitment})
	}
	return a.signing.Start(ctx, signingapp.StartInput{
		FundID: in.FundID, ProposalID: in.ProposalID, Version: in.Version, Recipient: in.Recipient,
		AmountZat: in.AmountZat, MaxFeeZat: in.MaxFeeZat, Signers: signers,
	})
}

func (a proposalSigning) Overview(ctx context.Context, memberID uuid.UUID, proposalIDs []uuid.UUID) (map[uuid.UUID]proposals.SigningInfo, error) {
	overview, err := a.signing.Overview(ctx, memberID, proposalIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]proposals.SigningInfo, len(overview))
	for id, o := range overview {
		out[id] = proposals.SigningInfo{SessionID: o.SessionID, ExpiresAt: o.ExpiresAt, Txid: o.Txid}
	}
	return out, nil
}

// signingProvider переводит порт PaymentProvider в узкий порт подписи и его ошибки в
// ошибки подписи. Неизвестные ошибки проходят как есть и считаются временными.
type signingProvider struct{ provider walletdomain.PaymentProvider }

func (a signingProvider) BuildSigningPackage(ctx context.Context, req signingapp.BuildRequest) (signing.Package, error) {
	commitments := make([]walletdomain.SignerCommitment, 0, len(req.Commitments))
	for _, c := range req.Commitments {
		commitments = append(commitments, walletdomain.SignerCommitment{MemberID: c.MemberID, Data: c.Data})
	}
	pkg, err := a.provider.BuildSigningPackage(ctx, walletdomain.BuildSigningPackageRequest{
		RequestID: req.RequestID, FundID: req.FundID,
		Outputs:     []walletdomain.Output{{Address: req.Recipient, Amount: walletdomain.Zatoshi(req.AmountZat)}},
		Commitments: commitments, MaxFee: walletdomain.Zatoshi(req.MaxFeeZat),
	})
	if err != nil {
		return signing.Package{}, signingProviderError(err)
	}
	return signing.Package{
		ID: pkg.PackageID, Data: pkg.Data, VerificationPayload: pkg.VerificationPayload,
		FeeZat: int64(pkg.Fee), ExpiryHeight: pkg.ExpiryHeight,
	}, nil
}

func (a signingProvider) CancelSigningPackage(ctx context.Context, fundID, packageID string) error {
	return signingProviderError(a.provider.CancelSigningPackage(ctx, fundID, packageID))
}

func (a signingProvider) AggregateAndBroadcast(ctx context.Context, req signingapp.AggregateRequest) (string, error) {
	shares := make([]walletdomain.SignatureShare, 0, len(req.Shares))
	for _, s := range req.Shares {
		shares = append(shares, walletdomain.SignatureShare{MemberID: s.MemberID, Data: s.Data})
	}
	result, err := a.provider.AggregateAndBroadcast(ctx, walletdomain.AggregateRequest{
		RequestID: req.RequestID, FundID: req.FundID, PackageID: req.PackageID, Shares: shares,
	})
	if err != nil {
		return "", signingProviderError(err)
	}
	return result.TxID, nil
}

func (a signingProvider) TransactionStatus(ctx context.Context, txid string) (signingapp.TxStatus, error) {
	status, err := a.provider.TransactionStatus(ctx, txid)
	if err != nil {
		return signingapp.TxStatus{}, signingProviderError(err)
	}
	return signingapp.TxStatus{State: signingapp.TxState(status.State), FailureReason: string(status.FailureReason)}, nil
}

func signingProviderError(err error) error {
	if err == nil {
		return nil
	}
	for _, m := range []struct{ from, to error }{
		{walletdomain.ErrFeeLimitExceeded, signingapp.ErrFeeLimitExceeded},
		{walletdomain.ErrInsufficientFunds, signingapp.ErrInsufficientFunds},
		{walletdomain.ErrInvalidAddress, signingapp.ErrInvalidAddress},
		{walletdomain.ErrInvalidInput, signingapp.ErrInvalidInput},
		{walletdomain.ErrInvalidShare, signingapp.ErrInvalidShare},
		{walletdomain.ErrNotFound, signingapp.ErrNotFound},
		{walletdomain.ErrConflict, signingapp.ErrConflict},
	} {
		if errors.Is(err, m.from) {
			return fmt.Errorf("%w: %w", m.to, err)
		}
	}
	return fmt.Errorf("payment provider: %w", err)
}

func (a proposalSigning) CommitmentUsed(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error) {
	return a.signing.CommitmentUsed(ctx, memberID, commitment)
}
