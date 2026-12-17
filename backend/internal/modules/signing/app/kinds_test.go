package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// decide создаёт заявку и набирает порог голосами owner и alice.
func (f *fixture) decide(terms proposals.Terms) proposals.Proposal {
	f.t.Helper()
	p, err := f.svc.Proposals.Create(ctx, f.users[0], f.fundID, proposalsapp.CreateInput{Terms: terms, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.vote(0, p, "kind-owner-"+p.ID.String()); err != nil {
		f.t.Fatal(err)
	}
	got, err := f.vote(1, p, "kind-alice-"+p.ID.String())
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// pot создаёт копилку и кладёт в неё деньги обычным путём: заявкой pot_transfer.
func (f *fixture) pot(amountZat int64) uuid.UUID {
	f.t.Helper()
	pot, err := f.svc.Pots.Create(ctx, f.users[0], f.fundID, potsapp.CreateInput{Name: "Копилка"})
	if err != nil {
		f.t.Fatal(err)
	}
	moved := f.decide(proposals.Terms{Kind: proposals.KindPotTransfer, AmountZat: amountZat, Purpose: "В копилку", PotID: &pot.ID, Direction: proposals.ToPot})
	if moved.Status != proposals.Confirmed {
		f.t.Fatalf("transfer to pot ended as %s", moved.Status)
	}
	return pot.ID
}

func (f *fixture) spendFromPot(potID uuid.UUID, amountZat, maxFeeZat int64) proposals.Proposal {
	f.t.Helper()
	p := f.decide(proposals.Terms{AmountZat: amountZat, MaxFeeZat: maxFeeZat, Recipient: recipient, Purpose: "Из копилки", SourcePotID: &potID})
	if p.Status != proposals.Approved {
		f.t.Fatalf("spend from pot ended as %s", p.Status)
	}
	return p
}

func (f *fixture) potBalance(potID uuid.UUID) int64 {
	f.t.Helper()
	return f.balance(ledgerdomain.PotAccount(potID))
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

func (f *fixture) loanCount() int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM loans WHERE fund_id = $1", f.fundID).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// Резерв взят из копилки, поэтому и неиспользованная комиссия возвращается в неё, а не в свободные деньги.
func TestPotBackedSpendSettlesUnusedFeeBackToThePot(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	pot := f.pot(500_000)
	p := f.spendFromPot(pot, amount, maxFee)
	if f.potBalance(pot) != 500_000-reserved || f.balance("hold:outgoing") != reserved || f.balance("fund:available") != 500_000 {
		t.Fatalf("after approval: pot %d, hold %d, available %d", f.potBalance(pot), f.balance("hold:outgoing"), f.balance("fund:available"))
	}

	txid := f.broadcast(p)
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if got := f.potBalance(pot); got != 500_000-amount-actualFee {
		t.Errorf("pot = %d, want %d: the unused %d must return to the pot", got, 500_000-amount-actualFee, maxFee-actualFee)
	}
	if f.balance("fund:available") != 500_000 || f.balance("hold:outgoing") != 0 || f.balance("external") != -1_000_000+amount || f.balance("fees") != actualFee {
		t.Errorf("available %d, hold %d, external %d, fees %d", f.balance("fund:available"), f.balance("hold:outgoing"), f.balance("external"), f.balance("fees"))
	}
	f.wantZeroSum()

	// Повтор исхода ничего не двигает.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if f.potBalance(pot) != 500_000-amount-actualFee || f.get(p).Status != proposals.Confirmed {
		t.Errorf("after replay: pot %d, status %s", f.potBalance(pot), f.get(p).Status)
	}
}

func TestPotBackedSpendFailureReturnsReserveToThePot(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	pot := f.pot(500_000)
	p := f.spendFromPot(pot, amount, maxFee)
	txid := f.broadcast(p)

	if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, "rejected_by_network"); err != nil {
		t.Fatal(err)
	}
	if f.potBalance(pot) != 500_000 || f.balance("fund:available") != 500_000 || f.balance("hold:outgoing") != 0 {
		t.Errorf("pot %d, available %d, hold %d: the whole reserve returns to the pot", f.potBalance(pot), f.balance("fund:available"), f.balance("hold:outgoing"))
	}
	f.wantZeroSum()
	// Повтор отказа не возвращает резерв второй раз.
	if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, "rejected_by_network"); err != nil || f.potBalance(pot) != 500_000 {
		t.Errorf("replay: err %v, pot %d", err, f.potBalance(pot))
	}
}

// Сессия не собралась: платёж отменён, резерв возвращается в копилку, откуда был взят.
func TestPotBackedSpendThatCannotBeBuiltReleasesToThePot(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	pot := f.pot(500_000)
	f.provider.set(func(p *flakyProvider) { p.buildErr = walletdomain.ErrInvalidInput })
	p := f.spendFromPot(pot, amount, maxFee)
	f.process()

	if f.get(p).Status != proposals.Failed {
		t.Fatalf("status = %s", f.get(p).Status)
	}
	if f.potBalance(pot) != 500_000 || f.balance("fund:available") != 500_000 || f.balance("hold:outgoing") != 0 {
		t.Errorf("pot %d, available %d, hold %d", f.potBalance(pot), f.balance("fund:available"), f.balance("hold:outgoing"))
	}
	f.wantZeroSum()
}

func TestLoanConfirmationBecomesReceivableInsteadOfPayment(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.decide(proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Заём Бобу",
		BorrowerMemberID: &f.members[2],
	})
	if p.Status != proposals.Approved {
		t.Fatalf("status = %s", p.Status)
	}
	txid := f.broadcast(p)
	if f.loanCount() != 0 {
		t.Fatal("a loan exists before the network confirmed the payment")
	}

	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	got := f.get(p)
	if got.Status != proposals.Confirmed || got.LoanID == nil {
		t.Fatalf("after confirmation: status %s, loan %v", got.Status, got.LoanID)
	}
	loan, err := f.svc.Loans.Get(ctx, f.users[0], *got.LoanID)
	if err != nil {
		t.Fatal(err)
	}
	if loan.ProposalID != p.ID || loan.BorrowerMemberID != f.members[2] || loan.PrincipalZat != amount || loan.RepaidZat != 0 || loan.Status != "active" {
		t.Errorf("loan = %+v", loan)
	}
	// Платёж ушёл в сеть, но для учёта это требование к заёмщику, а не расход: external не растёт.
	receivable := f.balance(ledgerdomain.LoanAccount(loan.ID))
	if receivable != amount || f.balance("external") != -1_000_000 {
		t.Errorf("receivable %d, external %d", receivable, f.balance("external"))
	}
	if f.balance("fund:available") != 1_000_000-reserved+(maxFee-actualFee) || f.balance("hold:outgoing") != 0 || f.balance("fees") != actualFee {
		t.Errorf("available %d, hold %d, fees %d", f.balance("fund:available"), f.balance("hold:outgoing"), f.balance("fees"))
	}
	f.wantZeroSum()
	if created := f.events("loan.created"); len(created) != 1 || created[0].Data["loan_id"] != loan.ID.String() || created[0].Data["principal_zat"] != "100000" {
		t.Errorf("loan.created events = %+v", created)
	}
	page, err := f.svc.Proposals.List(ctx, f.users[0], f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].LoanID == nil || *page.Items[0].LoanID != loan.ID {
		t.Errorf("list = %+v, %v", page, err)
	}

	// Повтор подтверждения не оформляет второй заём и не проводит платёж второй раз.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if f.loanCount() != 1 || f.balance(ledgerdomain.LoanAccount(loan.ID)) != amount || len(f.events("loan.created")) != 1 {
		t.Errorf("after replay: loans %d, receivable %d", f.loanCount(), f.balance(ledgerdomain.LoanAccount(loan.ID)))
	}
}

// Отказ сети по займу возвращает резерв целиком: заём не оформляется.
func TestFailedLoanReleasesReserveAndCreatesNoLoan(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.decide(proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Заём Бобу",
		BorrowerMemberID: &f.members[2],
	})
	txid := f.broadcast(p)
	if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, "rejected_by_network"); err != nil {
		t.Fatal(err)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
	if got := f.get(p); got.Status != proposals.Failed || got.LoanID != nil || f.loanCount() != 0 {
		t.Errorf("status %s, loan %v, loans %d", got.Status, got.LoanID, f.loanCount())
	}
}

// Расхождение с цепочкой по займу такая же окончательная ошибка, как и по расходу: заём не создаётся.
func TestLoanOutcomeMismatchCreatesNoLoan(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.decide(proposals.Terms{
		Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Заём Бобу",
		BorrowerMemberID: &f.members[2],
	})
	txid := f.broadcast(p)
	err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount+1, actualFee)
	wantCode(t, err, "tx_outcome_mismatch")
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	if f.loanCount() != 0 || f.get(p).Status != proposals.Broadcast {
		t.Errorf("loans %d, status %s", f.loanCount(), f.get(p).Status)
	}
}

// Возмещение идёт как расход: платёж уходит наружу, неиспользованная комиссия возвращается.
func TestReimbursementSettlesLikeASpend(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.decide(proposals.Terms{Kind: proposals.KindReimbursement, AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Чек"})
	if p.Status != proposals.Approved || p.PayeeMemberID == nil || *p.PayeeMemberID != f.members[0] {
		t.Fatalf("approved = %+v", p)
	}
	txid := f.broadcast(p)
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if got := f.get(p); got.Status != proposals.Confirmed || got.LoanID != nil {
		t.Errorf("status %s, loan %v", got.Status, got.LoanID)
	}
}
