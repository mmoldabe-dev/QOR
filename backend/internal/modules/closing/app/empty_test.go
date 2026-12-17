package app_test

import (
	"slices"
	"strings"
	"testing"

	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
)

// outboxOrder возвращает типы событий фонда из списка в порядке записи.
func (f *fixture) outboxOrder(types ...string) []string {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT type FROM outbox WHERE fund_id = $1 AND type = ANY($2) ORDER BY id", f.fundID, types)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var eventType string
		if err := rows.Scan(&eventType); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, eventType)
	}
	return out
}

// wantClosedWithoutPayout проверяет итог закрытия без выплаты: фонд closed, события и аудит по порядку, заявок нет.
func (f *fixture) wantClosedWithoutPayout(actor bool) {
	f.t.Helper()
	t := f.t
	if f.fundStatus() != "closed" {
		t.Fatalf("fund status = %s, want closed", f.fundStatus())
	}
	if got := f.outboxOrder("fund.closing", "fund.closed"); !slices.Equal(got, []string{"fund.closing", "fund.closed"}) {
		t.Errorf("events in order = %v, want fund.closing then fund.closed", got)
	}
	// Выплаты не было, поэтому payout_proposal_id в событии нет: схема объявляет его необязательным.
	if closed := f.events("fund.closed"); len(closed) != 1 || len(closed[0].Data) != 0 || len(closed[0].MemberIDs) != 0 {
		t.Errorf("fund.closed events = %+v", closed)
	}
	for _, action := range []string{"fund.closing", "fund.closed"} {
		entries := f.audit(action)
		if len(entries) != 1 || (entries[0].Actor != nil) != actor {
			t.Errorf("%s audit = %+v, want one entry (actor: %v)", action, entries, actor)
		}
	}
	if entries := f.audit("fund.closed"); len(entries) == 1 && !strings.Contains(entries[0].Payload, `"reason":"nothing_payable"`) {
		t.Errorf("fund.closed audit payload = %s", entries[0].Payload)
	}
	if n := f.count("SELECT count(*) FROM proposals WHERE fund_id = $1 AND kind = 'closing'", f.fundID); n != 0 {
		t.Errorf("closing proposals = %d, want none", n)
	}
	if v, err := f.svc.Audit.Verify(ctx, "fund:"+f.fundID.String()); err != nil || !v.Valid {
		t.Errorf("audit chain: %+v, %v", v, err)
	}
}

// Пустой фонд закрывается сразу при начале закрытия: платить нечего, заявка на выплату не нужна.
func TestStartClosesEmptyFundImmediately(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	view := f.start()
	if view.Status != "closed" || len(view.Blockers) != 0 || len(view.Payouts) != 0 || view.PoolZat != 0 {
		t.Errorf("view = %+v", view)
	}
	f.wantClosedWithoutPayout(true)
	f.wantBooks(0, 0, 0, 0)

	wantCode(t, f.startErr(), "fund_state_conflict")
	_, err := f.payout(maxFee)
	wantCode(t, err, "fund_state_conflict")
	assertFrozen(t, f, "closed")
}

// Пыль не больше комиссии по умолчанию делить нечем: фонд закрывается сразу, пыль остаётся в нём. Один
// лишний zatoshi уже делится, и тогда нужен обычный путь через выплату.
func TestStartClosesFundWithDustBelowFee(t *testing.T) {
	// Три участника: комиссия по умолчанию 25 000.
	for _, tc := range []struct {
		deposit int64
		closed  bool
	}{{20_000, true}, {25_000, true}, {25_001, false}} {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, tc.deposit)
		view := f.start()
		if tc.closed {
			if view.Status != "closed" || f.fundStatus() != "closed" {
				t.Errorf("deposit %d: status = %s, want closed", tc.deposit, view.Status)
			}
			f.wantClosedWithoutPayout(true)
			f.wantBooks(tc.deposit, 0, -tc.deposit, 0)
			continue
		}
		if view.Status != "closing" || len(view.Payouts) != 3 || view.Payouts[0].PayoutZat != 1 {
			t.Errorf("deposit %d: view = %+v, want closing with a one zatoshi payout", tc.deposit, view)
		}
		if len(f.events("fund.closed")) != 0 {
			t.Errorf("deposit %d: fund.closed was published", tc.deposit)
		}
	}
}

// Закрывающийся фонд с делимым пулом требует обычной выплаты; повторные вызовы закрытия идемпотентны.
func TestRepeatedStartIsIdempotentWhilePoolIsPayable(t *testing.T) {
	f := fundedClosing(t)
	for range 3 {
		view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
		if err != nil || view.Status != "closing" || view.PoolZat != 900_000 {
			t.Fatalf("repeated start: %+v, %v", view, err)
		}
	}
	_, err := f.svc.Closing.Start(ctx, f.users[alice], f.fundID)
	wantCode(t, err, "forbidden")
	if n, m := len(f.events("fund.closing")), len(f.audit("fund.closing")); n != 1 || m != 1 {
		t.Errorf("fund.closing events = %d, audit entries = %d, want 1 and 1", n, m)
	}
	if len(f.events("fund.closed")) != 0 || f.fundStatus() != "closing" {
		t.Errorf("a payable fund was closed: %s", f.fundStatus())
	}

	// Выплата в процессе держит все деньги в резерве, но закрывать фонд нельзя: выплату нужно довести.
	f.addressesExcept(bob)
	p := f.approve(f.mustPayout(maxFee))
	f.wantBooks(0, 900_000, -900_000, 0)
	view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil || view.Status != "closing" {
		t.Fatalf("start during a payout: %+v, %v", view, err)
	}
	wantBlockers(t, view.Blockers, closing.PayoutInProgress)

	// Выплата упала, деньги вернулись: пул снова делимый, фонд остаётся в closing.
	f.failChain(p, f.broadcast(p))
	if view, err = f.svc.Closing.Start(ctx, f.users[owner], f.fundID); err != nil || view.Status != "closing" {
		t.Fatalf("start after a failed payout: %+v, %v", view, err)
	}
	if len(f.events("fund.closed")) != 0 {
		t.Error("fund.closed was published")
	}
}

// Если уже после начала закрытия делить нечего, владелец закрывает фонд тем же вызовом; выплата отказывает с подсказкой.
func TestStartClosesClosingFundWhenNothingIsPayable(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	f.start()
	f.addressesExcept(alice, bob)
	// Деньги ушли в резерв вне заявок (комиссии, пыль): остаётся 20 000, меньше комиссии по умолчанию.
	if err := f.svc.Ledger.Reserve(ctx, f.fundID, "drain", ledgerdomain.AccAvailable, 80_000); err != nil {
		t.Fatal(err)
	}
	view := f.closingView()
	for _, p := range view.Payouts {
		if p.PayoutZat != 0 {
			t.Errorf("preview payout = %+v, want nothing payable", p)
		}
	}
	small, err := f.payout(5_000) // с меньшей комиссией платить можно, но по умолчанию делить уже нечего
	if err != nil {
		t.Fatalf("payout with a small fee: %v", err)
	}
	// Отменяем её: фонд остаётся в closing без открытой выплаты.
	if _, err := f.svc.Proposals.Cancel(ctx, f.users[owner], small.ID, small.Version); err != nil {
		t.Fatal(err)
	}
	_, err = f.payout(maxFee)
	wantCode(t, err, "invalid_amount")

	closed, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil || closed.Status != "closed" || len(closed.Payouts) != 0 {
		t.Fatalf("closing a fund with nothing payable: %+v, %v", closed, err)
	}
	if f.fundStatus() != "closed" {
		t.Fatalf("fund status = %s", f.fundStatus())
	}
	if got := f.outboxOrder("fund.closing", "fund.closed"); !slices.Equal(got, []string{"fund.closing", "fund.closed"}) {
		t.Errorf("events in order = %v", got)
	}
	if e := f.events("fund.closed"); len(e) != 1 || len(e[0].Data) != 0 {
		t.Errorf("fund.closed events = %+v", e)
	}
	// Повтор после закрытия это уже конфликт состояния.
	wantCode(t, f.startErr(), "fund_state_conflict")
	assertFrozen(t, f, "closed")
}

// Заявка в полёте может вернуть деньги в фонд: пока она не завершена, закрывать нечего, а потом можно.
func TestInFlightProposalKeepsFundClosingUntilItFinishes(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	p := f.approve(f.mustSpend(80_000)) // резерв 95 000, свободно 5 000
	f.wantBooks(5_000, 95_000, -100_000, 0)

	view := f.start()
	if view.Status != "closing" {
		t.Fatalf("status = %s, want closing: the proposal in flight may still return money", view.Status)
	}
	view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil || view.Status != "closing" {
		t.Fatalf("start while in flight: %+v, %v", view, err)
	}
	wantBlockers(t, view.Blockers, closing.ProposalsInFlight)

	f.confirmChain(p, f.broadcast(p))
	// Неиспользованные 5 000 комиссии вернулись: свободно 10 000, меньше комиссии по умолчанию.
	f.wantBooks(10_000, 0, -20_000, actualFee)
	view, err = f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil || view.Status != "closed" {
		t.Fatalf("start after the proposal finished: %+v, %v", view, err)
	}
	f.wantBooks(10_000, 0, -20_000, actualFee)
}

// Плановое закрытие пустого фонда тоже закрывает его сразу, от имени системы.
func TestScheduledStartClosesEmptyFundImmediately(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.endNow(1)
	f.startDue()
	f.wantClosedWithoutPayout(false)
	if e := f.events("fund.closing"); len(e) != 1 || e[0].Data["initiated_by"] != "schedule" {
		t.Errorf("fund.closing events = %+v", e)
	}
	f.startDue()
	if n := len(f.events("fund.closed")); n != 1 {
		t.Errorf("fund.closed events after a rerun = %d", n)
	}
}
