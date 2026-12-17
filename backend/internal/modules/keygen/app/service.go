// Package app содержит сценарии DKG: запуск церемонии, три раунда, регистрация кошелька.
// Любое изменение идёт под блокировкой строки фонда: два последних отправителя раунда
// выстраиваются в очередь, и переход состояния и событие случаются ровно один раз.
package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	StatusFundKeygen = "keygen"

	maintainBatch = 100
)

type Due struct {
	ID     uuid.UUID
	FundID uuid.UUID
}

type Repository interface {
	// Insert создаёт церемонию с участниками; идентификатор участника это его позиция в memberIDs, с 1.
	// domain.ErrRoundClosed, если у фонда уже есть действующая церемония.
	Insert(ctx context.Context, fundID, creator uuid.UUID, threshold int32, expiresAt time.Time, memberIDs []uuid.UUID) (uuid.UUID, error)
	// FundID, Get и Live возвращают apperr.ErrNotFound, если церемонии нет.
	FundID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	Get(ctx context.Context, id uuid.UUID) (domain.Session, error)
	Live(ctx context.Context, fundID uuid.UUID) (domain.Session, error)
	Received(ctx context.Context, sessionID, recipient uuid.UUID) ([]domain.Envelope, error)
	// SubmitRound1, SubmitRound2 и SubmitFinalize возвращают domain.ErrRoundClosed при повторной отправке.
	SubmitRound1(ctx context.Context, sessionID, memberID uuid.UUID, publicPackage, transportKey []byte) error
	SubmitRound2(ctx context.Context, sessionID, sender uuid.UUID, packages []domain.Envelope) error
	SubmitFinalize(ctx context.Context, sessionID, memberID uuid.UUID, groupPackage []byte) error
	// AgreedPackage возвращает пакет, уже подтверждённый кем-то из участников, или nil.
	AgreedPackage(ctx context.Context, sessionID uuid.UUID) ([]byte, error)
	GroupPackage(ctx context.Context, sessionID uuid.UUID) ([]byte, error)
	// Transition меняет статус только из from, иначе domain.ErrRoundClosed.
	// groupPackage сохраняется при переходе, если не nil.
	Transition(ctx context.Context, id uuid.UUID, from, to domain.Status, groupPackage []byte) error
	ListDue(ctx context.Context, now time.Time, limit int32) ([]Due, error)
	ListRegistering(ctx context.Context, limit int32) ([]Due, error)
}

type Member struct {
	ID   uuid.UUID
	Role string
}

// Signer связывает участника с его FROST-идентификатором.
type Signer struct {
	MemberID        uuid.UUID
	FrostIdentifier uint32
}

// Members это то, что нужно от модуля участников.
type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
	// Active возвращает действующих участников фонда из списка; выбывшие в ответ не попадают.
	Active(ctx context.Context, fundID uuid.UUID, ids []uuid.UUID) ([]Member, error)
	// AssignSigners выдаёт участникам FROST-идентификаторы.
	AssignSigners(ctx context.Context, fundID uuid.UUID, signers []Signer) error
}

type Fund struct {
	Status    string
	Threshold int32
}

type Funds interface {
	// Lock берёт блокировку строки фонда до конца транзакции.
	Lock(ctx context.Context, fundID uuid.UUID) (Fund, error)
	// Activate переводит фонд из keygen в active.
	Activate(ctx context.Context, fundID uuid.UUID) error
}

type RegisterWalletInput struct {
	FundID uuid.UUID
	// GroupPublicPackage содержит ключ просмотра: не логировать.
	GroupPublicPackage []byte
	Threshold          int32
	Signers            []Signer
}

// Wallets регистрирует кошелёк фонда. Вызов идемпотентен по фонду: повтор с тем же пакетом
// возвращает nil, другой пакет это apperr с кодом keygen_result_conflict. Конфликт и ошибки
// проверки это окончательный отказ, остальные ошибки (недоступность, таймаут) повторяются позже.
type Wallets interface {
	RegisterFundWallet(ctx context.Context, in RegisterWalletInput) error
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
	wallets Wallets
	audit   Auditor
	events  Events
	tx      Tx
	now     func() time.Time
}

func NewService(repo Repository, members Members, funds Funds, wallets Wallets, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, funds: funds, wallets: wallets, audit: audit, events: events, tx: tx, now: time.Now}
}

type Round1Input struct {
	PublicPackage      []byte
	TransportPublicKey []byte
}

// FinalizeResult: при ResultConflict церемония уже помечена failed и зафиксирована, а вызывающий
// обязан ответить ошибкой domain.ErrResultConflict. Ошибкой это вернуть нельзя: откат
// транзакции (в том числе идемпотентности) унёс бы и отметку о провале.
type FinalizeResult struct {
	View           domain.View
	ResultConflict bool
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

// Start запускает церемонию. Только владелец, фонд в статусе keygen, без другой действующей церемонии.
func (s *Service) Start(ctx context.Context, actor, fundID uuid.UUID, memberIDs []uuid.UUID) (domain.View, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.View{}, err
	}
	if member.Role != "owner" {
		return domain.View{}, apperr.ErrForbidden
	}

	var id uuid.UUID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if fund.Status != StatusFundKeygen {
			return domain.ErrRoundClosed
		}
		if member, err = s.members.Require(ctx, fundID, actor); err != nil {
			return err
		}
		if member.Role != "owner" {
			return apperr.ErrForbidden
		}
		if err := domain.ValidateRoster(memberIDs, member.ID, fund.Threshold); err != nil {
			return err
		}
		active, err := s.members.Active(ctx, fundID, memberIDs)
		if err != nil {
			return err
		}
		if len(active) != len(memberIDs) {
			return domain.ErrInvalidRoster
		}
		for _, m := range active {
			if !domain.CanHoldKey(m.Role) {
				return domain.ErrInvalidRoster
			}
		}
		if err := s.expireStale(ctx, fundID); err != nil {
			return err
		}
		if id, err = s.repo.Insert(ctx, fundID, member.ID, fund.Threshold, s.now().Add(domain.TTL), memberIDs); err != nil {
			return err
		}
		return s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "keygen.started",
			map[string]any{"keygen_session_id": id, "threshold": fund.Threshold, "participants": len(memberIDs)})
	})
	if err != nil {
		return domain.View{}, err
	}
	return s.Get(ctx, actor, id)
}

// expireStale освобождает фонд от просроченной церемонии, которую фоновое задание ещё не закрыло.
func (s *Service) expireStale(ctx context.Context, fundID uuid.UUID) error {
	live, err := s.repo.Live(ctx, fundID)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !live.Expired(s.now()) {
		return domain.ErrRoundClosed
	}
	return s.expire(ctx, live)
}

func (s *Service) expire(ctx context.Context, session domain.Session) error {
	if err := s.repo.Transition(ctx, session.ID, session.Status, domain.Expired, nil); err != nil {
		return err
	}
	return s.audit.Record(ctx, auditChain(session.FundID), &session.FundID, nil, "keygen.expired",
		map[string]any{"keygen_session_id": session.ID, "was": session.Status})
}

// Get возвращает церемонию участнику. Член фонда вне состава получает 403, посторонний 404.
func (s *Service) Get(ctx context.Context, actor, id uuid.UUID) (domain.View, error) {
	fundID, err := s.repo.FundID(ctx, id)
	if err != nil {
		return domain.View{}, err
	}
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.View{}, err
	}
	session, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.View{}, err
	}
	return s.view(ctx, session, member.ID)
}

// LiveSessionFor возвращает действующую церемонию фонда, если пользователь в ней участвует:
// так участник находит сессию, не получая её от владельца.
func (s *Service) LiveSessionFor(ctx context.Context, fundID, actor uuid.UUID) (uuid.UUID, bool, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return uuid.Nil, false, err
	}
	session, err := s.repo.Live(ctx, fundID)
	if errors.Is(err, apperr.ErrNotFound) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	if _, ok := session.Participant(member.ID); !ok {
		return uuid.Nil, false, nil
	}
	return session.ID, true, nil
}

// view собирает ответ для участника. Чужие пакеты раскрываются по мере готовности раундов:
// публичные пакеты первого раунда со второго, шифротексты второго для получателя с финализации.
func (s *Service) view(ctx context.Context, session domain.Session, memberID uuid.UUID) (domain.View, error) {
	me, ok := session.Participant(memberID)
	if !ok {
		return domain.View{}, domain.ErrNotParticipant
	}
	v := domain.View{Session: session, MyRound1Submitted: me.Round1Submitted, MyRound2Submitted: me.Round2Submitted, MyFinalized: me.Finalized}
	switch session.Status {
	case domain.Round2, domain.Finalizing, domain.RegisteringWallet, domain.Completed:
	default:
		for i := range v.Participants {
			v.Participants[i].Round1Package, v.Participants[i].TransportPublicKey = nil, nil
		}
	}
	switch session.Status {
	case domain.Finalizing, domain.RegisteringWallet, domain.Completed:
		received, err := s.repo.Received(ctx, session.ID, memberID)
		if err != nil {
			return domain.View{}, err
		}
		v.MyReceived = received
	}
	return v, nil
}

// step выполняет шаг участника под блокировкой фонда. Состояние читается после блокировки,
// поэтому проверки видят результат всех завершённых конкурентов.
func (s *Service) step(ctx context.Context, actor, id uuid.UUID, want domain.Status, fn func(ctx context.Context, session domain.Session, me domain.Participant) (domain.Session, error)) (domain.View, error) {
	fundID, err := s.repo.FundID(ctx, id)
	if err != nil {
		return domain.View{}, err
	}
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
		return domain.View{}, err
	}
	var out domain.View
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		session, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		me, ok := session.Participant(member.ID)
		if !ok {
			return domain.ErrNotParticipant
		}
		if session.Status != want || session.Expired(s.now()) {
			return domain.ErrRoundClosed
		}
		if err := s.checkRoster(ctx, session); err != nil {
			return err
		}
		if session, err = fn(ctx, session, me); err != nil {
			return err
		}
		out, err = s.view(ctx, session, member.ID)
		return err
	})
	return out, err
}

// checkRoster: все участники всё ещё действующие члены фонда с правом подписи.
func (s *Service) checkRoster(ctx context.Context, session domain.Session) error {
	active, err := s.members.Active(ctx, session.FundID, session.MemberIDs())
	if err != nil {
		return err
	}
	if len(active) != len(session.Participants) {
		return domain.ErrRosterChanged
	}
	for _, m := range active {
		if !domain.CanHoldKey(m.Role) {
			return domain.ErrRosterChanged
		}
	}
	return nil
}

// SubmitRound1 принимает публичный пакет и транспортный ключ участника. Принятое не меняется.
func (s *Service) SubmitRound1(ctx context.Context, actor, id uuid.UUID, in Round1Input) (domain.View, error) {
	return s.step(ctx, actor, id, domain.Round1, func(ctx context.Context, session domain.Session, me domain.Participant) (domain.Session, error) {
		if err := domain.ValidateRound1(in.PublicPackage, in.TransportPublicKey); err != nil {
			return session, err
		}
		if err := s.repo.SubmitRound1(ctx, id, me.MemberID, in.PublicPackage, in.TransportPublicKey); err != nil {
			return session, err
		}
		if err := s.record(ctx, session, &actor, "keygen.round1_submitted", me.MemberID); err != nil {
			return session, err
		}
		return s.advance(ctx, id, domain.Round1, domain.Round2, 1, func(p domain.Participant) bool { return p.Round1Submitted })
	})
}

// SubmitRound2 принимает шифротексты для всех остальных участников одним действием.
func (s *Service) SubmitRound2(ctx context.Context, actor, id uuid.UUID, packages []domain.Envelope) (domain.View, error) {
	return s.step(ctx, actor, id, domain.Round2, func(ctx context.Context, session domain.Session, me domain.Participant) (domain.Session, error) {
		if err := domain.ValidateRound2(me.MemberID, session.Participants, packages); err != nil {
			return session, err
		}
		if err := s.repo.SubmitRound2(ctx, id, me.MemberID, packages); err != nil {
			return session, err
		}
		if err := s.record(ctx, session, &actor, "keygen.round2_submitted", me.MemberID); err != nil {
			return session, err
		}
		return s.advance(ctx, id, domain.Round2, domain.Finalizing, 2, func(p domain.Participant) bool { return p.Round2Submitted })
	})
}

// advance переводит церемонию в следующий раунд, когда все участники прошли текущий,
// и сообщает участникам, что пакеты раунда готовы.
func (s *Service) advance(ctx context.Context, id uuid.UUID, from, to domain.Status, round int, done func(domain.Participant) bool) (domain.Session, error) {
	session, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Session{}, err
	}
	if !session.AllDone(done) {
		return session, nil
	}
	if err := s.repo.Transition(ctx, id, from, to, nil); err != nil {
		return domain.Session{}, err
	}
	session.Status = to
	if err := s.audit.Record(ctx, auditChain(session.FundID), &session.FundID, nil, fmt.Sprintf("keygen.round%d_completed", round),
		map[string]any{"keygen_session_id": id}); err != nil {
		return domain.Session{}, err
	}
	err = s.events.Publish(ctx, session.FundID, "keygen.round_ready", map[string]any{"keygen_session_id": id, "round": round}, session.MemberIDs())
	return session, err
}

// Finalize принимает публичный результат участника. Расхождение с уже подтверждённым пакетом
// завершает церемонию провалом: доли участников несовместимы. Когда подтвердили все, церемония
// переходит в registering_wallet; сам вызов кошелька делает Register уже вне транзакции.
func (s *Service) Finalize(ctx context.Context, actor, id uuid.UUID, groupPackage []byte) (FinalizeResult, error) {
	var result FinalizeResult
	view, err := s.step(ctx, actor, id, domain.Finalizing, func(ctx context.Context, session domain.Session, me domain.Participant) (domain.Session, error) {
		if err := domain.ValidateGroupPackage(groupPackage); err != nil {
			return session, err
		}
		agreed, err := s.repo.AgreedPackage(ctx, id)
		if err != nil {
			return session, err
		}
		if agreed != nil && !bytes.Equal(agreed, groupPackage) {
			if err := s.repo.Transition(ctx, id, domain.Finalizing, domain.Failed, nil); err != nil {
				return session, err
			}
			session.Status = domain.Failed
			result.ResultConflict = true
			return session, s.record(ctx, session, &actor, "keygen.failed", me.MemberID)
		}
		if err := s.repo.SubmitFinalize(ctx, id, me.MemberID, groupPackage); err != nil {
			return session, err
		}
		if err := s.record(ctx, session, &actor, "keygen.finalized", me.MemberID); err != nil {
			return session, err
		}
		if session, err = s.repo.Get(ctx, id); err != nil {
			return session, err
		}
		if !session.AllDone(func(p domain.Participant) bool { return p.Finalized }) {
			return session, nil
		}
		if err := s.repo.Transition(ctx, id, domain.Finalizing, domain.RegisteringWallet, groupPackage); err != nil {
			return session, err
		}
		session.Status = domain.RegisteringWallet
		return session, s.audit.Record(ctx, auditChain(session.FundID), &session.FundID, nil, "keygen.finalize_completed",
			map[string]any{"keygen_session_id": id})
	})
	result.View = view
	return result, err
}

func (s *Service) record(ctx context.Context, session domain.Session, actor *uuid.UUID, action string, memberID uuid.UUID) error {
	return s.audit.Record(ctx, auditChain(session.FundID), &session.FundID, actor, action,
		map[string]any{"keygen_session_id": session.ID, "member_id": memberID})
}

// Register регистрирует кошелёк для церемонии в registering_wallet и завершает её. Вызов
// провайдера идёт вне транзакции и без блокировки фонда: он может быть медленным, а повтор с
// тем же запросом безопасен. Завершение перепроверяет статус под блокировкой, поэтому
// параллельные вызовы (запрос участника и фоновое задание) завершают церемонию один раз.
// Временный отказ оставляет статус и возвращается ошибкой для повтора, окончательный
// переводит церемонию в failed.
func (s *Service) Register(ctx context.Context, id uuid.UUID) error {
	session, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if session.Status != domain.RegisteringWallet {
		return nil
	}
	groupPackage, err := s.repo.GroupPackage(ctx, id)
	if err != nil {
		return err
	}
	signers := make([]Signer, len(session.Participants))
	for i, p := range session.Participants {
		signers[i] = Signer{MemberID: p.MemberID, FrostIdentifier: uint32(p.Identifier)}
	}
	err = s.wallets.RegisterFundWallet(ctx, RegisterWalletInput{FundID: session.FundID, GroupPublicPackage: groupPackage, Threshold: session.Threshold, Signers: signers})
	if err != nil {
		if permanent(err) {
			if failErr := s.fail(ctx, id, session.FundID, "wallet_rejected"); failErr != nil {
				return errors.Join(fmt.Errorf("register wallet: %w", err), failErr)
			}
		}
		return fmt.Errorf("register wallet: %w", err)
	}
	return s.complete(ctx, id, session.FundID, signers)
}

// permanent: повтор не поможет, если провайдер отверг сами данные.
func permanent(err error) bool {
	appErr, ok := apperr.As(err)
	return ok && (appErr.Kind == apperr.Conflict || appErr.Kind == apperr.Unprocessable || appErr.Kind == apperr.Validation)
}

func (s *Service) fail(ctx context.Context, id, fundID uuid.UUID, reason string) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		session, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if session.Status != domain.RegisteringWallet {
			return nil
		}
		if err := s.repo.Transition(ctx, id, domain.RegisteringWallet, domain.Failed, nil); err != nil {
			return err
		}
		return s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "keygen.failed", map[string]any{"keygen_session_id": id, "reason": reason})
	})
}

func (s *Service) complete(ctx context.Context, id, fundID uuid.UUID, signers []Signer) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.funds.Lock(ctx, fundID); err != nil {
			return err
		}
		session, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if session.Status != domain.RegisteringWallet {
			return nil
		}
		if err := s.members.AssignSigners(ctx, fundID, signers); err != nil {
			return err
		}
		if err := s.funds.Activate(ctx, fundID); err != nil {
			return err
		}
		if err := s.repo.Transition(ctx, id, domain.RegisteringWallet, domain.Completed, nil); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "keygen.completed", map[string]any{"keygen_session_id": id}); err != nil {
			return err
		}
		return s.events.Publish(ctx, fundID, "keygen.completed", map[string]any{"keygen_session_id": id}, nil)
	})
}

// Maintain закрывает просроченные церемонии и повторяет регистрацию кошелька. Вызывается по таймеру.
// Церемония в registering_wallet не истекает: доли участников уже подтверждены.
func (s *Service) Maintain(ctx context.Context) error {
	errs := []error{s.expireDue(ctx)}
	pending, err := s.repo.ListRegistering(ctx, maintainBatch)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, d := range pending {
		if err := s.Register(ctx, d.ID); err != nil {
			errs = append(errs, fmt.Errorf("register wallet for keygen %s: %w", d.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) expireDue(ctx context.Context) error {
	var errs []error
	for {
		due, err := s.repo.ListDue(ctx, s.now(), maintainBatch)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		expired := 0
		for _, d := range due {
			ok, err := s.expireOne(ctx, d)
			if err != nil {
				errs = append(errs, fmt.Errorf("expire keygen %s: %w", d.ID, err))
				continue
			}
			if ok {
				expired++
			}
		}
		// Церемонии с ошибкой остаются в выборке, поэтому выходим, если за круг ничего не закрыто.
		if len(due) < maintainBatch || expired == 0 {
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
		session, err := s.repo.Get(ctx, d.ID)
		if err != nil {
			return err
		}
		// Пока ждали блокировку, церемония могла перейти дальше.
		if !session.Status.Live() || !session.Expired(s.now()) {
			return nil
		}
		done = true
		return s.expire(ctx, session)
	})
	return done && err == nil, err
}
