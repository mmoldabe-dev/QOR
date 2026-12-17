package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
)

var moneySeq int

// loan выдаёт заём alice со сроком возврата due (может быть nil) и возвращает его id.
func (s *kindScene) loan(principal int64, due *time.Time) uuid.UUID {
	s.e.t.Helper()
	bg := context.Background()
	moneySeq++
	var proposalID uuid.UUID
	err := s.e.svc.DB.Pool().QueryRow(bg, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'broadcast', $3, 10000, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`, s.fundID, s.ownerMember, principal).Scan(&proposalID)
	if err != nil {
		s.e.t.Fatal(err)
	}
	reserved := principal + 10_000
	if err := s.e.svc.Ledger.Reserve(bg, s.fundID, "proposal:"+proposalID.String()+":reserve", ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(reserved)); err != nil {
		s.e.t.Fatal(err)
	}
	err = s.e.svc.DB.Do(bg, func(ctx context.Context) error {
		return s.e.svc.Loans.Disburse(ctx, loansapp.DisburseInput{
			FundID: s.fundID, ProposalID: proposalID, BorrowerMemberID: s.aliceMember, SourceAccount: ledgerdomain.AccAvailable,
			ReservedZat: reserved, AmountZat: principal, FeeZat: 5_000, DueAt: due,
		})
	})
	if err != nil {
		s.e.t.Fatal(err)
	}
	ids, err := s.e.svc.Loans.LoanIDs(bg, []uuid.UUID{proposalID})
	if err != nil || ids[proposalID] == uuid.Nil {
		s.e.t.Fatalf("loan ids = %v, err %v", ids, err)
	}
	return ids[proposalID]
}

// fundOwner засчитывает owner подтверждённое пополнение на его адрес: деньги фонда и вклад.
func (s *kindScene) fundOwner(amount int64) {
	s.e.t.Helper()
	bg := context.Background()
	moneySeq++
	tx := fmt.Sprintf("%064x", 9_000+moneySeq)
	_, err := s.e.svc.DB.Pool().Exec(bg, `INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, member_id, status, confirmations)
		VALUES ($1, $2, 'incoming', $3, 'utest1owner', $4, 'confirmed', 3)`, s.fundID, tx, amount, s.ownerMember)
	if err != nil {
		s.e.t.Fatal(err)
	}
	if err := s.e.svc.Ledger.Deposit(bg, s.fundID, "deposit:"+tx, ledgerdomain.Zatoshi(amount)); err != nil {
		s.e.t.Fatal(err)
	}
}

func (s *kindScene) get(path, cookie string) (int, map[string]any) {
	s.e.t.Helper()
	res := s.e.call("GET", path, nil, cookie, nil)
	var out map[string]any
	if res.status == 200 {
		res.json(s.e.t, &out)
	}
	return res.status, out
}

// sameInstant сравнивает момент времени из JSON: сервер отдаёт его в местном поясе.
func sameInstant(value any, want time.Time) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	got, err := time.Parse(time.RFC3339, text)
	return err == nil && got.Equal(want)
}

func items(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("no items in %v", body)
	}
	out := make([]map[string]any, len(raw))
	for i, item := range raw {
		out[i] = item.(map[string]any)
	}
	return out
}

func TestLoanGuaranteesAndContributionsOverHTTP(t *testing.T) {
	s := newKindScene(t)
	stranger := s.e.register("stranger")
	s.fundOwner(200_000)
	loan, big := s.loan(100_000, nil), s.loan(300_000, nil)
	path := "/api/v1/loans/" + loan.String() + "/guarantees"

	// Гарантия блокирует деньги; повтор с тем же ключом возвращает тот же ответ, не вторую гарантию.
	idem := key()
	first := s.e.call("POST", path, map[string]any{"amount_zat": "40000"}, s.owner, idem)
	again := s.e.call("POST", path, map[string]any{"amount_zat": "40000"}, s.owner, idem)
	if first.status != 201 || again.status != 201 || string(first.body) != string(again.body) {
		t.Fatalf("create and replay: %d %s / %d %s", first.status, first.body, again.status, again.body)
	}
	var g map[string]any
	first.json(t, &g)
	if g["loan_id"] != loan.String() || g["guarantor_member_id"] != s.ownerMember.String() || g["amount_zat"] != "40000" ||
		g["status"] != "active" || g["covered_zat"] != "0" || g["id"] == nil || g["created_at"] == nil {
		t.Errorf("guarantee = %v", g)
	}
	if res := s.e.call("POST", path, map[string]any{"amount_zat": "41000"}, s.owner, idem); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("same key, other body: %d %s", res.status, res.body)
	}
	var n int
	if err := s.e.svc.DB.Pool().QueryRow(context.Background(), "SELECT count(*) FROM loan_guarantees WHERE loan_id = $1", loan).Scan(&n); err != nil || n != 1 {
		t.Errorf("guarantees = %d, err %v, want 1 after a replay", n, err)
	}

	for name, c := range map[string]struct {
		path, cookie string
		body         map[string]any
		status       int
		code         string
	}{
		"borrower":              {path, s.alice, map[string]any{"amount_zat": "1000"}, 403, "forbidden"},
		"stranger":              {path, stranger, map[string]any{"amount_zat": "1000"}, 404, "not_found"},
		"unknown loan":          {"/api/v1/loans/" + uuid.NewString() + "/guarantees", s.owner, map[string]any{"amount_zat": "1000"}, 404, "not_found"},
		"above the outstanding": {path, s.owner, map[string]any{"amount_zat": "60001"}, 409, "guarantee_exceeds_outstanding"},
		"above the free equity": {"/api/v1/loans/" + big.String() + "/guarantees", s.owner, map[string]any{"amount_zat": "170000"}, 409, "guarantee_exceeds_equity"},
		"zero":                  {path, s.owner, map[string]any{"amount_zat": "0"}, 400, "validation_failed"},
		"leading zero":          {path, s.owner, map[string]any{"amount_zat": "01000"}, 400, "validation_failed"},
		"not a number":          {path, s.owner, map[string]any{"amount_zat": "1e3"}, 400, "validation_failed"},
		"overflow":              {path, s.owner, map[string]any{"amount_zat": "9223372036854775808"}, 400, "validation_failed"},
	} {
		res := s.e.call("POST", c.path, c.body, c.cookie, key())
		if res.status != c.status || problemCode(t, res) != c.code {
			t.Errorf("%s: %d %s, want %d %s", name, res.status, res.body, c.status, c.code)
		}
	}
	if res := s.e.call("POST", path, map[string]any{"amount_zat": "1000"}, s.owner, nil); res.status != 400 {
		t.Errorf("missing Idempotency-Key: %d, want 400", res.status)
	}
	if res := s.e.call("POST", path, map[string]any{"amount_zat": "10000"}, s.owner, key()); res.status != 201 {
		t.Fatalf("second guarantee: %d %s", res.status, res.body)
	}

	// Читают все участники, от новых к старым, страницами по курсору; посторонний получает 404.
	status, page := s.get(path+"?limit=1", s.alice)
	if status != 200 || len(items(t, page)) != 1 || page["next_cursor"] == nil || items(t, page)[0]["amount_zat"] != "10000" {
		t.Fatalf("first page: %d %v", status, page)
	}
	status, rest := s.get(path+"?limit=1&cursor="+page["next_cursor"].(string), s.alice)
	if status != 200 || len(items(t, rest)) != 1 || rest["next_cursor"] != nil || items(t, rest)[0]["amount_zat"] != "40000" {
		t.Errorf("second page: %d %v", status, rest)
	}
	if status, _ := s.get(path, stranger); status != 404 {
		t.Errorf("stranger reads guarantees: %d", status)
	}
	if status, _ := s.get(path+"?cursor=garbage", s.alice); status != 400 {
		t.Errorf("garbage cursor: %d, want 400", status)
	}

	// Вклады: залог вклад не уменьшает, займы alice вычитаются, вклад не ниже нуля.
	contributions := "/api/v1/funds/" + s.fundID.String() + "/contributions"
	status, body := s.get(contributions, s.alice)
	if status != 200 {
		t.Fatalf("contributions: %d", status)
	}
	byMember := map[string]map[string]any{}
	for _, c := range items(t, body) {
		byMember[c["member_id"].(string)] = c
	}
	owner, alice := byMember[s.ownerMember.String()], byMember[s.aliceMember.String()]
	if len(byMember) != 2 || owner["deposits_zat"] != "200000" || owner["net_zat"] != "200000" || owner["cover_paid_zat"] != "0" ||
		alice["borrowed_zat"] != "400000" || alice["net_zat"] != "0" || alice["deposits_zat"] != "0" {
		t.Errorf("contributions = %v", byMember)
	}
	if status, _ := s.get(contributions, stranger); status != 404 {
		t.Errorf("stranger reads contributions: %d", status)
	}
	if status, _ := s.get("/api/v1/funds/"+uuid.NewString()+"/contributions", s.owner); status != 404 {
		t.Errorf("unknown fund contributions: %d", status)
	}
}

func TestLoanWriteOffProposalOverHTTP(t *testing.T) {
	s := newKindScene(t)
	s.fundOwner(200_000)
	loan := s.loan(100_000, nil)
	if res := s.e.call("POST", "/api/v1/loans/"+loan.String()+"/guarantees", map[string]any{"amount_zat": "30000"}, s.owner, key()); res.status != 201 {
		t.Fatalf("guarantee: %d %s", res.status, res.body)
	}

	for name, c := range map[string]struct {
		fields map[string]any
		status int
		code   string
	}{
		"wrong amount":     {map[string]any{"kind": "loan_writeoff", "loan_id": loan.String(), "amount_zat": "99999"}, 422, "invalid_amount"},
		"no loan":          {map[string]any{"kind": "loan_writeoff"}, 400, "validation_failed"},
		"unknown loan":     {map[string]any{"kind": "loan_writeoff", "loan_id": uuid.NewString()}, 404, "not_found"},
		"with a recipient": {map[string]any{"kind": "loan_writeoff", "loan_id": loan.String(), "recipient": "utest1recipient"}, 400, "validation_failed"},
		"with a fee":       {map[string]any{"kind": "loan_writeoff", "loan_id": loan.String(), "max_fee_zat": "10"}, 400, "validation_failed"},
		"with a due date":  {map[string]any{"kind": "loan_writeoff", "loan_id": loan.String(), "due_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}, 400, "validation_failed"},
		"loan id on spend": {map[string]any{"loan_id": loan.String(), "max_fee_zat": "10", "recipient": "utest1recipient"}, 400, "validation_failed"},
	} {
		res := s.create(c.fields)
		if res.status != c.status || problemCode(t, res) != c.code {
			t.Errorf("%s: %d %s, want %d %s", name, res.status, res.body, c.status, c.code)
		}
	}

	p := s.mustCreate(map[string]any{"kind": "loan_writeoff", "loan_id": loan.String()})
	if p["kind"] != "loan_writeoff" || p["loan_id"] != loan.String() || p["amount_zat"] != "100000" || p["status"] != "voting" {
		t.Errorf("created = %v", p)
	}
	for _, absent := range []string{"recipient", "max_fee_zat", "due_at", "signing_session_id", "borrower_member_id"} {
		if _, ok := p[absent]; ok {
			t.Errorf("write-off exposes %s: %v", absent, p[absent])
		}
	}
	if res := s.create(map[string]any{"kind": "loan_writeoff", "loan_id": loan.String()}); res.status != 409 || problemCode(t, res) != "proposal_state_conflict" {
		t.Errorf("a second open write-off: %d %s", res.status, res.body)
	}

	done := s.approve(p)
	if done["status"] != "confirmed" || done["loan_id"] != loan.String() {
		t.Fatalf("after the threshold: %v", done)
	}
	status, l := s.get("/api/v1/loans/"+loan.String(), s.alice)
	if status != 200 || l["status"] != "written_off" || l["outstanding_zat"] != "0" || l["repaid_zat"] != "0" || l["principal_zat"] != "100000" {
		t.Errorf("loan after write-off: %d %v", status, l)
	}
	status, gs := s.get("/api/v1/loans/"+loan.String()+"/guarantees", s.alice)
	if status != 200 || len(items(t, gs)) != 1 || items(t, gs)[0]["status"] != "called" || items(t, gs)[0]["covered_zat"] != "30000" {
		t.Errorf("guarantees after write-off: %d %v", status, gs)
	}
	status, body := s.get("/api/v1/funds/"+s.fundID.String()+"/contributions", s.owner)
	if status != 200 {
		t.Fatalf("contributions: %d", status)
	}
	for _, c := range items(t, body) {
		switch c["member_id"] {
		case s.ownerMember.String():
			if c["cover_paid_zat"] != "30000" || c["net_zat"] != "170000" {
				t.Errorf("guarantor contribution = %v", c)
			}
		case s.aliceMember.String():
			if c["cover_received_zat"] != "30000" || c["borrowed_zat"] != "100000" || c["net_zat"] != "0" {
				t.Errorf("borrower contribution = %v", c)
			}
		}
	}
}

func TestLoanDueDateOverHTTP(t *testing.T) {
	s := newKindScene(t)
	due := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	withDue, without := s.loan(50_000, &due), s.loan(20_000, nil)

	status, l := s.get("/api/v1/loans/"+withDue.String(), s.alice)
	if status != 200 || !sameInstant(l["due_at"], due) {
		t.Errorf("loan with a due date: %d %v, want due_at %s", status, l, due.Format(time.RFC3339))
	}
	if status, l := s.get("/api/v1/loans/"+without.String(), s.alice); status != 200 || l["due_at"] != nil {
		t.Errorf("loan without a due date: %d %v", status, l)
	}

	loanFields := map[string]any{"kind": "loan", "borrower_member_id": s.aliceMember.String(), "max_fee_zat": "1000", "recipient": "utest1recipient"}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range loanFields {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	p := s.mustCreate(with(map[string]any{"due_at": due.Format(time.RFC3339)}))
	if !sameInstant(p["due_at"], due) {
		t.Errorf("created loan proposal = %v", p)
	}
	if status, read := s.get("/api/v1/proposals/"+p["id"].(string), s.alice); status != 200 || !sameInstant(read["due_at"], due) {
		t.Errorf("read back: %d %v", status, read)
	}
	if p := s.mustCreate(with(nil)); p["due_at"] != nil {
		t.Errorf("a loan proposal without a due date = %v", p)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for name, fields := range map[string]map[string]any{
		"past":     with(map[string]any{"due_at": past}),
		"on spend": {"max_fee_zat": "1000", "recipient": "utest1recipient", "due_at": due.Format(time.RFC3339)},
	} {
		if res := s.create(fields); res.status != 400 || problemCode(t, res) != "validation_failed" {
			t.Errorf("%s: %d %s", name, res.status, res.body)
		}
	}
}
