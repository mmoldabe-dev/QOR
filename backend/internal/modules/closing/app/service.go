// Package app содержит сценарии закрытия временного фонда: начало закрытия, расчёт долей, заявку на выплату
// и адреса выплат. Любое изменение идёт под блокировкой строки фонда: начало закрытия, создание заявок и
// резервы выстраиваются в очередь, а победитель гонки определён однозначно.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// scheduledBatch это размер страницы фондов с наступившим ends_at.
const scheduledBatch = 100

// MaxAddressLength ограничивает адрес выплаты, как и получателя заявки.
const MaxAddressLength = 512

type Fund struct {
	Type   string
	Status string
	EndsAt *time.Time
}

// Funds это то, что нужно от модуля фондов.
type Funds interface {
	// Lock берёт блокировку строки фонда до конца транзакции и возвращает его состояние.
	Lock(ctx context.Context, fundID uuid.UUID) (Fund, error)
	Info(ctx context.Context, fundID uuid.UUID) (Fund, error)
	// BeginClosing переводит фонд в closing, пишет аудит и событие. actor пуст при закрытии по расписанию.
	BeginClosing(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID, initiatedBy string) error
	// MarkClosed закрывает фонд после подтверждённой выплаты, пишет аудит и событие.
	MarkClosed(ctx context.Context, fundID, payoutProposalID uuid.UUID) error
	// CloseWithoutPayout переводит закрывающийся фонд в closed, пишет аудит и событие. actor пуст при закрытии по расписанию.
	CloseWithoutPayout(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID) error
	// Ended возвращает временные активные фонды с наступившим ends_at по возрастанию id после after.
	Ended(ctx context.Context, after uuid.UUID, limit int32) ([]uuid.UUID, error)
}

type Member struct {
	ID   uuid.UUID
	Role string
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

// Contribution это чистый вклад действующего участника.
type Contribution struct {
	MemberID uuid.UUID
	NetZat   int64
}

type Equity interface {
	// Contributions возвращает вклады всех действующих участников в порядке вступления.
	Contributions(ctx context.Context, fundID uuid.UUID) ([]Contribution, error)
}

type Ledger interface {
	// Available возвращает свободный остаток фонда: деньги вне резервов, копилок и залогов.
	Available(ctx context.Context, fundID uuid.UUID) (int64, error)
}

type Deposits interface {
	// PendingIncoming возвращает сумму обнаруженных, но не подтверждённых пополнений фонда.
	PendingIncoming(ctx context.Context, fundID uuid.UUID) (int64, error)
}

type Pots interface {
	// HasUnsettled сообщает, есть ли копилка, которая не закрыта или не пуста.
	HasUnsettled(ctx context.Context, fundID uuid.UUID) (bool, error)
}

type Loans interface {
	// HasOutstanding сообщает, есть ли заём с остатком долга.
	HasOutstanding(ctx context.Context, fundID uuid.UUID) (bool, error)
	HasActiveGuarantees(ctx context.Context, fundID uuid.UUID) (bool, error)
}

// ProposalOutput это выход заявки на выплату.
type ProposalOutput struct {
	MemberID  uuid.UUID
	Address   string
	AmountZat int64
}

type ProposalInput struct {
	MaxFeeZat int64
	ExpiresAt time.Time
	Outputs   []ProposalOutput
}

type Proposals interface {
	// CancelOpenForClosing отменяет заявки на голосовании и ждущие денег и возвращает их число.
	CancelOpenForClosing(ctx context.Context, fundID uuid.UUID) (int, error)
	// NotifyCancelled сообщает метрикам об n отменах после фиксации транзакции.
	NotifyCancelled(n int)
	// HasInFlight сообщает, есть ли заявка в статусе approved, signing или broadcast (кроме выплаты при закрытии).
	HasInFlight(ctx context.Context, fundID uuid.UUID) (bool, error)
	// HasInFlightLoan сообщает, есть ли заём в полёте: заявка kind=loan в статусе approved, signing или broadcast.
	HasInFlightLoan(ctx context.Context, fundID uuid.UUID) (bool, error)
	// HasOpenClosing сообщает, не завершена ли выплата при закрытии.
	HasOpenClosing(ctx context.Context, fundID uuid.UUID) (bool, error)
	// CreateClosing создаёт заявку kind=closing и возвращает её идентификатор.
	CreateClosing(ctx context.Context, actor, fundID uuid.UUID, in ProposalInput) (uuid.UUID, error)
}

// Wallet проверяет адрес выплаты. Неверный адрес это domain.ErrInvalidAddress, недоступность провайдера любая другая ошибка.
type Wallet interface {
	ValidateAddress(ctx context.Context, address string) error
}

type Repository interface {
	// SetAddress сохраняет адрес выплаты участника, заменяя прежний.
	SetAddress(ctx context.Context, fundID, memberID uuid.UUID, address string) error
	// Address возвращает пустую строку, если участник адрес не задавал.
	Address(ctx context.Context, memberID uuid.UUID) (string, error)
	// Addresses возвращает адреса выплат участников фонда.
	Addresses(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]string, error)
	// NoteBlocked запоминает неудавшееся плановое закрытие и возвращает true, если отметка новая или дата
	// окончания изменилась: только тогда нужна запись в аудит.
	NoteBlocked(ctx context.Context, fundID uuid.UUID, endsAt time.Time, blockers []string) (bool, error)
	// BlockNoted сообщает, записана ли уже причина для этой даты окончания; запрос не требует блокировки фонда.
	BlockNoted(ctx context.Context, fundID uuid.UUID, endsAt time.Time) (bool, error)
	// MarkScheduled запоминает фонд, закрытие которого началось по расписанию; ForgetScheduled снимает отметку.
	MarkScheduled(ctx context.Context, fundID uuid.UUID) error
	ForgetScheduled(ctx context.Context, fundID uuid.UUID) error
	// ScheduledClosings возвращает фонды с отметкой по возрастанию id после after.
	ScheduledClosings(ctx context.Context, after uuid.UUID, limit int32) ([]uuid.UUID, error)
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo      Repository
	funds     Funds
	members   Members
	equity    Equity
	ledger    Ledger
	deposits  Deposits
	pots      Pots
	loans     Loans
	proposals Proposals
	wallet    Wallet
	audit     Auditor
	tx        Tx
	now       func() time.Time
}

func NewService(repo Repository, funds Funds, members Members, equity Equity, ledger Ledger, deposits Deposits, pots Pots, loans Loans,
	proposals Proposals, wallet Wallet, audit Auditor, tx Tx) *Service {
	return &Service{
		repo: repo, funds: funds, members: members, equity: equity, ledger: ledger, deposits: deposits, pots: pots, loans: loans,
		proposals: proposals, wallet: wallet, audit: audit, tx: tx, now: time.Now,
	}
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

// View это состояние закрытия и расчёт выплат.
type View struct {
	Status   string
	Blockers []domain.Blocker
	// PoolZat это свободный остаток фонда; между участниками делится он за вычетом MaxFeeZat.
	PoolZat   int64
	MaxFeeZat int64
	Payouts   []domain.Payout
}

// member возвращает участника фонда: чужой и несуществующий фонд неразличимы.
func (s *Service) member(ctx context.Context, fundID, actor uuid.UUID) (Member, error) {
	return s.members.Require(ctx, fundID, actor)
}

// owner возвращает владельца фонда; остальные участники получают отказ.
func (s *Service) owner(ctx context.Context, fundID, actor uuid.UUID) (Member, error) {
	member, err := s.member(ctx, fundID, actor)
	if err != nil {
		return Member{}, err
	}
	if member.Role != "owner" {
		return Member{}, apperr.ErrForbidden
	}
	return member, nil
}

// Get возвращает состояние закрытия: препятствия и расчёт долей. Читать может любой участник фонда.
// Расчёт ориентировочный: деньги и вклады могут измениться до создания заявки на выплату.
func (s *Service) Get(ctx context.Context, actor, fundID uuid.UUID) (View, error) {
	if _, err := s.member(ctx, fundID, actor); err != nil {
		return View{}, err
	}
	fund, err := s.funds.Info(ctx, fundID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, fundID, fund.Status, nil)
}

// view считает препятствия и доли. maxFee пуст: берётся предел комиссии по умолчанию.
func (s *Service) view(ctx context.Context, fundID uuid.UUID, status string, maxFee *int64) (View, error) {
	available, err := s.ledger.Available(ctx, fundID)
	if err != nil {
		return View{}, fmt.Errorf("fund available balance: %w", err)
	}
	if status == domain.FundClosed {
		// Всё выплачено: на счёте остаётся только неизрасходованная комиссия.
		return View{Status: status, Blockers: []domain.Blocker{}, PoolZat: available, Payouts: []domain.Payout{}}, nil
	}
	snap, err := s.snapshot(ctx, fundID, available, maxFee)
	if err != nil {
		return View{}, err
	}
	blockers, err := s.blockers(ctx, fundID, status, snap)
	if err != nil {
		return View{}, err
	}
	return View{Status: status, Blockers: blockers, PoolZat: available, MaxFeeZat: snap.maxFee, Payouts: snap.payouts}, nil
}

// snapshot это расчёт долей на текущий остаток.
type snapshot struct {
	maxFee      int64
	distributed int64
	payouts     []domain.Payout
}

func (s *Service) snapshot(ctx context.Context, fundID uuid.UUID, available int64, maxFee *int64) (snapshot, error) {
	contributions, err := s.equity.Contributions(ctx, fundID)
	if err != nil {
		return snapshot{}, fmt.Errorf("member contributions: %w", err)
	}
	addresses, err := s.repo.Addresses(ctx, fundID)
	if err != nil {
		return snapshot{}, err
	}
	snap := snapshot{}
	if maxFee != nil {
		snap.maxFee = *maxFee
	} else {
		snap.maxFee = domain.DefaultMaxFee(len(contributions))
	}
	shares := make([]domain.Share, 0, len(contributions))
	for _, c := range contributions {
		shares = append(shares, domain.Share{MemberID: c.MemberID, NetZat: c.NetZat, Address: addresses[c.MemberID]})
	}
	if available > snap.maxFee {
		snap.distributed = available - snap.maxFee
	}
	if snap.payouts, err = domain.Allocate(snap.distributed, shares); err != nil {
		return snapshot{}, err
	}
	return snap, nil
}

// startBlockers возвращает препятствия началу закрытия: копилки, займы и гарантии. Заём в полёте считается
// займом с остатком: после подтверждения сетью он стал бы им, а закрывающийся фонд новых заявок не принимает.
func (s *Service) startBlockers(ctx context.Context, fundID uuid.UUID) ([]domain.Blocker, error) {
	var out []domain.Blocker
	loans, err := s.loans.HasOutstanding(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("check outstanding loans: %w", err)
	}
	if !loans {
		if loans, err = s.proposals.HasInFlightLoan(ctx, fundID); err != nil {
			return nil, fmt.Errorf("check in-flight loans: %w", err)
		}
	}
	if loans {
		out = append(out, domain.LoansOutstanding)
	}
	pots, err := s.pots.HasUnsettled(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("check pots: %w", err)
	}
	if pots {
		out = append(out, domain.PotsNotEmpty)
	}
	guarantees, err := s.loans.HasActiveGuarantees(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("check guarantees: %w", err)
	}
	if guarantees {
		out = append(out, domain.GuaranteesActive)
	}
	return out, nil
}

// blockers возвращает препятствия выплате в порядке схемы. Пока фонд не закрывается, это только препятствия
// началу закрытия: заявки и адреса важны, когда выплата создаётся.
func (s *Service) blockers(ctx context.Context, fundID uuid.UUID, status string, snap snapshot) ([]domain.Blocker, error) {
	blockers, err := s.startBlockers(ctx, fundID)
	if err != nil {
		return nil, err
	}
	if status != domain.FundClosing {
		return orEmpty(blockers), nil
	}
	inFlight, err := s.proposals.HasInFlight(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("check in-flight proposals: %w", err)
	}
	if inFlight {
		blockers = append(blockers, domain.ProposalsInFlight)
	}
	if missingAddress(snap) {
		blockers = append(blockers, domain.PayoutAddressMissing)
	}
	open, err := s.proposals.HasOpenClosing(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("check open closing payout: %w", err)
	}
	if open {
		blockers = append(blockers, domain.PayoutInProgress)
	}
	return orEmpty(blockers), nil
}

func orEmpty(blockers []domain.Blocker) []domain.Blocker {
	if blockers == nil {
		return []domain.Blocker{}
	}
	return blockers
}

// missingAddress: выплату получает участник без адреса, либо платить некому, потому что при нулевых вкладах
// ни у кого нет адреса.
func missingAddress(snap snapshot) bool {
	var paid int64
	for _, p := range snap.payouts {
		if p.PayoutZat > 0 && p.Address == "" {
			return true
		}
		paid += p.PayoutZat
	}
	return snap.distributed > 0 && paid == 0
}

// Start начинает закрытие временного фонда по просьбе владельца. Если платить нечего (свободный остаток не больше
// комиссии по умолчанию и ничего не в полёте), фонд сразу становится closed, заявки на выплату не будет.
//
// Повторный вызов для закрывающегося фонда идемпотентен: он заново проверяет, есть ли что платить, закрывает фонд,
// если нет, а иначе возвращает текущее состояние.
func (s *Service) Start(ctx context.Context, actor, fundID uuid.UUID) (View, error) {
	if _, err := s.owner(ctx, fundID, actor); err != nil {
		return View{}, err
	}
	cancelled := 0
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		// Роль могла измениться, пока ждали блокировку.
		if _, err := s.owner(ctx, fundID, actor); err != nil {
			return err
		}
		if fund.Type != domain.FundTemporary {
			return domain.ErrClosingNotAllowed
		}
		switch fund.Status {
		case domain.FundActive:
			blockers, err := s.startBlockers(ctx, fundID)
			if err != nil {
				return err
			}
			if len(blockers) > 0 {
				return domain.Blocked(blockers)
			}
			if cancelled, err = s.begin(ctx, fundID, &actor, domain.InitiatedByOwner); err != nil {
				return err
			}
		case domain.FundClosing:
		default:
			return domain.ErrFundState
		}
		return s.closeIfNothingPayable(ctx, fundID, &actor)
	})
	if err != nil {
		return View{}, err
	}
	s.proposals.NotifyCancelled(cancelled)
	fund, err := s.funds.Info(ctx, fundID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, fundID, fund.Status, nil)
}

// nothingPayable сообщает, что закрывающемуся фонду делить нечего: свободный остаток не больше комиссии по
// умолчанию, нет ожидаемых пополнений, заявок в полёте, незавершённой выплаты и других препятствий. Иначе деньги
// ещё могут появиться (резерв освободится, комиссия вернётся, пополнение подтвердится) или выплату нужно довести.
func (s *Service) nothingPayable(ctx context.Context, fundID uuid.UUID) (bool, error) {
	available, err := s.ledger.Available(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("fund available balance: %w", err)
	}
	snap, err := s.snapshot(ctx, fundID, available, nil)
	if err != nil || snap.distributed > 0 {
		return false, err
	}
	pending, err := s.deposits.PendingIncoming(ctx, fundID)
	if err != nil {
		return false, fmt.Errorf("pending deposits: %w", err)
	}
	if pending > 0 {
		return false, nil
	}
	blockers, err := s.blockers(ctx, fundID, domain.FundClosing, snap)
	return err == nil && len(blockers) == 0, err
}

// closeIfNothingPayable закрывает закрывающийся фонд без выплаты, если делить нечего. Вызывается под блокировкой фонда.
func (s *Service) closeIfNothingPayable(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID) error {
	ok, err := s.nothingPayable(ctx, fundID)
	if err != nil || !ok {
		return err
	}
	if err := s.funds.CloseWithoutPayout(ctx, fundID, actor); err != nil {
		return err
	}
	return s.repo.ForgetScheduled(ctx, fundID)
}

// FinishPayout вызывается, когда сеть подтвердила выплату (в той же транзакции и под блокировкой фонда). Фонд
// закрывается, только если делить больше нечего. Пополнение, пришедшее между созданием выплаты и подтверждением,
// оставляет фонд в closing: выплата завершена, и владелец создаёт следующую из нового остатка.
func (s *Service) FinishPayout(ctx context.Context, fundID, payoutProposalID uuid.UUID) error {
	ok, err := s.nothingPayable(ctx, fundID)
	if err != nil || !ok {
		return err
	}
	if err := s.funds.MarkClosed(ctx, fundID, payoutProposalID); err != nil {
		return err
	}
	return s.repo.ForgetScheduled(ctx, fundID)
}

// checkStartable проверяет тип и статус фонда.
func checkStartable(fund Fund) error {
	if fund.Type != domain.FundTemporary {
		return domain.ErrClosingNotAllowed
	}
	if fund.Status != domain.FundActive {
		return domain.ErrFundState
	}
	return nil
}

// begin отменяет открытые заявки и переводит фонд в closing. Вызывается под блокировкой фонда, когда
// препятствий нет; всё идёт в одной транзакции, поэтому заявку нельзя создать между отменой и сменой статуса.
func (s *Service) begin(ctx context.Context, fundID uuid.UUID, actor *uuid.UUID, initiatedBy string) (int, error) {
	cancelled, err := s.proposals.CancelOpenForClosing(ctx, fundID)
	if err != nil {
		return 0, err
	}
	if err := s.funds.BeginClosing(ctx, fundID, actor, initiatedBy); err != nil {
		return 0, err
	}
	return cancelled, nil
}

// StartDue начинает закрытие временных фондов, у которых наступил ends_at, и доводит до конца закрытия, начатые по
// расписанию. Фонд с препятствиями остаётся в очереди и проверяется при каждом запуске, а в аудит причина попадает
// один раз. Сначала всё проверяется без блокировки фонда, блокировка и повторная проверка нужны, только когда
// что-то может сдвинуться. Ошибка одного фонда не мешает остальным.
func (s *Service) StartDue(ctx context.Context) error {
	return errors.Join(
		s.walk(ctx, "start closing", s.funds.Ended, s.startScheduled),
		s.walk(ctx, "finish closing", s.repo.ScheduledClosings, s.finishScheduled),
	)
}

// walk обходит страницы фондов по id и применяет handle к каждому, собирая ошибки.
func (s *Service) walk(ctx context.Context, what string, list func(context.Context, uuid.UUID, int32) ([]uuid.UUID, error),
	handle func(context.Context, uuid.UUID) error) error {
	var errs []error
	after := uuid.Nil
	for {
		ids, err := list(ctx, after, scheduledBatch)
		if err != nil {
			return errors.Join(append(errs, fmt.Errorf("list funds to %s: %w", what, err))...)
		}
		for _, id := range ids {
			if err := handle(ctx, id); err != nil {
				errs = append(errs, fmt.Errorf("%s of fund %s: %w", what, id, err))
			}
		}
		if len(ids) < scheduledBatch {
			return errors.Join(errs...)
		}
		after = ids[len(ids)-1]
	}
}

func (s *Service) startScheduled(ctx context.Context, fundID uuid.UUID) error {
	// Дешёвая проверка без блокировки: фонд, которому мешают препятствия и причина которых уже в аудите, не трогаем.
	fund, err := s.funds.Info(ctx, fundID)
	if err != nil {
		return err
	}
	if checkStartable(fund) != nil || fund.EndsAt == nil || fund.EndsAt.After(s.now()) {
		return nil
	}
	blockers, err := s.startBlockers(ctx, fundID)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		if noted, err := s.repo.BlockNoted(ctx, fundID, *fund.EndsAt); err != nil || noted {
			return err
		}
	}

	cancelled := 0
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		// Пока ждали блокировку, фонд могли закрыть владелец или другой экземпляр, а дату окончания перенести.
		if checkStartable(fund) != nil || fund.EndsAt == nil || fund.EndsAt.After(s.now()) {
			return nil
		}
		blockers, err := s.startBlockers(ctx, fundID)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return s.noteBlocked(ctx, fundID, *fund.EndsAt, blockers)
		}
		if cancelled, err = s.begin(ctx, fundID, nil, domain.InitiatedBySchedule); err != nil {
			return err
		}
		if err := s.repo.MarkScheduled(ctx, fundID); err != nil {
			return err
		}
		return s.closeIfNothingPayable(ctx, fundID, nil)
	})
	if err != nil {
		return err
	}
	s.proposals.NotifyCancelled(cancelled)
	return nil
}

// finishScheduled закрывает фонд, закрытие которого началось по расписанию, когда делить нечего: например, заявка
// в полёте завершилась и вернула только пыль. Без блокировки проверяется, можно ли закрывать, и только тогда берётся
// блокировка и проверка повторяется.
func (s *Service) finishScheduled(ctx context.Context, fundID uuid.UUID) error {
	fund, err := s.funds.Info(ctx, fundID)
	if err != nil {
		return err
	}
	if fund.Status != domain.FundClosing {
		return s.repo.ForgetScheduled(ctx, fundID)
	}
	if ok, err := s.nothingPayable(ctx, fundID); err != nil || !ok {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil || fund.Status != domain.FundClosing {
			return err
		}
		return s.closeIfNothingPayable(ctx, fundID, nil)
	})
}

// noteBlocked пишет в аудит, что плановое закрытие не началось, один раз на дату окончания.
func (s *Service) noteBlocked(ctx context.Context, fundID uuid.UUID, endsAt time.Time, blockers []domain.Blocker) error {
	names := make([]string, len(blockers))
	for i, b := range blockers {
		names[i] = string(b)
	}
	first, err := s.repo.NoteBlocked(ctx, fundID, endsAt, names)
	if err != nil || !first {
		return err
	}
	return s.audit.Record(ctx, auditChain(fundID), &fundID, nil, "fund.closing_blocked",
		map[string]any{"initiated_by": domain.InitiatedBySchedule, "blockers": names})
}

// PayoutInput это параметры заявки на выплату.
type PayoutInput struct {
	MaxFeeZat int64
	ExpiresAt time.Time
}

// CreatePayout создаёт заявку kind=closing: один перевод с выходом каждому участнику с положительной долей.
// Расчёт и заявка в одной транзакции под блокировкой фонда: выходы заморожены, пока заявка жива. Возвращает
// идентификатор заявки.
func (s *Service) CreatePayout(ctx context.Context, actor, fundID uuid.UUID, in PayoutInput) (uuid.UUID, error) {
	if _, err := s.owner(ctx, fundID, actor); err != nil {
		return uuid.Nil, err
	}
	if in.MaxFeeZat < 0 {
		return uuid.Nil, apperr.Invalid("max_fee_zat must not be negative")
	}
	if !in.ExpiresAt.After(s.now()) {
		return uuid.Nil, apperr.Invalid("expires_at must be in the future")
	}
	var id uuid.UUID
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		if _, err := s.owner(ctx, fundID, actor); err != nil {
			return err
		}
		if fund.Type != domain.FundTemporary {
			return domain.ErrClosingNotAllowed
		}
		if fund.Status != domain.FundClosing {
			return domain.ErrFundState
		}
		available, err := s.ledger.Available(ctx, fundID)
		if err != nil {
			return fmt.Errorf("fund available balance: %w", err)
		}
		snap, err := s.snapshot(ctx, fundID, available, &in.MaxFeeZat)
		if err != nil {
			return err
		}
		blockers, err := s.blockers(ctx, fundID, fund.Status, snap)
		if err != nil {
			return err
		}
		if err := payoutBlocked(blockers); err != nil {
			return err
		}
		if snap.distributed == 0 {
			return domain.ErrNothingToPay
		}
		outputs := make([]ProposalOutput, 0, len(snap.payouts))
		for _, p := range snap.payouts {
			if p.PayoutZat > 0 {
				outputs = append(outputs, ProposalOutput{MemberID: p.MemberID, Address: p.Address, AmountZat: p.PayoutZat})
			}
		}
		id, err = s.proposals.CreateClosing(ctx, actor, fundID, ProposalInput{MaxFeeZat: in.MaxFeeZat, ExpiresAt: in.ExpiresAt, Outputs: outputs})
		return err
	})
	return id, err
}

// payoutBlocked переводит препятствия в ошибку создания выплаты. Выплата в процессе и отсутствие адреса имеют
// свои коды, остальные препятствия дают closing_blocked.
func payoutBlocked(blockers []domain.Blocker) error {
	var rest []domain.Blocker
	var missing bool
	for _, b := range blockers {
		switch b {
		case domain.PayoutInProgress:
			return domain.ErrPayoutInProgress
		case domain.PayoutAddressMissing:
			missing = true
		default:
			rest = append(rest, b)
		}
	}
	if len(rest) > 0 {
		return domain.Blocked(rest)
	}
	if missing {
		return domain.ErrAddressMissing
	}
	return nil
}

// SetPayoutAddress задаёт адрес выплаты участника. Адрес проверяется провайдером до транзакции: внешний
// вызов не должен держать блокировку фонда. Менять адрес нельзя, пока выплата голосуется или подписывается:
// её выходы уже заморожены.
func (s *Service) SetPayoutAddress(ctx context.Context, actor, fundID uuid.UUID, address string) error {
	if _, err := s.member(ctx, fundID, actor); err != nil {
		return err
	}
	if address == "" || len(address) > MaxAddressLength {
		return apperr.Invalid("address must be 1 to 512 characters")
	}
	if err := s.checkAddress(ctx, address); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		fund, err := s.funds.Lock(ctx, fundID)
		if err != nil {
			return err
		}
		// Участник мог выйти из фонда, пока шла проверка.
		member, err := s.member(ctx, fundID, actor)
		if err != nil {
			return err
		}
		if fund.Type != domain.FundTemporary {
			return domain.ErrClosingNotAllowed
		}
		if fund.Status != domain.FundActive && fund.Status != domain.FundClosing {
			return domain.ErrFundState
		}
		open, err := s.proposals.HasOpenClosing(ctx, fundID)
		if err != nil {
			return fmt.Errorf("check open closing payout: %w", err)
		}
		if open {
			return domain.ErrPayoutInProgress
		}
		if err := s.repo.SetAddress(ctx, fundID, member.ID, address); err != nil {
			return err
		}
		// Адреса в журнал не пишем: достаточно участника.
		return s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "member.payout_address_set",
			map[string]any{"member_id": member.ID})
	})
}

// GetPayoutAddress возвращает адрес выплаты самого участника.
func (s *Service) GetPayoutAddress(ctx context.Context, actor, fundID uuid.UUID) (string, error) {
	member, err := s.member(ctx, fundID, actor)
	if err != nil {
		return "", err
	}
	address, err := s.repo.Address(ctx, member.ID)
	if err != nil {
		return "", err
	}
	if address == "" {
		return "", domain.ErrAddressNotSet
	}
	return address, nil
}

func (s *Service) checkAddress(ctx context.Context, address string) error {
	err := s.wallet.ValidateAddress(ctx, address)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrInvalidAddress):
		return domain.ErrInvalidAddress
	}
	return fmt.Errorf("validate payout address: %w: %w", domain.ErrUnavailable, err)
}
