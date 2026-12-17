// Package app содержит сценарии заявок: создание, изменение, отмена, голосование.
// Любое изменение идёт под блокировкой строки фонда: голос, отмена и резерв денег
// выстраиваются в очередь, а победитель гонки определён однозначно.
package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	StatusFundActive  = "active"
	StatusFundClosing = "closing"
	// PotActive это статус копилки, в которую ещё можно переносить деньги и из которой можно платить.
	PotActive = "active"

	dueBatch = 100
)

// ErrInsufficientFunds возвращает Ledger, когда на счёте-источнике меньше нужной суммы.
var ErrInsufficientFunds = errors.New("insufficient funds")

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Page struct {
	Items      []domain.Proposal
	NextCursor *Cursor
}

type Due struct {
	ID     uuid.UUID
	FundID uuid.UUID
}

type Repository interface {
	Insert(ctx context.Context, fundID, authorMemberID uuid.UUID, terms domain.Terms, expiresAt time.Time) (uuid.UUID, error)
	// FundID возвращает apperr.ErrNotFound, если заявки нет.
	FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	// Get возвращает заявку с подсчётом голосов; viewer задаёт, чей голос показать в MyDecision.
	Get(ctx context.Context, id uuid.UUID, viewer *uuid.UUID) (domain.Proposal, error)
	List(ctx context.Context, fundID uuid.UUID, viewer uuid.UUID, after *Cursor, limit int32) ([]domain.Proposal, error)
	SetStatus(ctx context.Context, id uuid.UUID, status domain.Status) error
	UpdateTerms(ctx context.Context, id uuid.UUID, terms domain.Terms) error
	// InsertVote возвращает domain.ErrVoteAlreadyCast при повторном голосе той же версии.
	InsertVote(ctx context.Context, proposalID uuid.UUID, version int32, memberID uuid.UUID, decision domain.Decision, commitment []byte) error
	ListDue(ctx context.Context, limit int32) ([]Due, error)
	FundsWithInsufficient(ctx context.Context) ([]uuid.UUID, error)
	InsufficientIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error)
	// Approvals возвращает голоса за текущей версии с commitments, от ранних к поздним.
	Approvals(ctx context.Context, proposalID uuid.UUID, version int32) ([]domain.Approval, error)
	// CommitmentVoted сообщает, использовал ли участник эти байты commitment в каком-либо голосе.
	CommitmentVoted(ctx context.Context, memberID uuid.UUID, commitment []byte) (bool, error)
	// HasOpenForPot сообщает, есть ли заявка в статусе voting, insufficient_funds, approved, signing
	// или broadcast, которая переносит деньги в копилку или резервирует их из неё.
	HasOpenForPot(ctx context.Context, fundID, potID uuid.UUID) (bool, error)
	// HasOpenLoanWriteOff сообщает, идёт ли голосование о списании долга по займу.
	HasOpenLoanWriteOff(ctx context.Context, fundID, loanID uuid.UUID) (bool, error)
	// OpenDeadlines возвращает сроки голосования открытых заявок фонда в [from, to) для календаря.
	OpenDeadlines(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]Deadline, error)
	// InsertOutputs сохраняет выходы заявки kind=closing в порядке слайса.
	InsertOutputs(ctx context.Context, proposalID, fundID uuid.UUID, outputs []domain.Output) error
	// Outputs возвращает выходы заявок по их идентификаторам; у заявок без выходов записи в ответе нет.
	Outputs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID][]domain.Output, error)
	// HasOpenClosing сообщает, есть ли выплата при закрытии на голосовании, в ожидании денег или в подписи.
	HasOpenClosing(ctx context.Context, fundID uuid.UUID) (bool, error)
	// HasInFlight сообщает, есть ли заявка (кроме выплаты при закрытии) в статусе approved, signing или broadcast.
	HasInFlight(ctx context.Context, fundID uuid.UUID) (bool, error)
	// OpenIDs возвращает заявки фонда в статусах voting и insufficient_funds от старых к новым.
	OpenIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error)
	// HasInFlightLoan сообщает, есть ли заявка kind=loan в статусе approved, signing или broadcast.
	HasInFlightLoan(ctx context.Context, fundID uuid.UUID) (bool, error)
}

type Member struct {
	ID       uuid.UUID
	Role     string
	IsSigner bool
}

// Members это то, что нужно от модуля участников.
type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
	SignerCount(ctx context.Context, fundID uuid.UUID) (int32, error)
	// IsActive сообщает, что memberID это действующий участник фонда.
	IsActive(ctx context.Context, fundID, memberID uuid.UUID) (bool, error)
}

type Fund struct {
	Status    string
	Threshold int32
}

type Funds interface {
	Info(ctx context.Context, fundID uuid.UUID) (Fund, error)
	// Lock берёт блокировку строки фонда до конца транзакции.
	Lock(ctx context.Context, fundID uuid.UUID) (Fund, error)
}

type Ledger interface {
	// Reserve идемпотентен по ключу и возвращает ErrInsufficientFunds, если денег не хватает.
	// potID задаёт копилку-источник; nil означает свободный остаток фонда.
	Reserve(ctx context.Context, fundID uuid.UUID, key string, potID *uuid.UUID, amountZat int64) error
	// Transfer переносит деньги между свободным остатком и копилкой; идемпотентен по ключу и
	// возвращает ErrInsufficientFunds, если на счёте, откуда берутся деньги, их не хватает.
	Transfer(ctx context.Context, fundID uuid.UUID, key string, potID uuid.UUID, direction domain.Direction, amountZat int64) error
}

type Pot struct {
	ID     uuid.UUID
	Status string
}

// Pots это то, что нужно от модуля копилок.
type Pots interface {
	// Require возвращает apperr.ErrNotFound, если копилки нет в этом фонде.
	Require(ctx context.Context, fundID, potID uuid.UUID) (Pot, error)
}

// Loans это то, что нужно от модуля займов.
type Loans interface {
	// LoanIDs возвращает id займа по id заявки; заявок без займа в результате нет.
	LoanIDs(ctx context.Context, proposalIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	// Info возвращает состояние займа фонда или apperr.ErrNotFound, если такого займа в фонде нет.
	Info(ctx context.Context, fundID, loanID uuid.UUID) (LoanInfo, error)
	// WriteOff списывает остаток долга займа по решению заявки proposalID. Идемпотентен по заявке.
	WriteOff(ctx context.Context, fundID, proposalID, loanID uuid.UUID) error
}

// LoanInfo это то, что нужно знать о займе, чтобы голосовать за списание его долга.
type LoanInfo struct {
	Active         bool
	OutstandingZat int64
}

// Wallet проверяет адрес получателя. Неверный адрес это domain.ErrInvalidRecipient,
// недоступность провайдера любая другая ошибка.
type Wallet interface {
	ValidateAddress(ctx context.Context, address string) error
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Events interface {
	Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo    Repository
	members Members
	funds   Funds
	ledger  Ledger
	wallet  Wallet
	signing Signing
	pots    Pots
	loans   Loans
	audit   Auditor
	events  Events
	tx      Tx
	now     func() time.Time
	// OnTransition вызывается после фиксации нового статуса, для метрик.
	OnTransition func(status domain.Status)
}

func NewService(repo Repository, members Members, funds Funds, ledger Ledger, wallet Wallet, signing Signing, pots Pots, loans Loans,
	audit Auditor, events Events, tx Tx) *Service {
	return &Service{
		repo: repo, members: members, funds: funds, ledger: ledger, wallet: wallet, signing: signing, pots: pots, loans: loans,
		audit: audit, events: events, tx: tx, now: time.Now,
	}
}

type CreateInput struct {
	Terms     domain.Terms
	ExpiresAt time.Time
}

// UpdateInput: пустые поля не меняются.
type UpdateInput struct {
	Version   int32
	AmountZat *int64
	MaxFeeZat *int64
	Recipient *string
	Purpose   *string
}

type VoteInput struct {
	Version    int32
	Decision   domain.Decision
	Commitment []byte
}

func reserveKey(id uuid.UUID) string { return "proposal:" + id.String() + ":reserve" }

// Перенос в копилку и обратно проводится один раз на заявку: ключ делает повтор безопасным.
func transferKey(id uuid.UUID) string { return "proposal:" + id.String() + ":transfer" }

func canPropose(role string) bool { return role == "owner" || role == "admin" || role == "member" }

func (s *Service) Create(ctx context.Context, actor, fundID uuid.UUID, in CreateInput) (domain.Proposal, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Proposal{}, err
	}
	if !canPropose(member.Role) {
		return domain.Proposal{}, apperr.ErrForbidden
	}
	terms := in.Terms
	if terms.Kind == "" {
		terms.Kind = domain.KindSpend
	}
	purpose, err := domain.NormalizePurpose(terms.Purpose)
	if err != nil {
		return domain.Proposal{}, err
	}
	terms.Purpose = purpose
	if err := terms.Validate(); err != nil {
		return domain.Proposal{}, err
	}
	if err := domain.ValidateAmounts(terms.AmountZat, terms.MaxFeeZat); err != nil {
		return domain.Proposal{}, err
	}
	if err := domain.ValidateExpiry(in.ExpiresAt, s.now()); err != nil {
		return domain.Proposal{}, err
	}
	if err := domain.ValidateDueAt(terms.DueAt, s.now()); err != nil {
		return domain.Proposal{}, err
	}
	// Адрес проверяется до транзакции: внешний вызов не должен держать блокировку фонда.
	if terms.Kind.Signed() {
		if err := s.checkRecipient(ctx, terms.Recipient); err != nil {
			return domain.Proposal{}, err
		}
	}

	var id uuid.UUID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if !acceptsKind(fund.Status, terms.Kind) {
			return domain.ErrFundState
		}
		// Автор мог выйти из фонда, пока шла проверка.
		if member, err = s.members.Require(ctx, fundID, actor); err != nil {
			return err
		}
		if !canPropose(member.Role) {
			return apperr.ErrForbidden
		}
		// Копилка и заёмщик проверяются под блокировкой фонда: закрыть копилку или выйти из фонда
		// можно только между нашими транзакциями.
		if err := s.bindKind(ctx, fundID, member, &terms); err != nil {
			return err
		}
		if id, err = s.repo.Insert(ctx, fundID, member.ID, terms, in.ExpiresAt); err != nil {
			return err
		}
		p, err := s.repo.Get(ctx, id, &member.ID)
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "proposal.created", auditTerms(p)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "proposal.created", map[string]any{
			"proposal_id": p.ID, "version": p.Version, "amount_zat": strconv.FormatInt(p.AmountZat, 10),
			"purpose": p.Purpose, "author_member_id": p.AuthorMemberID,
		}, nil)
	})
	if err != nil {
		return domain.Proposal{}, err
	}
	s.notify(domain.Voting)
	return s.Get(ctx, actor, id)
}

// bindKind проверяет ссылки, которых требует вид заявки, и дополняет условия: получатель
// возмещения всегда автор.
func (s *Service) bindKind(ctx context.Context, fundID uuid.UUID, author Member, t *domain.Terms) error {
	switch t.Kind {
	case domain.KindSpend:
		if t.SourcePotID != nil {
			return s.requireActivePot(ctx, fundID, *t.SourcePotID)
		}
	case domain.KindPotTransfer:
		return s.requireActivePot(ctx, fundID, *t.PotID)
	case domain.KindLoan:
		active, err := s.members.IsActive(ctx, fundID, *t.BorrowerMemberID)
		if err != nil {
			return err
		}
		if !active {
			return apperr.Invalid("borrower_member_id is not an active member of the fund")
		}
	case domain.KindLoanWriteOff:
		return s.checkWriteOff(ctx, fundID, *t)
	case domain.KindReimbursement:
		if t.PayeeMemberID != nil && *t.PayeeMemberID != author.ID {
			return apperr.Invalid("payee_member_id must be the author of the proposal")
		}
		payee := author.ID
		t.PayeeMemberID = &payee
	}
	return nil
}

func (s *Service) requireActivePot(ctx context.Context, fundID, potID uuid.UUID) error {
	pot, err := s.pots.Require(ctx, fundID, potID)
	if err != nil {
		return err
	}
	if pot.Status != PotActive {
		return domain.ErrPotClosed
	}
	return nil
}

func (s *Service) Get(ctx context.Context, actor, id uuid.UUID) (domain.Proposal, error) {
	fundID, err := s.repo.FundID(ctx, id)
	if err != nil {
		return domain.Proposal{}, err
	}
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Proposal{}, err
	}
	p, err := s.repo.Get(ctx, id, &member.ID)
	if err != nil {
		return domain.Proposal{}, err
	}
	if err := s.fillRoster(ctx, &p); err != nil {
		return domain.Proposal{}, err
	}
	// Срез из одной заявки: fillSigning и fillLoans заполняют элементы по месту.
	items := []domain.Proposal{p}
	if err := s.fillSigning(ctx, member.ID, items); err != nil {
		return domain.Proposal{}, err
	}
	if err := s.fillLoans(ctx, items); err != nil {
		return domain.Proposal{}, err
	}
	if err := s.fillOutputs(ctx, items); err != nil {
		return domain.Proposal{}, err
	}
	return items[0], nil
}

func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (Page, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.repo.List(ctx, fundID, member.ID, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	if len(page.Items) == 0 {
		return page, nil
	}
	fund, err := s.funds.Info(ctx, fundID)
	if err != nil {
		return Page{}, err
	}
	eligible, err := s.members.SignerCount(ctx, fundID)
	if err != nil {
		return Page{}, err
	}
	for i := range page.Items {
		page.Items[i].Votes.Eligible, page.Items[i].Votes.Threshold = eligible, fund.Threshold
	}
	if err := s.fillSigning(ctx, member.ID, page.Items); err != nil {
		return Page{}, err
	}
	if err := s.fillLoans(ctx, page.Items); err != nil {
		return Page{}, err
	}
	if err := s.fillOutputs(ctx, page.Items); err != nil {
		return Page{}, err
	}
	return page, nil
}

// Update меняет условия заявки. Только автор, пока заявка открыта. Изменение условий
// повышает версию и сбрасывает голоса: за новые условия голосуют заново. Поля вида (копилка,
// направление, заёмщик, получатель возмещения) не меняются никогда.
func (s *Service) Update(ctx context.Context, actor, id uuid.UUID, in UpdateInput) (domain.Proposal, error) {
	if in.AmountZat == nil && in.MaxFeeZat == nil && in.Recipient == nil && in.Purpose == nil {
		return domain.Proposal{}, apperr.Invalid("nothing to update")
	}
	if in.Purpose != nil {
		purpose, err := domain.NormalizePurpose(*in.Purpose)
		if err != nil {
			return domain.Proposal{}, err
		}
		in.Purpose = &purpose
	}
	current, err := s.repo.Get(ctx, id, nil)
	if err != nil {
		return domain.Proposal{}, err
	}
	fundID := current.FundID
	// Выходы выплаты при закрытии заморожены: вместо правки создаётся новая выплата.
	if current.Kind == domain.KindClosing {
		return domain.Proposal{}, apperr.Invalid("a closing payout cannot be edited")
	}
	// У заявок без платежа нет ни получателя, ни комиссии: их нечего менять.
	if !current.Kind.Signed() && (in.MaxFeeZat != nil || in.Recipient != nil) {
		return domain.Proposal{}, apperr.Invalid("max_fee_zat and recipient are not allowed for " + string(current.Kind))
	}
	// Сумма списания равна остатку долга на момент создания и не редактируется: нужна новая заявка.
	if current.Kind == domain.KindLoanWriteOff && in.AmountZat != nil {
		return domain.Proposal{}, apperr.Invalid("amount_zat is not allowed for " + string(current.Kind))
	}
	if in.Recipient != nil {
		if err := s.checkRecipient(ctx, *in.Recipient); err != nil {
			return domain.Proposal{}, err
		}
	}

	changed := false
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		p, err := s.repo.Get(ctx, id, nil)
		if err != nil {
			return err
		}
		if p.AuthorMemberID != member.ID {
			return domain.ErrNotAuthor
		}
		if p.Version != in.Version {
			return domain.ErrProposalChanged
		}
		if !p.Status.Open() || !p.ExpiresAt.After(s.now()) {
			return domain.ErrProposalState
		}
		if fund.Status != StatusFundActive {
			return domain.ErrFundState
		}
		terms := p.Terms()
		next := terms
		if in.AmountZat != nil {
			next.AmountZat = *in.AmountZat
		}
		if in.MaxFeeZat != nil {
			next.MaxFeeZat = *in.MaxFeeZat
		}
		if in.Recipient != nil {
			next.Recipient = *in.Recipient
		}
		if in.Purpose != nil {
			next.Purpose = *in.Purpose
		}
		if err := domain.ValidateAmounts(next.AmountZat, next.MaxFeeZat); err != nil {
			return err
		}
		if next.SameEditable(terms) {
			return nil
		}
		if err := s.repo.UpdateTerms(ctx, id, next); err != nil {
			return err
		}
		changed = true
		p.Version++
		p.AmountZat, p.MaxFeeZat, p.Recipient, p.Purpose = next.AmountZat, next.MaxFeeZat, next.Recipient, next.Purpose
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "proposal.updated", auditTerms(p)); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "proposal.updated", map[string]any{
			"proposal_id": p.ID, "version": p.Version, "amount_zat": strconv.FormatInt(p.AmountZat, 10), "purpose": p.Purpose,
		}, nil)
	})
	if err != nil {
		return domain.Proposal{}, err
	}
	if changed {
		s.notify(domain.Voting)
	}
	return s.Get(ctx, actor, id)
}

// Cancel отменяет заявку. Только автор до одобрения. Если одобрение уже прошло, отмена
// получает конфликт, а резерв остаётся: деньги к этому моменту уже закреплены за платежом.
func (s *Service) Cancel(ctx context.Context, actor, id uuid.UUID, version int32) (domain.Proposal, error) {
	fundID, err := s.repo.FundID(ctx, id)
	if err != nil {
		return domain.Proposal{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		p, err := s.repo.Get(ctx, id, nil)
		if err != nil {
			return err
		}
		if p.AuthorMemberID != member.ID {
			return domain.ErrNotAuthor
		}
		if p.Version != version {
			return domain.ErrProposalChanged
		}
		if !p.Status.Open() {
			return domain.ErrProposalState
		}
		return s.transition(ctx, p, domain.Cancelled, &actor, "proposal.cancelled", "proposal.cancelled")
	})
	if err != nil {
		return domain.Proposal{}, err
	}
	s.notify(domain.Cancelled)
	return s.Get(ctx, actor, id)
}

// Vote принимает голос. По достижении порога деньги резервируются (или переносятся в копилку)
// в том же коммите.
func (s *Service) Vote(ctx context.Context, actor, id uuid.UUID, in VoteInput) (domain.Proposal, error) {
	if !in.Decision.Valid() || (in.Decision == domain.Approve) != (len(in.Commitment) > 0) {
		return domain.Proposal{}, domain.ErrInvalidCommit
	}
	fundID, err := s.repo.FundID(ctx, id)
	if err != nil {
		return domain.Proposal{}, err
	}

	var final domain.Status
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		if !member.IsSigner {
			return domain.ErrNotSigner
		}
		p, err := s.repo.Get(ctx, id, &member.ID)
		if err != nil {
			return err
		}
		if p.Version != in.Version {
			return domain.ErrProposalChanged
		}
		if p.Votes.MyDecision != nil {
			return domain.ErrVoteAlreadyCast
		}
		if p.Status != domain.Voting || !p.ExpiresAt.After(s.now()) {
			return domain.ErrProposalState
		}
		if !acceptsKind(fund.Status, p.Kind) {
			return domain.ErrFundState
		}
		var commitment []byte
		if in.Decision == domain.Approve {
			commitment = in.Commitment
			// Те же nonces под другим сообщением раскрывают долю ключа: commitment годится один раз за
			// всё время. Отклоняется только этот голос, остальные голосующие не затронуты.
			if err := s.checkCommitmentFresh(ctx, member.ID, commitment); err != nil {
				return err
			}
		}
		if err := s.repo.InsertVote(ctx, id, p.Version, member.ID, in.Decision, commitment); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "vote.cast",
			map[string]any{"proposal_id": id, "member_id": member.ID, "decision": in.Decision, "proposal_version": p.Version}); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, fundID, "vote.cast", map[string]any{
			"proposal_id": id, "member_id": member.ID, "decision": in.Decision, "proposal_version": p.Version,
		}, nil); err != nil {
			return err
		}

		if in.Decision == domain.Approve {
			p.Votes.Approvals++
		} else {
			p.Votes.Rejections++
		}
		eligible, err := s.members.SignerCount(ctx, fundID)
		if err != nil {
			return err
		}
		switch domain.Tally(p.Votes.Approvals, p.Votes.Rejections, eligible, fund.Threshold) {
		case domain.Reached:
			final, err = s.approve(ctx, p, &actor)
		case domain.Unreachable:
			final = domain.Rejected
			err = s.transition(ctx, p, domain.Rejected, &actor, "proposal.rejected", "proposal.rejected")
		}
		return err
	})
	if err != nil {
		return domain.Proposal{}, err
	}
	if final != "" {
		s.notify(final)
	}
	return s.Get(ctx, actor, id)
}

// approve исполняет одобренную заявку: платёжные виды резервируют деньги под подпись, перенос в
// копилку и списание долга проводятся сразу.
func (s *Service) approve(ctx context.Context, p domain.Proposal, actor *uuid.UUID) (domain.Status, error) {
	switch {
	case p.Kind == domain.KindLoanWriteOff:
		return s.writeOff(ctx, p, actor)
	case !p.Kind.Signed():
		return s.transferToPot(ctx, p, actor)
	}
	return s.reserve(ctx, p, actor)
}

// reserve резервирует сумму с максимальной комиссией. Нехватка денег не отменяет голоса:
// заявка уходит в insufficient_funds и ждёт пополнения.
func (s *Service) reserve(ctx context.Context, p domain.Proposal, actor *uuid.UUID) (domain.Status, error) {
	err := s.ledger.Reserve(ctx, p.FundID, reserveKey(p.ID), p.SourcePotID, p.Reserved())
	switch {
	case err == nil:
		if err := s.transition(ctx, p, domain.Approved, actor, "proposal.approved", "proposal.approved"); err != nil {
			return "", err
		}
		return domain.Approved, s.startSigning(ctx, p)
	case errors.Is(err, ErrInsufficientFunds):
		return s.awaitFunds(ctx, p, actor)
	}
	return "", fmt.Errorf("reserve proposal %s: %w", p.ID, err)
}

// transferToPot переносит деньги между свободным остатком и копилкой и сразу подтверждает заявку:
// подпись не нужна, деньги не покидают фонд. Нехватка денег ведёт себя как у расхода.
func (s *Service) transferToPot(ctx context.Context, p domain.Proposal, actor *uuid.UUID) (domain.Status, error) {
	err := s.ledger.Transfer(ctx, p.FundID, transferKey(p.ID), *p.PotID, p.Direction, p.AmountZat)
	switch {
	case err == nil:
		pot, err := s.pots.Require(ctx, p.FundID, *p.PotID)
		if err != nil {
			return "", fmt.Errorf("load pot %s of proposal %s: %w", *p.PotID, p.ID, err)
		}
		if err := s.transition(ctx, p, domain.Confirmed, actor, "proposal.approved", "proposal.approved"); err != nil {
			return "", err
		}
		fundID := p.FundID
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, actor, "pot.transferred", map[string]any{
			"proposal_id": p.ID, "pot_id": pot.ID, "direction": p.Direction, "amount_zat": strconv.FormatInt(p.AmountZat, 10),
		}); err != nil {
			return "", err
		}
		err = s.events.Publish(ctx, fundID, "pot.updated", map[string]any{"pot_id": pot.ID, "status": pot.Status}, nil)
		return domain.Confirmed, err
	case errors.Is(err, ErrInsufficientFunds):
		return s.awaitFunds(ctx, p, actor)
	}
	return "", fmt.Errorf("transfer for proposal %s: %w", p.ID, err)
}

// awaitFunds переводит заявку в insufficient_funds; повтор для уже ждущей заявки ничего не пишет.
func (s *Service) awaitFunds(ctx context.Context, p domain.Proposal, actor *uuid.UUID) (domain.Status, error) {
	if p.Status == domain.InsufficientFunds {
		return domain.InsufficientFunds, nil
	}
	return domain.InsufficientFunds, s.transition(ctx, p, domain.InsufficientFunds, actor, "proposal.insufficient_funds", "")
}

// transition меняет статус, пишет аудит и, если задан eventType, событие.
func (s *Service) transition(ctx context.Context, p domain.Proposal, status domain.Status, actor *uuid.UUID, action, eventType string) error {
	if err := s.repo.SetStatus(ctx, p.ID, status); err != nil {
		return err
	}
	fundID := p.FundID
	if err := s.audit.Record(ctx, auditChain(fundID), &fundID, actor, action, map[string]any{"proposal_id": p.ID, "version": p.Version}); err != nil {
		return err
	}
	if eventType == "" {
		return nil
	}
	return s.events.Publish(ctx, fundID, eventType, map[string]any{
		"proposal_id": p.ID, "amount_zat": strconv.FormatInt(p.AmountZat, 10), "purpose": p.Purpose,
	}, nil)
}

// ExpireDue закрывает заявки, у которых вышел срок голосования.
func (s *Service) ExpireDue(ctx context.Context) error {
	var errs []error
	for {
		due, err := s.repo.ListDue(ctx, dueBatch)
		if err != nil {
			return err
		}
		expired := 0
		for _, d := range due {
			ok, err := s.expireOne(ctx, d)
			if err != nil {
				errs = append(errs, fmt.Errorf("expire proposal %s: %w", d.ID, err))
				continue
			}
			if ok {
				expired++
			}
		}
		// Заявки с ошибкой остаются в выборке, поэтому выходим, если за круг ничего не закрыто.
		if len(due) < dueBatch || expired == 0 {
			return errors.Join(errs...)
		}
	}
}

func (s *Service) expireOne(ctx context.Context, d Due) (bool, error) {
	done := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, d.FundID); err != nil {
			return err
		}
		p, err := s.repo.Get(ctx, d.ID, nil)
		if err != nil {
			return err
		}
		// Пока ждали блокировку, заявку могли одобрить, отменить или продлить изменением.
		if !p.Status.Open() || p.ExpiresAt.After(s.now()) {
			return nil
		}
		done = true
		return s.transition(ctx, p, domain.Expired, nil, "proposal.expired", "proposal.expired")
	})
	if err == nil && done {
		s.notify(domain.Expired)
	}
	return done, err
}

// RetryInsufficient повторяет резерв или перенос для заявок, ждавших денег. Вызывается по таймеру и
// после поступления денег. Заявки обрабатываются от старых к новым.
func (s *Service) RetryInsufficient(ctx context.Context) error {
	funds, err := s.repo.FundsWithInsufficient(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, fundID := range funds {
		if err := s.retryFund(ctx, fundID); err != nil {
			errs = append(errs, fmt.Errorf("retry fund %s: %w", fundID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) retryFund(ctx context.Context, fundID uuid.UUID) error {
	var approved []domain.Status
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		approved = approved[:0]
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		ids, err := s.repo.InsufficientIDs(ctx, fundID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			p, err := s.repo.Get(ctx, id, nil)
			if err != nil {
				return err
			}
			if p.Status != domain.InsufficientFunds || !p.ExpiresAt.After(s.now()) {
				continue
			}
			status, err := s.approve(ctx, p, nil)
			if err != nil {
				return err
			}
			if status != domain.InsufficientFunds {
				approved = append(approved, status)
			}
		}
		return nil
	})
	if err == nil {
		for _, status := range approved {
			s.notify(status)
		}
	}
	return err
}

// HasOpenForPot сообщает, есть ли незавершённая заявка, связанная с копилкой. Модуль копилок
// спрашивает это под блокировкой фонда перед закрытием копилки.
func (s *Service) HasOpenForPot(ctx context.Context, fundID, potID uuid.UUID) (bool, error) {
	return s.repo.HasOpenForPot(ctx, fundID, potID)
}

func (s *Service) checkRecipient(ctx context.Context, address string) error {
	err := s.wallet.ValidateAddress(ctx, address)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrInvalidRecipient):
		return domain.ErrInvalidRecipient
	}
	return fmt.Errorf("validate recipient: %w", err)
}

// fillRoster дополняет сводку голосов числом голосующих и порогом фонда.
func (s *Service) fillRoster(ctx context.Context, p *domain.Proposal) error {
	fund, err := s.funds.Info(ctx, p.FundID)
	if err != nil {
		return err
	}
	eligible, err := s.members.SignerCount(ctx, p.FundID)
	if err != nil {
		return err
	}
	p.Votes.Eligible, p.Votes.Threshold = eligible, fund.Threshold
	return nil
}

// fillLoans дополняет подтверждённые заявки kind=loan идентификатором займа.
func (s *Service) fillLoans(ctx context.Context, items []domain.Proposal) error {
	var ids []uuid.UUID
	for _, p := range items {
		if p.Kind == domain.KindLoan && p.Status == domain.Confirmed {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	loanIDs, err := s.loans.LoanIDs(ctx, ids)
	if err != nil {
		return fmt.Errorf("loan ids: %w", err)
	}
	for i := range items {
		if id, ok := loanIDs[items[i].ID]; ok {
			items[i].LoanID = &id
		}
	}
	return nil
}

func (s *Service) notify(status domain.Status) {
	if s.OnTransition != nil {
		s.OnTransition(status)
	}
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func auditTerms(p domain.Proposal) map[string]any {
	terms := map[string]any{
		"proposal_id": p.ID, "version": p.Version, "kind": p.Kind, "amount_zat": strconv.FormatInt(p.AmountZat, 10), "purpose": p.Purpose,
	}
	if p.Kind.Signed() {
		terms["max_fee_zat"] = strconv.FormatInt(p.MaxFeeZat, 10)
	}
	if p.Kind.Signed() && p.Kind != domain.KindClosing {
		terms["recipient"] = p.Recipient
	}
	if p.Kind == domain.KindClosing {
		// Адреса выплат в журнал не пишем: достаточно участника и суммы.
		outputs := make([]map[string]string, 0, len(p.Outputs))
		for _, o := range p.Outputs {
			outputs = append(outputs, map[string]string{"member_id": o.MemberID.String(), "amount_zat": strconv.FormatInt(o.AmountZat, 10)})
		}
		terms["outputs"] = outputs
	}
	for name, id := range map[string]*uuid.UUID{
		"pot_id": p.PotID, "source_pot_id": p.SourcePotID, "borrower_member_id": p.BorrowerMemberID, "payee_member_id": p.PayeeMemberID,
		"loan_id": p.LoanID,
	} {
		if id != nil {
			terms[name] = *id
		}
	}
	if p.Direction != "" {
		terms["direction"] = p.Direction
	}
	if p.DueAt != nil {
		terms["due_at"] = p.DueAt.UTC().Format(time.RFC3339)
	}
	return terms
}
