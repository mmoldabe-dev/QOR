package httpapi_test

import (
	"bytes"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

type calendarEventBody struct {
	ID                uuid.UUID  `json:"id"`
	FundID            uuid.UUID  `json:"fund_id"`
	Title             string     `json:"title"`
	StartsAt          time.Time  `json:"starts_at"`
	RemindAt          *time.Time `json:"remind_at"`
	Visibility        string     `json:"visibility"`
	CreatedByMemberID uuid.UUID  `json:"created_by_member_id"`
}

type calendarEntryBody struct {
	ID         string     `json:"id"`
	Source     string     `json:"source"`
	RefID      *uuid.UUID `json:"ref_id"`
	Title      string     `json:"title"`
	StartsAt   time.Time  `json:"starts_at"`
	Visibility string     `json:"visibility"`
}

func TestCalendarOverHTTP(t *testing.T) {
	e := setup(t)
	owner, member, stranger := e.register("owner"), e.register("member"), e.register("stranger")
	fund := e.createFund(owner)
	e.join(owner, member, fund.ID)
	eventsPath := "/api/v1/funds/" + fund.ID.String() + "/calendar/events"
	window := func(from, to time.Time) string {
		q := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
		return "/api/v1/funds/" + fund.ID.String() + "/calendar?" + q.Encode()
	}

	starts := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{"title": "  Взнос за январь ", "starts_at": starts, "remind_at": starts.Add(-time.Hour), "visibility": "fund"}
	k := key()
	first := e.call("POST", eventsPath, body, owner, k)
	if first.status != 201 {
		t.Fatalf("create: %d %s", first.status, first.body)
	}
	var shared calendarEventBody
	first.json(t, &shared)
	if shared.FundID != fund.ID || shared.Title != "Взнос за январь" || shared.Visibility != "fund" || !shared.StartsAt.Equal(starts) ||
		shared.RemindAt == nil || !shared.RemindAt.Equal(starts.Add(-time.Hour)) || shared.CreatedByMemberID != e.memberID(fund.ID, "owner@x.test") {
		t.Errorf("created event = %+v", shared)
	}
	if again := e.call("POST", eventsPath, body, owner, k); again.status != 201 || !bytes.Equal(again.body, first.body) {
		t.Errorf("replay: %d %s", again.status, again.body)
	}
	if res := e.call("POST", eventsPath, map[string]any{"title": "Другое", "starts_at": starts}, owner, k); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("same key, other body: %d %s", res.status, res.body)
	}
	if res := e.call("POST", eventsPath, body, owner, nil); res.status != 400 {
		t.Errorf("missing Idempotency-Key: %d, want 400", res.status)
	}
	if res := e.call("POST", eventsPath, map[string]any{"title": "x", "starts_at": starts, "visibility": "group"}, owner, key()); res.status != 400 {
		t.Errorf("unknown visibility: %d %s, want 400", res.status, res.body)
	}
	if res := e.call("POST", eventsPath, map[string]any{"title": "x", "starts_at": starts, "remind_at": time.Now().Add(-time.Hour)}, owner, key()); res.status != 400 || problemCode(t, res) != "validation_failed" {
		t.Errorf("remind_at in the past: %d %s", res.status, res.body)
	}
	if res := e.call("POST", eventsPath, body, stranger, key()); res.status != 404 {
		t.Errorf("stranger create: %d, want 404", res.status)
	}

	// Без visibility событие личное.
	res := e.call("POST", eventsPath, map[string]any{"title": "Мой платёж", "starts_at": starts.Add(time.Hour)}, member, key())
	if res.status != 201 {
		t.Fatalf("personal create: %d %s", res.status, res.body)
	}
	var personal calendarEventBody
	res.json(t, &personal)
	if personal.Visibility != "personal" {
		t.Errorf("default visibility = %q, want personal", personal.Visibility)
	}

	var page struct {
		Items []calendarEntryBody `json:"items"`
	}
	from, to := starts.Add(-24*time.Hour), starts.Add(24*time.Hour)
	e.call("GET", window(from, to), nil, member, nil).json(t, &page)
	if len(page.Items) != 2 || page.Items[0].ID != "custom:"+shared.ID.String() || page.Items[0].Source != "custom" || page.Items[1].ID != "custom:"+personal.ID.String() ||
		page.Items[1].Visibility != "personal" || page.Items[0].RefID != nil {
		t.Errorf("member calendar = %+v", page.Items)
	}
	page.Items = nil
	e.call("GET", window(from, to), nil, owner, nil).json(t, &page)
	if len(page.Items) != 1 || page.Items[0].ID != "custom:"+shared.ID.String() {
		t.Errorf("owner calendar = %+v, want only the fund event", page.Items)
	}
	// Пустое окно это пустой список, а не null.
	if res := e.call("GET", window(from.Add(-48*time.Hour), from), nil, owner, nil); res.status != 200 || !bytes.Contains(res.body, []byte(`"items":[]`)) {
		t.Errorf("empty window: %d %s", res.status, res.body)
	}
	if res := e.call("GET", window(from, to), nil, stranger, nil); res.status != 404 {
		t.Errorf("stranger calendar: %d, want 404", res.status)
	}
	if res := e.call("GET", window(to, from), nil, owner, nil); res.status != 400 || problemCode(t, res) != "validation_failed" {
		t.Errorf("reversed range: %d %s", res.status, res.body)
	}
	if res := e.call("GET", window(from, from.Add(367*24*time.Hour)), nil, owner, nil); res.status != 400 {
		t.Errorf("range over 366 days: %d, want 400", res.status)
	}
	if res := e.call("GET", "/api/v1/funds/"+fund.ID.String()+"/calendar", nil, owner, nil); res.status != 400 {
		t.Errorf("missing from and to: %d, want 400", res.status)
	}

	deletePath := func(id uuid.UUID) string { return "/api/v1/calendar/events/" + id.String() }
	if res := e.call("DELETE", deletePath(shared.ID), nil, member, nil); res.status != 403 || problemCode(t, res) != "forbidden" {
		t.Errorf("member deletes owner's fund event: %d %s", res.status, res.body)
	}
	if res := e.call("DELETE", deletePath(personal.ID), nil, owner, nil); res.status != 404 {
		t.Errorf("owner deletes member's personal event: %d, want 404", res.status)
	}
	if res := e.call("DELETE", deletePath(personal.ID), nil, member, nil); res.status != 204 {
		t.Errorf("author deletes personal event: %d %s", res.status, res.body)
	}
	if res := e.call("DELETE", deletePath(personal.ID), nil, member, nil); res.status != 404 {
		t.Errorf("second delete: %d, want 404", res.status)
	}
	if res := e.call("DELETE", deletePath(shared.ID), nil, stranger, nil); res.status != 404 {
		t.Errorf("stranger delete: %d, want 404", res.status)
	}
	if res := e.call("DELETE", deletePath(shared.ID), nil, owner, nil); res.status != 204 {
		t.Errorf("owner deletes fund event: %d %s", res.status, res.body)
	}
	page.Items = nil
	e.call("GET", window(from, to), nil, member, nil).json(t, &page)
	if len(page.Items) != 0 {
		t.Errorf("calendar after deletes = %+v, want empty", page.Items)
	}
}
