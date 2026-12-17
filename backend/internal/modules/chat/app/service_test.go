package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	chatapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/app"
	chat "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/domain"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type person struct{ user, member uuid.UUID }

type fixture struct {
	t                         *testing.T
	svc                       *services.Services
	fundID                    uuid.UUID
	owner, member, restricted person
	outsider                  uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc}
	ownerUser := f.user("owner")
	fund, err := svc.Funds.Create(ctx, ownerUser, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.owner = f.person(ownerUser)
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

func (f *fixture) post(p person, body string) (chat.Message, error) {
	return f.svc.Chat.Post(ctx, p.user, f.fundID, body)
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func wantKind(t *testing.T, err error, kind apperr.Kind, code string) {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Kind != kind || (code != "" && appErr.Code != code) {
		t.Fatalf("err = %v, want kind %v code %q", err, kind, code)
	}
}

func TestEveryActiveMemberPostsAndReadsOutsiderGetsNotFound(t *testing.T) {
	f := newFixture(t)
	for _, p := range []person{f.owner, f.member, f.restricted} {
		m, err := f.post(p, "Привет")
		if err != nil {
			t.Fatalf("post: %v", err)
		}
		if m.AuthorMemberID != p.member || m.FundID != f.fundID || m.ID == uuid.Nil || m.Body != "Привет" {
			t.Fatalf("message = %+v", m)
		}
		page, err := f.svc.Chat.List(ctx, p.user, f.fundID, nil, 50)
		if err != nil || len(page.Items) == 0 {
			t.Fatalf("list: %+v, %v", page, err)
		}
	}
	_, err := f.svc.Chat.Post(ctx, f.outsider, f.fundID, "hi")
	wantKind(t, err, apperr.NotFound, "")
	_, err = f.svc.Chat.List(ctx, f.outsider, f.fundID, nil, 10)
	wantKind(t, err, apperr.NotFound, "")
	if f.count("SELECT count(*) FROM chat_messages") != 3 {
		t.Error("outsider's message was stored")
	}
	// Чат не пишет в аудит: слишком шумно, деньги он не двигает.
	if n := f.count("SELECT count(*) FROM audit_log WHERE action LIKE 'chat%'"); n != 0 {
		t.Errorf("chat wrote %d audit entries", n)
	}
}

func TestBodyIsTrimmedAndValidatedByRuneCount(t *testing.T) {
	f := newFixture(t)
	m, err := f.post(f.member, " \n  привет мир \t")
	if err != nil || m.Body != "привет мир" {
		t.Fatalf("trimmed post: %+v, %v", m, err)
	}
	// 2000 символов по 2 байта: длина считается в символах, а не в байтах.
	if _, err := f.post(f.member, strings.Repeat("я", 2000)); err != nil {
		t.Fatalf("2000 runes: %v", err)
	}
	if _, err := f.post(f.member, "  я"+strings.Repeat("я", 1999)+"  "); err != nil {
		t.Fatalf("2000 runes with outer spaces: %v", err)
	}
	for name, body := range map[string]string{
		"empty":        "",
		"spaces only":  " \t\n ",
		"2001 runes":   strings.Repeat("я", 2001),
		"nul byte":     "a\x00b",
		"invalid utf8": "a\xffb",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.post(f.member, body)
			wantKind(t, err, apperr.Validation, "validation_failed")
		})
	}
	if n := f.count("SELECT count(*) FROM chat_messages"); n != 3 {
		t.Errorf("stored %d messages, want 3", n)
	}
}

func TestPostPublishesEventToAllMembersMatchingSchema(t *testing.T) {
	f := newFixture(t)
	m, err := f.post(f.restricted, "Всем привет")
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	var recipients []uuid.UUID
	err = f.svc.DB.Pool().QueryRow(ctx, "SELECT data, member_ids FROM outbox WHERE type = 'chat.message'").Scan(&data, &recipients)
	if err != nil {
		t.Fatal(err)
	}
	if len(recipients) != 0 {
		t.Errorf("event is addressed to %v, want all members", recipients)
	}
	var event map[string]any
	if err := json.Unmarshal(data, &event); err != nil {
		t.Fatal(err)
	}
	assertChatEventShape(t, event)
	if event["message_id"] != m.ID.String() || event["author_member_id"] != f.restricted.member.String() || event["body"] != "Всем привет" {
		t.Fatalf("event = %v", event)
	}
}

// assertChatEventShape проверяет data события по api/events/chat.message.schema.json.
func assertChatEventShape(t *testing.T, data map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("../../../../../api/events/chat.message.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required             []string `json:"required"`
		AdditionalProperties bool     `json:"additionalProperties"`
		Properties           map[string]struct {
			Ref       string `json:"$ref"`
			MinLength int    `json:"minLength"`
			MaxLength int    `json:"maxLength"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for _, name := range schema.Required {
		if _, ok := data[name]; !ok {
			t.Errorf("required field %q is missing in %v", name, data)
		}
	}
	for name, value := range data {
		prop, ok := schema.Properties[name]
		if !ok {
			t.Errorf("unexpected field %q", name)
			continue
		}
		text, ok := value.(string)
		if !ok {
			t.Errorf("%s = %v, want a string", name, value)
			continue
		}
		if prop.Ref != "" {
			if _, err := uuid.Parse(text); err != nil || !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(text) {
				t.Errorf("%s = %q is not an id", name, text)
			}
		}
		if n := len([]rune(text)); (prop.MinLength > 0 && n < prop.MinLength) || (prop.MaxLength > 0 && n > prop.MaxLength) {
			t.Errorf("%s has %d runes, outside [%d, %d]", name, n, prop.MinLength, prop.MaxLength)
		}
	}
}

func TestListIsNewestFirstAndPagesWithoutGapsOrRepeats(t *testing.T) {
	f := newFixture(t)
	// Часть сообщений с одинаковым временем: порядок внутри секунды задаёт идентификатор, курсор не теряет записи.
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var tick atomic.Int64
	f.svc.Chat.Now = func() time.Time { return base.Add(time.Duration(tick.Add(1)/3) * time.Second) }
	var posted []chat.Message
	for i := 0; i < 11; i++ {
		who := []person{f.owner, f.member, f.restricted}[i%3]
		m, err := f.post(who, "m"+string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		posted = append(posted, m)
	}

	var seen []uuid.UUID
	var cursor *chatapp.Cursor
	pages := 0
	for {
		page, err := f.svc.Chat.List(ctx, f.restricted.user, f.fundID, cursor, 4)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, m := range page.Items {
			seen = append(seen, m.ID)
		}
		if page.NextCursor == nil {
			break
		}
		if len(page.Items) != 4 {
			t.Fatalf("non-final page has %d items", len(page.Items))
		}
		cursor = page.NextCursor
	}
	if pages != 3 || len(seen) != len(posted) {
		t.Fatalf("pages = %d, seen %d of %d", pages, len(seen), len(posted))
	}
	unique := map[uuid.UUID]bool{}
	for _, id := range seen {
		unique[id] = true
	}
	if len(unique) != len(posted) {
		t.Fatalf("repeats in pagination: %v", seen)
	}
	first, _ := f.svc.Chat.List(ctx, f.owner.user, f.fundID, nil, 100)
	for i := 1; i < len(first.Items); i++ {
		a, b := first.Items[i-1], first.Items[i]
		if a.CreatedAt.Before(b.CreatedAt) || (a.CreatedAt.Equal(b.CreatedAt) && a.ID.String() < b.ID.String()) {
			t.Fatalf("order violated at %d: %v then %v", i, a, b)
		}
	}
	if posted[len(posted)-1].ID != first.Items[0].ID && !first.Items[0].CreatedAt.Equal(posted[len(posted)-1].CreatedAt) {
		t.Errorf("newest message is not first")
	}
	// Другой фонд своих сообщений не видит.
	other, err := f.svc.Funds.Create(ctx, f.outsider, fundsapp.CreateInput{Name: "Чужой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.Chat.List(ctx, f.outsider, other.ID, nil, 10)
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("foreign fund list: %+v, %v", page, err)
	}
}

func TestRateLimitIsPerMemberAndSlidesWithTheWindow(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	f.svc.Chat.Now = func() time.Time { return now }
	for i := 0; i < chat.RateLimit; i++ {
		if _, err := f.post(f.member, "msg"); err != nil {
			t.Fatalf("message %d: %v", i+1, err)
		}
	}
	_, err := f.post(f.member, "one too many")
	wantKind(t, err, apperr.RateLimited, "rate_limited")
	if f.count("SELECT count(*) FROM outbox WHERE type = 'chat.message'") != chat.RateLimit {
		t.Error("rejected message published an event")
	}
	// Лимит на участника: другие пишут свободно.
	if _, err := f.post(f.restricted, "ok"); err != nil {
		t.Fatalf("other member: %v", err)
	}
	// Окно скользящее: ровно через минуту первое сообщение выходит из окна.
	now = now.Add(chat.RateWindow - time.Second)
	if _, err := f.post(f.member, "still blocked"); !errors.Is(err, chat.ErrRateLimited) {
		t.Fatalf("inside the window: %v", err)
	}
	now = now.Add(time.Second + time.Microsecond)
	if _, err := f.post(f.member, "free again"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

func TestRateLimitHoldsUnderParallelPosters(t *testing.T) {
	f := newFixture(t)
	const posters = 45
	var wg sync.WaitGroup
	var ok, limited, other atomic.Int64
	start := make(chan struct{})
	for i := 0; i < posters; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.post(f.member, "parallel")
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, chat.ErrRateLimited):
				limited.Add(1)
			default:
				other.Add(1)
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok.Load() != chat.RateLimit || limited.Load() != posters-chat.RateLimit || other.Load() != 0 {
		t.Fatalf("ok=%d limited=%d other=%d, want %d/%d/0", ok.Load(), limited.Load(), other.Load(), chat.RateLimit, posters-chat.RateLimit)
	}
	if n := f.count("SELECT count(*) FROM chat_messages WHERE author_member_id = $1", f.member.member); n != chat.RateLimit {
		t.Errorf("stored %d messages", n)
	}
	if n := f.count("SELECT count(*) FROM outbox WHERE type = 'chat.message'"); n != chat.RateLimit {
		t.Errorf("published %d events", n)
	}
}

func TestMessagesAreAppendOnly(t *testing.T) {
	f := newFixture(t)
	m, err := f.post(f.member, "навсегда")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"UPDATE chat_messages SET body = 'правка' WHERE id = $1",
		"DELETE FROM chat_messages WHERE id = $1",
		"TRUNCATE chat_messages",
	} {
		var args []any
		if strings.Contains(sql, "$1") {
			args = append(args, m.ID)
		}
		_, err := f.svc.DB.Pool().Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55000" {
			t.Errorf("%s: err = %v, want append-only violation", sql, err)
		}
	}
	if f.count("SELECT count(*) FROM chat_messages WHERE body = 'навсегда'") != 1 {
		t.Error("message changed")
	}
}
