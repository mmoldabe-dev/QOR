package httpapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type keygenSession struct {
	ID           uuid.UUID `json:"id"`
	Status       string    `json:"status"`
	Threshold    int       `json:"threshold"`
	Participants []struct {
		MemberID           uuid.UUID `json:"member_id"`
		Identifier         string    `json:"identifier"`
		Round1Package      string    `json:"round1_package"`
		TransportPublicKey string    `json:"transport_public_key"`
	} `json:"participants"`
	MyReceived []struct {
		SenderMemberID uuid.UUID `json:"sender_member_id"`
		Package        string    `json:"encrypted_package"`
	} `json:"my_received_packages"`
	MyRound1Submitted bool `json:"my_round1_submitted"`
	MyRound2Submitted bool `json:"my_round2_submitted"`
	MyFinalized       bool `json:"my_finalized"`
}

// memberIDs возвращает идентификаторы участников фонда по имени.
func (e *env) memberIDs(cookie string, fundID uuid.UUID) map[string]uuid.UUID {
	e.t.Helper()
	res := e.call("GET", "/api/v1/funds/"+fundID.String()+"/members", nil, cookie, nil)
	if res.status != 200 {
		e.t.Fatalf("members: %d %s", res.status, res.body)
	}
	var page struct {
		Items []struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		} `json:"items"`
	}
	res.json(e.t, &page)
	out := map[string]uuid.UUID{}
	for _, m := range page.Items {
		out[m.Name] = m.ID
	}
	return out
}

func TestKeygenFullCeremonyOverHTTP(t *testing.T) {
	e := setup(t)
	owner, alice, bob, stranger := e.register("owner"), e.register("alice"), e.register("bob"), e.register("stranger")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	e.join(owner, bob, fund.ID)
	ids := e.memberIDs(owner, fund.ID)
	names := []string{"owner", "alice", "bob"}
	cookies := map[string]string{"owner": owner, "alice": alice, "bob": bob}

	startKey := key()
	startBody := map[string]any{"member_ids": []uuid.UUID{ids["owner"], ids["alice"], ids["bob"]}}
	if res := e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", startBody, alice, key()); res.status != 403 {
		t.Errorf("start by non-owner: %d %s", res.status, res.body)
	}
	if res := e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", startBody, stranger, key()); res.status != 404 {
		t.Errorf("start by stranger: %d %s", res.status, res.body)
	}
	res := e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", startBody, owner, startKey)
	if res.status != 201 {
		t.Fatalf("start: %d %s", res.status, res.body)
	}
	var session keygenSession
	res.json(t, &session)
	if session.Status != "round1" || len(session.Participants) != 3 || session.Participants[0].Identifier != "AQ==" || session.Participants[2].Identifier != "Aw==" {
		t.Fatalf("started = %s", res.body)
	}
	var replay keygenSession
	e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", startBody, owner, startKey).json(t, &replay)
	if replay.ID != session.ID {
		t.Errorf("replay started another session: %s != %s", replay.ID, session.ID)
	}
	if res = e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", startBody, owner, key()); res.status != 409 || problemCode(t, res) != "keygen_round_closed" {
		t.Errorf("second live session: %d %s", res.status, res.body)
	}
	if res = e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", map[string]any{"member_ids": []uuid.UUID{ids["owner"], ids["bob"]}}, owner, startKey); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("key reuse: %d %s", res.status, res.body)
	}

	base := "/api/v1/keygen/" + session.ID.String()
	if res = e.call("GET", base, nil, stranger, nil); res.status != 404 {
		t.Errorf("stranger reads session: %d", res.status)
	}
	// Роль участника во время церемонии менять нельзя.
	patch := "/api/v1/funds/" + fund.ID.String() + "/members/" + ids["alice"].String()
	if res = e.call("PATCH", patch, map[string]any{"role": "restricted"}, owner, nil); res.status != 409 || problemCode(t, res) != "signer_roster_locked" {
		t.Errorf("role change during keygen: %d %s", res.status, res.body)
	}

	for _, name := range names {
		body := map[string]any{"public_package": "AQIDBA==", "transport_public_key": "BAUGBw=="}
		if res = e.call("POST", base+"/round1", body, cookies[name], key()); res.status != 200 {
			t.Fatalf("round1 %s: %d %s", name, res.status, res.body)
		}
	}
	res = e.call("GET", base, nil, bob, nil)
	res.json(t, &session)
	if session.Status != "round2" || session.Participants[0].Round1Package != "AQIDBA==" || session.Participants[0].TransportPublicKey != "BAUGBw==" || !session.MyRound1Submitted {
		t.Fatalf("round2 state = %s", res.body)
	}

	partial := map[string]any{"packages": []map[string]any{{"recipient_member_id": ids["bob"], "encrypted_package": "AQIDBA=="}}}
	if res = e.call("POST", base+"/round2", partial, owner, key()); res.status != 422 || problemCode(t, res) != "invalid_keygen_package" {
		t.Errorf("partial round2: %d %s", res.status, res.body)
	}
	for _, name := range names {
		var packages []map[string]any
		for _, other := range names {
			if other != name {
				packages = append(packages, map[string]any{"recipient_member_id": ids[other], "encrypted_package": "AQIDBA=="})
			}
		}
		round2Key := key()
		res = e.call("POST", base+"/round2", map[string]any{"packages": packages}, cookies[name], round2Key)
		if res.status != 200 {
			t.Fatalf("round2 %s: %d %s", name, res.status, res.body)
		}
		if again := e.call("POST", base+"/round2", map[string]any{"packages": packages}, cookies[name], round2Key); again.status != 200 {
			t.Errorf("round2 replay %s: %d %s", name, again.status, again.body)
		}
		if again := e.call("POST", base+"/round2", map[string]any{"packages": packages}, cookies[name], key()); again.status != 409 || problemCode(t, again) != "keygen_round_closed" {
			t.Errorf("round2 twice %s: %d %s", name, again.status, again.body)
		}
	}
	res = e.call("GET", base, nil, alice, nil)
	res.json(t, &session)
	if session.Status != "finalizing" || len(session.MyReceived) != 2 || !session.MyRound2Submitted {
		t.Fatalf("finalizing state = %s", res.body)
	}

	finalize := map[string]any{"group_public_package": "Z3JvdXA="}
	for i, name := range names {
		res = e.call("POST", base+"/finalize", finalize, cookies[name], key())
		if res.status != 200 {
			t.Fatalf("finalize %s: %d %s", name, res.status, res.body)
		}
		res.json(t, &session)
		want := "finalizing"
		if i == len(names)-1 {
			// Провайдер отвечает сразу, регистрация кошелька завершает церемонию в том же запросе.
			want = "completed"
		}
		if session.Status != want || !session.MyFinalized {
			t.Errorf("finalize %s state = %s, want %s", name, res.body, want)
		}
	}
	if got := e.call("GET", fmt.Sprintf("/api/v1/funds/%s", fund.ID), nil, owner, nil); got.status != 200 {
		t.Fatalf("get fund: %d", got.status)
	} else {
		var f fundBody
		got.json(t, &f)
		if f.Status != "active" {
			t.Errorf("fund status = %s, want active", f.Status)
		}
	}
	if res = e.call("GET", "/api/v1/funds/"+fund.ID.String()+"/members", nil, owner, nil); res.status != 200 ||
		strings.Count(string(res.body), `"is_signer":true`) != 3 {
		t.Errorf("members after keygen: %d %s", res.status, res.body)
	}
}

func TestKeygenResultConflictIsStableOverHTTP(t *testing.T) {
	e := setup(t)
	owner, alice := e.register("owner"), e.register("alice")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	ids := e.memberIDs(owner, fund.ID)

	var session keygenSession
	e.call("POST", "/api/v1/funds/"+fund.ID.String()+"/keygen", map[string]any{"member_ids": []uuid.UUID{ids["owner"], ids["alice"]}}, owner, key()).json(t, &session)
	base := "/api/v1/keygen/" + session.ID.String()
	for name, cookie := range map[string]string{"owner": owner, "alice": alice} {
		if res := e.call("POST", base+"/round1", map[string]any{"public_package": "AQIDBA==", "transport_public_key": "AQIDBA=="}, cookie, key()); res.status != 200 {
			t.Fatalf("round1 %s: %d %s", name, res.status, res.body)
		}
	}
	for name, cookie := range map[string]string{"owner": owner, "alice": alice} {
		other := ids["alice"]
		if name == "alice" {
			other = ids["owner"]
		}
		body := map[string]any{"packages": []map[string]any{{"recipient_member_id": other, "encrypted_package": "AQIDBA=="}}}
		if res := e.call("POST", base+"/round2", body, cookie, key()); res.status != 200 {
			t.Fatalf("round2 %s: %d %s", name, res.status, res.body)
		}
	}

	if res := e.call("POST", base+"/finalize", map[string]any{"group_public_package": "Z3JvdXA="}, owner, key()); res.status != 200 {
		t.Fatalf("first finalize: %d %s", res.status, res.body)
	}
	conflictKey := key()
	different := map[string]any{"group_public_package": "b3RoZXI="}
	res := e.call("POST", base+"/finalize", different, alice, conflictKey)
	if res.status != 409 || problemCode(t, res) != "keygen_result_conflict" {
		t.Fatalf("mismatching finalize: %d %s", res.status, res.body)
	}
	// Провал церемонии зафиксирован, а повтор запроса даёт тот же ответ, а не «раунд закрыт».
	res = e.call("POST", base+"/finalize", different, alice, conflictKey)
	if res.status != 409 || problemCode(t, res) != "keygen_result_conflict" {
		t.Errorf("replay: %d %s", res.status, res.body)
	}
	res = e.call("GET", base, nil, owner, nil)
	res.json(t, &session)
	if session.Status != "failed" {
		t.Errorf("status = %s, want failed", session.Status)
	}
	if res = e.call("POST", base+"/finalize", different, alice, key()); res.status != 409 || problemCode(t, res) != "keygen_round_closed" {
		t.Errorf("finalize after failure: %d %s", res.status, res.body)
	}
}

func TestFundExposesLiveKeygenSessionToParticipantsOnly(t *testing.T) {
	e := setup(t)
	owner, alice, bob := e.register("owner"), e.register("alice"), e.register("bob")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	e.join(owner, bob, fund.ID)
	ids := e.memberIDs(owner, fund.ID)
	path := "/api/v1/funds/" + fund.ID.String()
	sessionOf := func(cookie, url string) string {
		var f struct {
			KeygenSessionID string `json:"keygen_session_id"`
		}
		res := e.call("GET", url, nil, cookie, nil)
		if res.status != 200 {
			t.Fatalf("%s: %d %s", url, res.status, res.body)
		}
		res.json(t, &f)
		return f.KeygenSessionID
	}
	if got := sessionOf(alice, path); got != "" {
		t.Errorf("session before the ceremony: %q", got)
	}

	// В церемонию входят владелец и alice, bob остаётся участником фонда без неё.
	res := e.call("POST", path+"/keygen", map[string]any{"member_ids": []uuid.UUID{ids["owner"], ids["alice"]}}, owner, key())
	if res.status != 201 {
		t.Fatalf("start keygen: %d %s", res.status, res.body)
	}
	var started keygenSession
	res.json(t, &started)
	if got := sessionOf(alice, path); got != started.ID.String() {
		t.Errorf("participant sees %q, want %s", got, started.ID)
	}
	if got := sessionOf(bob, path); got != "" {
		t.Errorf("non-participant sees %q", got)
	}
	var list struct {
		Items []struct {
			KeygenSessionID string `json:"keygen_session_id"`
		} `json:"items"`
	}
	e.call("GET", "/api/v1/funds", nil, alice, nil).json(t, &list)
	if len(list.Items) != 1 || list.Items[0].KeygenSessionID != started.ID.String() {
		t.Errorf("fund list = %+v", list.Items)
	}
}
