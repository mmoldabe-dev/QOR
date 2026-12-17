package httpapi_test

import (
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

type chatMessageBody struct {
	ID             uuid.UUID `json:"id"`
	FundID         uuid.UUID `json:"fund_id"`
	AuthorMemberID uuid.UUID `json:"author_member_id"`
	Body           string    `json:"body"`
	CreatedAt      time.Time `json:"created_at"`
}

func TestChatOverHTTP(t *testing.T) {
	e := setup(t)
	owner, alice, stranger := e.register("owner"), e.register("alice"), e.register("stranger")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	path := "/api/v1/funds/" + fund.ID.String() + "/chat/messages"

	replayKey := headers{"Idempotency-Key": "chat-1"}
	first := e.call("POST", path, map[string]string{"body": "  Всем привет  "}, alice, replayKey)
	again := e.call("POST", path, map[string]string{"body": "  Всем привет  "}, alice, replayKey)
	if first.status != 201 || again.status != 201 || string(first.body) != string(again.body) {
		t.Fatalf("replay: %d %s / %d %s", first.status, first.body, again.status, again.body)
	}
	var msg chatMessageBody
	first.json(t, &msg)
	if msg.Body != "Всем привет" || msg.FundID != fund.ID || msg.AuthorMemberID != e.memberID(fund.ID, "alice@x.test") || msg.ID == uuid.Nil {
		t.Fatalf("message = %+v", msg)
	}
	if res := e.call("POST", path, map[string]string{"body": "другой текст"}, alice, replayKey); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("same key, other body: %d %s", res.status, res.body)
	}
	var n int
	if err := e.svc.DB.Pool().QueryRow(t.Context(), "SELECT count(*) FROM chat_messages").Scan(&n); err != nil || n != 1 {
		t.Fatalf("stored %d messages, %v", n, err)
	}

	for name, c := range map[string]struct {
		body    map[string]string
		headers headers
		status  int
	}{
		"missing key": {map[string]string{"body": "x"}, headers{"Idempotency-Key": ""}, 400},
		"blank body":  {map[string]string{"body": "   "}, key(), 400},
	} {
		if res := e.call("POST", path, c.body, alice, c.headers); res.status != c.status {
			t.Errorf("%s: %d %s, want %d", name, res.status, res.body, c.status)
		}
	}
	if res := e.call("POST", path, map[string]string{"body": "x"}, stranger, key()); res.status != 404 {
		t.Errorf("stranger posts: %d %s", res.status, res.body)
	}
	if res := e.call("GET", path, nil, stranger, nil); res.status != 404 {
		t.Errorf("stranger reads: %d %s", res.status, res.body)
	}

	// Пагинация: от новых к старым.
	for i := 2; i <= 5; i++ {
		if res := e.call("POST", path, map[string]string{"body": "m" + strconv.Itoa(i)}, owner, key()); res.status != 201 {
			t.Fatalf("post %d: %d %s", i, res.status, res.body)
		}
	}
	var page pageBody[chatMessageBody]
	e.call("GET", path+"?limit=2", nil, alice, nil).json(t, &page)
	if len(page.Items) != 2 || page.NextCursor == nil || page.Items[0].Body != "m5" || page.Items[1].Body != "m4" {
		t.Fatalf("page 1 = %+v", page)
	}
	var rest pageBody[chatMessageBody]
	e.call("GET", path+"?limit=10&cursor="+url.QueryEscape(*page.NextCursor), nil, alice, nil).json(t, &rest)
	if len(rest.Items) != 3 || rest.NextCursor != nil || rest.Items[2].Body != "Всем привет" {
		t.Fatalf("page 2 = %+v", rest)
	}
	if res := e.call("GET", path+"?cursor=garbage", nil, alice, nil); res.status != 400 {
		t.Errorf("bad cursor: %d", res.status)
	}

	// Лимит: 30 сообщений в минуту на участника (owner уже написал 4), 31-е получает 429 с Retry-After.
	for i := 0; i < 26; i++ {
		if res := e.call("POST", path, map[string]string{"body": "flood"}, owner, key()); res.status != 201 {
			t.Fatalf("flood %d: %d %s", i, res.status, res.body)
		}
	}
	res := e.call("POST", path, map[string]string{"body": "too many"}, owner, key())
	if res.status != 429 || problemCode(t, res) != "rate_limited" || res.header.Get("Retry-After") == "" {
		t.Fatalf("31st message: %d %s %v", res.status, res.body, res.header)
	}
}

type analyticsBody struct {
	Bucket string `json:"bucket"`
	Series []struct {
		PeriodStart time.Time `json:"period_start"`
		InflowZat   string    `json:"inflow_zat"`
		OutflowZat  string    `json:"outflow_zat"`
		FeesZat     string    `json:"fees_zat"`
		BalanceZat  string    `json:"balance_zat"`
	} `json:"series"`
	ByMember []struct {
		MemberID    uuid.UUID `json:"member_id"`
		DepositsZat string    `json:"deposits_zat"`
	} `json:"by_member"`
	TopRecipients []struct {
		Recipient string `json:"recipient"`
		TotalZat  string `json:"total_zat"`
		Count     int    `json:"count"`
	} `json:"top_recipients"`
}

func TestAnalyticsOverHTTP(t *testing.T) {
	e := setup(t)
	owner, stranger := e.register("owner"), e.register("stranger")
	fund := e.createFund(owner)
	ownerMember := e.memberID(fund.ID, "owner@x.test")
	pool := e.svc.DB.Pool()
	if _, err := pool.Exec(t.Context(), `INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, member_id, status, confirmations, confirmed_at)
		VALUES ($1, 'aa', 'incoming', 500, 'utest1x', $2, 'confirmed', 3, now())`, fund.ID, ownerMember); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Ledger.Deposit(t.Context(), fund.ID, "dep-1", 500); err != nil {
		t.Fatal(err)
	}
	from := time.Now().UTC().AddDate(0, 0, -1).Format(time.RFC3339)
	to := time.Now().UTC().AddDate(0, 0, 1).Format(time.RFC3339)
	path := "/api/v1/funds/" + fund.ID.String() + "/analytics"
	query := func(from, to, bucket string) string {
		v := url.Values{"from": {from}, "to": {to}}
		if bucket != "" {
			v.Set("bucket", bucket)
		}
		return path + "?" + v.Encode()
	}

	res := e.call("GET", query(from, to, "day"), nil, owner, nil)
	if res.status != 200 {
		t.Fatalf("analytics: %d %s", res.status, res.body)
	}
	var out analyticsBody
	res.json(t, &out)
	if out.Bucket != "day" || len(out.Series) < 2 || out.TopRecipients == nil || len(out.ByMember) != 1 ||
		out.ByMember[0].MemberID != ownerMember || out.ByMember[0].DepositsZat != "500" {
		t.Fatalf("analytics = %+v", out)
	}
	last := out.Series[len(out.Series)-1]
	if last.BalanceZat != "500" || last.OutflowZat != "0" || last.FeesZat != "0" {
		t.Errorf("last period = %+v", last)
	}
	var inflow int
	for _, p := range out.Series {
		n, _ := strconv.Atoi(p.InflowZat)
		inflow += n
	}
	if inflow != 500 {
		t.Errorf("inflow total = %d", inflow)
	}
	if res := e.call("GET", query(from, to, ""), nil, owner, nil); res.status != 200 {
		t.Errorf("default bucket: %d", res.status)
	} else {
		var monthly analyticsBody
		res.json(t, &monthly)
		if monthly.Bucket != "month" {
			t.Errorf("default bucket = %q", monthly.Bucket)
		}
	}

	for name, c := range map[string]struct {
		url    string
		cookie string
		status int
	}{
		"stranger":       {query(from, to, ""), stranger, 404},
		"reversed range": {query(to, from, ""), owner, 400},
		"too long":       {query("2025-01-01T00:00:00Z", "2026-12-01T00:00:00Z", ""), owner, 400},
		"unknown bucket": {query(from, to, "year"), owner, 400},
		"missing from":   {path + "?to=" + url.QueryEscape(to), owner, 400},
		"bad timestamp":  {query("yesterday", to, ""), owner, 400},
	} {
		if res := e.call("GET", c.url, nil, c.cookie, nil); res.status != c.status {
			t.Errorf("%s: %d %s, want %d", name, res.status, res.body, c.status)
		}
	}
}
