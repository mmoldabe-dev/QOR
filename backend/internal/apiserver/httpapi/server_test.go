package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/apiserver/httpapi"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/wshub"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

const origin = "https://app.qor.test"

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

type env struct {
	t      *testing.T
	server *httptest.Server
	svc    *services.Services
	hub    *wshub.Hub
}

func setup(t *testing.T) *env {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	pool := pgtest.New(t)
	svc, err := services.NewServices(pool, identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := platform.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	hub, err := wshub.New(logger, registry)
	if err != nil {
		t.Fatal(err)
	}
	api := httpapi.New(httpapi.Options{Services: svc, Hub: hub, Logger: logger, Origin: origin})
	handler, err := platform.NewHTTPHandler(logger, pool.Ping, platform.Options{Registry: registry, Mount: api.Mount})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &env{t: t, server: server, svc: svc, hub: hub}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) json(t *testing.T, into any) {
	t.Helper()
	if err := json.Unmarshal(r.body, into); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
}

type headers map[string]string

// call отправляет запрос с защитными заголовками. Cookie передаётся вручную: она Secure, а сервер тестов работает по http.
func (e *env) call(method, path string, body any, cookie string, extra headers) response {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Protection", "1")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for k, v := range extra {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(res.Body)
	return response{status: res.StatusCode, header: res.Header, body: data}
}

func (e *env) register(name string) string {
	e.t.Helper()
	res := e.call("POST", "/api/v1/auth/register", map[string]string{"email": name + "@x.test", "name": name, "password": "correct horse battery"}, "", nil)
	if res.status != 201 {
		e.t.Fatalf("register %s: %d %s", name, res.status, res.body)
	}
	for _, c := range res.header.Values("Set-Cookie") {
		if strings.HasPrefix(c, "__Host-qor_session=") {
			return strings.SplitN(c, ";", 2)[0]
		}
	}
	e.t.Fatal("no session cookie")
	return ""
}

func key() headers { return headers{"Idempotency-Key": uuid.NewString()} }

type fundBody struct {
	ID     uuid.UUID `json:"id"`
	MyRole string    `json:"my_role"`
	Status string    `json:"status"`
}

func (e *env) createFund(cookie string) fundBody {
	e.t.Helper()
	res := e.call("POST", "/api/v1/funds", map[string]any{"name": "Trip", "threshold": 2}, cookie, key())
	if res.status != 201 {
		e.t.Fatalf("create fund: %d %s", res.status, res.body)
	}
	var f fundBody
	res.json(e.t, &f)
	return f
}

func (e *env) join(owner, user string, fundID uuid.UUID) {
	e.t.Helper()
	res := e.call("POST", "/api/v1/funds/"+fundID.String()+"/invites", map[string]string{"role": "member"}, owner, key())
	if res.status != 201 {
		e.t.Fatalf("invite: %d %s", res.status, res.body)
	}
	var invite struct{ Token string }
	res.json(e.t, &invite)
	if res = e.call("POST", "/api/v1/invites/accept", map[string]string{"token": invite.Token}, user, nil); res.status != 200 {
		e.t.Fatalf("accept: %d %s", res.status, res.body)
	}
}

func problemCode(t *testing.T, res response) string {
	t.Helper()
	if ct := res.header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("content type = %q, want problem+json", ct)
	}
	var p struct{ Code string }
	res.json(t, &p)
	return p.Code
}

func TestCSRFProtection(t *testing.T) {
	e := setup(t)
	body := map[string]string{"email": "a@x.test", "name": "a", "password": "correct horse battery"}
	for name, extra := range map[string]headers{
		"no csrf header": {"X-CSRF-Protection": ""},
		"wrong header":   {"X-CSRF-Protection": "0"},
		"no origin":      {"Origin": ""},
		"foreign origin": {"Origin": "https://evil.test"},
		"origin prefix":  {"Origin": origin + ".evil.test"},
	} {
		res := e.call("POST", "/api/v1/auth/register", body, "", extra)
		if res.status != 403 || problemCode(t, res) != "csrf_rejected" {
			t.Errorf("%s: status %d, body %s, want 403 csrf_rejected", name, res.status, res.body)
		}
	}
}

func TestAuthRequired(t *testing.T) {
	e := setup(t)
	for _, path := range []string{"/api/v1/me", "/api/v1/funds", "/api/v1/funds/" + uuid.NewString()} {
		res := e.call("GET", path, nil, "", nil)
		if res.status != 401 || problemCode(t, res) != "unauthenticated" {
			t.Errorf("GET %s: %d %s", path, res.status, res.body)
		}
	}
	if res := e.call("GET", "/api/v1/me", nil, "__Host-qor_session=garbage", nil); res.status != 401 {
		t.Errorf("garbage session: %d", res.status)
	}
	// Фиксированная сессия не принимается и после выхода.
	cookie := e.register("alice")
	if res := e.call("GET", "/api/v1/me", nil, cookie, nil); res.status != 200 || res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("me: %d, cache-control %q", res.status, res.header.Get("Cache-Control"))
	}
	if res := e.call("POST", "/api/v1/auth/logout", nil, cookie, nil); res.status != 204 {
		t.Errorf("logout: %d %s", res.status, res.body)
	}
	if res := e.call("GET", "/api/v1/me", nil, cookie, nil); res.status != 401 {
		t.Errorf("session after logout: %d, want 401", res.status)
	}
}

func TestRegisterLoginAndCookieFlags(t *testing.T) {
	e := setup(t)
	res := e.call("POST", "/api/v1/auth/register", map[string]string{"email": "Bob@X.test", "name": "Bob", "password": "correct horse battery"}, "", nil)
	cookie := res.header.Get("Set-Cookie")
	for _, want := range []string{"__Host-qor_session=", "HttpOnly", "Secure", "SameSite=Lax", "Path=/"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("cookie %q has no %s", cookie, want)
		}
	}
	if strings.Contains(string(res.body), "password") {
		t.Errorf("response mentions password: %s", res.body)
	}
	if res := e.call("POST", "/api/v1/auth/register", map[string]string{"email": "bob@x.test", "name": "Bob", "password": "correct horse battery"}, "", nil); res.status != 409 {
		t.Errorf("duplicate email (other case): %d, want 409", res.status)
	}
	if res := e.call("POST", "/api/v1/auth/register", map[string]string{"email": "c@x.test", "name": "C", "password": "short"}, "", nil); res.status != 400 {
		t.Errorf("short password: %d, want 400", res.status)
	}
	good := e.call("POST", "/api/v1/auth/login", map[string]string{"email": "bob@x.test", "password": "correct horse battery"}, "", nil)
	bad := e.call("POST", "/api/v1/auth/login", map[string]string{"email": "bob@x.test", "password": "wrong wrong wrong"}, "", nil)
	unknown := e.call("POST", "/api/v1/auth/login", map[string]string{"email": "nobody@x.test", "password": "wrong wrong wrong"}, "", nil)
	if good.status != 200 || bad.status != 401 || unknown.status != 401 {
		t.Errorf("login statuses: %d %d %d, want 200 401 401", good.status, bad.status, unknown.status)
	}
	if !bytes.Equal(bad.body, unknown.body) {
		t.Errorf("login errors differ, which reveals registered emails: %s vs %s", bad.body, unknown.body)
	}
}

func TestMalformedAndOversizedBodies(t *testing.T) {
	e := setup(t)
	req, _ := http.NewRequest("POST", e.server.URL+"/api/v1/auth/register", strings.NewReader("{not json"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	req.Header.Set("X-CSRF-Protection", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 400 {
		t.Errorf("malformed json: %d, want 400", res.StatusCode)
	}
	huge := map[string]string{"email": "a@x.test", "name": strings.Repeat("a", 100<<10), "password": "correct horse battery"}
	if r := e.call("POST", "/api/v1/auth/register", huge, "", nil); r.status != 400 && r.status != 413 {
		t.Errorf("oversized body: %d, want 400 or 413", r.status)
	}
}

func TestCreateFundIdempotency(t *testing.T) {
	e := setup(t)
	cookie := e.register("owner")
	headers := headers{"Idempotency-Key": "key-1"}
	body := map[string]any{"name": "Trip", "threshold": 2}

	first := e.call("POST", "/api/v1/funds", body, cookie, headers)
	again := e.call("POST", "/api/v1/funds", body, cookie, headers)
	if first.status != 201 || again.status != 201 || !bytes.Equal(first.body, again.body) {
		t.Fatalf("replay: %d %s / %d %s", first.status, first.body, again.status, again.body)
	}
	if res := e.call("POST", "/api/v1/funds", map[string]any{"name": "Other", "threshold": 2}, cookie, headers); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("same key, other body: %d %s", res.status, res.body)
	}
	if res := e.call("POST", "/api/v1/funds", body, cookie, nil); res.status != 400 {
		t.Errorf("missing Idempotency-Key: %d, want 400", res.status)
	}
	var list struct{ Items []fundBody }
	e.call("GET", "/api/v1/funds", nil, cookie, nil).json(t, &list)
	if len(list.Items) != 1 {
		t.Errorf("funds after a replayed create = %d, want 1", len(list.Items))
	}
	// Ключ другого пользователя не пересекается.
	other := e.register("other")
	if res := e.call("POST", "/api/v1/funds", body, other, headers); res.status != 201 || bytes.Equal(res.body, first.body) {
		t.Errorf("another user with the same key: %d %s", res.status, res.body)
	}
}

func TestFundAccessAndRoles(t *testing.T) {
	e := setup(t)
	owner, member, stranger := e.register("owner"), e.register("member"), e.register("stranger")
	fund := e.createFund(owner)
	path := "/api/v1/funds/" + fund.ID.String()
	if fund.MyRole != "owner" || fund.Status != "keygen" {
		t.Errorf("fund = %+v", fund)
	}

	if res := e.call("GET", path, nil, stranger, nil); res.status != 404 {
		t.Errorf("stranger reads fund: %d, want 404 not 403", res.status)
	}
	if res := e.call("GET", "/api/v1/funds/"+uuid.NewString(), nil, stranger, nil); res.status != 404 {
		t.Errorf("missing fund: %d, want 404", res.status)
	}
	if res := e.call("GET", "/api/v1/funds/not-a-uuid", nil, owner, nil); res.status != 400 {
		t.Errorf("bad fund id: %d, want 400", res.status)
	}
	if res := e.call("POST", path+"/invites", map[string]string{"role": "member"}, stranger, key()); res.status != 404 {
		t.Errorf("stranger invites: %d, want 404", res.status)
	}

	e.join(owner, member, fund.ID)
	if res := e.call("PATCH", path, map[string]string{"name": "New"}, member, nil); res.status != 403 {
		t.Errorf("member renames: %d, want 403", res.status)
	}
	if res := e.call("PATCH", path, map[string]string{"name": "New"}, owner, nil); res.status != 200 {
		t.Errorf("owner renames: %d %s", res.status, res.body)
	}
	if res := e.call("POST", path+"/invites", map[string]string{"role": "member"}, member, key()); res.status != 403 {
		t.Errorf("member invites: %d, want 403", res.status)
	}

	var members struct {
		Items []struct {
			ID, Role string
			IsSigner bool `json:"is_signer"`
		}
	}
	e.call("GET", path+"/members", nil, owner, nil).json(t, &members)
	if len(members.Items) != 2 || members.Items[0].Role != "owner" || members.Items[0].IsSigner {
		t.Fatalf("members = %+v", members.Items)
	}
	memberPath := path + "/members/" + members.Items[1].ID
	if res := e.call("PATCH", memberPath, map[string]string{"role": "admin"}, member, nil); res.status != 403 {
		t.Errorf("member promotes self: %d, want 403", res.status)
	}
	if res := e.call("PATCH", memberPath, map[string]string{"role": "admin"}, owner, nil); res.status != 200 {
		t.Errorf("owner promotes: %d %s", res.status, res.body)
	}
	if res := e.call("PATCH", memberPath, map[string]string{"role": "owner"}, owner, nil); res.status != 400 {
		t.Errorf("assign owner: %d, want 400", res.status)
	}
}

func TestInviteHTTPContract(t *testing.T) {
	e := setup(t)
	owner, user := e.register("owner"), e.register("user")
	fund := e.createFund(owner)
	path := "/api/v1/funds/" + fund.ID.String() + "/invites"

	headers := headers{"Idempotency-Key": "invite-1"}
	first := e.call("POST", path, map[string]string{"role": "restricted"}, owner, headers)
	second := e.call("POST", path, map[string]string{"role": "restricted"}, owner, headers)
	if first.status != 201 || first.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("invite: %d, cache-control %q", first.status, first.header.Get("Cache-Control"))
	}
	if !bytes.Equal(first.body, second.body) {
		t.Errorf("repeat with the same key created a different invite: %s / %s", first.body, second.body)
	}
	if res := e.call("POST", path, map[string]string{"role": "member"}, owner, headers); res.status != 409 {
		t.Errorf("same key, other role: %d, want 409", res.status)
	}
	var invite struct {
		Token string `json:"token"`
		Role  string `json:"role"`
	}
	first.json(t, &invite)
	if len(invite.Token) < 32 || len(invite.Token) > 128 || strings.Trim(invite.Token, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		t.Errorf("token %q does not match the contract", invite.Token)
	}

	res := e.call("POST", "/api/v1/invites/accept", map[string]string{"token": invite.Token}, user, nil)
	var accepted struct {
		FundID uuid.UUID `json:"fund_id"`
		Member struct{ Role string }
	}
	res.json(t, &accepted)
	if res.status != 200 || accepted.FundID != fund.ID || accepted.Member.Role != "restricted" {
		t.Errorf("accept: %d %s", res.status, res.body)
	}
	if res := e.call("POST", "/api/v1/invites/accept", map[string]string{"token": invite.Token}, user, nil); res.status != 200 {
		t.Errorf("repeat accept by the same user: %d", res.status)
	}
	third := e.register("third")
	if res := e.call("POST", "/api/v1/invites/accept", map[string]string{"token": invite.Token}, third, nil); res.status != 410 || problemCode(t, res) != "invite_expired" {
		t.Errorf("used invite: %d %s", res.status, res.body)
	}
}

func TestVerifyAuditEndpoint(t *testing.T) {
	e := setup(t)
	owner, member := e.register("owner"), e.register("member")
	fund := e.createFund(owner)
	e.join(owner, member, fund.ID)
	path := "/api/v1/funds/" + fund.ID.String() + "/audit/verify"

	var result struct {
		Valid   bool
		Entries int
	}
	res := e.call("GET", path, nil, owner, nil)
	res.json(t, &result)
	if res.status != 200 || !result.Valid || result.Entries != 3 { // fund.created, invite.created, member.joined
		t.Errorf("verify: %d %s", res.status, res.body)
	}
	if res := e.call("GET", path, nil, member, nil); res.status != 403 {
		t.Errorf("member verifies: %d, want 403", res.status)
	}
	if res := e.call("GET", path, nil, e.register("stranger"), nil); res.status != 404 {
		t.Errorf("stranger verifies: %d, want 404", res.status)
	}
}

func TestUnimplementedOperationsAnswer501(t *testing.T) {
	e := setup(t)
	owner := e.register("owner")
	fund := e.createFund(owner)
	res := e.call("GET", "/api/v1/funds/"+fund.ID.String()+"/balance", nil, owner, nil)
	if res.status != 501 || problemCode(t, res) != "not_implemented" {
		t.Errorf("balance: %d %s", res.status, res.body)
	}
}

func TestMetricsUseRouteTemplates(t *testing.T) {
	e := setup(t)
	owner := e.register("owner")
	fund := e.createFund(owner)
	e.call("GET", "/api/v1/funds/"+fund.ID.String(), nil, owner, nil)

	out := string(e.call("GET", "/metrics", nil, "", nil).body)
	if !strings.Contains(out, `route="/api/v1/funds/{fund_id}"`) {
		t.Errorf("metrics have no route template:\n%s", out)
	}
	if strings.Contains(out, fund.ID.String()) {
		t.Error("metrics leak fund id")
	}
	if !strings.Contains(out, `ledger_transactions_total`) && !strings.Contains(out, `ws_connections 0`) {
		t.Error("business metrics are not registered")
	}
}

func (e *env) dial(cookie string, originHeader string) (*websocket.Conn, *http.Response, error) {
	url := "ws" + strings.TrimPrefix(e.server.URL, "http") + "/api/v1/ws"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie}, "Origin": {originHeader}}})
}

func TestWebSocketDeliversOnlyToFundMembers(t *testing.T) {
	e := setup(t)
	owner, stranger, joiner := e.register("owner"), e.register("stranger"), e.register("joiner")
	fund := e.createFund(owner)

	if _, _, err := e.dial("", origin); err == nil {
		t.Error("websocket without a session was accepted")
	}
	if _, _, err := e.dial(owner, "https://evil.test"); err == nil {
		t.Error("websocket from a foreign origin was accepted")
	}
	ownerConn, _, err := e.dial(owner, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ownerConn.CloseNow() }()
	strangerConn, _, err := e.dial(stranger, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = strangerConn.CloseNow() }()
	joinerConn, _, err := e.dial(joiner, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = joinerConn.CloseNow() }()

	e.join(owner, joiner, fund.ID)
	if _, err := e.svc.Outbox.Relay(context.Background(), 10, e.hub); err != nil {
		t.Fatal(err)
	}

	read := func(conn *websocket.Conn, wait time.Duration) (map[string]any, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		_, data, err := conn.Read(ctx)
		if err != nil {
			return nil, false
		}
		var msg map[string]any
		_ = json.Unmarshal(data, &msg)
		return msg, true
	}
	msg, ok := read(ownerConn, 3*time.Second)
	if !ok || msg["type"] != "member.joined" || msg["fund_id"] != fund.ID.String() {
		t.Fatalf("owner got %v, %t", msg, ok)
	}
	// Новый участник, подключившийся до вступления, начинает получать события фонда сразу.
	if msg, ok := read(joinerConn, 3*time.Second); !ok || msg["type"] != "member.joined" {
		t.Errorf("joiner got %v, %t", msg, ok)
	}
	if msg, ok := read(strangerConn, 300*time.Millisecond); ok {
		t.Errorf("stranger received an event of a foreign fund: %v", msg)
	}
}
