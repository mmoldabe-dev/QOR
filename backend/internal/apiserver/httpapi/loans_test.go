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

type loanBody struct {
	ID               uuid.UUID `json:"id"`
	FundID           uuid.UUID `json:"fund_id"`
	BorrowerMemberID uuid.UUID `json:"borrower_member_id"`
	PrincipalZat     string    `json:"principal_zat"`
	RepaidZat        string    `json:"repaid_zat"`
	OutstandingZat   string    `json:"outstanding_zat"`
	Status           string    `json:"status"`
}

type repaymentBody struct {
	ID          uuid.UUID `json:"id"`
	LoanID      uuid.UUID `json:"loan_id"`
	Txid        string    `json:"txid"`
	OutputIndex int32     `json:"output_index"`
	AmountZat   string    `json:"amount_zat"`
	CreatedAt   time.Time `json:"created_at"`
}

type pageBody[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// loanScene это фонд с займом участника alice на 100 000 и подтверждённым пополнением alice на 500 000.
type loanScene struct {
	e                           *env
	fundID                      uuid.UUID
	loanID                      uuid.UUID
	owner, alice, bob, stranger string
	aliceMemberID               uuid.UUID
	loansPath, repaymentsPath   string
}

func (e *env) memberID(fundID uuid.UUID, email string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	err := e.svc.DB.Pool().QueryRow(context.Background(),
		"SELECT m.id FROM fund_members m JOIN users u ON u.id = m.user_id WHERE m.fund_id = $1 AND u.email = $2", fundID, email).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func newLoanScene(t *testing.T) *loanScene {
	t.Helper()
	e := setup(t)
	bg := context.Background()
	s := &loanScene{e: e, owner: e.register("owner"), alice: e.register("alice"), bob: e.register("bob"), stranger: e.register("stranger")}
	fund := e.createFund(s.owner)
	e.join(s.owner, s.alice, fund.ID)
	e.join(s.owner, s.bob, fund.ID)
	s.fundID = fund.ID
	s.aliceMemberID = e.memberID(fund.ID, "alice@x.test")
	ownerMemberID := e.memberID(fund.ID, "owner@x.test")

	pool := e.svc.DB.Pool()
	var proposalID uuid.UUID
	err := pool.QueryRow(bg, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'broadcast', 100000, 10000, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`, fund.ID, ownerMemberID).Scan(&proposalID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Ledger.Deposit(bg, fund.ID, "seed", 110_000); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Ledger.Reserve(bg, fund.ID, "proposal:"+proposalID.String()+":reserve", ledgerdomain.AccAvailable, 110_000); err != nil {
		t.Fatal(err)
	}
	err = e.svc.DB.Do(bg, func(ctx context.Context) error {
		return e.svc.Loans.Disburse(ctx, loansapp.DisburseInput{
			FundID: fund.ID, ProposalID: proposalID, BorrowerMemberID: s.aliceMemberID, SourceAccount: ledgerdomain.AccAvailable,
			ReservedZat: 110_000, AmountZat: 100_000, FeeZat: 5_000,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := e.svc.Loans.LoanIDs(bg, []uuid.UUID{proposalID})
	if err != nil || ids[proposalID] == uuid.Nil {
		t.Fatalf("loan ids = %v, err %v", ids, err)
	}
	s.loanID = ids[proposalID]
	s.loansPath = "/api/v1/funds/" + fund.ID.String() + "/loans"
	s.repaymentsPath = "/api/v1/loans/" + s.loanID.String() + "/repayments"

	s.deposit(0, 500_000)
	return s
}

func txidOf(n int) string { return fmt.Sprintf("%064x", n) }

// deposit добавляет подтверждённое пополнение alice так, как это делает watcher.
func (s *loanScene) deposit(n int, amount int64) {
	s.e.t.Helper()
	bg := context.Background()
	_, err := s.e.svc.DB.Pool().Exec(bg, `INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, member_id, status, confirmations)
		VALUES ($1, $2, 'incoming', $3, 'utest1alice', $4, 'confirmed', 3)`, s.fundID, txidOf(n), amount, s.aliceMemberID)
	if err != nil {
		s.e.t.Fatal(err)
	}
	if err := s.e.svc.Ledger.Deposit(bg, s.fundID, fmt.Sprintf("deposit:%s:0", txidOf(n)), ledgerdomain.Zatoshi(amount)); err != nil {
		s.e.t.Fatal(err)
	}
}

func (s *loanScene) repayBody(n int, amount string) map[string]any {
	return map[string]any{"txid": txidOf(n), "output_index": 0, "amount_zat": amount}
}

func TestLoanRepaymentOverHTTP(t *testing.T) {
	s := newLoanScene(t)
	e := s.e

	var loans pageBody[loanBody]
	res := e.call("GET", s.loansPath, nil, s.bob, nil)
	if res.status != 200 {
		t.Fatalf("list loans: %d %s", res.status, res.body)
	}
	res.json(t, &loans)
	if len(loans.Items) != 1 || loans.NextCursor != nil {
		t.Fatalf("loans = %+v", loans)
	}
	if l := loans.Items[0]; l.ID != s.loanID || l.FundID != s.fundID || l.BorrowerMemberID != s.aliceMemberID || l.PrincipalZat != "100000" ||
		l.RepaidZat != "0" || l.OutstandingZat != "100000" || l.Status != "active" {
		t.Errorf("loan = %+v", l)
	}

	// Повтор с тем же ключом возвращает тот же ответ и не засчитывает возврат второй раз.
	headers := headers{"Idempotency-Key": "repay-1"}
	first := e.call("POST", s.repaymentsPath, s.repayBody(0, "40000"), s.owner, headers)
	again := e.call("POST", s.repaymentsPath, s.repayBody(0, "40000"), s.owner, headers)
	if first.status != 201 || again.status != 201 || string(first.body) != string(again.body) {
		t.Fatalf("replay: %d %s / %d %s", first.status, first.body, again.status, again.body)
	}
	var made repaymentBody
	first.json(t, &made)
	if made.LoanID != s.loanID || made.Txid != txidOf(0) || made.OutputIndex != 0 || made.AmountZat != "40000" || made.ID == uuid.Nil {
		t.Errorf("repayment = %+v", made)
	}
	if res := e.call("POST", s.repaymentsPath, s.repayBody(0, "41000"), s.owner, headers); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("same key, other body: %d %s", res.status, res.body)
	}
	var loan loanBody
	e.call("GET", "/api/v1/loans/"+s.loanID.String(), nil, s.alice, nil).json(t, &loan)
	if loan.RepaidZat != "40000" || loan.OutstandingZat != "60000" || loan.Status != "active" {
		t.Errorf("loan after a replayed repayment = %+v", loan)
	}

	// Ошибки правил отражаются кодами контракта.
	for name, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"above the debt":    {s.repayBody(0, "60001"), 409, "repayment_exceeds_outstanding"},
		"unknown deposit":   {s.repayBody(7, "1000"), 422, "deposit_not_found"},
		"zero amount":       {s.repayBody(0, "0"), 400, "validation_failed"},
		"leading zero":      {s.repayBody(0, "01000"), 400, "validation_failed"},
		"not a number":      {s.repayBody(0, "10e3"), 400, "validation_failed"},
		"overflow":          {s.repayBody(0, "9223372036854775808"), 400, "validation_failed"},
		"malformed txid":    {map[string]any{"txid": "xyz", "amount_zat": "1000"}, 400, "validation_failed"},
		"negative output":   {map[string]any{"txid": txidOf(0), "output_index": -1, "amount_zat": "1000"}, 400, "validation_failed"},
		"output index zero": {map[string]any{"txid": txidOf(0), "amount_zat": "1000"}, 201, ""},
	} {
		res := e.call("POST", s.repaymentsPath, c.body, s.alice, key())
		if res.status != c.status || (c.code != "" && problemCode(t, res) != c.code) {
			t.Errorf("%s: %d %s, want %d %s", name, res.status, res.body, c.status, c.code)
		}
	}
	if res := e.call("POST", s.repaymentsPath, s.repayBody(0, "1000"), s.alice, nil); res.status != 400 {
		t.Errorf("missing Idempotency-Key: %d, want 400", res.status)
	}

	// Права: не заёмщик без управления получает 403, посторонний 404.
	if res := e.call("POST", s.repaymentsPath, s.repayBody(0, "1000"), s.bob, key()); res.status != 403 || problemCode(t, res) != "forbidden" {
		t.Errorf("member who is not the borrower: %d %s", res.status, res.body)
	}
	if res := e.call("POST", s.repaymentsPath, s.repayBody(0, "1000"), s.stranger, key()); res.status != 404 {
		t.Errorf("stranger posts a repayment: %d %s", res.status, res.body)
	}
	for _, path := range []string{s.loansPath, "/api/v1/loans/" + s.loanID.String(), s.repaymentsPath} {
		if res := e.call("GET", path, nil, s.stranger, nil); res.status != 404 {
			t.Errorf("stranger reads %s: %d", path, res.status)
		}
	}
	if res := e.call("GET", "/api/v1/loans/"+uuid.NewString(), nil, s.owner, nil); res.status != 404 {
		t.Errorf("unknown loan: %d", res.status)
	}
	if res := e.call("GET", "/api/v1/loans/not-a-uuid", nil, s.owner, nil); res.status != 400 {
		t.Errorf("bad loan id: %d, want 400", res.status)
	}

	// Возвраты отдаются от новых к старым страницами по курсору.
	var page pageBody[repaymentBody]
	e.call("GET", s.repaymentsPath+"?limit=1", nil, s.bob, nil).json(t, &page)
	if len(page.Items) != 1 || page.NextCursor == nil || page.Items[0].AmountZat != "1000" {
		t.Fatalf("first page = %+v", page)
	}
	var rest pageBody[repaymentBody]
	e.call("GET", s.repaymentsPath+"?limit=1&cursor="+*page.NextCursor, nil, s.bob, nil).json(t, &rest)
	if len(rest.Items) != 1 || rest.NextCursor != nil || rest.Items[0].ID != made.ID {
		t.Errorf("second page = %+v, want the first repayment %s", rest, made.ID)
	}
	if res := e.call("GET", s.repaymentsPath+"?cursor=garbage", nil, s.bob, nil); res.status != 400 {
		t.Errorf("garbage cursor: %d, want 400", res.status)
	}
}
