package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

const (
	feeCap    = 10_000
	feeActual = 3_000
)

type fixture struct {
	t      *testing.T
	svc    *services.Services
	fundID uuid.UUID
	// Пользователи: owner, admin, alice и bob участники с ролью member, carol restricted, stranger вне фонда.
	owner, admin, alice, bob, carol, stranger uuid.UUID
	// Участники фонда.
	ownerM, adminM, aliceM, bobM, carolM uuid.UUID
	seeds                                atomic.Int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc}
	f.owner = f.user("owner")
	fund, err := svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.admin = f.join("dave", membership.MemberRole)
	f.alice, f.bob, f.carol = f.join("alice", membership.MemberRole), f.join("bob", membership.MemberRole), f.join("carol", membership.Restricted)
	f.stranger = f.user("stranger")
	f.ownerM, f.adminM, f.aliceM, f.bobM, f.carolM = f.member(f.owner), f.member(f.admin), f.member(f.alice), f.member(f.bob), f.member(f.carol)
	if _, err := svc.Members.UpdateRole(ctx, f.owner, f.fundID, f.adminM, membership.Admin); err != nil {
		t.Fatal(err)
	}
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

func (f *fixture) join(name string, role membership.Role) uuid.UUID {
	f.t.Helper()
	id := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner, f.fundID, role, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, id, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) member(user uuid.UUID) uuid.UUID {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return m.ID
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

func (f *fixture) balance(account string) int64 {
	f.t.Helper()
	b, err := f.svc.Ledger.Balance(ctx, f.fundID, account)
	if err != nil {
		f.t.Fatal(err)
	}
	return int64(b)
}

func (f *fixture) receivable(loanID uuid.UUID) int64 {
	return f.balance(ledgerdomain.LoanAccount(loanID))
}

// proposal создаёт строку заявки: займ ссылается на неё по ключу.
func (f *fixture) proposal(author uuid.UUID, amount int64) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'broadcast', $3, $4, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`,
		f.fundID, author, amount, feeCap).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// seed пополняет свободные деньги так, как это делает watcher.
func (f *fixture) seed(amount int64) {
	f.t.Helper()
	if err := f.svc.Ledger.Deposit(ctx, f.fundID, fmt.Sprintf("seed:%d", f.seeds.Add(1)), ledgerdomain.Zatoshi(amount)); err != nil {
		f.t.Fatal(err)
	}
}

// reserved готовит заявку на principal с запасом на комиссию и возвращает вход Disburse.
func (f *fixture) reserved(borrower uuid.UUID, principal int64, source string) loansapp.DisburseInput {
	f.t.Helper()
	proposalID := f.proposal(f.ownerM, principal)
	reserved := principal + feeCap
	if source == ledgerdomain.AccAvailable {
		f.seed(reserved)
	}
	if err := f.svc.Ledger.Reserve(ctx, f.fundID, "proposal:"+proposalID.String()+":reserve", source, ledgerdomain.Zatoshi(reserved)); err != nil {
		f.t.Fatal(err)
	}
	return loansapp.DisburseInput{
		FundID: f.fundID, ProposalID: proposalID, BorrowerMemberID: borrower, SourceAccount: source,
		ReservedZat: reserved, AmountZat: principal, FeeZat: feeActual,
	}
}

// disburse вызывает Disburse так, как это делает подтверждение платежа: внутри чужой транзакции.
func (f *fixture) disburse(in loansapp.DisburseInput) error {
	return f.svc.DB.Do(ctx, func(ctx context.Context) error { return f.svc.Loans.Disburse(ctx, in) })
}

// newLoan выдаёт заём на principal заёмщику-участнику и возвращает id займа.
func (f *fixture) newLoan(borrower uuid.UUID, principal int64) uuid.UUID {
	f.t.Helper()
	in := f.reserved(borrower, principal, ledgerdomain.AccAvailable)
	if err := f.disburse(in); err != nil {
		f.t.Fatal(err)
	}
	return f.loanOf(in.ProposalID)
}

func (f *fixture) loanOf(proposalID uuid.UUID) uuid.UUID {
	f.t.Helper()
	ids, err := f.svc.Loans.LoanIDs(ctx, []uuid.UUID{proposalID})
	if err != nil || ids[proposalID] == uuid.Nil {
		f.t.Fatalf("loan of proposal %s: %v, err %v", proposalID, ids, err)
	}
	return ids[proposalID]
}

// deposit фиксирует входящее пополнение участника: строка цепочки и, для подтверждённого, зачисление
// в ledger, как у watcher.
func (f *fixture) deposit(member uuid.UUID, txid string, output int, amount int64, status string) {
	f.t.Helper()
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status, confirmations)
		VALUES ($1, $2, $3, 'incoming', $4, 'utest1member', $5, $6, 3)`, f.fundID, txid, output, amount, member, status)
	if status == "confirmed" {
		if err := f.svc.Ledger.Deposit(ctx, f.fundID, fmt.Sprintf("deposit:%s:%d", txid, output), ledgerdomain.Zatoshi(amount)); err != nil {
			f.t.Fatal(err)
		}
	}
}

func txid(n int) string { return fmt.Sprintf("%064x", n) }

func (f *fixture) repay(actor, loanID uuid.UUID, tx string, output int32, amount int64) (loans.Repayment, error) {
	return f.svc.Loans.RecordRepayment(ctx, actor, loanID, loansapp.RepaymentInput{TxID: tx, OutputIndex: output, AmountZat: amount})
}

func (f *fixture) loan(id uuid.UUID) loans.Loan {
	f.t.Helper()
	l, err := f.svc.Loans.Get(ctx, f.owner, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

// assertBooks проверяет, что учёт сходится: сумма всех счетов равна нулю, дебиторка каждого займа
// равна его остатку, ни один счёт кроме external и fees не ушёл в минус.
func (f *fixture) assertBooks(loanIDs ...uuid.UUID) {
	f.t.Helper()
	balances, err := f.svc.Ledger.Balances(ctx, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	var total int64
	for _, b := range balances {
		total += int64(b.Balance)
		if b.Balance < 0 && b.Code != ledgerdomain.AccExternal && b.Code != ledgerdomain.AccFees {
			f.t.Errorf("account %s is negative: %d", b.Code, b.Balance)
		}
	}
	if total != 0 {
		f.t.Errorf("sum of all accounts = %d, want 0", total)
	}
	for _, id := range loanIDs {
		l := f.loan(id)
		if got := f.receivable(id); got != l.Outstanding() {
			f.t.Errorf("receivable of loan %s = %d, outstanding = %d", id, got, l.Outstanding())
		}
		// Заём активен ровно тогда, когда остался долг; закрытый заём либо погашен, либо списан.
		if (l.Status == loans.Active) != (l.Outstanding() > 0) {
			f.t.Errorf("loan %s status %s with outstanding %d", id, l.Status, l.Outstanding())
		}
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func (f *fixture) events(eventType string) []map[string]any {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT data FROM outbox WHERE fund_id = $1 AND type = $2 ORDER BY id", f.fundID, eventType)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var data map[string]any
		if err := rows.Scan(&data); err != nil {
			f.t.Fatal(err)
		}
		assertEventShape(f.t, eventType, data)
		out = append(out, data)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

type schemaProp struct {
	Ref     string   `json:"$ref"`
	Type    string   `json:"type"`
	Format  string   `json:"format"`
	Pattern string   `json:"pattern"`
	Enum    []string `json:"enum"`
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
// формат uuid, шаблоны сумм и перечисления.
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
		if prop.Pattern != "" && !regexp.MustCompile(prop.Pattern).MatchString(text) {
			t.Errorf("%s.%s = %q does not match %s", eventType, name, text, prop.Pattern)
		}
		if prop.Format == "uuid" {
			if _, err := uuid.Parse(text); err != nil {
				t.Errorf("%s.%s = %q is not a uuid", eventType, name, text)
			}
		}
		if len(prop.Enum) > 0 && !slices.Contains(prop.Enum, text) {
			t.Errorf("%s.%s = %q is not in %v", eventType, name, text, prop.Enum)
		}
	}
}

func TestDisburseCreatesLoanAndPostsExactBalances(t *testing.T) {
	f := newFixture(t)
	f.seed(1_000_000)
	in := f.reserved(f.aliceM, 100_000, ledgerdomain.AccAvailable)
	if hold, avail := f.balance(ledgerdomain.AccHold), f.balance(ledgerdomain.AccAvailable); hold != 110_000 || avail != 1_000_000+110_000-110_000 {
		t.Fatalf("after reserve hold = %d, available = %d", hold, avail)
	}
	if err := f.disburse(in); err != nil {
		t.Fatal(err)
	}
	id := f.loanOf(in.ProposalID)

	l := f.loan(id)
	if l.FundID != f.fundID || l.ProposalID != in.ProposalID || l.BorrowerMemberID != f.aliceM || l.PrincipalZat != 100_000 ||
		l.RepaidZat != 0 || l.Status != loans.Active || l.Outstanding() != 100_000 {
		t.Errorf("loan = %+v", l)
	}
	// Резерв закрыт; платёж в дебиторке; комиссия в расходах; неизрасходованная часть комиссии вернулась в свободные.
	want := map[string]int64{
		ledgerdomain.AccHold:      0,
		ledgerdomain.AccAvailable: 1_000_000 + 110_000 - 110_000 + (feeCap - feeActual),
		ledgerdomain.AccFees:      feeActual,
		ledgerdomain.AccExternal:  -(1_000_000 + 110_000),
	}
	for account, balance := range want {
		if got := f.balance(account); got != balance {
			t.Errorf("%s = %d, want %d", account, got, balance)
		}
	}
	if got := f.receivable(id); got != 100_000 {
		t.Errorf("receivable = %d, want 100000", got)
	}
	f.assertBooks(id)

	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.created'", f.fundID); n != 1 {
		t.Errorf("loan.created audit entries = %d, want 1", n)
	}
	created := f.events("loan.created")
	if len(created) != 1 || created[0]["loan_id"] != id.String() || created[0]["proposal_id"] != in.ProposalID.String() ||
		created[0]["borrower_member_id"] != f.aliceM.String() || created[0]["principal_zat"] != "100000" {
		t.Errorf("loan.created events = %v", created)
	}

	ids, err := f.svc.Loans.LoanIDs(ctx, []uuid.UUID{in.ProposalID, uuid.New()})
	if err != nil || len(ids) != 1 || ids[in.ProposalID] != id {
		t.Errorf("LoanIDs = %v, err %v, want only the disbursed proposal", ids, err)
	}
	if ids, err := f.svc.Loans.LoanIDs(ctx, nil); err != nil || len(ids) != 0 {
		t.Errorf("LoanIDs(nil) = %v, err %v", ids, err)
	}
}

func TestDisburseFromPotReturnsUnusedFeeToThePot(t *testing.T) {
	f := newFixture(t)
	f.seed(500_000)
	pot := ledgerdomain.PotAccount(uuid.New())
	if err := f.svc.Ledger.OpenAccount(ctx, f.fundID, pot); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Ledger.Transfer(ctx, f.fundID, "to-pot", ledgerdomain.AccAvailable, pot, 300_000); err != nil {
		t.Fatal(err)
	}
	in := f.reserved(f.aliceM, 200_000, pot)
	if err := f.disburse(in); err != nil {
		t.Fatal(err)
	}
	id := f.loanOf(in.ProposalID)
	if got := f.balance(pot); got != 300_000-200_000-feeActual {
		t.Errorf("pot = %d, want %d: the unused fee goes back to the source pot", got, 300_000-200_000-feeActual)
	}
	if got := f.balance(ledgerdomain.AccAvailable); got != 200_000 {
		t.Errorf("available = %d, want 200000, untouched by a pot loan", got)
	}
	f.assertBooks(id)
}

func TestDisburseIsExactlyOnceUnderReplayAndConcurrency(t *testing.T) {
	f := newFixture(t)
	in := f.reserved(f.aliceM, 100_000, ledgerdomain.AccAvailable)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.disburse(in)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent disburse: %v", err)
		}
	}
	if err := f.disburse(in); err != nil {
		t.Errorf("sequential replay: %v", err)
	}

	if n := f.count("SELECT count(*) FROM loans WHERE proposal_id = $1", in.ProposalID); n != 1 {
		t.Errorf("loans = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND idempotency_key = $2", f.fundID, "proposal:"+in.ProposalID.String()+":settle"); n != 1 {
		t.Errorf("settle postings = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM ledger_accounts WHERE fund_id = $1 AND code LIKE 'receivable:loan:%'", f.fundID); n != 1 {
		t.Errorf("loan accounts = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.created'", f.fundID); n != 1 {
		t.Errorf("loan.created audit entries = %d, want 1", n)
	}
	if got := f.events("loan.created"); len(got) != 1 {
		t.Errorf("loan.created events = %d, want 1", len(got))
	}
	f.assertBooks(f.loanOf(in.ProposalID))
}

func TestDisburseFailureLeavesNoLoanBehind(t *testing.T) {
	f := newFixture(t)

	// Платёж с комиссией больше резерва: проводка отклонена, заём и счёт откатываются вместе с ней.
	over := f.reserved(f.aliceM, 100_000, ledgerdomain.AccAvailable)
	over.FeeZat = feeCap + 1
	wantCode(t, f.disburse(over), "fee_exceeds_reserve")

	// Резерв под заявку не делали, а списать нужно больше всего резерва фонда: hold ушёл бы в минус.
	unreserved := loansapp.DisburseInput{
		FundID: f.fundID, ProposalID: f.proposal(f.ownerM, 50_000), BorrowerMemberID: f.aliceM, SourceAccount: ledgerdomain.AccAvailable,
		ReservedZat: 200_000, AmountZat: 50_000, FeeZat: 1_000,
	}
	if err := f.disburse(unreserved); err == nil {
		t.Error("disburse without a reserve succeeded")
	}

	for _, proposalID := range []uuid.UUID{over.ProposalID, unreserved.ProposalID} {
		if n := f.count("SELECT count(*) FROM loans WHERE proposal_id = $1", proposalID); n != 0 {
			t.Errorf("loan of failed disburse exists for %s", proposalID)
		}
	}
	if n := f.count("SELECT count(*) FROM ledger_accounts WHERE fund_id = $1 AND code LIKE 'receivable:loan:%'", f.fundID); n != 0 {
		t.Errorf("loan account survived the rollback: %d", n)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.created'", f.fundID); n != 0 {
		t.Errorf("audit entries of failed disburse = %d", n)
	}
	// Резерв остался нетронутым и вернётся по Release.
	if hold := f.balance(ledgerdomain.AccHold); hold != 100_000+feeCap {
		t.Errorf("hold = %d, want the untouched reserve %d", hold, 100_000+feeCap)
	}
	f.assertBooks()
}

func TestRecordRepaymentMovesDebtAndCompletesLoan(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 150_000, "confirmed")
	available := f.balance(ledgerdomain.AccAvailable)

	r, err := f.repay(f.owner, id, txid(1), 0, 40_000)
	if err != nil {
		t.Fatal(err)
	}
	if r.LoanID != id || r.AmountZat != 40_000 || r.TxID != txid(1) || r.OutputIndex != 0 || r.RecordedByMemberID != f.ownerM || r.ID == uuid.Nil || r.CreatedAt.IsZero() {
		t.Errorf("repayment = %+v", r)
	}
	if l := f.loan(id); l.RepaidZat != 40_000 || l.Status != loans.Active || l.Outstanding() != 60_000 {
		t.Errorf("loan after a partial repayment = %+v", l)
	}
	// Деньги уже в свободном остатке: проводка только закрывает долг и не двигает available.
	if got := f.balance(ledgerdomain.AccAvailable); got != available {
		t.Errorf("available moved from %d to %d", available, got)
	}
	f.assertBooks(id)

	// Заёмщик сам засчитывает остаток того же пополнения и закрывает заём.
	if _, err := f.repay(f.alice, id, txid(1), 0, 60_000); err != nil {
		t.Fatal(err)
	}
	if l := f.loan(id); l.RepaidZat != 100_000 || l.Status != loans.Repaid || l.Outstanding() != 0 {
		t.Errorf("repaid loan = %+v", l)
	}
	if got := f.receivable(id); got != 0 {
		t.Errorf("receivable of a repaid loan = %d", got)
	}
	f.assertBooks(id)

	_, err = f.repay(f.admin, id, txid(1), 0, 1)
	wantCode(t, err, "loan_repaid")

	events := f.events("loan.repayment_recorded")
	if len(events) != 2 || events[0]["amount_zat"] != "40000" || events[0]["outstanding_zat"] != "60000" || events[0]["status"] != "active" ||
		events[1]["amount_zat"] != "60000" || events[1]["outstanding_zat"] != "0" || events[1]["status"] != "repaid" {
		t.Errorf("repayment events = %v", events)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.repayment_recorded'", f.fundID); n != 2 {
		t.Errorf("repayment audit entries = %d, want 2", n)
	}
}

func TestRecordRepaymentRejectsAmountsAboveDebtAndDeposit(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 60_000, "confirmed")
	f.deposit(f.aliceM, txid(2), 0, 500_000, "confirmed")

	_, err := f.repay(f.owner, id, txid(2), 0, 100_001)
	wantCode(t, err, "repayment_exceeds_outstanding")

	// Из пополнения в 60 000 нельзя засчитать больше 60 000 суммарно, как бы ни дробились возвраты.
	for _, amount := range []int64{25_000, 25_000} {
		if _, err := f.repay(f.alice, id, txid(1), 0, amount); err != nil {
			t.Fatal(err)
		}
	}
	_, err = f.repay(f.alice, id, txid(1), 0, 10_001)
	wantCode(t, err, "deposit_already_attributed")
	if _, err := f.repay(f.alice, id, txid(1), 0, 10_000); err != nil {
		t.Fatalf("the last 10000 of the deposit: %v", err)
	}
	_, err = f.repay(f.alice, id, txid(1), 0, 1)
	wantCode(t, err, "deposit_already_attributed")

	// Другой выход той же транзакции это другое пополнение со своим лимитом.
	f.deposit(f.aliceM, txid(1), 1, 30_000, "confirmed")
	if _, err := f.repay(f.alice, id, txid(1), 1, 30_000); err != nil {
		t.Fatalf("second output of the transaction: %v", err)
	}

	if l := f.loan(id); l.RepaidZat != 90_000 || l.Status != loans.Active {
		t.Errorf("loan = %+v, want 90000 repaid and active", l)
	}
	if n := f.count("SELECT count(*) FROM loan_repayments WHERE loan_id = $1", id); n != 4 {
		t.Errorf("repayment rows = %d, want only the 4 accepted ones", n)
	}
	f.assertBooks(id)
}

func TestOneDepositCannotRepayTwoLoansBeyondItsAmount(t *testing.T) {
	f := newFixture(t)
	first, second := f.newLoan(f.aliceM, 80_000), f.newLoan(f.aliceM, 80_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")

	if _, err := f.repay(f.alice, first, txid(1), 0, 80_000); err != nil {
		t.Fatal(err)
	}
	_, err := f.repay(f.alice, second, txid(1), 0, 30_000)
	wantCode(t, err, "deposit_already_attributed")
	if _, err := f.repay(f.alice, second, txid(1), 0, 20_000); err != nil {
		t.Fatalf("the rest of the deposit: %v", err)
	}
	f.assertBooks(first, second)
}

func TestRecordRepaymentChecksTheDeposit(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "pending")
	f.deposit(f.bobM, txid(2), 0, 100_000, "confirmed")
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, status)
		VALUES ($1, $2, 'incoming', 100000, 'utest1fundaddress', 'confirmed')`, f.fundID, txid(3))
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, fee_zat, status)
		VALUES ($1, $2, 'outgoing', 100000, 10, 'confirmed')`, f.fundID, txid(4))
	before := f.balance(ledgerdomain.AccAvailable)

	for name, c := range map[string]struct {
		tx     string
		output int32
		code   string
	}{
		"unknown txid":           {txid(9), 0, "deposit_not_found"},
		"wrong output index":     {txid(1), 7, "deposit_not_found"},
		"outgoing transaction":   {txid(4), 0, "deposit_not_found"},
		"unconfirmed deposit":    {txid(1), 0, "deposit_not_confirmed"},
		"another member deposit": {txid(2), 0, "deposit_not_from_borrower"},
		"deposit to fund wallet": {txid(3), 0, "deposit_not_from_borrower"},
	} {
		_, err := f.repay(f.owner, id, c.tx, c.output, 10_000)
		if appErr, ok := apperr.As(err); !ok || appErr.Code != c.code || appErr.Kind != apperr.Unprocessable {
			t.Errorf("%s: err = %v, want 422 %s", name, err, c.code)
		}
	}

	// Подтверждение приходит позже: тот же возврат проходит.
	f.exec("UPDATE chain_transactions SET status = 'confirmed' WHERE fund_id = $1 AND txid = $2", f.fundID, txid(1))
	if err := f.svc.Ledger.Deposit(ctx, f.fundID, "deposit:"+txid(1)+":0", 100_000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repay(f.owner, id, txid(1), 0, 10_000); err != nil {
		t.Fatalf("after the confirmation: %v", err)
	}
	if n := f.count("SELECT count(*) FROM loan_repayments WHERE loan_id = $1", id); n != 1 {
		t.Errorf("repayments = %d, want only the confirmed one", n)
	}
	if got := f.balance(ledgerdomain.AccAvailable); got != before+100_000 {
		t.Errorf("available = %d, want %d: a rejected repayment must not move money", got, before+100_000)
	}
	f.assertBooks(id)
}

func TestRecordRepaymentValidatesInput(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")

	for name, in := range map[string]loansapp.RepaymentInput{
		"short txid":     {TxID: "abc", AmountZat: 1},
		"uppercase txid": {TxID: "ABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCD", AmountZat: 1},
		"zero amount":    {TxID: txid(1), AmountZat: 0},
		"negative":       {TxID: txid(1), AmountZat: -5},
		"negative index": {TxID: txid(1), OutputIndex: -1, AmountZat: 1},
	} {
		if _, err := f.svc.Loans.RecordRepayment(ctx, f.owner, id, in); err == nil {
			t.Errorf("%s: accepted", name)
		} else {
			wantCode(t, err, "validation_failed")
		}
	}
	if n := f.count("SELECT count(*) FROM loan_repayments"); n != 0 {
		t.Errorf("repayments = %d, want 0", n)
	}
}

func TestRecordRepaymentAuthorization(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	carolLoan := f.newLoan(f.carolM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")
	f.deposit(f.carolM, txid(2), 0, 100_000, "confirmed")

	// Не заёмщик без прав управления: участник member не засчитывает чужой возврат.
	_, err := f.repay(f.bob, id, txid(1), 0, 1_000)
	wantCode(t, err, "forbidden")
	_, err = f.repay(f.carol, id, txid(1), 0, 1_000)
	wantCode(t, err, "forbidden")
	// Не участник фонда не узнаёт о существовании займа.
	_, err = f.repay(f.stranger, id, txid(1), 0, 1_000)
	wantCode(t, err, "not_found")
	_, err = f.repay(f.owner, uuid.New(), txid(1), 0, 1_000)
	wantCode(t, err, "not_found")
	// Права проверяются раньше формата: чужому об ошибке в теле тоже не сообщают.
	_, err = f.svc.Loans.RecordRepayment(ctx, f.stranger, id, loansapp.RepaymentInput{TxID: "bad", AmountZat: 1})
	wantCode(t, err, "not_found")

	for name, actor := range map[string]uuid.UUID{"owner": f.owner, "admin": f.admin, "borrower": f.alice} {
		if _, err := f.repay(actor, id, txid(1), 0, 1_000); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Заёмщик с ролью restricted тоже вправе засчитать собственный возврат.
	if _, err := f.repay(f.carol, carolLoan, txid(2), 0, 1_000); err != nil {
		t.Errorf("restricted borrower: %v", err)
	}
	if got := f.loan(id).RepaidZat; got != 3_000 {
		t.Errorf("repaid = %d, want 3000: forbidden attempts must not count", got)
	}
	f.assertBooks(id, carolLoan)
}

func TestParallelRepaymentsOfOneDepositNeverOverAttribute(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 300_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")

	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.repay(f.owner, id, txid(1), 0, 30_000)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
			continue
		}
		wantCode(t, err, "deposit_already_attributed")
	}
	if accepted != 3 {
		t.Errorf("accepted repayments = %d, want exactly 3 (90000 of the 100000 deposit)", accepted)
	}
	if l := f.loan(id); l.RepaidZat != 90_000 {
		t.Errorf("repaid = %d, want 90000", l.RepaidZat)
	}
	if n := f.count("SELECT COALESCE(sum(amount_zat), 0) FROM loan_repayments WHERE txid = $1", txid(1)); n != 90_000 {
		t.Errorf("attributed = %d, want 90000", n)
	}
	f.assertBooks(id)
}

func TestParallelRepaymentsNeverExceedOutstanding(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 1_000_000, "confirmed")

	var wg sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.repay(f.alice, id, txid(1), 0, 30_000)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
			continue
		}
		wantCode(t, err, "repayment_exceeds_outstanding")
	}
	if accepted != 3 {
		t.Errorf("accepted repayments = %d, want 3", accepted)
	}
	if got := f.receivable(id); got != 10_000 {
		t.Errorf("receivable = %d, want 10000: it must never go negative", got)
	}
	f.assertBooks(id)
}

func TestRecordRepaymentRollsBackWhenLedgerRefuses(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")
	// Дебиторку уменьшили в обход займов: ledger не даст уйти ниже нуля, и возврат не должен остаться наполовину.
	if err := f.svc.Ledger.ApplyRepayment(ctx, f.fundID, "manual", ledgerdomain.LoanAccount(id), 90_000); err != nil {
		t.Fatal(err)
	}
	available := f.balance(ledgerdomain.AccAvailable)

	if _, err := f.repay(f.owner, id, txid(1), 0, 20_000); err == nil {
		t.Fatal("repayment above the receivable was recorded")
	}
	if n := f.count("SELECT count(*) FROM loan_repayments WHERE loan_id = $1", id); n != 0 {
		t.Errorf("repayment row survived the failure: %d", n)
	}
	if l := f.loan(id); l.RepaidZat != 0 || l.Status != loans.Active {
		t.Errorf("loan changed by a failed repayment: %+v", l)
	}
	if got := f.receivable(id); got != 10_000 {
		t.Errorf("receivable = %d, want 10000", got)
	}
	if got := f.balance(ledgerdomain.AccAvailable); got != available {
		t.Errorf("available moved from %d to %d", available, got)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.repayment_recorded'", f.fundID); n != 0 {
		t.Errorf("audit entries of a failed repayment = %d", n)
	}
}

func TestReadsAreMembersOnly(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")
	if _, err := f.repay(f.owner, id, txid(1), 0, 10_000); err != nil {
		t.Fatal(err)
	}

	// Любой участник, в том числе restricted, читает займы фонда.
	for name, user := range map[string]uuid.UUID{"owner": f.owner, "member": f.bob, "restricted": f.carol} {
		if l, err := f.svc.Loans.Get(ctx, user, id); err != nil || l.ID != id {
			t.Errorf("%s: get = %+v, err %v", name, l, err)
		}
		if page, err := f.svc.Loans.List(ctx, user, f.fundID, nil, 10); err != nil || len(page.Items) != 1 {
			t.Errorf("%s: list = %+v, err %v", name, page, err)
		}
		if page, err := f.svc.Loans.ListRepayments(ctx, user, id, nil, 10); err != nil || len(page.Items) != 1 {
			t.Errorf("%s: repayments = %+v, err %v", name, page, err)
		}
	}

	// Чужой фонд: участник другого фонда видит 404 и в том, что заём существует, и в самом фонде.
	other := f.user("mallory")
	if _, err := f.svc.Funds.Create(ctx, other, fundsapp.CreateInput{Name: "Чужой", Threshold: 2}); err != nil {
		t.Fatal(err)
	}
	for name, user := range map[string]uuid.UUID{"stranger": f.stranger, "member of another fund": other} {
		_, err := f.svc.Loans.Get(ctx, user, id)
		wantCode(t, err, "not_found")
		_, err = f.svc.Loans.List(ctx, user, f.fundID, nil, 10)
		wantCode(t, err, "not_found")
		_, err = f.svc.Loans.ListRepayments(ctx, user, id, nil, 10)
		wantCode(t, err, "not_found")
		if t.Failed() {
			t.Fatalf("%s sees a foreign loan", name)
		}
	}
	_, err := f.svc.Loans.Get(ctx, f.owner, uuid.New())
	wantCode(t, err, "not_found")
}

func TestLoanListPaginationNewestFirstWithTieBreak(t *testing.T) {
	f := newFixture(t)
	var ids []uuid.UUID
	for i := range 5 {
		ids = append(ids, f.newLoan(f.aliceM, int64(10_000+i)))
	}
	// Три займа с одинаковым временем: порядок задаёт id, ни один не теряется между страницами.
	f.exec("UPDATE loans SET created_at = '2026-01-02 03:04:05.123456+00' WHERE id = ANY($1)", ids[:3])
	f.exec("UPDATE loans SET created_at = '2026-02-01 00:00:00+00' WHERE id = $1", ids[3])

	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT id FROM loans WHERE fund_id = $1 ORDER BY created_at DESC, id DESC", f.fundID)
	if err != nil {
		t.Fatal(err)
	}
	var want []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		want = append(want, id)
	}
	rows.Close()

	var got []uuid.UUID
	var cursor *loansapp.Cursor
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination does not terminate")
		}
		page, err := f.svc.Loans.List(ctx, f.bob, f.fundID, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range page.Items {
			got = append(got, l.ID)
		}
		if page.NextCursor == nil {
			if len(page.Items) == 0 {
				t.Error("last page is empty")
			}
			break
		}
		cursor = page.NextCursor
	}
	if !slices.Equal(got, want) || len(got) != 5 {
		t.Errorf("paged ids = %v, want %v", got, want)
	}
}

func TestRepaymentListPaginationNewestFirst(t *testing.T) {
	f := newFixture(t)
	id := f.newLoan(f.aliceM, 100_000)
	f.deposit(f.aliceM, txid(1), 0, 100_000, "confirmed")
	var recorded []uuid.UUID
	for range 5 {
		r, err := f.repay(f.owner, id, txid(1), 0, 1_000)
		if err != nil {
			t.Fatal(err)
		}
		recorded = append(recorded, r.ID)
	}
	f.exec("UPDATE loan_repayments SET created_at = '2026-01-02 03:04:05+00' WHERE id = ANY($1)", recorded[:4])

	var got []uuid.UUID
	var cursor *loansapp.Cursor
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination does not terminate")
		}
		page, err := f.svc.Loans.ListRepayments(ctx, f.bob, id, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			got = append(got, r.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = page.NextCursor
	}
	if len(got) != 5 || got[0] != recorded[4] {
		t.Fatalf("paged repayments = %v, want 5 starting with the newest %v", got, recorded[4])
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range got {
		if seen[id] {
			t.Errorf("repayment %s returned twice", id)
		}
		seen[id] = true
	}
	tied := got[1:]
	if !slices.IsSortedFunc(tied, func(a, b uuid.UUID) int { return -slices.Compare(a[:], b[:]) }) {
		t.Errorf("tied repayments are not ordered by id descending: %v", tied)
	}
}
