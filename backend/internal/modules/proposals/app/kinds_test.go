package app_test

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// pot создаёт копилку фонда: владелец, пустая, активная.
func (f *fixture) pot(name string) uuid.UUID {
	f.t.Helper()
	pot, err := f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return pot.ID
}

func (f *fixture) potBalance(potID uuid.UUID) int64 {
	f.t.Helper()
	return f.balance(ledgerdomain.PotAccount(potID))
}

func (f *fixture) createTerms(author uuid.UUID, terms proposals.Terms) (proposals.Proposal, error) {
	return f.svc.Proposals.Create(ctx, author, f.fundID, proposalsapp.CreateInput{Terms: terms, ExpiresAt: time.Now().Add(time.Hour)})
}

func (f *fixture) mustCreateTerms(author uuid.UUID, terms proposals.Terms) proposals.Proposal {
	f.t.Helper()
	p, err := f.createTerms(author, terms)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func potTransfer(potID uuid.UUID, direction proposals.Direction, amount int64) proposals.Terms {
	return proposals.Terms{Kind: proposals.KindPotTransfer, AmountZat: amount, Purpose: "Копилка", PotID: &potID, Direction: direction}
}

func spendFromPot(potID uuid.UUID, amount, fee int64) proposals.Terms {
	return proposals.Terms{Kind: proposals.KindSpend, AmountZat: amount, MaxFeeZat: fee, Recipient: recipient, Purpose: "Из копилки", SourcePotID: &potID}
}

// decide набирает порог голосами первых двух подписантов и возвращает итоговое состояние заявки.
func (f *fixture) decide(p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	f.mustApprove(f.signers[0], p)
	return f.mustApprove(f.signers[1], p)
}

// moveToPot кладёт деньги в копилку обычным путём: заявка pot_transfer и порог голосов.
func (f *fixture) moveToPot(potID uuid.UUID, amount int64) {
	f.t.Helper()
	if got := f.decide(f.mustCreateTerms(f.owner, potTransfer(potID, proposals.ToPot, amount))); got.Status != proposals.Confirmed {
		f.t.Fatalf("transfer to pot ended as %s", got.Status)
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
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			f.t.Fatal(err)
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, data)
	}
	return out
}

func (f *fixture) proposalCount() int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM proposals WHERE fund_id = $1", f.fundID).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) wantZeroSum() {
	f.t.Helper()
	balances, err := f.svc.Ledger.Balances(ctx, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	var total ledgerdomain.Zatoshi
	for _, b := range balances {
		total += b.Balance
	}
	if total != 0 {
		f.t.Errorf("sum of all accounts = %d, want 0", total)
	}
}

func TestCreateKindValidationMatrix(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	closed := f.pot("Старая")
	if _, err := f.svc.Pots.Close(ctx, f.owner, closed); err != nil {
		t.Fatal(err)
	}

	// Копилка и участник из чужого фонда не годятся: фонды друг друга не видят.
	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Другой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", other.ID)
	foreignPot, err := f.svc.Pots.Create(ctx, f.owner, other.ID, potsapp.CreateInput{Name: "Чужая"})
	if err != nil {
		t.Fatal(err)
	}
	var foreignMember uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1", other.ID).Scan(&foreignMember); err != nil {
		t.Fatal(err)
	}
	alice := f.memberOf(f.signers[1])
	author := f.memberOf(f.owner)

	spend := func(mutate func(*proposals.Terms)) proposals.Terms {
		t := proposals.Terms{Kind: proposals.KindSpend, AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Расход"}
		mutate(&t)
		return t
	}
	transfer := func(mutate func(*proposals.Terms)) proposals.Terms {
		t := potTransfer(pot, proposals.ToPot, 1000)
		mutate(&t)
		return t
	}
	loan := func(mutate func(*proposals.Terms)) proposals.Terms {
		t := proposals.Terms{Kind: proposals.KindLoan, AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Заём", BorrowerMemberID: &alice}
		mutate(&t)
		return t
	}
	reimbursement := func(mutate func(*proposals.Terms)) proposals.Terms {
		t := proposals.Terms{Kind: proposals.KindReimbursement, AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Возмещение"}
		mutate(&t)
		return t
	}
	none := func(*proposals.Terms) {}

	cases := []struct {
		name  string
		terms proposals.Terms
		code  string // пусто: заявка должна создаться
	}{
		{"spend", spend(none), ""},
		{"spend from pot", spend(func(t *proposals.Terms) { t.SourcePotID = &pot }), ""},
		{"spend without recipient", spend(func(t *proposals.Terms) { t.Recipient = "" }), "validation_failed"},
		{"spend with pot_id", spend(func(t *proposals.Terms) { t.PotID = &pot }), "validation_failed"},
		{"spend with direction", spend(func(t *proposals.Terms) { t.Direction = proposals.ToPot }), "validation_failed"},
		{"spend with borrower", spend(func(t *proposals.Terms) { t.BorrowerMemberID = &alice }), "validation_failed"},
		{"spend with payee", spend(func(t *proposals.Terms) { t.PayeeMemberID = &author }), "validation_failed"},
		{"spend from missing pot", spend(func(t *proposals.Terms) { t.SourcePotID = new(uuid.New()) }), "not_found"},
		{"spend from foreign pot", spend(func(t *proposals.Terms) { t.SourcePotID = &foreignPot.ID }), "not_found"},
		{"spend from closed pot", spend(func(t *proposals.Terms) { t.SourcePotID = &closed }), "pot_closed"},

		{"pot transfer to pot", transfer(none), ""},
		{"pot transfer from pot", transfer(func(t *proposals.Terms) { t.Direction = proposals.FromPot }), ""},
		{"pot transfer without pot", transfer(func(t *proposals.Terms) { t.PotID = nil }), "validation_failed"},
		{"pot transfer without direction", transfer(func(t *proposals.Terms) { t.Direction = "" }), "validation_failed"},
		{"pot transfer with unknown direction", transfer(func(t *proposals.Terms) { t.Direction = "sideways" }), "validation_failed"},
		{"pot transfer with recipient", transfer(func(t *proposals.Terms) { t.Recipient = recipient }), "validation_failed"},
		{"pot transfer with fee", transfer(func(t *proposals.Terms) { t.MaxFeeZat = 5 }), "validation_failed"},
		{"pot transfer with source pot", transfer(func(t *proposals.Terms) { t.SourcePotID = &pot }), "validation_failed"},
		{"pot transfer with borrower", transfer(func(t *proposals.Terms) { t.BorrowerMemberID = &alice }), "validation_failed"},
		{"pot transfer with payee", transfer(func(t *proposals.Terms) { t.PayeeMemberID = &author }), "validation_failed"},
		{"pot transfer zero amount", transfer(func(t *proposals.Terms) { t.AmountZat = 0 }), "invalid_amount"},
		{"pot transfer to missing pot", transfer(func(t *proposals.Terms) { t.PotID = new(uuid.New()) }), "not_found"},
		{"pot transfer to foreign pot", transfer(func(t *proposals.Terms) { t.PotID = &foreignPot.ID }), "not_found"},
		{"pot transfer to closed pot", transfer(func(t *proposals.Terms) { t.PotID = &closed }), "pot_closed"},

		{"loan", loan(none), ""},
		{"loan to the author", loan(func(t *proposals.Terms) { t.BorrowerMemberID = &author }), ""},
		{"loan without borrower", loan(func(t *proposals.Terms) { t.BorrowerMemberID = nil }), "validation_failed"},
		{"loan without recipient", loan(func(t *proposals.Terms) { t.Recipient = "" }), "validation_failed"},
		{"loan with pot_id", loan(func(t *proposals.Terms) { t.PotID = &pot }), "validation_failed"},
		{"loan with direction", loan(func(t *proposals.Terms) { t.Direction = proposals.ToPot }), "validation_failed"},
		{"loan with source pot", loan(func(t *proposals.Terms) { t.SourcePotID = &pot }), "validation_failed"},
		{"loan with payee", loan(func(t *proposals.Terms) { t.PayeeMemberID = &author }), "validation_failed"},
		{"loan to a stranger", loan(func(t *proposals.Terms) { t.BorrowerMemberID = new(uuid.New()) }), "validation_failed"},
		{"loan to a member of another fund", loan(func(t *proposals.Terms) { t.BorrowerMemberID = &foreignMember }), "validation_failed"},

		{"reimbursement", reimbursement(none), ""},
		{"reimbursement to the author explicitly", reimbursement(func(t *proposals.Terms) { t.PayeeMemberID = &author }), ""},
		{"reimbursement to another member", reimbursement(func(t *proposals.Terms) { t.PayeeMemberID = &alice }), "validation_failed"},
		{"reimbursement without recipient", reimbursement(func(t *proposals.Terms) { t.Recipient = "" }), "validation_failed"},
		{"reimbursement with pot_id", reimbursement(func(t *proposals.Terms) { t.PotID = &pot }), "validation_failed"},
		{"reimbursement with source pot", reimbursement(func(t *proposals.Terms) { t.SourcePotID = &pot }), "validation_failed"},
		{"reimbursement with borrower", reimbursement(func(t *proposals.Terms) { t.BorrowerMemberID = &alice }), "validation_failed"},

		{"unknown kind", spend(func(t *proposals.Terms) { t.Kind = "donation" }), "validation_failed"},
		{"invalid recipient", spend(func(t *proposals.Terms) { t.Recipient = "t1notatestnetunified" }), "invalid_recipient"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := f.proposalCount()
			p, err := f.createTerms(f.owner, c.terms)
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				wantKind := c.terms.Kind
				if p.Kind != wantKind || p.Status != proposals.Voting || f.proposalCount() != before+1 {
					t.Errorf("created %+v, kind %s, proposals %d -> %d", p, wantKind, before, f.proposalCount())
				}
				return
			}
			wantCode(t, err, c.code)
			if f.proposalCount() != before {
				t.Error("a rejected request left a proposal behind")
			}
		})
	}
}

func TestCreateKindsRequireProposerRole(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	restricted := f.join("viewer", membership.Restricted)
	admin := f.join("admin", membership.MemberRole)
	if _, err := f.svc.Members.UpdateRole(ctx, f.owner, f.fundID, f.memberOf(admin), membership.Admin); err != nil {
		t.Fatal(err)
	}
	member := f.memberOf(f.owner)
	stranger := f.user("stranger")

	for name, terms := range map[string]proposals.Terms{
		"spend":         spendFromPot(pot, 1000, 10),
		"pot transfer":  potTransfer(pot, proposals.ToPot, 1000),
		"loan":          {Kind: proposals.KindLoan, AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Заём", BorrowerMemberID: &member},
		"reimbursement": {Kind: proposals.KindReimbursement, AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Чек"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.createTerms(restricted, terms)
			wantCode(t, err, "forbidden")
			_, err = f.createTerms(stranger, terms)
			wantCode(t, err, "not_found")
			if _, err := f.createTerms(admin, terms); err != nil {
				t.Errorf("admin: %v", err)
			}
		})
	}
}

func TestPotTransferToPotMovesMoneyOnThresholdWithoutSigning(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	var transitions []proposals.Status
	f.svc.Proposals.OnTransition = func(s proposals.Status) { transitions = append(transitions, s) }

	p := f.mustCreateTerms(f.owner, potTransfer(pot, proposals.ToPot, 400_000))
	if p.Kind != proposals.KindPotTransfer || p.PotID == nil || *p.PotID != pot || p.Direction != proposals.ToPot ||
		p.Recipient != "" || p.MaxFeeZat != 0 || p.SourcePotID != nil || p.BorrowerMemberID != nil || p.PayeeMemberID != nil {
		t.Fatalf("created = %+v", p)
	}
	if got := f.mustApprove(f.signers[0], p); got.Status != proposals.Voting || f.potBalance(pot) != 0 || f.balance("fund:available") != 1_000_000 {
		t.Fatalf("one vote moved money or changed status: %s, pot %d", got.Status, f.potBalance(pot))
	}

	done := f.mustApprove(f.signers[1], p)
	if done.Status != proposals.Confirmed {
		t.Fatalf("status = %s, want confirmed straight away", done.Status)
	}
	if f.potBalance(pot) != 400_000 || f.balance("fund:available") != 600_000 || f.balance("hold:outgoing") != 0 {
		t.Errorf("pot = %d, available = %d, hold = %d", f.potBalance(pot), f.balance("fund:available"), f.balance("hold:outgoing"))
	}
	// Подпись не нужна: сессии нет, участникам нечего подписывать.
	if rows := f.sessions(p); len(rows) != 0 {
		t.Errorf("signing sessions = %+v, want none", rows)
	}
	if done.Signing.SessionID != nil || done.Signing.ExpiresAt != nil || done.Signing.Txid != nil {
		t.Errorf("signing info = %+v", done.Signing)
	}
	f.wantZeroSum()

	approved := f.events("proposal.approved")
	if len(approved) != 1 || approved[0]["proposal_id"] != p.ID.String() || approved[0]["amount_zat"] != "400000" || len(approved[0]) != 3 {
		t.Errorf("proposal.approved events = %v", approved)
	}
	updated := f.events("pot.updated")
	if len(updated) != 1 || updated[0]["pot_id"] != pot.String() || updated[0]["status"] != "active" || len(updated[0]) != 2 {
		t.Errorf("pot.updated events = %v", updated)
	}
	if !slices.Contains(transitions, proposals.Confirmed) {
		t.Errorf("transitions = %v, want confirmed counted", transitions)
	}

	// Решённая заявка закрыта: голос, изменение и отмена конфликтуют, деньги не двигаются повторно.
	_, err := f.approve(f.signers[2], done)
	wantCode(t, err, "proposal_state_conflict")
	_, err = f.svc.Proposals.Cancel(ctx, f.owner, p.ID, done.Version)
	wantCode(t, err, "proposal_state_conflict")
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.potBalance(pot) != 400_000 {
		t.Errorf("retry after confirmation: err = %v, pot = %d", err, f.potBalance(pot))
	}
	if v, err := f.svc.Audit.Verify(ctx, "fund:"+f.fundID.String()); err != nil || !v.Valid {
		t.Errorf("audit chain: %+v, %v", v, err)
	}
}

func TestPotTransferFromPotReturnsMoney(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	f.moveToPot(pot, 400_000)

	got := f.decide(f.mustCreateTerms(f.signers[1], potTransfer(pot, proposals.FromPot, 150_000)))
	if got.Status != proposals.Confirmed || got.Direction != proposals.FromPot {
		t.Fatalf("got %+v", got)
	}
	if f.potBalance(pot) != 250_000 || f.balance("fund:available") != 750_000 {
		t.Errorf("pot = %d, available = %d, want 250000 and 750000", f.potBalance(pot), f.balance("fund:available"))
	}
	f.wantZeroSum()
}

func TestPotTransferInsufficientFundsKeepsVotesAndRetries(t *testing.T) {
	f := newFixture(t, 100_000)
	pot := f.pot("Отпуск")

	// Из пустой копилки взять нечего, как бы ни хватало свободных денег.
	out := f.decide(f.mustCreateTerms(f.owner, potTransfer(pot, proposals.FromPot, 30_000)))
	if out.Status != proposals.InsufficientFunds || out.Votes.Approvals != 2 {
		t.Fatalf("from empty pot: status = %s, approvals = %d", out.Status, out.Votes.Approvals)
	}
	// В копилку нельзя положить больше свободного остатка.
	in := f.decide(f.mustCreateTerms(f.owner, potTransfer(pot, proposals.ToPot, 150_000)))
	if in.Status != proposals.InsufficientFunds {
		t.Fatalf("to pot above available: status = %s", in.Status)
	}
	if f.potBalance(pot) != 0 || f.balance("fund:available") != 100_000 {
		t.Fatalf("a refused transfer moved money: pot %d, available %d", f.potBalance(pot), f.balance("fund:available"))
	}
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.get(out).Status != proposals.InsufficientFunds || f.get(in).Status != proposals.InsufficientFunds {
		t.Fatalf("retry without money: err = %v", err)
	}

	// Пополнение свободного остатка проводит перенос в копилку; следом освобождается и обратный.
	f.deposit("top-up", 100_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	// Заявки идут от старых к новым: сначала из пустой копилки (всё ещё нельзя), потом в копилку.
	if f.get(in).Status != proposals.Confirmed || f.get(out).Status != proposals.InsufficientFunds {
		t.Fatalf("after top-up: in = %s, out = %s", f.get(in).Status, f.get(out).Status)
	}
	if f.potBalance(pot) != 150_000 || f.balance("fund:available") != 50_000 {
		t.Errorf("pot = %d, available = %d, want 150000 and 50000", f.potBalance(pot), f.balance("fund:available"))
	}
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(out).Status != proposals.Confirmed || f.potBalance(pot) != 120_000 || f.balance("fund:available") != 80_000 {
		t.Errorf("second retry: out = %s, pot = %d, available = %d", f.get(out).Status, f.potBalance(pot), f.balance("fund:available"))
	}
	// Повторные проходы деньги не двигают.
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.potBalance(pot) != 120_000 {
		t.Errorf("third retry: err = %v, pot = %d", err, f.potBalance(pot))
	}
	f.wantZeroSum()
}

func TestSpendFromPotReservesAgainstThePot(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	f.moveToPot(pot, 500_000)

	p := f.mustCreateTerms(f.owner, spendFromPot(pot, 100_000, 15_000))
	if p.SourcePotID == nil || *p.SourcePotID != pot || p.Kind != proposals.KindSpend {
		t.Fatalf("created = %+v", p)
	}
	got := f.decide(p)
	if got.Status != proposals.Approved {
		t.Fatalf("status = %s", got.Status)
	}
	// Резерв взят из копилки, свободные деньги не тронуты.
	if f.potBalance(pot) != 385_000 || f.balance("hold:outgoing") != 115_000 || f.balance("fund:available") != 500_000 {
		t.Errorf("pot = %d, hold = %d, available = %d", f.potBalance(pot), f.balance("hold:outgoing"), f.balance("fund:available"))
	}
	if rows := f.sessions(p); len(rows) != 1 {
		t.Errorf("signing sessions = %d, want 1: платёжная заявка идёт на подпись", len(rows))
	}
	f.wantZeroSum()
}

// Свободных денег много, но копилки не хватает: заявка ждёт, пока копилку пополнят.
func TestSpendFromPotWaitsForPotNotForFreeBalance(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	f.moveToPot(pot, 50_000)

	p := f.decide(f.mustCreateTerms(f.owner, spendFromPot(pot, 100_000, 0)))
	if p.Status != proposals.InsufficientFunds || f.balance("hold:outgoing") != 0 {
		t.Fatalf("status = %s, hold = %d", p.Status, f.balance("hold:outgoing"))
	}
	f.deposit("top-up-available", 1_000_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.get(p).Status != proposals.InsufficientFunds {
		t.Fatalf("free balance must not cover a pot spend: err = %v, status = %s", err, f.get(p).Status)
	}
	f.moveToPot(pot, 60_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(p).Status != proposals.Approved || f.potBalance(pot) != 10_000 || f.balance("hold:outgoing") != 100_000 {
		t.Errorf("status = %s, pot = %d, hold = %d", f.get(p).Status, f.potBalance(pot), f.balance("hold:outgoing"))
	}
	f.wantZeroSum()
}

// Повтор резерва берёт деньги из счёта самой заявки: заявка из копилки не съедает свободные деньги
// и наоборот.
func TestRetryInsufficientUsesEachProposalsOwnSource(t *testing.T) {
	f := newFixture(t, 200_000)
	pot := f.pot("Отпуск")
	f.moveToPot(pot, 150_000) // копилка 150 000, свободно 50 000

	fromFree := f.decide(f.mustCreateTerms(f.owner, proposals.Terms{AmountZat: 100_000, Recipient: recipient, Purpose: "Из свободных"}))
	fromPotFirst := f.decide(f.mustCreateTerms(f.owner, spendFromPot(pot, 100_000, 0)))
	fromPotSecond := f.decide(f.mustCreateTerms(f.owner, spendFromPot(pot, 100_000, 0)))
	if fromFree.Status != proposals.InsufficientFunds || fromPotFirst.Status != proposals.Approved || fromPotSecond.Status != proposals.InsufficientFunds {
		t.Fatalf("statuses: free %s, pot first %s, pot second %s", fromFree.Status, fromPotFirst.Status, fromPotSecond.Status)
	}

	f.deposit("top-up-available", 100_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(fromFree).Status != proposals.Approved || f.get(fromPotSecond).Status != proposals.InsufficientFunds {
		t.Fatalf("after available top-up: free %s, pot second %s", f.get(fromFree).Status, f.get(fromPotSecond).Status)
	}
	if f.potBalance(pot) != 50_000 || f.balance("fund:available") != 50_000 {
		t.Errorf("pot = %d, available = %d, want 50000 each", f.potBalance(pot), f.balance("fund:available"))
	}

	f.moveToPot(pot, 50_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(fromPotSecond).Status != proposals.Approved || f.potBalance(pot) != 0 || f.balance("fund:available") != 0 {
		t.Errorf("after pot top-up: status %s, pot = %d, available = %d", f.get(fromPotSecond).Status, f.potBalance(pot), f.balance("fund:available"))
	}
	f.wantZeroSum()
}

func TestLoanProposalCarriesBorrowerAndReservesFromAvailable(t *testing.T) {
	f := newFixture(t, 1_000_000)
	bob := f.memberOf(f.signers[2])
	p := f.mustCreateTerms(f.owner, proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: 200_000, MaxFeeZat: 10_000, Recipient: recipient, Purpose: "Заём Бобу", BorrowerMemberID: &bob,
	})
	if p.Kind != proposals.KindLoan || p.BorrowerMemberID == nil || *p.BorrowerMemberID != bob || p.LoanID != nil {
		t.Fatalf("created = %+v", p)
	}
	got := f.decide(p)
	if got.Status != proposals.Approved || f.balance("hold:outgoing") != 210_000 || f.balance("fund:available") != 790_000 {
		t.Errorf("status = %s, hold = %d, available = %d", got.Status, f.balance("hold:outgoing"), f.balance("fund:available"))
	}
	if rows := f.sessions(p); len(rows) != 1 || rows[0].Recipient != recipient || rows[0].Amount != 200_000 {
		t.Errorf("signing sessions = %+v", rows)
	}
	// Заём ещё не выдан: идентификатора нет, пока сеть не подтвердила платёж.
	if got.LoanID != nil {
		t.Errorf("loan id before confirmation: %v", got.LoanID)
	}
}

func TestReimbursementPayeeIsTheAuthor(t *testing.T) {
	f := newFixture(t, 1_000_000)
	author := f.memberOf(f.signers[1])
	terms := proposals.Terms{Kind: proposals.KindReimbursement, AmountZat: 70_000, MaxFeeZat: 5_000, Recipient: recipient, Purpose: "Чек из магазина"}

	p := f.mustCreateTerms(f.signers[1], terms)
	if p.Kind != proposals.KindReimbursement || p.PayeeMemberID == nil || *p.PayeeMemberID != author || p.AuthorMemberID != author {
		t.Fatalf("created = %+v", p)
	}
	explicit := terms
	explicit.PayeeMemberID = &author
	if q := f.mustCreateTerms(f.signers[1], explicit); q.PayeeMemberID == nil || *q.PayeeMemberID != author {
		t.Errorf("explicit payee = %+v", q.PayeeMemberID)
	}
	// Тот же набор условий от другого участника: получатель всегда сам автор, чужой id отклоняется.
	_, err := f.createTerms(f.owner, explicit)
	wantCode(t, err, "validation_failed")

	got := f.decide(p)
	if got.Status != proposals.Approved || f.balance("hold:outgoing") != 75_000 {
		t.Errorf("status = %s, hold = %d: возмещение идёт как расход", got.Status, f.balance("hold:outgoing"))
	}
}

func TestUpdateRestrictionsPerKind(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	bob := f.memberOf(f.signers[2])
	author := f.memberOf(f.owner)
	feeLimit, recipientAddress := int64(7_000), "utest1anotherrecipientaddress"

	t.Run("pot transfer changes amount and purpose only", func(t *testing.T) {
		p := f.mustCreateTerms(f.owner, potTransfer(pot, proposals.ToPot, 100_000))
		f.mustApprove(f.signers[1], p)

		_, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, MaxFeeZat: &feeLimit})
		wantCode(t, err, "validation_failed")
		_, err = f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, Recipient: &recipientAddress})
		wantCode(t, err, "validation_failed")
		if got := f.get(p); got.Version != 1 || got.Votes.Approvals != 1 {
			t.Fatalf("a refused update changed the proposal: %+v", got)
		}

		amount, purpose := int64(120_000), "Другая цель"
		got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount, Purpose: &purpose})
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || got.Votes.Approvals != 0 || got.AmountZat != 120_000 || got.Purpose != purpose ||
			got.Kind != proposals.KindPotTransfer || got.PotID == nil || *got.PotID != pot || got.Direction != proposals.ToPot ||
			got.MaxFeeZat != 0 || got.Recipient != "" {
			t.Errorf("updated = %+v", got)
		}
		// Одобрение новой версии переносит новую сумму.
		if done := f.decide(got); done.Status != proposals.Confirmed || f.potBalance(pot) != 120_000 {
			t.Errorf("status = %s, pot = %d", done.Status, f.potBalance(pot))
		}
	})

	t.Run("spend keeps its source pot", func(t *testing.T) {
		p := f.mustCreateTerms(f.owner, spendFromPot(pot, 10_000, 1_000))
		amount := int64(20_000)
		got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount, MaxFeeZat: &feeLimit, Recipient: &recipientAddress})
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || got.AmountZat != 20_000 || got.MaxFeeZat != 7_000 || got.Recipient != recipientAddress ||
			got.SourcePotID == nil || *got.SourcePotID != pot {
			t.Errorf("updated = %+v", got)
		}
	})

	t.Run("loan keeps its borrower", func(t *testing.T) {
		p := f.mustCreateTerms(f.owner, proposals.Terms{Kind: proposals.KindLoan, AmountZat: 10_000, MaxFeeZat: 1_000, Recipient: recipient, Purpose: "Заём", BorrowerMemberID: &bob})
		amount := int64(30_000)
		got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount, Recipient: &recipientAddress})
		if err != nil {
			t.Fatal(err)
		}
		if got.Kind != proposals.KindLoan || got.AmountZat != 30_000 || got.Recipient != recipientAddress || got.BorrowerMemberID == nil || *got.BorrowerMemberID != bob {
			t.Errorf("updated = %+v", got)
		}
	})

	t.Run("reimbursement keeps its payee", func(t *testing.T) {
		p := f.mustCreateTerms(f.owner, proposals.Terms{Kind: proposals.KindReimbursement, AmountZat: 10_000, MaxFeeZat: 1_000, Recipient: recipient, Purpose: "Чек"})
		got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, Recipient: &recipientAddress})
		if err != nil {
			t.Fatal(err)
		}
		if got.Kind != proposals.KindReimbursement || got.Recipient != recipientAddress || got.PayeeMemberID == nil || *got.PayeeMemberID != author {
			t.Errorf("updated = %+v", got)
		}
		// Получатель возмещения сам автор: чужой адрес в качестве получателя проверяет адрес, а не id.
		bad := "t1notatestnetunified"
		_, err = f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 2, Recipient: &bad})
		wantCode(t, err, "invalid_recipient")
	})
}

func TestHasOpenForPot(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot, other := f.pot("Отпуск"), f.pot("Резерв")
	open := func(id uuid.UUID) bool {
		t.Helper()
		got, err := f.svc.Proposals.HasOpenForPot(ctx, f.fundID, id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if open(pot) || open(other) {
		t.Fatal("open proposals before any exist")
	}

	// Голосование: ссылаются и перенос, и расход из копилки.
	transfer := f.mustCreateTerms(f.owner, potTransfer(pot, proposals.ToPot, 100_000))
	if !open(pot) || open(other) {
		t.Errorf("voting transfer: pot %v, other %v", open(pot), open(other))
	}
	if _, err := f.svc.Proposals.Cancel(ctx, f.owner, transfer.ID, 1); err != nil {
		t.Fatal(err)
	}
	if open(pot) {
		t.Error("a cancelled proposal still counts as open")
	}

	// Исполненный перенос не держит копилку.
	f.moveToPot(pot, 200_000)
	if open(pot) {
		t.Error("a confirmed transfer still counts as open")
	}

	// Расход из копилки держит её на всём пути до подтверждения: голосование и резерв.
	spend := f.mustCreateTerms(f.owner, spendFromPot(pot, 50_000, 5_000))
	if !open(pot) || open(other) {
		t.Errorf("voting spend: pot %v, other %v", open(pot), open(other))
	}
	if got := f.decide(spend); got.Status != proposals.Approved || !open(pot) {
		t.Errorf("approved spend: status %s, open %v", got.Status, open(pot))
	}
	f.exec("UPDATE proposals SET status = 'confirmed' WHERE id = $1", spend.ID)
	if open(pot) {
		t.Error("a confirmed spend still counts as open")
	}

	// Ждущая денег заявка тоже считается: копилку закрывать рано.
	waiting := f.decide(f.mustCreateTerms(f.owner, potTransfer(other, proposals.FromPot, 1)))
	if waiting.Status != proposals.InsufficientFunds || !open(other) {
		t.Errorf("waiting transfer: status %s, open %v", waiting.Status, open(other))
	}
	// Заявка видна только в своём фонде.
	if got, err := f.svc.Proposals.HasOpenForPot(ctx, uuid.New(), other); err != nil || got {
		t.Errorf("another fund: %v, %v", got, err)
	}
}

// Перенос из копилки и расход из неё одновременно набирают порог: копилка не уходит в минус,
// каждая копейка достаётся ровно одной заявке.
func TestPotTransfersRacingWithSpendsNeverOverdrawThePot(t *testing.T) {
	f := newFixture(t, 1_000_000)
	pot := f.pot("Отпуск")
	f.moveToPot(pot, 100_000)

	// Все заявки просят по 25 000, в копилке 100 000: проходят ровно четыре из восьми.
	var all []proposals.Proposal
	for i := range 8 {
		if i%2 == 0 {
			all = append(all, f.mustCreateTerms(f.owner, spendFromPot(pot, 20_000, 5_000)))
		} else {
			all = append(all, f.mustCreateTerms(f.owner, potTransfer(pot, proposals.FromPot, 25_000)))
		}
	}
	for _, p := range all {
		f.mustApprove(f.signers[0], p)
	}
	var wg sync.WaitGroup
	for _, p := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.approve(f.signers[1], p); err != nil {
				t.Errorf("vote: %v", err)
			}
		}()
	}
	wg.Wait()

	var funded, waiting int
	for _, p := range all {
		switch got := f.get(p).Status; got {
		case proposals.Approved, proposals.Confirmed:
			funded++
		case proposals.InsufficientFunds:
			waiting++
		default:
			t.Errorf("proposal %s ended as %s", p.ID, got)
		}
	}
	if funded != 4 || waiting != 4 {
		t.Errorf("funded = %d, waiting = %d, want 4 and 4", funded, waiting)
	}
	if f.potBalance(pot) != 0 {
		t.Errorf("pot = %d, want 0", f.potBalance(pot))
	}
	f.wantZeroSum()
}

// Схема не пускает строки, которые не складываются в вид заявки, даже в обход приложения.
func TestDatabaseEnforcesKindFields(t *testing.T) {
	f := newFixture(t, 0)
	author, other := f.memberOf(f.owner), f.memberOf(f.signers[1])
	pot := uuid.New()
	// Ссылка на копилку защищена составным внешним ключом: нужна настоящая строка.
	if _, err := f.svc.DB.Pool().Exec(ctx, "INSERT INTO pots (id, fund_id, name, created_by_member_id) VALUES ($1, $2, 'p', $3)", pot, f.fundID, author); err != nil {
		t.Fatal(err)
	}
	insert := func(kind string, fee int64, recipient string, potID *uuid.UUID, direction *string, source, borrower, payee *uuid.UUID) error {
		_, err := f.svc.DB.Pool().Exec(ctx, `INSERT INTO proposals
			(fund_id, author_member_id, kind, amount_zat, max_fee_zat, recipient, purpose, expires_at,
			 pot_id, direction, source_pot_id, borrower_member_id, payee_member_id)
			VALUES ($1, $2, $3, 1000, $4, $5, 'x', now() + interval '1 hour', $6, $7, $8, $9, $10)`,
			f.fundID, author, kind, fee, recipient, potID, direction, source, borrower, payee)
		return err
	}
	toPot := new("to_pot")
	valid := map[string]error{
		"spend":                insert("spend", 10, "addr", nil, nil, nil, nil, nil),
		"spend from pot":       insert("spend", 10, "addr", nil, nil, &pot, nil, nil),
		"pot transfer":         insert("pot_transfer", 0, "", &pot, toPot, nil, nil, nil),
		"loan":                 insert("loan", 10, "addr", nil, nil, nil, &other, nil),
		"reimbursement":        insert("reimbursement", 10, "addr", nil, nil, nil, nil, &author),
		"spend with empty fee": insert("spend", 0, "addr", nil, nil, nil, nil, nil),
	}
	for name, err := range valid {
		if err != nil {
			t.Errorf("%s: valid row refused: %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"unknown kind":                     insert("donation", 10, "addr", nil, nil, nil, nil, nil),
		"spend without recipient":          insert("spend", 10, "", nil, nil, nil, nil, nil),
		"spend with pot_id":                insert("spend", 10, "addr", &pot, nil, nil, nil, nil),
		"spend with direction":             insert("spend", 10, "addr", nil, toPot, nil, nil, nil),
		"spend with borrower":              insert("spend", 10, "addr", nil, nil, nil, &other, nil),
		"spend with payee":                 insert("spend", 10, "addr", nil, nil, nil, nil, &author),
		"pot transfer without pot":         insert("pot_transfer", 0, "", nil, toPot, nil, nil, nil),
		"pot transfer without direction":   insert("pot_transfer", 0, "", &pot, nil, nil, nil, nil),
		"pot transfer sideways":            insert("pot_transfer", 0, "", &pot, new("sideways"), nil, nil, nil),
		"pot transfer with recipient":      insert("pot_transfer", 0, "addr", &pot, toPot, nil, nil, nil),
		"pot transfer with fee":            insert("pot_transfer", 5, "", &pot, toPot, nil, nil, nil),
		"pot transfer with source pot":     insert("pot_transfer", 0, "", &pot, toPot, &pot, nil, nil),
		"loan without borrower":            insert("loan", 10, "addr", nil, nil, nil, nil, nil),
		"loan with source pot":             insert("loan", 10, "addr", nil, nil, &pot, &other, nil),
		"reimbursement without payee":      insert("reimbursement", 10, "addr", nil, nil, nil, nil, nil),
		"reimbursement for someone else":   insert("reimbursement", 10, "addr", nil, nil, nil, nil, &other),
		"reimbursement with borrower":      insert("reimbursement", 10, "addr", nil, nil, nil, &other, &author),
		"reimbursement from a source pot":  insert("reimbursement", 10, "addr", nil, nil, &pot, nil, &author),
		"loan with payee":                  insert("loan", 10, "addr", nil, nil, nil, &other, &author),
		"loan with pot_id":                 insert("loan", 10, "addr", &pot, nil, nil, &other, nil),
		"pot transfer with borrower":       insert("pot_transfer", 0, "", &pot, toPot, nil, &other, nil),
		"pot transfer with payee":          insert("pot_transfer", 0, "", &pot, toPot, nil, nil, &author),
		"spend with a stranger as payee":   insert("spend", 10, "addr", nil, nil, nil, nil, new(uuid.New())),
		"loan to a member that is missing": insert("loan", 10, "addr", nil, nil, nil, new(uuid.New()), nil),
	} {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || (pgErr.Code != "23514" && pgErr.Code != "23503") {
			t.Errorf("%s: err = %v, want a check or foreign key violation", name, err)
		}
	}
}
