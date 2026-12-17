package app_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

type health struct {
	FailCount int
	Delayed   bool
	Attention string
}

func (f *fixture) health(sessionID uuid.UUID) health {
	f.t.Helper()
	var h health
	err := f.svc.DB.Pool().QueryRow(ctx, `SELECT fail_count, next_attempt_at > now(), coalesce(attention_reason, '')
		FROM signing_sessions WHERE id = $1`, sessionID).Scan(&h.FailCount, &h.Delayed, &h.Attention)
	if err != nil {
		f.t.Fatal(err)
	}
	return h
}

func (f *fixture) auditCount(action string) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = $2", f.fundID, action).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) track() *atomic.Int64 {
	var stuck atomic.Int64
	f.svc.Signing.OnStuck = func(n int) { stuck.Store(int64(n)) }
	return &stuck
}

// Больные сессии не вытесняют здоровые: после сбоя сессия уходит в конец очереди, и следующий
// проход берёт тех, кто не поместился в пачку.
func TestSickSessionsDoNotStarveHealthyOnes(t *testing.T) {
	f := newFixture(t, 10_000_000, 10_000_000)
	const total, batch = 105, 100
	var all []proposals.Proposal
	for range total {
		all = append(all, f.approved(1_000, 10_000))
	}
	// Первые сто по очереди больны, остальные пять здоровы и в первую пачку не попадают.
	sick := map[string]bool{}
	var healthy []proposals.Proposal
	var sickProposals []proposals.Proposal
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT id, proposal_id FROM signing_sessions ORDER BY next_attempt_at, id")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]proposals.Proposal{}
	for _, p := range all {
		byID[p.ID] = p
	}
	for i := 0; rows.Next(); i++ {
		var sessionID, proposalID uuid.UUID
		if err := rows.Scan(&sessionID, &proposalID); err != nil {
			t.Fatal(err)
		}
		if i < batch {
			sick["signing:"+sessionID.String()+":build"] = true
			sickProposals = append(sickProposals, byID[proposalID])
		} else {
			healthy = append(healthy, byID[proposalID])
		}
	}
	rows.Close()
	f.provider.set(func(p *flakyProvider) { p.buildFailIDs = sick })

	if err := f.svc.Signing.Process(ctx); !errors.Is(err, errUnavailable) {
		t.Fatalf("first pass: %v", err)
	}
	// Второй проход без ожидания: больные в паузе, очередь доходит до здоровых.
	if err := f.svc.Signing.Process(ctx); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	for _, p := range healthy {
		if got := f.get(p).Status; got != proposals.Signing {
			t.Errorf("healthy proposal is %s, want signing: it was starved", got)
		}
	}
	for _, p := range sickProposals[:3] {
		s := f.session(p)
		if h := f.health(s.ID); s.Status != "preparing_package" || h.FailCount != 1 || !h.Delayed {
			t.Errorf("sick session %+v, health %+v", s, h)
		}
	}
	// Пока пауза не вышла, больных не трогают.
	builds := len(f.provider.callsOf("build"))
	if err := f.svc.Signing.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(f.provider.callsOf("build")); n != builds {
		t.Errorf("sick sessions were retried during backoff: %d new calls", n-builds)
	}
}

// После порога сбоев сессия помечается для ручного разбора один раз; метрика отражает число таких
// сессий, а пометка снимается, когда сессия пошла дальше.
func TestRepeatedFailuresEscalateOnceAndClearOnProgress(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	stuck := f.track()
	p := f.approved(amount, maxFee)
	s := f.session(p)
	f.provider.set(func(p *flakyProvider) { p.buildFailures = 1_000 })
	for i := 1; i <= 7; i++ {
		if err := f.processErr(); !errors.Is(err, errUnavailable) {
			t.Fatalf("pass %d: %v", i, err)
		}
		h := f.health(s.ID)
		wantAttention := i >= 5
		if h.FailCount != i || (h.Attention != "") != wantAttention {
			t.Fatalf("pass %d: health %+v", i, h)
		}
	}
	if got := f.health(s.ID).Attention; got != "repeated_failures" {
		t.Errorf("attention reason = %q", got)
	}
	if n := f.auditCount("signing.needs_attention"); n != 1 || stuck.Load() != 1 {
		t.Errorf("audit entries = %d, stuck gauge = %d, want 1 and 1", n, stuck.Load())
	}
	f.provider.set(func(p *flakyProvider) { p.buildFailures = 0 })
	f.process()
	if h := f.health(s.ID); h.Attention != "" || h.FailCount != 0 || stuck.Load() != 0 {
		t.Errorf("after recovery: health %+v, stuck gauge %d", h, stuck.Load())
	}
}

// Неоднозначный ответ при отправке: деньги не трогаются, сессия сразу помечается для ручного разбора
// и не занимает очередь.
func TestAmbiguousAggregateAnswersEscalateWithoutReleasing(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		reason string
	}{
		"already_submitted": {walletdomain.ErrConflict, "package_already_submitted"},
		"package_closed":    {walletdomain.ErrNotFound, "package_unknown_or_closed"},
		"invalid_input":     {walletdomain.ErrInvalidInput, "aggregate_invalid_input"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1_000_000, 1_000_000)
			stuck := f.track()
			p := f.approved(amount, maxFee)
			s := f.ready(p)
			f.mustShare(s.ID, 0)
			f.mustShare(s.ID, 1)
			f.provider.set(func(p *flakyProvider) { p.aggregateErr = tc.err })
			if err := f.svc.Signing.Process(ctx); !errors.Is(err, tc.err) {
				t.Fatalf("process: %v", err)
			}
			if h := f.health(s.ID); h.Attention != tc.reason || !h.Delayed {
				t.Fatalf("health %+v, want attention %q and a delay", h, tc.reason)
			}
			if f.session(p).Status != "broadcasting" || f.get(p).Status != proposals.Signing || len(f.provider.callsOf("cancel")) != 0 {
				t.Error("state changed or the package was cancelled after an ambiguous answer")
			}
			f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
			if f.auditCount("signing.needs_attention") != 1 || stuck.Load() != 1 {
				t.Errorf("audit entries %d, stuck gauge %d", f.auditCount("signing.needs_attention"), stuck.Load())
			}
			calls := len(f.provider.callsOf("aggregate"))
			if err := f.svc.Signing.Process(ctx); err != nil || len(f.provider.callsOf("aggregate")) != calls {
				t.Errorf("a delayed session was retried at once: %v", err)
			}
			// Провайдер пришёл в себя: сессия доходит до отправки, пометка снимается.
			f.provider.set(func(p *flakyProvider) { p.aggregateErr = nil })
			f.process()
			if f.get(p).Status != proposals.Broadcast || stuck.Load() != 0 || f.health(s.ID).Attention != "" {
				t.Errorf("after recovery: proposal %s, gauge %d", f.get(p).Status, stuck.Load())
			}
		})
	}
}

// Отмена после попытки отправки не может подтвердить, что транзакции нет, если пакет «не найден».
func TestMissingPackageAfterBroadcastAttemptKeepsReserve(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)
	f.provider.set(func(p *flakyProvider) {
		p.aggregateErr = walletdomain.ErrInvalidShare
		p.cancelErr = walletdomain.ErrNotFound
	})
	if err := f.svc.Signing.Process(ctx); !errors.Is(err, walletdomain.ErrNotFound) {
		t.Fatalf("process: %v", err)
	}
	if h := f.health(s.ID); h.Attention != "package_missing_after_broadcast_attempt" {
		t.Errorf("health %+v", h)
	}
	if f.session(p).Status != "broadcasting" || f.get(p).Status != proposals.Signing {
		t.Error("state changed")
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
}

// Подпись, пришедшая после того, как сессия закрыта по сроку, не может запустить отправку
// пакета, который сейчас отменяется: закрытие идёт до отмены, под той же блокировкой и по часам БД.
func TestShareCannotRaceWithPackageCancellation(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.expire(s.ID)

	var lateErr error
	f.provider.set(func(pr *flakyProvider) {
		pr.onCancel = func() { _, lateErr = f.share(s.ID, 1, "last-second-share") }
	})
	f.process()
	wantCode(t, lateErr, "signing_session_closed")
	rows := f.sessions(p)
	if len(rows) != 2 || rows[0].Status != "expired" || rows[1].Status != "collecting_commitments" {
		t.Fatalf("sessions = %+v", rows)
	}
	if n := len(f.provider.callsOf("aggregate")); n != 0 {
		t.Errorf("aggregate called %d times for a cancelled package", n)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
}

// Решение о сроке принимается по часам БД: подпись в последний момент и отмена по сроку
// не могут выиграть обе. Если подпись принята до срока, отправка запускается, а отмены нет.
func TestShareAcceptedBeforeDeadlineWinsOverExpiry(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)
	f.expire(s.ID) // срок вышел уже после приёма всех долей
	f.process()
	if f.get(p).Status != proposals.Broadcast || len(f.provider.callsOf("cancel")) != 0 || len(f.sessions(p)) != 1 {
		t.Errorf("proposal %s, cancels %d, sessions %d", f.get(p).Status, len(f.provider.callsOf("cancel")), len(f.sessions(p)))
	}
}

// Пакет дороже лимита заявки, даже если провайдер его собрал: пакет отменяется, резерв возвращается.
func TestPackageFeeAboveLimitIsRefusedAndCancelled(t *testing.T) {
	for name, fee := range map[string]walletdomain.Zatoshi{"above_limit": maxFee + 1, "negative": -1} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1_000_000, 1_000_000)
			p := f.approved(amount, maxFee)
			s := f.session(p)
			f.provider.set(func(pr *flakyProvider) { pr.buildFee = &fee; pr.cancelFailures = 1 })
			// Пока отмена не прошла, резерв не возвращается.
			if err := f.processErr(); !errors.Is(err, errUnavailable) {
				t.Fatalf("process: %v", err)
			}
			if f.session(p).Status != "preparing_package" || f.get(p).Status != proposals.Approved {
				t.Fatal("session closed before the package was cancelled")
			}
			f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
			f.process()
			if got := f.session(p); got.Status != "failed" || got.Reason != "fee_limit_exceeded" || f.get(p).Status != proposals.Failed {
				t.Fatalf("session %+v, proposal %s", got, f.get(p).Status)
			}
			f.wantBalances(1_000_000, 0, -1_000_000, 0)
			if c := f.provider.callsOf("cancel"); len(c) != 2 || c[1].requestID != "signing:"+s.ID.String()+":build" {
				t.Errorf("cancel calls = %+v", c)
			}
		})
	}
}

// Расхождение цепочки с заявкой это окончательная ошибка Conflict: деньги не двигаются.
func TestChainOutcomeMismatchIsAFinalConflict(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	txid := f.broadcast(p)
	for _, args := range [][2]int64{
		{amount + 1, actualFee}, // другая сумма
		{amount, maxFee + 1},    // комиссия выше лимита заявки
		{amount, -1},            // отрицательная комиссия
	} {
		err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, args[0], args[1])
		wantCode(t, err, "tx_outcome_mismatch")
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	if f.get(p).Status != proposals.Broadcast || len(f.events("tx.confirmed")) != 0 {
		t.Errorf("proposal %s, confirmed events %d", f.get(p).Status, len(f.events("tx.confirmed")))
	}
	// Верные цифры по-прежнему проходят.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if f.get(p).Status != proposals.Confirmed {
		t.Errorf("status = %s", f.get(p).Status)
	}
}

// Провайдер вернул пакет без данных: это сбой протокола, а не нарушение схемы БД. Сессия остаётся
// собираемой, повтор после исправления проходит.
func TestEmptyPackageIsATransientProviderError(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.session(p)
	f.provider.set(func(pr *flakyProvider) { pr.buildEmpty = true })
	err := f.processErr()
	if err == nil || !strings.Contains(err.Error(), "empty signing package") {
		t.Fatalf("process: %v", err)
	}
	if got := f.session(p); got.Status != "preparing_package" || got.PackageID != "" || f.get(p).Status != proposals.Approved {
		t.Fatalf("session %+v, proposal %s", got, f.get(p).Status)
	}
	if h := f.health(s.ID); h.FailCount != 1 || !h.Delayed {
		t.Errorf("health %+v", h)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	f.provider.set(func(pr *flakyProvider) { pr.buildEmpty = false })
	f.process()
	if f.session(p).Status != "collecting_shares" {
		t.Errorf("session = %s after the provider recovered", f.session(p).Status)
	}
}

// Commitment, использованный в сессии подписи, нельзя отдать в голос, и наоборот: commitment
// голоса нельзя прислать как свежий для сессии. Повтор nonces раскрывает долю ключа.
func TestCommitmentReuseAcrossVotesAndSessionsIsRejected(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	first := f.ready(p)
	f.expire(first.ID)
	f.process()
	second := f.session(p)
	if second.Attempt != 2 {
		t.Fatalf("session = %+v", second)
	}
	// Голос на другой заявке уже несёт commitment: прислать его как свежий для сессии нельзя.
	other, err := f.svc.Proposals.Create(ctx, f.users[0], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: 5_000, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Другое"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.vote(0, other, "pending-vote-commitment"); err != nil {
		t.Fatal(err)
	}
	_, err = f.commit(second.ID, 0, "pending-vote-commitment")
	wantCode(t, err, "invalid_commitment")
	// Свежий commitment сессии нельзя отдать в голос.
	if _, err := f.commit(second.ID, 0, "session-fresh-commitment"); err != nil {
		t.Fatal(err)
	}
	third, err := f.svc.Proposals.Create(ctx, f.users[0], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: 6_000, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Третье"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.vote(0, third, "session-fresh-commitment")
	wantCode(t, err, "invalid_commitment")
	// Отклонён только этот голос: остальные голосуют, а сам участник голосует со свежим commitment.
	if _, err := f.vote(1, third, "alice-third-commitment"); err != nil {
		t.Fatal(err)
	}
	if got, err := f.vote(0, third, "owner-third-commitment"); err != nil || got.Status != proposals.Approved {
		t.Fatalf("vote with a fresh commitment: %+v, %v", got.Status, err)
	}
}

// Повторный commitment ловится и схемой БД: даже мимо проверок приложения вставить его нельзя.
func TestDatabaseRejectsReusedCommitments(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	_, err := f.svc.DB.Pool().Exec(ctx, `INSERT INTO proposal_votes (proposal_id, proposal_version, member_id, decision, commitment)
		SELECT proposal_id, proposal_version + 1, member_id, 'approve', commitment FROM proposal_votes WHERE proposal_id = $1 LIMIT 1`, p.ID)
	if err == nil || !strings.Contains(err.Error(), "proposal_votes_commitment_idx") {
		t.Errorf("duplicate vote commitment: %v", err)
	}

	first := f.ready(p)
	f.expire(first.ID)
	f.process()
	second := f.session(p)
	_, err = f.svc.DB.Pool().Exec(ctx, `UPDATE signing_signers SET commitment = old.commitment, commitment_at = now()
		FROM (SELECT member_id, commitment FROM signing_signers WHERE session_id = $1 LIMIT 1) old
		WHERE session_id = $2 AND signing_signers.member_id = old.member_id`, first.ID, second.ID)
	if err == nil || !strings.Contains(err.Error(), "signing_signers_digest_idx") {
		t.Errorf("commitment carried over to another session: %v", err)
	}
}
