package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
)

// View это сессия глазами одного подписанта. Чужие commitments и доли подписи сюда не попадают.
type View struct {
	ID              uuid.UUID
	ProposalID      uuid.UUID
	ProposalVersion int32
	Status          domain.Status
	SignerIDs       []uuid.UUID
	Deadline        time.Time
	Recipient       string
	AmountZat       int64
	MaxFeeZat       int64
	// Outputs заданы у платежа с несколькими выходами вместо Recipient.
	Outputs               []domain.Output
	MyCommitmentSubmitted bool
	MyShareSubmitted      bool
}

// PackageView это пакет для подписи в браузере.
type PackageView struct {
	SessionID           uuid.UUID
	ProposalID          uuid.UUID
	ProposalVersion     int32
	Deadline            time.Time
	Recipient           string
	AmountZat           int64
	MaxFeeZat           int64
	Outputs             []domain.Output
	FeeZat              int64
	VerificationPayload []byte
	Package             []byte
}

// Overview это данные подписи для карточки заявки.
type Overview struct {
	// SessionID виден только выбранному подписанту.
	SessionID *uuid.UUID
	// ExpiresAt показывается, пока подписи ещё собираются.
	ExpiresAt *time.Time
	Txid      *string
}

type SignerInput struct {
	MemberID   uuid.UUID
	Commitment []byte
}

type StartInput struct {
	FundID     uuid.UUID
	ProposalID uuid.UUID
	Version    int32
	// Recipient пуст, если платёж идёт несколькими выходами: AmountZat тогда равна их сумме.
	Recipient string
	AmountZat int64
	MaxFeeZat int64
	Outputs   []domain.Output
	// Signers это участники, проголосовавшие за, с commitments из голосования.
	Signers []SignerInput
}

// Start создаёт первую сессию для одобренной заявки. Вызывается в транзакции одобрения под
// блокировкой фонда. Commitments из голосования годятся для первой сессии: если они все есть,
// сессия сразу ждёт сборки пакета, иначе сначала собирает недостающие.
func (s *Service) Start(ctx context.Context, in StartInput) error {
	if len(in.Signers) < 2 {
		return fmt.Errorf("start signing for proposal %s: at least two signers are required", in.ProposalID)
	}
	if err := checkOutputs(in); err != nil {
		return fmt.Errorf("start signing for proposal %s: %w", in.ProposalID, err)
	}
	signers := make([]domain.Signer, 0, len(in.Signers))
	status := domain.PreparingPackage
	for _, g := range in.Signers {
		if len(g.Commitment) == 0 {
			status = domain.CollectingCommitments
		}
		signers = append(signers, domain.Signer{MemberID: g.MemberID, Commitment: g.Commitment})
	}
	// Запасной рубеж: голос с использованным commitment должен быть отклонён ещё при голосовании.
	for _, g := range in.Signers {
		if len(g.Commitment) == 0 {
			continue
		}
		used, err := s.repo.CommitmentUsedElsewhere(ctx, uuid.Nil, g.MemberID, g.Commitment)
		if err != nil {
			return err
		}
		if used {
			return domain.ErrInvalidCommitment
		}
	}
	id, err := s.repo.Insert(ctx, NewSession{
		FundID: in.FundID, ProposalID: in.ProposalID, ProposalVersion: in.Version, Attempt: 1, Status: status,
		Recipient: in.Recipient, AmountZat: in.AmountZat, MaxFeeZat: in.MaxFeeZat, Outputs: in.Outputs,
		TTL: s.opts.SessionTTL, Signers: signers,
	}, s.now())
	if err != nil {
		return err
	}
	return s.audit.Record(ctx, auditChain(in.FundID), &in.FundID, nil, "signing.session_started",
		map[string]any{"session_id": id, "proposal_id": in.ProposalID, "attempt": 1})
}

// checkOutputs проверяет, что платёж либо идёт одному получателю, либо несколькими выходами, сумма которых
// равна сумме сессии: по ней проводится ledger, а сеть сверяется при подтверждении.
func checkOutputs(in StartInput) error {
	if len(in.Outputs) == 0 {
		if in.Recipient == "" {
			return errors.New("recipient is required")
		}
		return nil
	}
	if in.Recipient != "" {
		return errors.New("recipient and outputs are mutually exclusive")
	}
	var total int64
	for _, o := range in.Outputs {
		if o.Address == "" || o.AmountZat <= 0 || total > math.MaxInt64-o.AmountZat {
			return errors.New("outputs must have an address and a positive amount")
		}
		total += o.AmountZat
	}
	if total != in.AmountZat {
		return fmt.Errorf("outputs add up to %d, session amount is %d", total, in.AmountZat)
	}
	return nil
}

// access находит сессию и проверяет доступ. Не участник фонда получает 404, участник фонда
// вне набора подписантов этой сессии 403.
func (s *Service) access(ctx context.Context, fundID, actor, sessionID uuid.UUID) (domain.Session, domain.Signer, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Session{}, domain.Signer{}, err
	}
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return domain.Session{}, domain.Signer{}, err
	}
	signer, ok := sess.Signer(member.ID)
	if !ok {
		return domain.Session{}, domain.Signer{}, domain.ErrNotSigner
	}
	return sess, signer, nil
}

func (s *Service) view(sess domain.Session, me domain.Signer, now time.Time) View {
	return View{
		ID: sess.ID, ProposalID: sess.ProposalID, ProposalVersion: sess.ProposalVersion, Status: sess.EffectiveStatus(now),
		SignerIDs: sess.SignerIDs(), Deadline: sess.Deadline, Recipient: sess.Recipient, AmountZat: sess.AmountZat,
		MaxFeeZat: sess.MaxFeeZat, Outputs: sess.Outputs, MyCommitmentSubmitted: len(me.Commitment) > 0, MyShareSubmitted: len(me.Share) > 0,
	}
}

// Get возвращает сессию выбранному подписанту.
func (s *Service) Get(ctx context.Context, actor, sessionID uuid.UUID) (View, error) {
	fundID, err := s.repo.FundID(ctx, sessionID)
	if err != nil {
		return View{}, err
	}
	sess, me, err := s.access(ctx, fundID, actor, sessionID)
	if err != nil {
		return View{}, err
	}
	return s.view(sess, me, s.now()), nil
}

// SubmitCommitment принимает свежий commitment для сессии, ждущей commitments. Принятый
// commitment неизменяем; тот же commitment повторно принимается как успех.
func (s *Service) SubmitCommitment(ctx context.Context, actor, sessionID uuid.UUID, commitment []byte) (View, error) {
	if err := domain.ValidateCommitment(commitment); err != nil {
		return View{}, err
	}
	fundID, err := s.repo.FundID(ctx, sessionID)
	if err != nil {
		return View{}, err
	}
	var view View
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, fundID); err != nil {
			return err
		}
		sess, me, err := s.access(ctx, fundID, actor, sessionID)
		if err != nil {
			return err
		}
		// Срок решается по часам БД под блокировкой фонда: так отмена по сроку и приём подписи
		// не могут оба выиграть, даже если часы экземпляров приложения расходятся.
		now, err := s.repo.DBNow(ctx)
		if err != nil {
			return err
		}
		switch sess.EffectiveStatus(now) {
		case domain.CollectingCommitments, domain.PreparingPackage, domain.CollectingShares:
		default:
			return domain.ErrSessionClosed
		}
		// Если фаза commitments позади, у каждого подписанта он уже есть: принять можно только повтор.
		if len(me.Commitment) > 0 {
			if !bytes.Equal(me.Commitment, commitment) {
				return domain.ErrCommitmentSubmitted
			}
			view = s.view(sess, me, now)
			return nil
		}
		// Nonces под одним commitment нельзя использовать дважды: повтор из другой сессии или голоса раскрыл бы долю ключа.
		used, err := s.commitmentReused(ctx, sess.ID, me.MemberID, commitment)
		if err != nil {
			return err
		}
		if used {
			return domain.ErrInvalidCommitment
		}
		if ok, err := s.repo.SetCommitment(ctx, sess.ID, me.MemberID, commitment, now); err != nil || !ok {
			if err == nil {
				err = domain.ErrCommitmentSubmitted
			}
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "signing.commitment_submitted",
			map[string]any{"session_id": sess.ID, "proposal_id": sess.ProposalID, "member_id": me.MemberID}); err != nil {
			return err
		}
		missing, _, err := s.repo.Missing(ctx, sess.ID)
		if err != nil {
			return err
		}
		if missing == 0 {
			if _, err := s.repo.Move(ctx, sess.ID, []domain.Status{domain.CollectingCommitments}, domain.PreparingPackage, "", now); err != nil {
				return err
			}
		}
		view, err = s.reload(ctx, sess.ID, me.MemberID, now)
		return err
	})
	return view, err
}

// GetPackage отдаёт пакет подписи, пока сессия собирает доли.
func (s *Service) GetPackage(ctx context.Context, actor, sessionID uuid.UUID) (PackageView, error) {
	fundID, err := s.repo.FundID(ctx, sessionID)
	if err != nil {
		return PackageView{}, err
	}
	sess, _, err := s.access(ctx, fundID, actor, sessionID)
	if err != nil {
		return PackageView{}, err
	}
	switch sess.EffectiveStatus(s.now()) {
	case domain.CollectingCommitments, domain.PreparingPackage:
		return PackageView{}, domain.ErrRoundNotReady
	case domain.CollectingShares:
	default:
		return PackageView{}, domain.ErrSessionClosed
	}
	return PackageView{
		SessionID: sess.ID, ProposalID: sess.ProposalID, ProposalVersion: sess.ProposalVersion, Deadline: sess.Deadline,
		Recipient: sess.Recipient, AmountZat: sess.AmountZat, MaxFeeZat: sess.MaxFeeZat, Outputs: sess.Outputs, FeeZat: sess.Package.FeeZat,
		VerificationPayload: sess.Package.VerificationPayload, Package: sess.Package.Data,
	}, nil
}

// SubmitShare принимает долю подписи. Доля неизменяема, повтор той же доли принимается как успех.
// Когда доли собраны у всех, сессия переходит в broadcasting: отправку в сеть выполняет Process.
func (s *Service) SubmitShare(ctx context.Context, actor, sessionID uuid.UUID, share []byte) (View, error) {
	if err := domain.ValidateShare(share); err != nil {
		return View{}, err
	}
	fundID, err := s.repo.FundID(ctx, sessionID)
	if err != nil {
		return View{}, err
	}
	var view View
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, fundID); err != nil {
			return err
		}
		sess, me, err := s.access(ctx, fundID, actor, sessionID)
		if err != nil {
			return err
		}
		now, err := s.repo.DBNow(ctx)
		if err != nil {
			return err
		}
		switch sess.EffectiveStatus(now) {
		case domain.CollectingCommitments, domain.PreparingPackage:
			return domain.ErrRoundNotReady
		case domain.CollectingShares:
		case domain.Broadcasting, domain.Broadcast:
			// Повтор запроса, который пришёл после того, как последняя доля уже запустила отправку.
			if len(me.Share) == 0 || !bytes.Equal(me.Share, share) {
				return domain.ErrSessionClosed
			}
			view = s.view(sess, me, now)
			return nil
		default:
			return domain.ErrSessionClosed
		}
		if len(me.Share) > 0 {
			if !bytes.Equal(me.Share, share) {
				return domain.ErrShareSubmitted
			}
			view = s.view(sess, me, now)
			return nil
		}
		if ok, err := s.repo.SetShare(ctx, sess.ID, me.MemberID, share, now); err != nil || !ok {
			if err == nil {
				err = domain.ErrShareSubmitted
			}
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "signing.share_submitted",
			map[string]any{"session_id": sess.ID, "proposal_id": sess.ProposalID, "member_id": me.MemberID}); err != nil {
			return err
		}
		_, missing, err := s.repo.Missing(ctx, sess.ID)
		if err != nil {
			return err
		}
		if missing == 0 {
			if _, err := s.repo.Move(ctx, sess.ID, []domain.Status{domain.CollectingShares}, domain.Broadcasting, "", now); err != nil {
				return err
			}
		}
		view, err = s.reload(ctx, sess.ID, me.MemberID, now)
		return err
	})
	return view, err
}

func (s *Service) reload(ctx context.Context, sessionID, memberID uuid.UUID, now time.Time) (View, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return View{}, err
	}
	me, _ := sess.Signer(memberID)
	return s.view(sess, me, now), nil
}

// Overview возвращает данные подписи для заявок: последнюю сессию каждой. Заявки без сессий в
// результате отсутствуют.
func (s *Service) Overview(ctx context.Context, memberID uuid.UUID, proposalIDs []uuid.UUID) (map[uuid.UUID]Overview, error) {
	rows, err := s.repo.LatestSessions(ctx, memberID, proposalIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Overview, len(rows))
	for _, r := range rows {
		var o Overview
		if r.IsSigner {
			id := r.SessionID
			o.SessionID = &id
		}
		if r.Status.BeforeBroadcast() {
			deadline := r.Deadline
			o.ExpiresAt = &deadline
		}
		if r.Txid != "" {
			txid := r.Txid
			o.Txid = &txid
		}
		out[r.ProposalID] = o
	}
	return out, nil
}

// CommitmentUsed сообщает, использовал ли участник эти байты commitment в какой-либо сессии
// подписи. Модуль заявок спрашивает это при голосовании: повтор nonces под другим сообщением
// раскрывает долю ключа.
func (s *Service) CommitmentUsed(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error) {
	return s.repo.CommitmentUsedElsewhere(ctx, uuid.Nil, memberID, commitment)
}

// commitmentReused проверяет commitment для сессии: он не должен встречаться ни в других сессиях
// участника, ни в его голосах.
func (s *Service) commitmentReused(ctx context.Context, sessionID, memberID uuid.UUID, commitment []byte) (bool, error) {
	used, err := s.repo.CommitmentUsedElsewhere(ctx, sessionID, memberID, commitment)
	if err != nil || used {
		return used, err
	}
	return s.proposals.CommitmentVoted(ctx, memberID, commitment)
}
