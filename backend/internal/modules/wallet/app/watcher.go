package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// cursorName это имя позиции потока провайдера в watcher_cursors.
const cursorName = "zcash"

// errInvalidEvent помечает событие с некорректными данными: повтор его не исправит.
var errInvalidEvent = errors.New("invalid event")

const (
	defaultBackoffMin = time.Second
	defaultBackoffMax = 30 * time.Second
)

// OutgoingHandler получает итог исходящей транзакции в той же транзакции БД, что и запись
// о событии и позиция потока. Реализация должна быть идемпотентной: событие может повториться.
type OutgoingHandler interface {
	OnTxConfirmed(ctx context.Context, fundID uuid.UUID, txid string, amountZat, feeZat int64) error
	// reason это domain.FailureReason: "rejected_by_network" или "expired".
	OnTxFailed(ctx context.Context, fundID uuid.UUID, txid string, reason string) error
}

// Watcher читает поток событий провайдера и применяет их к учёту. Каждое событие целиком
// (строка chain_transactions, проводка ledger, события outbox, позиция потока) попадает в
// одну транзакцию БД, поэтому после перезапуска ничего не теряется и не задваивается.
//
// Ошибки делятся на два вида. Временные (БД, сеть, контекст: всё, что не ошибка приложения вида
// Conflict, Validation, Unprocessable, NotFound) откатывают событие, поток переподключается и
// повторяет его. Постоянные (бизнес-отказ или некорректное событие) повтор не лечит, а позиция
// потока общая для всех фондов, поэтому такое событие откладывается в parked_events, позиция
// идёт дальше, деньги не двигаются.
type Watcher struct {
	Deps
	outgoing OutgoingHandler

	// OnDeposit вызывается после коммита, если событие зачислило деньги в ledger.
	OnDeposit func(ctx context.Context) error
	// OnProcessed вызывается после коммита обработанного события, для метрик.
	OnProcessed func(kind domain.EventKind)
	// OnParked вызывается после коммита отложенного события, для метрик.
	OnParked func(kind domain.EventKind, code string)
	// OnError вызывается при каждом обрыве потока или ошибке обработки, для метрик.
	OnError func()

	Logger     *slog.Logger
	BackoffMin time.Duration
	BackoffMax time.Duration
}

func NewWatcher(deps Deps) *Watcher {
	return &Watcher{Deps: deps, Logger: slog.Default(), BackoffMin: defaultBackoffMin, BackoffMax: defaultBackoffMax}
}

// SetOutgoingHandler задаёт получателя итогов исходящих транзакций. Вызывать до Run.
func (w *Watcher) SetOutgoingHandler(h OutgoingHandler) { w.outgoing = h }

// Run читает поток, пока ctx не отменён. При обрыве переподключается с растущей паузой
// (с джиттером) и продолжает с сохранённой позиции.
func (w *Watcher) Run(ctx context.Context) {
	backoff := w.BackoffMin
	for {
		progressed, err := w.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if w.OnError != nil {
			w.OnError()
		}
		if err != nil {
			w.Logger.WarnContext(ctx, "transaction stream failed", "error", err)
		} else {
			w.Logger.WarnContext(ctx, "transaction stream closed")
		}
		if progressed {
			backoff = w.BackoffMin
		}
		timer := time.NewTimer(jitter(backoff))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, w.BackoffMax)
	}
}

// jitter возвращает паузу от половины до полной длины d: клиенты не бьют в провайдер синхронно.
func jitter(d time.Duration) time.Duration {
	return d/2 + rand.N(d/2+1)
}

// session держит один поток до обрыва. progressed говорит, обработано ли хоть одно событие.
func (w *Watcher) session(ctx context.Context) (progressed bool, err error) {
	cursor, err := w.Repo.Cursor(ctx, cursorName)
	if err != nil {
		return false, err
	}
	// Отдельный контекст потока освобождает подписку провайдера при любом выходе.
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	events, err := w.Provider.WatchTransactions(streamCtx, cursor)
	if err != nil {
		return false, fmt.Errorf("open transaction stream: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return progressed, nil
		case event, ok := <-events:
			if !ok {
				return progressed, nil
			}
			if err := w.handle(ctx, event); err != nil {
				return progressed, err
			}
			progressed = true
		}
	}
}

func (w *Watcher) handle(ctx context.Context, event domain.TransactionEvent) error {
	if event.Cursor == "" {
		return fmt.Errorf("%s event of tx %s has no cursor", event.Kind, event.TxID)
	}
	credited := false
	err := w.Tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if credited, err = w.apply(ctx, event); err != nil {
			return err
		}
		return w.Repo.SaveCursor(ctx, cursorName, event.Cursor)
	})
	if err != nil {
		if code, permanent := permanentCode(err); permanent {
			return w.park(ctx, event, code, err)
		}
		return fmt.Errorf("apply %s event of tx %s: %w", event.Kind, event.TxID, err)
	}
	if w.OnProcessed != nil {
		w.OnProcessed(event.Kind)
	}
	// Хук после коммита: заявки, ждавшие денег, видят уже зачисленный баланс. Сбой хука не
	// откатывает зачисление, повтор сделает периодическое задание.
	if credited && w.OnDeposit != nil {
		if err := w.OnDeposit(ctx); err != nil {
			w.Logger.WarnContext(ctx, "deposit hook failed", "error", err, "fund_id", event.FundID)
		}
	}
	return nil
}

// permanentCode сообщает, что повтор события не поможет, и возвращает машинный код причины.
func permanentCode(err error) (string, bool) {
	if errors.Is(err, errInvalidEvent) {
		return "invalid_event", true
	}
	appErr, ok := apperr.As(err)
	if !ok {
		return "", false
	}
	switch appErr.Kind {
	case apperr.Conflict, apperr.Validation, apperr.Unprocessable, apperr.NotFound:
		return appErr.Code, true
	}
	return "", false
}

// park откладывает событие и сдвигает позицию потока в отдельной короткой транзакции:
// неудавшаяся попытка применения уже откатана целиком. Сбой между откатом и записью безопасен,
// событие придёт снова и будет отложено повторно.
func (w *Watcher) park(ctx context.Context, event domain.TransactionEvent, code string, cause error) error {
	// В payload только поля события без адреса и ключей.
	payload, err := json.Marshal(map[string]any{
		"kind": event.Kind, "output_index": event.OutputIndex, "amount_zat": int64(event.Amount), "fee_zat": int64(event.Fee),
		"confirmations": event.Confirmations, "failure_reason": event.FailureReason,
	})
	if err != nil {
		return fmt.Errorf("encode parked event: %w", err)
	}
	err = w.Tx.Do(ctx, func(ctx context.Context) error {
		if err := w.Repo.InsertParkedEvent(ctx, ParkedEvent{
			Cursor: event.Cursor, FundID: event.FundID, TxID: event.TxID, Kind: string(event.Kind), ErrorCode: code, Payload: payload,
		}); err != nil {
			return err
		}
		return w.Repo.SaveCursor(ctx, cursorName, event.Cursor)
	})
	if err != nil {
		return fmt.Errorf("park %s event of tx %s: %w", event.Kind, event.TxID, err)
	}
	w.Logger.ErrorContext(ctx, "transaction event parked", "code", code, "kind", event.Kind,
		"fund_id", event.FundID, "txid", event.TxID, "cursor", event.Cursor, "error", cause)
	if w.OnParked != nil {
		w.OnParked(event.Kind, code)
	}
	return nil
}

// apply применяет событие внутри транзакции и сообщает, зачислены ли деньги в ledger.
func (w *Watcher) apply(ctx context.Context, event domain.TransactionEvent) (bool, error) {
	fundID, err := uuid.Parse(event.FundID)
	if err != nil {
		return false, nil
	}
	// Блокировка строки фонда выстраивает обработку в очередь с остальными денежными операциями
	// и защищает от двух наблюдателей, читающих один поток.
	if err := w.Funds.LockFund(ctx, fundID); err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return false, nil // событие чужого или удалённого фонда
		}
		return false, err
	}
	switch event.Kind {
	case domain.EventDepositDetected, domain.EventDepositConfirmed:
		return w.incoming(ctx, fundID, event)
	case domain.EventTxConfirmed, domain.EventTxFailed:
		return false, w.outgoingEvent(ctx, fundID, event)
	default:
		w.Logger.WarnContext(ctx, "unknown transaction event kind skipped", "kind", event.Kind)
		return false, nil
	}
}

func depositKey(txid string, outputIndex int32) string {
	return "deposit:" + txid + ":" + strconv.FormatInt(int64(outputIndex), 10)
}

func (w *Watcher) incoming(ctx context.Context, fundID uuid.UUID, event domain.TransactionEvent) (bool, error) {
	if event.TxID == "" || event.Address == "" || event.Amount <= 0 || event.Confirmations < 0 || event.OutputIndex > math.MaxInt32 {
		return false, fmt.Errorf("%w: %s of tx %q", errInvalidEvent, event.Kind, event.TxID)
	}
	outputIndex, amount, confirmations := int32(event.OutputIndex), int64(event.Amount), int32(min(event.Confirmations, math.MaxInt32))
	row, err := w.Repo.ChainRow(ctx, fundID, event.TxID, outputIndex)
	if err != nil {
		return false, err
	}

	if event.Kind == domain.EventDepositDetected {
		if row != nil {
			return false, nil // повтор или опоздавшее событие: состояние уже не хуже
		}
		member, err := w.Repo.MemberByAddress(ctx, fundID, event.Address)
		if err != nil {
			return false, err
		}
		if err := w.Repo.InsertIncoming(ctx, IncomingRow{
			FundID: fundID, TxID: event.TxID, OutputIndex: outputIndex, AmountZat: amount, Address: event.Address,
			MemberID: member, Status: StatusPending, Confirmations: confirmations,
		}); err != nil {
			return false, err
		}
		return false, w.Events.Publish(ctx, fundID, "deposit.detected", depositData(event.TxID, amount, member, nil), nil)
	}

	if row != nil && row.Status == StatusConfirmed {
		if confirmations > row.Confirmations {
			return false, w.Repo.SetConfirmations(ctx, row.ID, confirmations)
		}
		return false, nil
	}
	member, err := w.Repo.MemberByAddress(ctx, fundID, event.Address)
	if err != nil {
		return false, err
	}
	if row == nil {
		err = w.Repo.InsertIncoming(ctx, IncomingRow{
			FundID: fundID, TxID: event.TxID, OutputIndex: outputIndex, AmountZat: amount, Address: event.Address,
			MemberID: member, Status: StatusConfirmed, Confirmations: confirmations,
		})
	} else {
		err = w.Repo.ConfirmIncoming(ctx, row.ID, amount, confirmations)
	}
	if err != nil {
		return false, err
	}
	// Строка стала подтверждённой в этой транзакции, поэтому зачисление происходит ровно один раз;
	// ключ ledger остаётся второй линией защиты.
	if err := w.Ledger.Deposit(ctx, fundID, depositKey(event.TxID, outputIndex), amount); err != nil {
		return false, err
	}
	if err := w.Audit.Record(ctx, auditChain(fundID), &fundID, nil, "deposit.credited",
		map[string]any{"txid": event.TxID, "output_index": outputIndex, "amount_zat": strconv.FormatInt(amount, 10)}); err != nil {
		return false, err
	}
	return true, w.Events.Publish(ctx, fundID, "deposit.confirmed", depositData(event.TxID, amount, member, &confirmations), nil)
}

// depositData собирает data события по схемам deposit.detected и deposit.confirmed.
func depositData(txid string, amount int64, member *uuid.UUID, confirmations *int32) map[string]any {
	data := map[string]any{"txid": txid, "amount_zat": strconv.FormatInt(amount, 10)}
	if member != nil {
		data["member_id"] = *member
	}
	if confirmations != nil {
		data["confirmations"] = *confirmations
	}
	return data
}

// outgoingEvent записывает итог исходящей транзакции. События tx.* и деньги заявки ведёт
// получатель итога (модуль подписи), здесь только данные цепочки.
func (w *Watcher) outgoingEvent(ctx context.Context, fundID uuid.UUID, event domain.TransactionEvent) error {
	// Settle в ledger требует положительную сумму, поэтому подтверждение без суммы некорректно.
	if event.TxID == "" || event.Amount < 0 || event.Fee < 0 || event.Confirmations < 0 || event.OutputIndex > math.MaxInt32 ||
		(event.Kind == domain.EventTxConfirmed && event.Amount == 0) {
		return fmt.Errorf("%w: %s of tx %q", errInvalidEvent, event.Kind, event.TxID)
	}
	status := StatusConfirmed
	if event.Kind == domain.EventTxFailed {
		status = StatusFailed
	}
	if event.Amount > 0 {
		if err := w.Repo.UpsertOutgoing(ctx, OutgoingRow{
			FundID: fundID, TxID: event.TxID, OutputIndex: int32(event.OutputIndex), AmountZat: int64(event.Amount), FeeZat: int64(event.Fee),
			Status: status, Confirmations: int32(min(event.Confirmations, math.MaxInt32)),
		}); err != nil {
			return err
		}
	}
	if w.outgoing == nil {
		w.Logger.WarnContext(ctx, "outgoing transaction event has no handler", "kind", event.Kind, "fund_id", fundID)
		return nil
	}
	if event.Kind == domain.EventTxConfirmed {
		return w.outgoing.OnTxConfirmed(ctx, fundID, event.TxID, int64(event.Amount), int64(event.Fee))
	}
	return w.outgoing.OnTxFailed(ctx, fundID, event.TxID, string(event.FailureReason))
}
