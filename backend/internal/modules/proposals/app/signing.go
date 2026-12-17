package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// SigningSigner это подписант новой сессии: участник, проголосовавший за, и его commitment.
type SigningSigner struct {
	MemberID   uuid.UUID
	Commitment []byte
}

type SigningStart struct {
	FundID     uuid.UUID
	ProposalID uuid.UUID
	Version    int32
	Recipient  string
	AmountZat  int64
	MaxFeeZat  int64
	// Outputs заданы у выплаты при закрытии вместо Recipient; AmountZat равна их сумме.
	Outputs []domain.Output
	Signers []SigningSigner
}

// Signing это то, что нужно от модуля подписи.
type Signing interface {
	// Start создаёт сессию подписи для одобренной заявки в её транзакции.
	Start(ctx context.Context, in SigningStart) error
	// Overview возвращает данные подписи для заявок. Идентификатор сессии получает только её подписант memberID.
	Overview(ctx context.Context, memberID uuid.UUID, proposalIDs []uuid.UUID) (map[uuid.UUID]domain.SigningInfo, error)
	// CommitmentUsed сообщает, использовал ли участник эти байты commitment в какой-либо сессии подписи.
	CommitmentUsed(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error)
}

// startSigning передаёт одобренную заявку модулю подписи. Подписанты это проголосовавшие за
// текущей версии: порог набран, голоса больше не принимаются, поэтому их ровно порог.
func (s *Service) startSigning(ctx context.Context, p domain.Proposal) error {
	approvals, err := s.repo.Approvals(ctx, p.ID, p.Version)
	if err != nil {
		return err
	}
	signers := make([]SigningSigner, 0, len(approvals))
	for _, a := range approvals {
		signers = append(signers, SigningSigner{MemberID: a.MemberID, Commitment: a.Commitment})
	}
	var outputs []domain.Output
	if p.Kind == domain.KindClosing {
		byProposal, err := s.repo.Outputs(ctx, []uuid.UUID{p.ID})
		if err != nil {
			return err
		}
		outputs = byProposal[p.ID]
	}
	err = s.signing.Start(ctx, SigningStart{
		FundID: p.FundID, ProposalID: p.ID, Version: p.Version, Recipient: p.Recipient,
		AmountZat: p.AmountZat, MaxFeeZat: p.MaxFeeZat, Outputs: outputs, Signers: signers,
	})
	if err != nil {
		return fmt.Errorf("start signing for proposal %s: %w", p.ID, err)
	}
	return nil
}

// Payment говорит модулю подписи, откуда платить по заявке и чем завершить платёж.
type Payment struct {
	Kind domain.Kind
	// SourcePotID это копилка, из которой взят резерв; nil для свободного остатка.
	SourcePotID *uuid.UUID
	// BorrowerMemberID задан у заявок kind=loan.
	BorrowerMemberID *uuid.UUID
	// DueAt это срок возврата займа из заявки kind=loan; nil, если не задан.
	DueAt *time.Time
}

// Payment возвращает условия исполнения заявки. Модуль подписи вызывает его при исходе платежа
// в своей транзакции под блокировкой фонда.
func (s *Service) Payment(ctx context.Context, id uuid.UUID) (Payment, error) {
	p, err := s.repo.Get(ctx, id, nil)
	if err != nil {
		return Payment{}, err
	}
	return Payment{Kind: p.Kind, SourcePotID: p.SourcePotID, BorrowerMemberID: p.BorrowerMemberID, DueAt: p.DueAt}, nil
}

// fillSigning дополняет заявки, дошедшие до подписи, данными сессии. Заявки без сессии
// (голосование, отмена, перенос в копилку) не запрашиваются.
func (s *Service) fillSigning(ctx context.Context, memberID uuid.UUID, items []domain.Proposal) error {
	var ids []uuid.UUID
	for _, p := range items {
		if p.Status.Signable() && p.Kind.Signed() {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	info, err := s.signing.Overview(ctx, memberID, ids)
	if err != nil {
		return fmt.Errorf("signing overview: %w", err)
	}
	for i := range items {
		items[i].Signing = info[items[i].ID]
	}
	return nil
}

// Advance переводит заявку по ветке подписи. Единственный путь в статусы signing, broadcast,
// confirmed и failed. Вызывается модулем подписи в его транзакции под блокировкой фонда.
// События tx.* публикует модуль подписи; здесь только proposal.approved, когда заявка
// возвращается к сбору подписей, чтобы подписанты узнали о новой сессии.
func (s *Service) Advance(ctx context.Context, id uuid.UUID, from []domain.Status, to domain.Status) error {
	p, err := s.repo.Get(ctx, id, nil)
	if err != nil {
		return err
	}
	if !slices.Contains(from, p.Status) || !domain.CanAdvance(p.Status, to) {
		return domain.ErrProposalState
	}
	action, event := "proposal."+string(to), ""
	if to == domain.Approved {
		action, event = "proposal.signing_restarted", "proposal.approved"
	}
	if err := s.transition(ctx, p, to, nil, action, event); err != nil {
		return err
	}
	if to != domain.Approved {
		s.notify(to)
	}
	return nil
}

// checkCommitmentFresh отклоняет commitment, который участник уже использовал в голосе любой
// заявки и версии или в сессии подписи.
func (s *Service) checkCommitmentFresh(ctx context.Context, memberID uuid.UUID, commitment []byte) error {
	voted, err := s.repo.CommitmentVoted(ctx, memberID, commitment)
	if err != nil {
		return err
	}
	if voted {
		return domain.ErrCommitmentReused
	}
	used, err := s.signing.CommitmentUsed(ctx, memberID, commitment)
	if err != nil {
		return fmt.Errorf("check commitment reuse: %w", err)
	}
	if used {
		return domain.ErrCommitmentReused
	}
	return nil
}

// CommitmentVoted сообщает, использовал ли участник эти байты commitment в каком-либо голосе.
// Модуль подписи спрашивает это, когда принимает свежий commitment для замены сессии.
func (s *Service) CommitmentVoted(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error) {
	return s.repo.CommitmentVoted(ctx, memberID, commitment)
}
