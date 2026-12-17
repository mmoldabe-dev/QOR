package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
)

// Failure описывает сбой обработки сессии для RecordFailure.
type Failure struct {
	// Escalate: ошибка окончательная, сессию нужно сразу пометить для ручного разбора.
	Escalate  bool
	Reason    string
	Threshold int32
	Base, Max time.Duration
}

// attentionError это ошибка, которую повтор сам не исправит: сессия ждёт ручного разбора.
// Автоматические попытки при этом продолжаются, но с предельной паузой.
type attentionError struct {
	reason string
	err    error
}

func (e *attentionError) Error() string { return e.reason + ": " + e.err.Error() }
func (e *attentionError) Unwrap() error { return e.err }

func needsAttention(reason string, err error) error { return &attentionError{reason: reason, err: err} }

// errEmptyPackage: провайдер вернул пакет без данных. Это сбой протокола, а не отказ по существу.
var errEmptyPackage = errors.New("provider returned an empty signing package")

// Process делает всю фоновую работу сессий: собирает пакеты, отправляет транзакции, отменяет
// просроченные сессии и сверяет с провайдером транзакции, исход которых не пришёл. Безопасен
// при параллельном запуске в нескольких экземплярах: вызовы провайдера идемпотентны, а итог
// каждого шага записывается под блокировкой фонда с проверкой статуса. Ошибка одной сессии не
// мешает остальным: она получает растущую паузу до следующей попытки, а после порога сбоев
// (или сразу, если повтор бесполезен) пометку для ручного разбора. Очередь идёт по времени
// следующей попытки, поэтому больные сессии не вытесняют здоровые.
func (s *Service) Process(ctx context.Context) error {
	steps := []struct {
		name string
		run  func(context.Context, Ref) error
		list func(context.Context) ([]Ref, error)
	}{
		{"build package", s.buildOne, func(ctx context.Context) ([]Ref, error) {
			return s.repo.ListPreparing(ctx, batchSize)
		}},
		{"broadcast", s.broadcastOne, func(ctx context.Context) ([]Ref, error) {
			return s.repo.ListBroadcasting(ctx, batchSize)
		}},
		{"expire", s.expireOne, func(ctx context.Context) ([]Ref, error) {
			return s.repo.ListExpired(ctx, batchSize)
		}},
		{"reconcile", s.reconcileOne, func(ctx context.Context) ([]Ref, error) {
			return s.repo.ListUnsettled(ctx, s.opts.ReconcileAfter, batchSize)
		}},
	}
	var errs []error
	for _, step := range steps {
		refs, err := step.list(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("list sessions to %s: %w", step.name, err))
			continue
		}
		for _, ref := range refs {
			err := step.run(ctx, ref)
			if err == nil {
				continue
			}
			errs = append(errs, fmt.Errorf("%s for session %s: %w", step.name, ref.ID, err))
			if noteErr := s.noteFailure(ctx, ref, err); noteErr != nil {
				errs = append(errs, noteErr)
			}
		}
	}
	if s.OnStuck != nil {
		n, err := s.repo.CountStuck(ctx)
		if err != nil {
			errs = append(errs, err)
		} else {
			s.OnStuck(n)
		}
	}
	return errors.Join(errs...)
}

// noteFailure отодвигает следующую попытку сессии и при необходимости помечает её для ручного разбора.
func (s *Service) noteFailure(ctx context.Context, ref Ref, cause error) error {
	if ctx.Err() != nil {
		return nil // остановка, а не сбой сессии
	}
	f := Failure{Reason: "repeated_failures", Threshold: s.opts.FailureThreshold, Base: s.opts.BaseBackoff, Max: s.opts.MaxBackoff}
	var attention *attentionError
	if errors.As(cause, &attention) {
		f.Escalate, f.Reason = true, attention.reason
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		_, escalated, err := s.repo.RecordFailure(ctx, ref.ID, f)
		if err != nil || !escalated {
			return err
		}
		return s.audit.Record(ctx, auditChain(ref.FundID), &ref.FundID, nil, "signing.needs_attention",
			map[string]any{"session_id": ref.ID, "reason": f.Reason})
	})
	if err != nil {
		return fmt.Errorf("record failure of session %s: %w", ref.ID, err)
	}
	return nil
}

func participants(sess domain.Session, pick func(domain.Signer) []byte) []Participant {
	out := make([]Participant, 0, len(sess.Signers))
	for _, g := range sess.Signers {
		out = append(out, Participant{MemberID: g.MemberID.String(), Data: pick(g)})
	}
	return out
}

func (s *Service) buildPackage(ctx context.Context, sess domain.Session) (domain.Package, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
	defer cancel()
	return s.provider.BuildSigningPackage(ctx, BuildRequest{
		RequestID: buildRequestID(sess.ID), FundID: sess.FundID.String(), Recipient: sess.Recipient,
		AmountZat: sess.AmountZat, MaxFeeZat: sess.MaxFeeZat,
		Commitments: participants(sess, func(g domain.Signer) []byte { return g.Commitment }),
	})
}

// buildFailure возвращает причину закрытия, если ошибка сборки окончательна: повтор не поможет.
func buildFailure(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrFeeLimitExceeded):
		return domain.ReasonFeeLimit, true
	case errors.Is(err, ErrInsufficientFunds):
		return domain.ReasonInsufficient, true
	case errors.Is(err, ErrInvalidAddress):
		return domain.ReasonInvalidAddress, true
	case errors.Is(err, ErrInvalidInput):
		return domain.ReasonInvalidInput, true
	}
	return "", false
}

// buildOne собирает пакет для сессии. Сборка идёт вне транзакции: провайдер может работать
// долго, а блокировка фонда остановила бы голосование и деньги. Временная ошибка оставляет
// сессию как есть, следующий запуск повторит сборку с тем же RequestID.
func (s *Service) buildOne(ctx context.Context, ref Ref) error {
	sess, err := s.repo.Get(ctx, ref.ID)
	if err != nil {
		return err
	}
	if sess.Status != domain.PreparingPackage {
		return nil
	}
	pkg, err := s.buildPackage(ctx, sess)
	if reason, terminal := buildFailure(err); terminal {
		return s.retireLocked(ctx, sess, []domain.Status{domain.PreparingPackage}, domain.Failed, reason, false)
	}
	if err != nil {
		return err
	}
	// Пустой пакет нарушил бы схему БД и значил бы сбой протокола: считаем это временной ошибкой провайдера.
	if pkg.ID == "" || len(pkg.Data) == 0 || len(pkg.VerificationPayload) == 0 {
		return errEmptyPackage
	}
	// Провайдер обязан уложиться в лимит комиссии заявки. Если нет, пакет не годится: его нужно
	// отменить, и только после этого можно вернуть резерв.
	if pkg.FeeZat < 0 || pkg.FeeZat > sess.MaxFeeZat {
		if err := s.cancelByID(ctx, sess.FundID, pkg.ID, false); err != nil {
			return err
		}
		return s.retireLocked(ctx, sess, []domain.Status{domain.PreparingPackage}, domain.Failed, domain.ReasonFeeLimit, false)
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, sess.FundID); err != nil {
			return err
		}
		now, err := s.repo.DBNow(ctx)
		if err != nil {
			return err
		}
		cur, err := s.repo.Get(ctx, sess.ID)
		if err != nil {
			return err
		}
		// Сессию могли просрочить, пока строился пакет: тогда пакет отменит expireOne.
		if cur.Status != domain.PreparingPackage || !cur.Deadline.After(now) {
			return nil
		}
		if ok, err := s.repo.StorePackage(ctx, cur.ID, pkg, now); err != nil || !ok {
			return err
		}
		if err := s.proposals.Advance(ctx, cur.ProposalID, []ProposalStatus{ProposalApproved}, ProposalSigning); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(cur.FundID), &cur.FundID, nil, "signing.package_ready",
			map[string]any{"session_id": cur.ID, "proposal_id": cur.ProposalID}); err != nil {
			return err
		}
		return s.events.Publish(ctx, cur.FundID, "signing.package_ready", map[string]any{
			"signing_session_id": cur.ID, "proposal_id": cur.ProposalID, "deadline": cur.Deadline.UTC(),
		}, cur.SignerIDs())
	})
}

// broadcastOne отправляет подписанную транзакцию. Запрос к провайдеру одинаков при каждом
// повторе: после таймаута транзакция могла уйти в сеть, и провайдер вернёт тот же txid, а не
// отправит второй раз. Пока ответа нет, сессия остаётся в broadcasting, резерв и пакет не трогаем.
//
// Резерв возвращается только при однозначном ответе, что транзакции в сети быть не может.
// Таких ответов три: неверная доля подписи, лимит комиссии и нехватка денег. Остальное
// неоднозначно. «Пакет не найден или закрыт» значит, что пакет отменён или его транзакция истекла,
// но не говорит, уходила ли она; «уже отправлен» значит, что она ушла, а её txid нам неизвестен.
// В этих случаях (и при ошибке ввода) сессия помечается для ручного разбора, деньги не трогаются.
func (s *Service) broadcastOne(ctx context.Context, ref Ref) error {
	sess, err := s.repo.Get(ctx, ref.ID)
	if err != nil {
		return err
	}
	if sess.Status != domain.Broadcasting || sess.Package == nil {
		return nil
	}
	txid, err := s.aggregate(ctx, sess)
	switch {
	case err == nil:
		return s.storeBroadcast(ctx, sess, txid)
	case errors.Is(err, ErrInvalidShare):
		// Какая именно доля плохая, неизвестно, а использованные nonces повторно не годятся:
		// попытка закрывается, подписи собираются заново в замене.
		return s.abandon(ctx, sess, domain.ReasonInvalidShare, true)
	case errors.Is(err, ErrFeeLimitExceeded):
		return s.abandon(ctx, sess, domain.ReasonFeeLimit, false)
	case errors.Is(err, ErrInsufficientFunds):
		return s.abandon(ctx, sess, domain.ReasonInsufficient, false)
	case errors.Is(err, ErrConflict):
		return needsAttention("package_already_submitted", err)
	case errors.Is(err, ErrNotFound):
		return needsAttention("package_unknown_or_closed", err)
	case errors.Is(err, ErrInvalidInput):
		return needsAttention("aggregate_invalid_input", err)
	}
	return err
}

func (s *Service) aggregate(ctx context.Context, sess domain.Session) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
	defer cancel()
	return s.provider.AggregateAndBroadcast(ctx, AggregateRequest{
		RequestID: aggregateRequestID(sess.ID), FundID: sess.FundID.String(), PackageID: sess.Package.ID,
		Shares: participants(sess, func(g domain.Signer) []byte { return g.Share }),
	})
}

func (s *Service) storeBroadcast(ctx context.Context, sess domain.Session, txid string) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, sess.FundID); err != nil {
			return err
		}
		cur, err := s.repo.Get(ctx, sess.ID)
		if err != nil {
			return err
		}
		switch {
		case cur.Status == domain.Broadcast && cur.Txid == txid:
			return nil // другой экземпляр уже записал тот же результат
		case cur.Status != domain.Broadcasting:
			return fmt.Errorf("session %s is %s, provider returned txid %s: states diverged", cur.ID, cur.Status, txid)
		}
		if ok, err := s.repo.StoreBroadcast(ctx, cur.ID, txid, s.now()); err != nil || !ok {
			return err
		}
		if err := s.proposals.Advance(ctx, cur.ProposalID, []ProposalStatus{ProposalSigning}, ProposalBroadcast); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, auditChain(cur.FundID), &cur.FundID, nil, "signing.broadcast",
			map[string]any{"session_id": cur.ID, "proposal_id": cur.ProposalID, "txid": txid}); err != nil {
			return err
		}
		return s.events.Publish(ctx, cur.FundID, "tx.broadcast", map[string]any{
			"proposal_id": cur.ProposalID, "txid": txid, "amount_zat": amountString(cur.AmountZat),
		}, nil)
	})
}

// abandon закрывает сессию после окончательного отказа провайдера при отправке. Резерв и
// замена возможны только после успешной отмены пакета: пока она не прошла, транзакция могла
// уйти в сеть, и сессия остаётся в broadcasting.
func (s *Service) abandon(ctx context.Context, sess domain.Session, reason string, replaceable bool) error {
	// После попытки отправки «пакета нет» не доказывает, что транзакция не ушла: это не успех.
	if err := s.cancelByID(ctx, sess.FundID, sess.Package.ID, true); err != nil {
		return err
	}
	return s.retireLocked(ctx, sess, []domain.Status{domain.Broadcasting}, domain.Failed, reason, replaceable)
}

// expireOne отменяет сессию, у которой вышел срок до попытки отправки. Порядок важен: сначала
// под блокировкой фонда сессия переводится в expired (подписи после этого не принимаются), и
// только потом пакет отменяется у провайдера. Так подпись, принятая в последний момент, не может
// запустить отправку отменённого пакета: приём подписи и отмена по сроку решаются по одним
// часам БД под одной блокировкой, и выигрывает только одно из двух. Пока отмена не удалась,
// сессия остаётся expired с отметкой retire_from, а замена и возврат резерва ждут.
func (s *Service) expireOne(ctx context.Context, ref Ref) error {
	var sess domain.Session
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, ref.FundID); err != nil {
			return err
		}
		cur, err := s.repo.Get(ctx, ref.ID)
		if err != nil {
			return err
		}
		switch {
		case cur.Status.BeforeBroadcast():
			expired, err := s.repo.Expire(ctx, cur.ID, s.now())
			if err != nil || !expired {
				return err
			}
			if err := s.audit.Record(ctx, auditChain(cur.FundID), &cur.FundID, nil, "signing.session_expired",
				map[string]any{"session_id": cur.ID, "proposal_id": cur.ProposalID, "attempt": cur.Attempt}); err != nil {
				return err
			}
			cur.RetireFrom, cur.Status = cur.Status, domain.Expired
			sess = cur
		case cur.Status == domain.Expired && cur.RetireFrom != "":
			sess = cur
		}
		return nil
	})
	if err != nil || sess.ID == uuid.Nil {
		return err
	}
	if err := s.cancelPackage(ctx, sess); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, sess.FundID); err != nil {
			return err
		}
		cur, err := s.repo.Get(ctx, sess.ID)
		if err != nil {
			return err
		}
		if cur.Status != domain.Expired || cur.RetireFrom == "" {
			return nil // другой экземпляр уже довёл дело
		}
		if ok, err := s.repo.FinishRetire(ctx, cur.ID, s.now()); err != nil || !ok {
			return err
		}
		return s.decide(ctx, cur, domain.ReasonDeadline, true)
	})
}

// cancelPackage отменяет у провайдера пакет просроченной сессии. Если пакет мог быть собран, а
// ответ не сохранился (сессия была в preparing_package), его идентификатор находится повтором
// сборки с тем же RequestID.
func (s *Service) cancelPackage(ctx context.Context, sess domain.Session) error {
	var packageID string
	switch {
	case sess.Package != nil:
		packageID = sess.Package.ID
	case sess.RetireFrom == domain.PreparingPackage:
		pkg, err := s.buildPackage(ctx, sess)
		if _, terminal := buildFailure(err); terminal {
			return nil // провайдер отказал, значит пакета нет
		}
		if err != nil {
			return fmt.Errorf("find package to cancel: %w", err)
		}
		packageID = pkg.ID
	default:
		return nil
	}
	if packageID == "" {
		return needsAttention("package_without_id", errEmptyPackage)
	}
	return s.cancelByID(ctx, sess.FundID, packageID, false)
}

// cancelByID освобождает ноты пакета у провайдера. Без успешной отмены новый пакет для той же
// траты собирать нельзя, а резерв возвращать рано. afterBroadcastAttempt: отправка уже
// пробовалась, поэтому «пакет не найден или закрыт» не доказывает, что транзакция не ушла.
// «Уже отправлен» при отмене это всегда расхождение состояний. Оба случая ждут ручного разбора.
func (s *Service) cancelByID(ctx context.Context, fundID uuid.UUID, packageID string, afterBroadcastAttempt bool) error {
	ctx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
	defer cancel()
	err := s.provider.CancelSigningPackage(ctx, fundID.String(), packageID)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound) && !afterBroadcastAttempt:
		return nil
	case errors.Is(err, ErrNotFound):
		return needsAttention("package_missing_after_broadcast_attempt", fmt.Errorf("cancel signing package: %w", err))
	case errors.Is(err, ErrConflict):
		return needsAttention("package_already_submitted", fmt.Errorf("cancel signing package: %w", err))
	}
	return fmt.Errorf("cancel signing package: %w", err)
}

// retireLocked закрывает сессию в новой транзакции под блокировкой фонда. Если за время вызовов
// провайдера статус изменился, ничего не делает.
func (s *Service) retireLocked(ctx context.Context, sess domain.Session, from []domain.Status, to domain.Status, reason string, replaceable bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.funds.LockFund(ctx, sess.FundID); err != nil {
			return err
		}
		cur, err := s.repo.Get(ctx, sess.ID)
		if err != nil {
			return err
		}
		if !statusIn(cur.Status, from) {
			return nil
		}
		return s.retire(ctx, cur, to, reason, replaceable)
	})
}

func statusIn(status domain.Status, set []domain.Status) bool {
	for _, candidate := range set {
		if status == candidate {
			return true
		}
	}
	return false
}

// retire закрывает сессию и решает судьбу заявки. Вызывается под блокировкой фонда.
func (s *Service) retire(ctx context.Context, cur domain.Session, to domain.Status, reason string, replaceable bool) error {
	moved, err := s.repo.Move(ctx, cur.ID, []domain.Status{cur.Status}, to, reason, s.now())
	if err != nil || !moved {
		return err
	}
	if err := s.audit.Record(ctx, auditChain(cur.FundID), &cur.FundID, nil, "signing.session_"+string(to),
		map[string]any{"session_id": cur.ID, "proposal_id": cur.ProposalID, "attempt": cur.Attempt, "reason": reason}); err != nil {
		return err
	}
	return s.decide(ctx, cur, reason, replaceable)
}

// decide определяет судьбу заявки после закрытия сессии: замена с новыми commitments, если
// попытки ещё есть, иначе отказ и возврат резерва.
func (s *Service) decide(ctx context.Context, cur domain.Session, reason string, replaceable bool) error {
	// Заявка уходит в signing, когда пакет готов; до этого она остаётся approved.
	proposalFrom := ProposalApproved
	if cur.Package != nil {
		proposalFrom = ProposalSigning
	}
	if replaceable && cur.Attempt < s.opts.MaxAttempts {
		return s.replace(ctx, cur, proposalFrom, s.now())
	}
	return s.giveUp(ctx, cur, proposalFrom, reason)
}

// replace создаёт сессию взамен закрытой: те же подписанты, пустые commitments, новый срок.
// Резерв сохраняется, заявка возвращается в approved.
func (s *Service) replace(ctx context.Context, old domain.Session, proposalFrom ProposalStatus, now time.Time) error {
	signers := make([]domain.Signer, 0, len(old.Signers))
	for _, g := range old.Signers {
		signers = append(signers, domain.Signer{MemberID: g.MemberID})
	}
	id, err := s.repo.Insert(ctx, NewSession{
		FundID: old.FundID, ProposalID: old.ProposalID, ProposalVersion: old.ProposalVersion, Attempt: old.Attempt + 1,
		Status: domain.CollectingCommitments, Recipient: old.Recipient, AmountZat: old.AmountZat, MaxFeeZat: old.MaxFeeZat,
		TTL: s.opts.SessionTTL, Signers: signers,
	}, now)
	if err != nil {
		return err
	}
	if err := s.proposals.Advance(ctx, old.ProposalID, []ProposalStatus{proposalFrom}, ProposalApproved); err != nil {
		return err
	}
	return s.audit.Record(ctx, auditChain(old.FundID), &old.FundID, nil, "signing.session_replaced",
		map[string]any{"session_id": old.ID, "replacement_id": id, "proposal_id": old.ProposalID, "attempt": old.Attempt + 1})
}

// giveUp завершает заявку отказом и возвращает резерв. Ключ ledger делает возврат единственным.
func (s *Service) giveUp(ctx context.Context, cur domain.Session, proposalFrom ProposalStatus, reason string) error {
	if err := s.ledger.Release(ctx, cur.FundID, releaseKey(cur.ProposalID), cur.Reserved()); err != nil {
		return fmt.Errorf("release reserve of proposal %s: %w", cur.ProposalID, err)
	}
	if err := s.proposals.Advance(ctx, cur.ProposalID, []ProposalStatus{proposalFrom}, ProposalFailed); err != nil {
		return err
	}
	if err := s.audit.Record(ctx, auditChain(cur.FundID), &cur.FundID, nil, "signing.proposal_failed",
		map[string]any{"session_id": cur.ID, "proposal_id": cur.ProposalID, "reason": reason}); err != nil {
		return err
	}
	return s.events.Publish(ctx, cur.FundID, "tx.failed", map[string]any{
		"proposal_id": cur.ProposalID, "reason": domain.EventReason(reason),
	}, nil)
}

// reconcileOne запрашивает у провайдера статус транзакции, исход которой не пришёл событием.
// Исход применяется теми же методами, что и события потока, поэтому повтор безопасен.
func (s *Service) reconcileOne(ctx context.Context, ref Ref) error {
	sess, err := s.repo.Get(ctx, ref.ID)
	if err != nil {
		return err
	}
	if sess.Status != domain.Broadcast || sess.Outcome != "" || sess.Package == nil {
		return nil
	}
	// Отметка ставится до запроса: недоступный провайдер не вызывает опрос на каждом запуске.
	if err := s.repo.TouchChecked(ctx, sess.ID); err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
	defer cancel()
	status, err := s.provider.TransactionStatus(callCtx, sess.Txid)
	if err != nil {
		return fmt.Errorf("transaction status: %w", err)
	}
	switch status.State {
	case TxConfirmed:
		return s.OnTxConfirmed(ctx, sess.FundID, sess.Txid, sess.AmountZat, sess.Package.FeeZat)
	case TxFailed:
		return s.OnTxFailed(ctx, sess.FundID, sess.Txid, status.FailureReason)
	}
	return nil
}
