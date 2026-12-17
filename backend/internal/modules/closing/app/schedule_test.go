package app_test

import (
	"strings"
	"sync"
	"testing"

	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

func (f *fixture) endNow(minutesAgo int) {
	f.t.Helper()
	f.exec("UPDATE funds SET ends_at = now() - make_interval(mins => $2) WHERE id = $1", f.fundID, minutesAgo)
}

func (f *fixture) startDue() {
	f.t.Helper()
	if err := f.svc.Closing.StartDue(ctx); err != nil {
		f.t.Fatal(err)
	}
}

// Фонд, у которого наступил ends_at, закрывается сам: от имени системы, события и аудит как у ручного начала.
func TestScheduledStartClosesEndedFund(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	voting := f.mustSpend(10_000)

	// Срок ещё не наступил.
	f.startDue()
	if f.fundStatus() != "active" || f.get(voting).Status != proposals.Voting {
		t.Fatal("a fund that has not ended was touched")
	}

	f.endNow(1)
	f.startDue()
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status = %s, want closing", f.fundStatus())
	}
	if f.get(voting).Status != proposals.Cancelled {
		t.Errorf("open proposal status = %s, want cancelled", f.get(voting).Status)
	}
	closingEvents := f.events("fund.closing")
	if len(closingEvents) != 1 || closingEvents[0].Data["initiated_by"] != "schedule" {
		t.Errorf("fund.closing events = %+v", closingEvents)
	}
	entries := f.audit("fund.closing")
	if len(entries) != 1 || entries[0].Actor != nil || !strings.Contains(entries[0].Payload, `"initiated_by":"schedule"`) {
		t.Errorf("fund.closing audit = %+v", entries)
	}
	cancelled := f.audit("proposal.cancelled")
	if len(cancelled) != 1 || cancelled[0].Actor != nil {
		t.Errorf("proposal.cancelled audit = %+v", cancelled)
	}

	// Повторные запуски ничего не меняют.
	f.startDue()
	f.startDue()
	if n := len(f.events("fund.closing")); n != 1 {
		t.Errorf("fund.closing events after reruns = %d, want 1", n)
	}
	// Повторное начало закрытия идемпотентно: делить есть что, фонд остаётся в closing.
	if err := f.startErr(); err != nil || f.fundStatus() != "closing" {
		t.Errorf("start of a closing fund: %v, status %s", err, f.fundStatus())
	}
}

// Закрытие, которому мешают препятствия, повторяется при каждом запуске, а в аудит причина попадает один раз.
func TestScheduledStartRetriesWhileBlockedAndAuditsOnce(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	pot := f.openPot("Билеты")
	f.endNow(1)

	for range 3 {
		f.startDue()
	}
	if f.fundStatus() != "active" {
		t.Fatalf("fund status = %s, want active while blocked", f.fundStatus())
	}
	blocked := f.audit("fund.closing_blocked")
	if len(blocked) != 1 || blocked[0].Actor != nil || !strings.Contains(blocked[0].Payload, `"blockers":["pots_not_empty"]`) ||
		!strings.Contains(blocked[0].Payload, `"initiated_by":"schedule"`) {
		t.Fatalf("closing_blocked audit after three runs = %+v", blocked)
	}
	if len(f.events("fund.closing")) != 0 {
		t.Error("a blocked start published fund.closing")
	}

	// Владелец перенёс дату окончания: новая дата это новое препятствие в аудите.
	f.endNow(2)
	f.startDue()
	f.startDue()
	if n := len(f.audit("fund.closing_blocked")); n != 2 {
		t.Errorf("closing_blocked audit entries after the date changed = %d, want 2", n)
	}

	// Препятствие снято: на следующем запуске закрытие начинается.
	if _, err := f.svc.Pots.Close(ctx, f.users[owner], pot); err != nil {
		t.Fatal(err)
	}
	f.startDue()
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status = %s, want closing after the blocker is gone", f.fundStatus())
	}
	if e := f.events("fund.closing"); len(e) != 1 || e[0].Data["initiated_by"] != "schedule" {
		t.Errorf("fund.closing events = %+v", e)
	}
}

// Заблокированные фонды занимают больше страницы, но не вытесняют остальные: один запуск обходит все фонды.
func TestScheduledStartWalksEveryEndedFund(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	owner := f.users[0]
	f.exec(`INSERT INTO funds (name, type, status, threshold, ends_at, created_by)
		SELECT 'blocked ' || g, 'temporary', 'active', 2, now() - interval '1 minute', $1 FROM generate_series(1, 105) g`, owner)
	f.exec(`INSERT INTO funds (name, type, status, threshold, ends_at, created_by)
		SELECT 'free ' || g, 'temporary', 'active', 2, now() - interval '1 minute', $1 FROM generate_series(1, 5) g`, owner)
	f.exec(`INSERT INTO fund_members (fund_id, user_id, role) SELECT id, $1, 'owner' FROM funds WHERE name LIKE 'blocked %'`, owner)
	f.exec(`INSERT INTO pots (fund_id, name, created_by_member_id)
		SELECT f.id, 'Билеты', m.id FROM funds f JOIN fund_members m ON m.fund_id = f.id WHERE f.name LIKE 'blocked %'`)

	f.startDue()
	// Денег у фондов нет: свободные закрываются сразу.
	if n := f.count("SELECT count(*) FROM funds WHERE name LIKE 'free %' AND status = 'closed'"); n != 5 {
		t.Errorf("free funds closed = %d, want 5", n)
	}
	if n := f.count("SELECT count(*) FROM funds WHERE name LIKE 'blocked %' AND status = 'active'"); n != 105 {
		t.Errorf("blocked funds still active = %d, want 105", n)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE action = 'fund.closing_blocked'"); n != 105 {
		t.Errorf("closing_blocked audit entries = %d, want 105", n)
	}
	// Второй запуск не пишет в аудит заново.
	f.startDue()
	if n := f.count("SELECT count(*) FROM audit_log WHERE action = 'fund.closing_blocked'"); n != 105 {
		t.Errorf("closing_blocked audit entries after the second run = %d, want 105", n)
	}
}

// Параллельные запуски (два экземпляра API) и ручное начало закрывают фонд ровно один раз.
func TestScheduledStartRacesWithManualStart(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	f.endNow(1)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if err := f.svc.Closing.StartDue(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-gate
		if _, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID); err != nil {
			wantCode(t, err, "fund_state_conflict")
		}
	}()
	close(gate)
	wg.Wait()
	if f.fundStatus() != "closing" {
		t.Errorf("fund status = %s", f.fundStatus())
	}
	if n := len(f.events("fund.closing")); n != 1 {
		t.Errorf("fund.closing events = %d, want 1", n)
	}
}
