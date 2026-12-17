package httpapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
)

// kindScene это активный фонд с порогом 2 из двух подписантов, деньгами и копилкой.
type kindScene struct {
	e            *env
	fundID       uuid.UUID
	owner, alice string
	ownerMember  uuid.UUID
	aliceMember  uuid.UUID
	pot          uuid.UUID
	path         string
}

func newKindScene(t *testing.T) *kindScene {
	t.Helper()
	e := setup(t)
	owner, alice := e.register("owner"), e.register("alice")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	pool := e.svc.DB.Pool()
	for _, sql := range []string{
		"UPDATE fund_members SET frost_identifier = 1 WHERE role = 'owner'",
		"UPDATE fund_members SET frost_identifier = 2 WHERE role = 'member'",
		"UPDATE funds SET status = 'active'",
	} {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.Ledger.Deposit(context.Background(), fund.ID, "seed", 1_000_000); err != nil {
		t.Fatal(err)
	}
	s := &kindScene{e: e, fundID: fund.ID, owner: owner, alice: alice, path: "/api/v1/funds/" + fund.ID.String() + "/proposals"}
	for member, email := range map[*uuid.UUID]string{&s.ownerMember: "owner@x.test", &s.aliceMember: "alice@x.test"} {
		err := pool.QueryRow(context.Background(),
			"SELECT m.id FROM fund_members m JOIN users u ON u.id = m.user_id WHERE m.fund_id = $1 AND u.email = $2", fund.ID, email).Scan(member)
		if err != nil {
			t.Fatal(err)
		}
	}
	var founder uuid.UUID
	if err := pool.QueryRow(context.Background(), "SELECT id FROM users WHERE email = 'owner@x.test'").Scan(&founder); err != nil {
		t.Fatal(err)
	}
	pot, err := e.svc.Pots.Create(context.Background(), founder, fund.ID, potsapp.CreateInput{Name: "Отпуск"})
	if err != nil {
		t.Fatal(err)
	}
	s.pot = pot.ID
	return s
}

func (s *kindScene) body(fields map[string]any) map[string]any {
	out := map[string]any{"amount_zat": "100000", "purpose": "Цель", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

func (s *kindScene) create(fields map[string]any) response {
	return s.e.call("POST", s.path, s.body(fields), s.owner, key())
}

func (s *kindScene) mustCreate(fields map[string]any) map[string]any {
	s.e.t.Helper()
	res := s.create(fields)
	if res.status != 201 {
		s.e.t.Fatalf("create %v: %d %s", fields, res.status, res.body)
	}
	var out map[string]any
	res.json(s.e.t, &out)
	return out
}

// approve голосует «за» за обоих подписантов; commitment уникален по заявке.
func (s *kindScene) approve(p map[string]any) map[string]any {
	s.e.t.Helper()
	id := p["id"].(string)
	var out map[string]any
	for i, cookie := range []string{s.owner, s.alice} {
		commitment := []string{"AQIDBA==", "AQIDBQ=="}[i]
		// Один commitment годится одному голосу участника на всё время: делаем его уникальным по заявке.
		unique := []byte(id[:8] + commitment)
		res := s.e.call("POST", "/api/v1/proposals/"+id+"/votes",
			map[string]any{"proposal_version": 1, "decision": "approve", "commitment": unique}, cookie, key())
		if res.status != 200 {
			s.e.t.Fatalf("vote %d: %d %s", i, res.status, res.body)
		}
		res.json(s.e.t, &out)
	}
	return out
}

func TestCreateProposalByKindOverHTTP(t *testing.T) {
	s := newKindScene(t)

	t.Run("pot transfer has neither recipient nor fee and confirms on threshold", func(t *testing.T) {
		p := s.mustCreate(map[string]any{"kind": "pot_transfer", "pot_id": s.pot.String(), "direction": "to_pot"})
		if p["kind"] != "pot_transfer" || p["pot_id"] != s.pot.String() || p["direction"] != "to_pot" || p["status"] != "voting" {
			t.Errorf("created = %v", p)
		}
		for _, absent := range []string{"recipient", "max_fee_zat", "source_pot_id", "borrower_member_id", "payee_member_id", "loan_id", "signing_session_id"} {
			if _, ok := p[absent]; ok {
				t.Errorf("pot transfer exposes %s: %v", absent, p[absent])
			}
		}
		done := s.approve(p)
		if done["status"] != "confirmed" {
			t.Fatalf("status after threshold = %v", done["status"])
		}
		got := s.e.call("GET", "/api/v1/proposals/"+p["id"].(string), nil, s.alice, nil)
		var read map[string]any
		got.json(t, &read)
		if got.status != 200 || read["status"] != "confirmed" || read["pot_id"] != s.pot.String() {
			t.Errorf("read back: %d %v", got.status, read)
		}
	})

	t.Run("spend may name a source pot", func(t *testing.T) {
		p := s.mustCreate(map[string]any{"max_fee_zat": "1000", "recipient": "utest1recipient", "source_pot_id": s.pot.String()})
		if p["kind"] != "spend" || p["source_pot_id"] != s.pot.String() || p["recipient"] != "utest1recipient" || p["max_fee_zat"] != "1000" {
			t.Errorf("created = %v", p)
		}
		if _, ok := p["pot_id"]; ok {
			t.Errorf("a spend exposes pot_id: %v", p["pot_id"])
		}
	})

	t.Run("loan carries the borrower", func(t *testing.T) {
		p := s.mustCreate(map[string]any{"kind": "loan", "max_fee_zat": "1000", "recipient": "utest1recipient", "borrower_member_id": s.aliceMember.String()})
		if p["kind"] != "loan" || p["borrower_member_id"] != s.aliceMember.String() {
			t.Errorf("created = %v", p)
		}
		if _, ok := p["loan_id"]; ok {
			t.Errorf("loan id before the loan exists: %v", p["loan_id"])
		}
	})

	t.Run("reimbursement pays the author", func(t *testing.T) {
		p := s.mustCreate(map[string]any{"kind": "reimbursement", "max_fee_zat": "1000", "recipient": "utest1recipient"})
		if p["kind"] != "reimbursement" || p["payee_member_id"] != s.ownerMember.String() {
			t.Errorf("created = %v", p)
		}
		res := s.create(map[string]any{"kind": "reimbursement", "max_fee_zat": "1000", "recipient": "utest1recipient", "payee_member_id": s.aliceMember.String()})
		if res.status != 400 || problemCode(t, res) != "validation_failed" {
			t.Errorf("payee other than the author: %d %s", res.status, res.body)
		}
	})
}

func TestCreateProposalRejectsFieldsOfOtherKinds(t *testing.T) {
	s := newKindScene(t)
	closed, err := s.e.svc.Pots.Create(context.Background(), s.ownerUser(t), s.fundID, potsapp.CreateInput{Name: "Закрытая"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.e.svc.Pots.Close(context.Background(), s.ownerUser(t), closed.ID); err != nil {
		t.Fatal(err)
	}
	spend := map[string]any{"max_fee_zat": "1000", "recipient": "utest1recipient"}
	merge := func(base map[string]any, extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	transfer := map[string]any{"kind": "pot_transfer", "pot_id": s.pot.String(), "direction": "to_pot"}
	loan := merge(spend, map[string]any{"kind": "loan", "borrower_member_id": s.aliceMember.String()})
	reimbursement := merge(spend, map[string]any{"kind": "reimbursement"})

	for name, c := range map[string]struct {
		fields map[string]any
		status int
		code   string
	}{
		"spend without fee":                  {map[string]any{"recipient": "utest1recipient"}, 400, "validation_failed"},
		"spend without recipient":            {map[string]any{"max_fee_zat": "1000"}, 400, "validation_failed"},
		"spend with pot_id":                  {merge(spend, map[string]any{"pot_id": s.pot.String()}), 400, "validation_failed"},
		"spend with direction":               {merge(spend, map[string]any{"direction": "to_pot"}), 400, "validation_failed"},
		"spend with borrower":                {merge(spend, map[string]any{"borrower_member_id": s.aliceMember.String()}), 400, "validation_failed"},
		"spend from a closed pot":            {merge(spend, map[string]any{"source_pot_id": closed.ID.String()}), 409, "pot_closed"},
		"spend from an unknown pot":          {merge(spend, map[string]any{"source_pot_id": uuid.NewString()}), 404, "not_found"},
		"transfer without pot":               {map[string]any{"kind": "pot_transfer", "direction": "to_pot"}, 400, "validation_failed"},
		"transfer without direction":         {map[string]any{"kind": "pot_transfer", "pot_id": s.pot.String()}, 400, "validation_failed"},
		"transfer with a fee, even zero":     {merge(transfer, map[string]any{"max_fee_zat": "0"}), 400, "validation_failed"},
		"transfer with a recipient":          {merge(transfer, map[string]any{"recipient": "utest1recipient"}), 400, "validation_failed"},
		"transfer with a source pot":         {merge(transfer, map[string]any{"source_pot_id": s.pot.String()}), 400, "validation_failed"},
		"transfer into a closed pot":         {merge(transfer, map[string]any{"pot_id": closed.ID.String()}), 409, "pot_closed"},
		"transfer with zero amount":          {merge(transfer, map[string]any{"amount_zat": "0"}), 422, "invalid_amount"},
		"loan without borrower":              {merge(spend, map[string]any{"kind": "loan"}), 400, "validation_failed"},
		"loan to a stranger":                 {merge(loan, map[string]any{"borrower_member_id": uuid.NewString()}), 400, "validation_failed"},
		"loan with a source pot":             {merge(loan, map[string]any{"source_pot_id": s.pot.String()}), 400, "validation_failed"},
		"loan without fee":                   {map[string]any{"kind": "loan", "recipient": "utest1recipient", "borrower_member_id": s.aliceMember.String()}, 400, "validation_failed"},
		"reimbursement with a borrower":      {merge(reimbursement, map[string]any{"borrower_member_id": s.aliceMember.String()}), 400, "validation_failed"},
		"reimbursement with a pot":           {merge(reimbursement, map[string]any{"pot_id": s.pot.String()}), 400, "validation_failed"},
		"reimbursement without recipient":    {map[string]any{"kind": "reimbursement", "max_fee_zat": "1000"}, 400, "validation_failed"},
		"reimbursement for someone else":     {merge(reimbursement, map[string]any{"payee_member_id": s.aliceMember.String()}), 400, "validation_failed"},
		"reimbursement with a malformed fee": {merge(reimbursement, map[string]any{"max_fee_zat": "-1"}), 422, "invalid_fee_limit"},
	} {
		t.Run(name, func(t *testing.T) {
			res := s.create(c.fields)
			if res.status != c.status || problemCode(t, res) != c.code {
				t.Errorf("status %d, body %s; want %d %s", res.status, res.body, c.status, c.code)
			}
		})
	}

	var count int
	if err := s.e.svc.DB.Pool().QueryRow(context.Background(), "SELECT count(*) FROM proposals").Scan(&count); err != nil || count != 0 {
		t.Errorf("rejected requests left %d proposals, err %v", count, err)
	}
}

func (s *kindScene) ownerUser(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := s.e.svc.DB.Pool().QueryRow(context.Background(), "SELECT id FROM users WHERE email = 'owner@x.test'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestUpdateProposalByKindOverHTTP(t *testing.T) {
	s := newKindScene(t)
	transfer := s.mustCreate(map[string]any{"kind": "pot_transfer", "pot_id": s.pot.String(), "direction": "to_pot"})
	url := "/api/v1/proposals/" + transfer["id"].(string)

	for name, body := range map[string]map[string]any{
		"fee":       {"version": 1, "max_fee_zat": "1000"},
		"recipient": {"version": 1, "recipient": "utest1recipient"},
	} {
		res := s.e.call("PATCH", url, body, s.owner, key())
		if res.status != 400 || problemCode(t, res) != "validation_failed" {
			t.Errorf("transfer update of %s: %d %s", name, res.status, res.body)
		}
	}
	res := s.e.call("PATCH", url, map[string]any{"version": 1, "amount_zat": "250000"}, s.owner, key())
	var got map[string]any
	res.json(t, &got)
	if res.status != 200 || got["amount_zat"] != "250000" || got["version"] != float64(2) || got["pot_id"] != s.pot.String() || got["direction"] != "to_pot" {
		t.Errorf("transfer amount update: %d %v", res.status, got)
	}
	if _, ok := got["recipient"]; ok {
		t.Errorf("updated transfer exposes a recipient: %v", got["recipient"])
	}
}
