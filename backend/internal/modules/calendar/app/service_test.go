package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	calendarpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/adapters/postgres"
	calendarapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/domain"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type person struct {
	user   uuid.UUID
	member uuid.UUID
}

type fixture struct {
	t                                *testing.T
	svc                              *services.Services
	fundID                           uuid.UUID
	owner, admin, member, restricted person
	outsider                         uuid.UUID
	// base это начало окна тестов, заведомо в будущем: напоминания создаются только вперёд.
	base time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc, base: time.Now().Add(48 * time.Hour).Truncate(time.Second).UTC()}
	ownerUser := f.user("owner")
	fund, err := svc.Funds.Create(ctx, ownerUser, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.owner = f.person(ownerUser)
	f.admin = f.join("admin", membership.MemberRole)
	if _, err := svc.Members.UpdateRole(ctx, f.owner.user, f.fundID, f.admin.member, membership.Admin); err != nil {
		t.Fatal(err)
	}
	f.member = f.join("member", membership.MemberRole)
	f.restricted = f.join("restricted", membership.Restricted)
	f.outsider = f.user("outsider")
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.4.4."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) person(user uuid.UUID) person {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return person{user: user, member: m.ID}
}

func (f *fixture) join(name string, role membership.Role) person {
	f.t.Helper()
	user := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner.user, f.fundID, role, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, user, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return f.person(user)
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) create(who person, v domain.Visibility, title string, startsAt time.Time, remindAt *time.Time) (domain.Event, error) {
	return f.svc.Calendar.Create(ctx, who.user, f.fundID, calendarapp.CreateInput{Title: title, StartsAt: startsAt, RemindAt: remindAt, Visibility: v})
}

func (f *fixture) mustCreate(who person, v domain.Visibility, title string, startsAt time.Time, remindAt *time.Time) domain.Event {
	f.t.Helper()
	e, err := f.create(who, v, title, startsAt, remindAt)
	if err != nil {
		f.t.Fatal(err)
	}
	return e
}

func (f *fixture) entries(user uuid.UUID, from, to time.Time) []domain.Entry {
	f.t.Helper()
	out, err := f.svc.Calendar.Entries(ctx, user, f.fundID, from, to)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// makeDue переносит напоминание в прошлое: создать такое через сервис нельзя.
func (f *fixture) makeDue(id uuid.UUID) {
	f.t.Helper()
	f.exec("UPDATE calendar_events SET remind_at = now() - interval '1 minute' WHERE id = $1", id)
}

func wantErr(t *testing.T, err error, kind apperr.Kind, code string) {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Kind != kind || appErr.Code != code {
		t.Fatalf("error = %v, want kind %d code %q", err, kind, code)
	}
}

func ids(entries []domain.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

func customID(e domain.Event) string { return domain.EntryID(domain.SourceCustom, e.ID) }

func TestCreateRightsMatrix(t *testing.T) {
	f := newFixture(t)
	roles := []struct {
		name     string
		who      person
		fundDeny bool
	}{{"owner", f.owner, false}, {"admin", f.admin, false}, {"member", f.member, false}, {"restricted", f.restricted, true}}
	for _, r := range roles {
		personal, err := f.create(r.who, domain.Personal, "Личное "+r.name, f.base, nil)
		if err != nil {
			t.Fatalf("%s personal: %v", r.name, err)
		}
		if personal.CreatedByMemberID != r.who.member || personal.FundID != f.fundID || personal.Visibility != domain.Personal {
			t.Errorf("%s personal event = %+v", r.name, personal)
		}
		shared, err := f.create(r.who, domain.Fund, "Общее "+r.name, f.base, nil)
		if r.fundDeny {
			wantErr(t, err, apperr.Forbidden, "forbidden")
			continue
		}
		if err != nil || shared.Visibility != domain.Fund {
			t.Fatalf("%s fund event: %+v, %v", r.name, shared, err)
		}
	}
	if _, err := f.svc.Calendar.Create(ctx, f.outsider, f.fundID, calendarapp.CreateInput{Title: "x", StartsAt: f.base, Visibility: domain.Personal}); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider create err = %v, want not found", err)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'calendar.event_created'", f.fundID); n != 7 {
		t.Errorf("calendar.event_created audit entries = %d, want 7", n)
	}
	if n := f.count("SELECT count(*) FROM calendar_events WHERE fund_id = $1", f.fundID); n != 7 {
		t.Errorf("stored events = %d, want 7 (forbidden and outsider attempts store nothing)", n)
	}
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t)
	hour := func(h int) *time.Time { return new(time.Now().Add(time.Duration(h) * time.Hour)) }
	cases := []struct {
		name   string
		title  string
		starts time.Time
		remind *time.Time
		vis    domain.Visibility
	}{
		{"empty title", "", f.base, nil, domain.Personal},
		{"blank title", " \t ", f.base, nil, domain.Personal},
		{"title too long", strings.Repeat("я", 201), f.base, nil, domain.Personal},
		{"NUL byte", "bad\x00title", f.base, nil, domain.Personal},
		{"invalid UTF-8", "bad\xfftitle", f.base, nil, domain.Personal},
		{"unknown visibility", "x", f.base, nil, "group"},
		{"empty visibility", "x", f.base, nil, ""},
		{"remind in the past", "x", f.base, hour(-1), domain.Personal},
		{"remind after start", "x", f.base, new(f.base.Add(time.Second)), domain.Personal},
	}
	for _, c := range cases {
		_, err := f.create(f.member, c.vis, c.title, c.starts, c.remind)
		wantErr(t, err, apperr.Validation, "validation_failed")
	}
	if n := f.count("SELECT count(*) FROM calendar_events"); n != 0 {
		t.Errorf("invalid requests stored %d events", n)
	}

	// Границы допустимого: 200 символов, напоминание ровно в момент начала, пробелы по краям срезаются.
	long, err := f.create(f.member, domain.Personal, strings.Repeat("я", 200), f.base, new(f.base))
	if err != nil || len([]rune(long.Title)) != 200 || long.RemindAt == nil || !long.RemindAt.Equal(f.base) {
		t.Fatalf("boundary event = %+v, %v", long, err)
	}
	trimmed := f.mustCreate(f.member, domain.Personal, "  Взнос за январь \n", f.base, nil)
	if trimmed.Title != "Взнос за январь" || trimmed.RemindAt != nil {
		t.Errorf("trimmed event = %+v", trimmed)
	}
	if !trimmed.StartsAt.Equal(f.base) || trimmed.CreatedAt.IsZero() {
		t.Errorf("times of stored event: %+v", trimmed)
	}
}

func TestCalendarLimitPerMember(t *testing.T) {
	f := newFixture(t)
	seed := func(who person, n int) {
		f.exec(`INSERT INTO calendar_events (fund_id, title, starts_at, visibility, created_by_member_id)
			SELECT $1, 'e' || g, $2, 'personal', $3 FROM generate_series(1, $4::int) g`, f.fundID, f.base, who.member, n)
	}
	seed(f.member, domain.MaxEventsPerMember-1)

	// Пять одновременных созданий на одно свободное место: проходит ровно одно.
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.create(f.member, domain.Personal, "гонка", f.base, nil)
		}()
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		if err == nil {
			created++
			continue
		}
		wantErr(t, err, apperr.Conflict, "calendar_limit")
	}
	if created != 1 {
		t.Fatalf("%d concurrent creates succeeded, want exactly 1", created)
	}
	if n := f.count("SELECT count(*) FROM calendar_events WHERE created_by_member_id = $1", f.member.member); n != domain.MaxEventsPerMember {
		t.Fatalf("member has %d events, want %d", n, domain.MaxEventsPerMember)
	}

	// Прошедшие события в лимит не входят.
	f.exec("UPDATE calendar_events SET starts_at = now() - interval '1 day' WHERE id = (SELECT id FROM calendar_events WHERE created_by_member_id = $1 LIMIT 1)", f.member.member)
	f.mustCreate(f.member, domain.Personal, "место от прошедшего", f.base, nil)
	_, err := f.create(f.member, domain.Personal, "снова сверх лимита", f.base, nil)
	wantErr(t, err, apperr.Conflict, "calendar_limit")

	// Лимит у каждого участника свой, а удаление освобождает место.
	f.mustCreate(f.admin, domain.Personal, "у другого участника", f.base, nil)
	var victim uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM calendar_events WHERE created_by_member_id = $1 AND starts_at >= now() LIMIT 1", f.member.member).Scan(&victim); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Calendar.Delete(ctx, f.member.user, victim); err != nil {
		t.Fatal(err)
	}
	f.mustCreate(f.member, domain.Personal, "снова можно", f.base, nil)
	_, err = f.create(f.member, domain.Personal, "сверх лимита", f.base, nil)
	wantErr(t, err, apperr.Conflict, "calendar_limit")
}

func TestDeleteRightsMatrix(t *testing.T) {
	f := newFixture(t)
	type outcome int
	const (
		ok outcome = iota
		notFound
		forbidden
	)
	cases := []struct {
		name   string
		author person
		vis    domain.Visibility
		actor  uuid.UUID
		want   outcome
	}{
		{"author deletes personal", f.member, domain.Personal, f.member.user, ok},
		{"owner cannot see another's personal", f.member, domain.Personal, f.owner.user, notFound},
		{"admin cannot see another's personal", f.member, domain.Personal, f.admin.user, notFound},
		{"author deletes fund event", f.member, domain.Fund, f.member.user, ok},
		{"owner deletes fund event", f.member, domain.Fund, f.owner.user, ok},
		{"admin deletes fund event", f.member, domain.Fund, f.admin.user, ok},
		{"member cannot delete another's fund event", f.admin, domain.Fund, f.member.user, forbidden},
		{"restricted cannot delete fund event", f.admin, domain.Fund, f.restricted.user, forbidden},
		{"outsider sees nothing", f.admin, domain.Fund, f.outsider, notFound},
	}
	for _, c := range cases {
		e := f.mustCreate(c.author, c.vis, "событие", f.base, nil)
		err := f.svc.Calendar.Delete(ctx, c.actor, e.ID)
		switch c.want {
		case ok:
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			if n := f.count("SELECT count(*) FROM calendar_events WHERE id = $1 AND deleted_at IS NOT NULL", e.ID); n != 1 {
				t.Errorf("%s: event is not soft-deleted", c.name)
			}
			// Повторное удаление: события для вызывающего уже нет.
			if err := f.svc.Calendar.Delete(ctx, c.actor, e.ID); !errors.Is(err, apperr.ErrNotFound) {
				t.Errorf("%s: second delete err = %v, want not found", c.name, err)
			}
		case notFound:
			if !errors.Is(err, apperr.ErrNotFound) {
				t.Errorf("%s: err = %v, want not found", c.name, err)
			}
		case forbidden:
			wantErr(t, err, apperr.Forbidden, "forbidden")
		}
		if c.want != ok {
			if n := f.count("SELECT count(*) FROM calendar_events WHERE id = $1 AND deleted_at IS NULL", e.ID); n != 1 {
				t.Errorf("%s: a refused delete changed the event", c.name)
			}
		}
	}
	if err := f.svc.Calendar.Delete(ctx, f.owner.user, uuid.New()); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("delete of a missing event: %v", err)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'calendar.event_deleted'", f.fundID); n != 4 {
		t.Errorf("calendar.event_deleted audit entries = %d, want 4", n)
	}
}

func TestEntriesVisibilityAndWindow(t *testing.T) {
	f := newFixture(t)
	from, to := f.base, f.base.Add(24*time.Hour)
	ownerPrivate := f.mustCreate(f.owner, domain.Personal, "личное владельца", from.Add(time.Hour), nil)
	memberPrivate := f.mustCreate(f.member, domain.Personal, "личное участника", from.Add(2*time.Hour), new(from.Add(time.Hour)))
	shared := f.mustCreate(f.admin, domain.Fund, "общее", from.Add(3*time.Hour), nil)
	onFrom := f.mustCreate(f.admin, domain.Fund, "на границе from", from, nil)
	f.mustCreate(f.admin, domain.Fund, "ровно to", to, nil)
	f.mustCreate(f.admin, domain.Fund, "раньше окна", from.Add(-time.Second), nil)
	deleted := f.mustCreate(f.admin, domain.Fund, "удалено", from.Add(4*time.Hour), nil)
	if err := f.svc.Calendar.Delete(ctx, f.admin.user, deleted.ID); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		user uuid.UUID
		want []domain.Event
	}{
		{"owner", f.owner.user, []domain.Event{onFrom, ownerPrivate, shared}},
		{"member", f.member.user, []domain.Event{onFrom, memberPrivate, shared}},
		{"restricted reads fund events", f.restricted.user, []domain.Event{onFrom, shared}},
	}
	for _, c := range cases {
		got := f.entries(c.user, from, to)
		want := make([]string, len(c.want))
		for i, e := range c.want {
			want[i] = customID(e)
		}
		if !slices.Equal(ids(got), want) {
			t.Errorf("%s sees %v, want %v", c.name, ids(got), want)
		}
	}

	got := f.entries(f.member.user, from, to)
	entry := got[1]
	if entry.Source != domain.SourceCustom || entry.Title != "личное участника" || entry.Visibility != domain.Personal ||
		!entry.StartsAt.Equal(memberPrivate.StartsAt) || entry.RemindAt == nil || !entry.RemindAt.Equal(from.Add(time.Hour)) || entry.RefID != nil {
		t.Errorf("custom entry = %+v", entry)
	}

	if _, err := f.svc.Calendar.Entries(ctx, f.outsider, f.fundID, from, to); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider err = %v, want not found", err)
	}
	// Права проверяются раньше диапазона: чужой не узнаёт ничего и по ошибке 400.
	if _, err := f.svc.Calendar.Entries(ctx, f.outsider, f.fundID, to, from); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider with bad range err = %v, want not found", err)
	}
}

func TestEntriesSameStartOrderedByID(t *testing.T) {
	f := newFixture(t)
	var all []string
	for i := range 6 {
		who := f.owner
		if i%2 == 1 {
			who = f.admin
		}
		all = append(all, customID(f.mustCreate(who, domain.Fund, "одновременно", f.base.Add(time.Hour), nil)))
	}
	slices.Sort(all)
	if got := ids(f.entries(f.member.user, f.base, f.base.Add(24*time.Hour))); !slices.Equal(got, all) {
		t.Errorf("entries = %v, want sorted %v", got, all)
	}
}

func TestEntriesRangeLimits(t *testing.T) {
	f := newFixture(t)
	from := f.base
	for _, c := range []struct {
		name string
		to   time.Time
		ok   bool
	}{
		{"one second", from.Add(time.Second), true},
		{"exactly 366 days", from.Add(366 * 24 * time.Hour), true},
		{"366 days and a second", from.Add(366*24*time.Hour + time.Second), false},
		{"empty range", from, false},
		{"reversed range", from.Add(-time.Hour), false},
	} {
		_, err := f.svc.Calendar.Entries(ctx, f.member.user, f.fundID, from, c.to)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok {
			wantErr(t, err, apperr.Validation, "validation_failed")
		}
	}
}

type fakeProposals struct {
	rows     []calendarapp.ProposalDeadline
	fund     uuid.UUID
	from, to time.Time
	calls    int
	err      error
}

func (p *fakeProposals) OpenDeadlines(_ context.Context, fundID uuid.UUID, from, to time.Time) ([]calendarapp.ProposalDeadline, error) {
	p.calls, p.fund, p.from, p.to = p.calls+1, fundID, from, to
	return p.rows, p.err
}

type fakeLoans struct {
	rows     []calendarapp.LoanDeadline
	fund     uuid.UUID
	from, to time.Time
	err      error
}

func (l *fakeLoans) DueLoans(_ context.Context, fundID uuid.UUID, from, to time.Time) ([]calendarapp.LoanDeadline, error) {
	l.fund, l.from, l.to = fundID, from, to
	return l.rows, l.err
}

type fakeFunds struct{ endsAt *time.Time }

func (f fakeFunds) EndsAt(context.Context, uuid.UUID) (*time.Time, error) { return f.endsAt, nil }

type testMembers struct{ svc *services.Services }

func (m testMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (calendarapp.Member, error) {
	member, err := m.svc.Members.Require(ctx, fundID, userID)
	if err != nil {
		return calendarapp.Member{}, err
	}
	return calendarapp.Member{ID: member.ID, Role: string(member.Role)}, nil
}

// withPorts собирает сервис с настоящими хранилищем и участниками и подставными соседними модулями.
func (f *fixture) withPorts(p calendarapp.Proposals, l calendarapp.Loans, endsAt *time.Time) *calendarapp.Service {
	return calendarapp.NewService(calendarpg.NewRepository(f.svc.DB), testMembers{f.svc}, p, l, fakeFunds{endsAt}, f.svc.Audit, f.svc.Outbox, f.svc.DB)
}

func TestDerivedEntriesAreMergedAndSorted(t *testing.T) {
	f := newFixture(t)
	from, to := f.base, f.base.Add(10*24*time.Hour)
	day := func(d int) time.Time { return from.Add(time.Duration(d) * 24 * time.Hour) }
	p1, p2, loan := uuid.New(), uuid.New(), uuid.New()
	props := &fakeProposals{rows: []calendarapp.ProposalDeadline{{ProposalID: p1, Purpose: "Покупка серверов", ExpiresAt: day(5)}, {ProposalID: p2, Purpose: "Аренда", ExpiresAt: day(1)}}}
	loans := &fakeLoans{rows: []calendarapp.LoanDeadline{{LoanID: loan, DueAt: day(5)}}}
	svc := f.withPorts(props, loans, new(day(9)))
	custom, err := svc.Create(ctx, f.owner.user, f.fundID, calendarapp.CreateInput{Title: "Свое", StartsAt: day(5), Visibility: domain.Personal})
	if err != nil {
		t.Fatal(err)
	}

	got, err := svc.Entries(ctx, f.restricted.user, f.fundID, from, to)
	if err != nil {
		t.Fatal(err)
	}
	// В один момент записи идут по id: custom, loan, proposal. Чужое личное событие скрыто даже при совпадении времени.
	want := []string{
		domain.EntryID(domain.SourceProposal, p2),
		domain.EntryID(domain.SourceLoan, loan),
		domain.EntryID(domain.SourceProposal, p1),
		domain.EntryID(domain.SourceFund, f.fundID),
	}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("restricted sees %v, want %v", ids(got), want)
	}
	byID := map[string]domain.Entry{}
	for _, e := range got {
		byID[e.ID] = e
	}
	if e := byID[want[0]]; e.Source != domain.SourceProposal || e.Title != "Аренда" || e.RefID == nil || *e.RefID != p2 || !e.StartsAt.Equal(day(1)) || e.Visibility != domain.Fund || e.RemindAt != nil {
		t.Errorf("proposal entry = %+v", e)
	}
	if e := byID[want[1]]; e.Source != domain.SourceLoan || e.Title != domain.TitleLoanDue || *e.RefID != loan || !e.StartsAt.Equal(day(5)) {
		t.Errorf("loan entry = %+v", e)
	}
	if e := byID[want[3]]; e.Source != domain.SourceFund || e.Title != domain.TitleFundEnds || *e.RefID != f.fundID || !e.StartsAt.Equal(day(9)) {
		t.Errorf("fund entry = %+v", e)
	}
	if props.fund != f.fundID || !props.from.Equal(from) || !props.to.Equal(to) || loans.fund != f.fundID || !loans.from.Equal(from) || !loans.to.Equal(to) {
		t.Errorf("ports were asked for %v [%v, %v) and %v [%v, %v)", props.fund, props.from, props.to, loans.fund, loans.from, loans.to)
	}

	owner, err := svc.Entries(ctx, f.owner.user, f.fundID, from, to)
	if err != nil {
		t.Fatal(err)
	}
	wantOwner := []string{want[0], customID(custom), want[1], want[2], want[3]}
	if !slices.Equal(ids(owner), wantOwner) {
		t.Errorf("owner sees %v, want %v", ids(owner), wantOwner)
	}

	// Дата окончания фонда вне окна или не задана: записи нет, ровно to не входит.
	for name, endsAt := range map[string]*time.Time{"at to": new(to), "before from": new(from.Add(-time.Second)), "unset": nil} {
		got, err := f.withPorts(&fakeProposals{}, &fakeLoans{}, endsAt).Entries(ctx, f.member.user, f.fundID, from, to)
		if err != nil || len(got) != 0 {
			t.Errorf("ends_at %s: entries %v, err %v, want none", name, ids(got), err)
		}
	}
	if got, err := f.withPorts(&fakeProposals{}, &fakeLoans{}, new(from)).Entries(ctx, f.member.user, f.fundID, from, to); err != nil || len(got) != 1 || got[0].Source != domain.SourceFund {
		t.Errorf("ends_at at from: entries %v, err %v, want the fund entry", got, err)
	}
}

func TestDerivedPortFailureFailsRequest(t *testing.T) {
	f := newFixture(t)
	boom := errors.New("boom")
	from, to := f.base, f.base.Add(time.Hour)
	if _, err := f.withPorts(&fakeProposals{err: boom}, &fakeLoans{}, nil).Entries(ctx, f.owner.user, f.fundID, from, to); !errors.Is(err, boom) {
		t.Errorf("proposals failure: %v", err)
	}
	if _, err := f.withPorts(&fakeProposals{}, &fakeLoans{err: boom}, nil).Entries(ctx, f.owner.user, f.fundID, from, to); !errors.Is(err, boom) {
		t.Errorf("loans failure: %v", err)
	}
	// Ошибка проверки диапазона не доходит до соседних модулей.
	props := &fakeProposals{}
	if _, err := f.withPorts(props, &fakeLoans{}, nil).Entries(ctx, f.owner.user, f.fundID, to, from); err == nil || props.calls != 0 {
		t.Errorf("bad range: err %v, proposals calls %d", err, props.calls)
	}
}

// TestDerivedEntriesFromRealModules проверяет стыки с настоящими заявками и фондами: что попадает в окно и что нет.
func TestDerivedEntriesFromRealModules(t *testing.T) {
	f := newFixture(t)
	endsAt := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Microsecond).UTC()
	temp, err := f.svc.Funds.Create(ctx, f.owner.user, fundsapp.CreateInput{Name: "Поездка", Type: fundsdomain.Temporary, Threshold: 2, EndsAt: &endsAt})
	if err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", temp.ID)
	propose := func(purpose string, expires time.Time) proposals.Proposal {
		p, err := f.svc.Proposals.Create(ctx, f.owner.user, temp.ID, proposalsapp.CreateInput{
			Terms:     proposals.Terms{AmountZat: 1000, MaxFeeZat: 100, Recipient: "utest1recipientaddress", Purpose: purpose},
			ExpiresAt: expires,
		})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	now := time.Now()
	inWindow := propose("Билеты", now.Add(2*24*time.Hour))
	cancelled := propose("Отменённая", now.Add(3*24*time.Hour))
	propose("За окном", now.Add(90*24*time.Hour))
	if _, err := f.svc.Proposals.Cancel(ctx, f.owner.user, cancelled.ID, cancelled.Version); err != nil {
		t.Fatal(err)
	}

	got, err := f.svc.Calendar.Entries(ctx, f.owner.user, temp.ID, now, now.Add(60*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("entries = %+v, want the open proposal and the fund end", got)
	}
	if e := got[0]; e.Source != domain.SourceProposal || e.Title != "Билеты" || e.RefID == nil || *e.RefID != inWindow.ID || !e.StartsAt.Equal(inWindow.ExpiresAt) {
		t.Errorf("proposal entry = %+v (proposal expires %v)", e, inWindow.ExpiresAt)
	}
	if e := got[1]; e.Source != domain.SourceFund || e.RefID == nil || *e.RefID != temp.ID || !e.StartsAt.Equal(endsAt) {
		t.Errorf("fund entry = %+v", e)
	}

	// Другой фонд не видит ни заявок, ни даты окончания.
	if other := f.entries(f.owner.user, now, now.Add(60*24*time.Hour)); len(other) != 0 {
		t.Errorf("permanent fund entries = %v, want none", ids(other))
	}
}

type reminderPayload struct {
	EventID  uuid.UUID `json:"event_id"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
}

type outboxRow struct {
	fundID    uuid.UUID
	memberIDs []uuid.UUID
	data      map[string]any
}

func (f *fixture) reminders() []outboxRow {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT fund_id, member_ids, data FROM outbox WHERE type = 'reminder.due' ORDER BY id")
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.fundID, &r.memberIDs, &r.data); err != nil {
			f.t.Fatal(err)
		}
		assertEventShape(f.t, "reminder.due", r.data)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func TestReminderGoesOnceAndOnlyToItsAudience(t *testing.T) {
	f := newFixture(t)
	remind := time.Now().Add(time.Hour)
	personal := f.mustCreate(f.member, domain.Personal, "Личный платёж", f.base, new(remind))
	shared := f.mustCreate(f.admin, domain.Fund, "Взнос за январь", f.base.Add(time.Hour), new(remind))
	later := f.mustCreate(f.owner, domain.Fund, "Ещё не скоро", f.base, new(remind))
	f.mustCreate(f.owner, domain.Fund, "Без напоминания", f.base, nil)
	f.makeDue(personal.ID)
	f.makeDue(shared.ID)

	// Несколько воркеров одновременно: каждое напоминание уходит ровно один раз.
	var wg sync.WaitGroup
	fired := make([]int, 4)
	for i := range fired {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := f.svc.Calendar.FireDue(ctx)
			if err != nil {
				t.Error(err)
			}
			fired[i] = n
		}()
	}
	wg.Wait()
	total := 0
	for _, n := range fired {
		total += n
	}
	if total != 2 {
		t.Fatalf("workers fired %v reminders, want 2 in total", fired)
	}

	got := f.reminders()
	if len(got) != 2 {
		t.Fatalf("outbox reminders = %d, want 2", len(got))
	}
	byEvent := map[string]outboxRow{}
	for _, r := range got {
		byEvent[r.data["event_id"].(string)] = r
	}
	p := byEvent[personal.ID.String()]
	if p.fundID != f.fundID || !slices.Equal(p.memberIDs, []uuid.UUID{f.member.member}) || p.data["title"] != "Личный платёж" {
		t.Errorf("personal reminder = %+v, want only the author %v", p, f.member.member)
	}
	s := byEvent[shared.ID.String()]
	if s.fundID != f.fundID || len(s.memberIDs) != 0 || s.data["title"] != "Взнос за январь" {
		t.Errorf("fund reminder = %+v, want everybody (no member filter)", s)
	}
	var payload reminderPayload
	raw, _ := json.Marshal(s.data)
	if err := json.Unmarshal(raw, &payload); err != nil || !payload.StartsAt.Equal(shared.StartsAt) {
		t.Errorf("payload starts_at = %v (%v), want %v", payload.StartsAt, err, shared.StartsAt)
	}

	// Повторный запуск ничего не шлёт; событие с будущим напоминанием ждёт своего часа.
	if n, err := f.svc.Calendar.FireDue(ctx); err != nil || n != 0 {
		t.Errorf("second run fired %d, err %v", n, err)
	}
	if n := f.count("SELECT count(*) FROM calendar_events WHERE reminded_at IS NOT NULL"); n != 2 {
		t.Errorf("events marked as reminded = %d, want 2", n)
	}
	if n := f.count("SELECT count(*) FROM calendar_events WHERE id = $1 AND reminded_at IS NULL", later.ID); n != 1 {
		t.Errorf("a reminder that is not due yet was marked as sent")
	}
	f.makeDue(later.ID)
	if n, err := f.svc.Calendar.FireDue(ctx); err != nil || n != 1 {
		t.Errorf("run after it became due fired %d, err %v", n, err)
	}
	if got := f.reminders(); len(got) != 3 {
		t.Errorf("outbox reminders = %d, want 3", len(got))
	}
}

func TestDeletedEventNeverReminds(t *testing.T) {
	f := newFixture(t)
	e := f.mustCreate(f.member, domain.Fund, "Передумали", f.base, new(time.Now().Add(time.Hour)))
	kept := f.mustCreate(f.member, domain.Fund, "Остаётся", f.base, new(time.Now().Add(time.Hour)))
	if err := f.svc.Calendar.Delete(ctx, f.member.user, e.ID); err != nil {
		t.Fatal(err)
	}
	f.makeDue(e.ID)
	f.makeDue(kept.ID)
	n, err := f.svc.Calendar.FireDue(ctx)
	if err != nil || n != 1 {
		t.Fatalf("fired %d, err %v, want only the kept event", n, err)
	}
	got := f.reminders()
	if len(got) != 1 || got[0].data["event_id"] != kept.ID.String() {
		t.Errorf("reminders = %+v, want only %s", got, kept.ID)
	}
}

type flakyEvents struct {
	inner  calendarapp.Events
	failAt int
	calls  int
}

func (e *flakyEvents) Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error {
	e.calls++
	if e.calls == e.failAt {
		return errors.New("outbox is down")
	}
	return e.inner.Publish(ctx, fundID, eventType, data, memberIDs)
}

// TestFailedPublishKeepsRemindersPending: сбой посреди пачки откатывает и пометки, и уже записанные
// события, поэтому следующий запуск отправит все напоминания, и каждое один раз.
func TestFailedPublishKeepsRemindersPending(t *testing.T) {
	f := newFixture(t)
	for i := range 3 {
		e := f.mustCreate(f.member, domain.Fund, "напоминание", f.base.Add(time.Duration(i)*time.Hour), new(time.Now().Add(time.Hour)))
		f.makeDue(e.ID)
	}
	flaky := &flakyEvents{inner: f.svc.Outbox, failAt: 2}
	broken := calendarapp.NewService(calendarpg.NewRepository(f.svc.DB), testMembers{f.svc}, &fakeProposals{}, &fakeLoans{}, fakeFunds{}, f.svc.Audit, flaky, f.svc.DB)
	if n, err := broken.FireDue(ctx); err == nil || n != 0 {
		t.Fatalf("FireDue = %d, %v, want an error and nothing fired", n, err)
	}
	if n := f.count("SELECT count(*) FROM calendar_events WHERE reminded_at IS NOT NULL"); n != 0 {
		t.Errorf("%d events are marked as sent after a failed batch", n)
	}
	if got := f.reminders(); len(got) != 0 {
		t.Errorf("a failed batch left %d events in the outbox", len(got))
	}
	if n, err := f.svc.Calendar.FireDue(ctx); err != nil || n != 3 {
		t.Fatalf("retry fired %d, err %v, want 3", n, err)
	}
	if got := f.reminders(); len(got) != 3 {
		t.Errorf("outbox reminders = %d, want 3", len(got))
	}
}

// TestFireDueDrainsMoreThanOneBatch: больше пачки, несколько воркеров, без потерь и дублей.
func TestFireDueDrainsMoreThanOneBatch(t *testing.T) {
	f := newFixture(t)
	const total = 250
	f.exec(`INSERT INTO calendar_events (fund_id, title, starts_at, remind_at, visibility, created_by_member_id)
		SELECT $1, 'e' || g, now() + interval '1 day', now() - interval '1 minute', 'personal', $2 FROM generate_series(1, $3::int) g`,
		f.fundID, f.member.member, total)

	var wg sync.WaitGroup
	fired := make([]int, 4)
	for i := range fired {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := f.svc.Calendar.FireDue(ctx)
			if err != nil {
				t.Error(err)
			}
			fired[i] = n
		}()
	}
	wg.Wait()
	sum := 0
	for _, n := range fired {
		sum += n
	}
	if sum != total {
		t.Errorf("workers fired %v, want %d in total", fired, total)
	}
	seen := map[string]bool{}
	for _, r := range f.reminders() {
		id := r.data["event_id"].(string)
		if seen[id] {
			t.Errorf("reminder for %s sent twice", id)
		}
		seen[id] = true
		if !slices.Equal(r.memberIDs, []uuid.UUID{f.member.member}) {
			t.Errorf("personal reminder audience = %v", r.memberIDs)
		}
	}
	if len(seen) != total {
		t.Errorf("distinct reminders = %d, want %d", len(seen), total)
	}
}

type schemaProp struct {
	Ref       string   `json:"$ref"`
	Type      string   `json:"type"`
	Format    string   `json:"format"`
	MinLength int      `json:"minLength"`
	MaxLength int      `json:"maxLength"`
	Enum      []string `json:"enum"`
}

func readJSON(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "api", "events", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

// assertEventShape проверяет data события по схеме из api/events: обязательные поля, запрет лишних,
// uuid, время и длина строк.
func assertEventShape(t *testing.T, eventType string, data map[string]any) {
	t.Helper()
	var schema struct {
		Required             []string              `json:"required"`
		AdditionalProperties bool                  `json:"additionalProperties"`
		Properties           map[string]schemaProp `json:"properties"`
	}
	readJSON(t, eventType+".schema.json", &schema)
	var common struct {
		Defs map[string]schemaProp `json:"$defs"`
	}
	readJSON(t, "common.schema.json", &common)

	for _, name := range schema.Required {
		if _, ok := data[name]; !ok {
			t.Errorf("%s: required field %q is missing in %v", eventType, name, data)
		}
	}
	for name, value := range data {
		prop, ok := schema.Properties[name]
		if !ok {
			t.Errorf("%s: unexpected field %q (additionalProperties=%v)", eventType, name, schema.AdditionalProperties)
			continue
		}
		if prop.Ref != "" {
			def, ok := common.Defs[prop.Ref[len("common.schema.json#/$defs/"):]]
			if !ok {
				t.Fatalf("%s: unknown ref %q", eventType, prop.Ref)
			}
			prop = def
		}
		text, ok := value.(string)
		if !ok {
			t.Errorf("%s.%s = %v (%T), want a string", eventType, name, value, value)
			continue
		}
		switch prop.Format {
		case "uuid":
			if _, err := uuid.Parse(text); err != nil {
				t.Errorf("%s.%s = %q is not a uuid", eventType, name, text)
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
				t.Errorf("%s.%s = %q is not a date-time", eventType, name, text)
			}
		}
		if n := len([]rune(text)); (prop.MinLength > 0 && n < prop.MinLength) || (prop.MaxLength > 0 && n > prop.MaxLength) {
			t.Errorf("%s.%s has %d characters, schema allows %d..%d", eventType, name, n, prop.MinLength, prop.MaxLength)
		}
		if len(prop.Enum) > 0 && !slices.Contains(prop.Enum, text) {
			t.Errorf("%s.%s = %q is not in %v", eventType, name, text, prop.Enum)
		}
	}
}
