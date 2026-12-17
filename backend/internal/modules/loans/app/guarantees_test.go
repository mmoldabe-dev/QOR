package app_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
)

var fundSeq atomic.Int64

// fund засчитывает участнику подтверждённое пополнение на его адрес: деньги в свободном остатке и вклад.
func (f *fixture) fund(member uuid.UUID, amount int64) {
	f.t.Helper()
	f.deposit(member, txid(1_000_000+int(fundSeq.Add(1))), 0, amount, "confirmed")
}

func (f *fixture) contributions() map[uuid.UUID]equityapp.Contribution {
	f.t.Helper()
	rows, err := f.svc.Equity.Contributions(ctx, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	out := make(map[uuid.UUID]equityapp.Contribution, len(rows))
	for _, c := range rows {
		out[c.MemberID] = c
	}
	return out
}

func (f *fixture) guarantee(actor, loanID uuid.UUID, amount int64) loans.Guarantee {
	f.t.Helper()
	g, err := f.svc.Loans.CreateGuarantee(ctx, actor, loanID, amount)
	if err != nil {
		f.t.Fatal(err)
	}
	return g
}

// guaranteesOf возвращает все гарантии займа от новых к старым.
func (f *fixture) guaranteesOf(loanID uuid.UUID) []loans.Guarantee {
	f.t.Helper()
	page, err := f.svc.Loans.ListGuarantees(ctx, f.owner, loanID, nil, 100)
	if err != nil {
		f.t.Fatal(err)
	}
	return page.Items
}

func (f *fixture) hold(g loans.Guarantee) int64 {
	return f.balance(ledgerdomain.GuaranteeAccount(g.ID))
}

// writeOff списывает долг так, как это делает одобрение заявки: внутри чужой транзакции. Для заявки
// нужна строка: заём ссылается на неё по ключу.
func (f *fixture) writeOff(loanID, proposalID uuid.UUID) error {
	return f.svc.DB.Do(ctx, func(ctx context.Context) error {
		return f.svc.Loans.WriteOff(ctx, loansapp.WriteOffInput{FundID: f.fundID, ProposalID: proposalID, LoanID: loanID})
	})
}

// payOff вносит пополнение заёмщика и засчитывает его в погашение займа.
func (f *fixture) payOff(loanID uuid.UUID, amount int64) {
	f.t.Helper()
	tx := txid(2_000_000 + int(fundSeq.Add(1)))
	l := f.loan(loanID)
	f.deposit(l.BorrowerMemberID, tx, 0, amount, "confirmed")
	if _, err := f.repay(f.owner, loanID, tx, 0, amount); err != nil {
		f.t.Fatal(err)
	}
}

func TestCreateGuaranteeLocksFundsAndPublishesEvent(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 500_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	available := f.balance(ledgerdomain.AccAvailable)

	g := f.guarantee(f.bob, loanID, 60_000)
	if g.ID == uuid.Nil || g.LoanID != loanID || g.FundID != f.fundID || g.GuarantorMemberID != f.bobM || g.AmountZat != 60_000 ||
		g.Status != loans.GuaranteeActive || g.CoveredZat != 0 || g.CreatedAt.IsZero() || g.ClosedAt != nil {
		t.Errorf("guarantee = %+v", g)
	}
	// Деньги заперты внутри фонда: свободные уменьшились, на счёте гарантии лежит ровно залог.
	if got := f.balance(ledgerdomain.AccAvailable); got != available-60_000 {
		t.Errorf("available = %d, want %d", got, available-60_000)
	}
	if got := f.hold(g); got != 60_000 {
		t.Errorf("guarantee hold = %d, want 60000", got)
	}
	// Залог не уменьшает вклад, но занимает его свободную часть.
	if c := f.contributions()[f.bobM]; c.DepositsZat != 500_000 || c.NetZat != 500_000 {
		t.Errorf("contribution of the guarantor = %+v, want deposits and net 500000", c)
	}
	if free, err := f.svc.Equity.FreeEquity(ctx, f.fundID, f.bobM); err != nil || free != 440_000 {
		t.Errorf("free equity = %d, err %v, want 440000", free, err)
	}
	if pledged, err := f.svc.Loans.ActivePledged(ctx, f.fundID, f.bobM); err != nil || pledged != 60_000 {
		t.Errorf("pledged = %d, err %v, want 60000", pledged, err)
	}

	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'guarantee.created'", f.fundID); n != 1 {
		t.Errorf("guarantee.created audit entries = %d, want 1", n)
	}
	events := f.events("guarantee.created")
	if len(events) != 1 || events[0]["guarantee_id"] != g.ID.String() || events[0]["loan_id"] != loanID.String() ||
		events[0]["guarantor_member_id"] != f.bobM.String() || events[0]["amount_zat"] != "60000" {
		t.Errorf("guarantee.created events = %v", events)
	}
	f.assertBooks(loanID)
}

// Каждое правило отказа проверяется на займе, где остальные условия выполнены, и не оставляет следов.
func TestCreateGuaranteeRuleMatrix(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 500_000)
	f.fund(f.ownerM, 400_000)
	f.fund(f.adminM, 30_000)
	f.fund(f.carolM, 100_000)
	loanID := f.newLoan(f.aliceM, 100_000)

	untouched := func(step string) {
		t.Helper()
		if n := f.count("SELECT count(*) FROM loan_guarantees WHERE fund_id = $1", f.fundID); n != 0 {
			t.Errorf("%s left %d guarantees behind", step, n)
		}
		if n := f.count("SELECT count(*) FROM ledger_accounts WHERE fund_id = $1 AND code LIKE 'hold:guarantee:%'", f.fundID); n != 0 {
			t.Errorf("%s left %d guarantee accounts behind", step, n)
		}
	}
	create := func(actor uuid.UUID, loan uuid.UUID, amount int64) error {
		_, err := f.svc.Loans.CreateGuarantee(ctx, actor, loan, amount)
		return err
	}

	wantCode(t, create(f.alice, loanID, 10_000), "forbidden") // заёмщик не гарантирует свой заём
	wantCode(t, create(f.carol, loanID, 10_000), "forbidden") // ограниченный участник не даёт залог
	wantCode(t, create(f.stranger, loanID, 10_000), "not_found")
	wantCode(t, create(f.bob, uuid.New(), 10_000), "not_found")
	wantCode(t, create(f.bob, loanID, 0), "validation_failed")
	wantCode(t, create(f.bob, loanID, -5), "validation_failed")
	wantCode(t, create(f.admin, loanID, 50_000), "guarantee_exceeds_equity")
	wantCode(t, create(f.bob, loanID, 100_001), "guarantee_exceeds_outstanding")
	untouched("rejected guarantees")

	// Свободных денег меньше залога при достаточном вкладе: проверка идёт по свободному остатку, не по вкладу.
	available := f.balance(ledgerdomain.AccAvailable)
	if err := f.svc.Ledger.Reserve(ctx, f.fundID, "drain", ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(available-10_000)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, create(f.bob, loanID, 20_000), "insufficient_funds")
	untouched("guarantee above the free balance")
	if err := f.svc.Ledger.Release(ctx, f.fundID, "undrain", ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(available-10_000)); err != nil {
		t.Fatal(err)
	}

	// Сумма всех залогов займа не выше остатка долга: ровно остаток допустим, на копейку больше нет.
	f.guarantee(f.bob, loanID, 60_000)
	wantCode(t, create(f.owner, loanID, 40_001), "guarantee_exceeds_outstanding")
	f.guarantee(f.owner, loanID, 40_000)
	wantCode(t, create(f.bob, loanID, 1), "guarantee_exceeds_outstanding")

	// Залог занимает вклад по всем займам: у admin вклад 30000, на втором займе ему доступно ровно столько.
	second := f.newLoan(f.aliceM, 50_000)
	f.guarantee(f.admin, second, 30_000)
	wantCode(t, create(f.admin, second, 1), "guarantee_exceeds_equity")

	// Погашенный и списанный займы больше не принимают залог.
	repaid := f.newLoan(f.aliceM, 10_000)
	f.payOff(repaid, 10_000)
	wantCode(t, create(f.bob, repaid, 1_000), "loan_not_active")
	writtenOff := f.newLoan(f.aliceM, 10_000)
	if err := f.writeOff(writtenOff, f.proposal(f.ownerM, 10_000)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, create(f.bob, writtenOff, 1_000), "loan_not_active")

	if n := f.count("SELECT count(*) FROM loan_guarantees WHERE fund_id = $1", f.fundID); n != 3 {
		t.Errorf("guarantees = %d, want the 3 accepted ones", n)
	}
	f.assertBooks(loanID, second, repaid, writtenOff)
}

func TestListGuaranteesPaginatesNewestFirstForEveryMember(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 100_000)
	f.fund(f.ownerM, 100_000)
	f.fund(f.adminM, 100_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	first := f.guarantee(f.bob, loanID, 10_000)
	second := f.guarantee(f.owner, loanID, 20_000)
	third := f.guarantee(f.admin, loanID, 30_000)

	page, err := f.svc.Loans.ListGuarantees(ctx, f.alice, loanID, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].ID != third.ID || page.Items[1].ID != second.ID || page.NextCursor == nil {
		t.Fatalf("first page = %+v, want the two newest and a cursor", page)
	}
	page, err = f.svc.Loans.ListGuarantees(ctx, f.carol, loanID, page.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != first.ID || page.NextCursor != nil {
		t.Errorf("last page = %+v, want the oldest guarantee and no cursor", page)
	}
	wantCode(t, func() error { _, err := f.svc.Loans.ListGuarantees(ctx, f.stranger, loanID, nil, 10); return err }(), "not_found")
	wantCode(t, func() error { _, err := f.svc.Loans.ListGuarantees(ctx, f.owner, uuid.New(), nil, 10); return err }(), "not_found")
}

// Одновременные залоги одного займа не превышают остаток долга, даже когда каждый по отдельности допустим.
func TestConcurrentGuaranteesNeverExceedOutstanding(t *testing.T) {
	f := newFixture(t)
	for _, member := range []uuid.UUID{f.bobM, f.ownerM, f.adminM} {
		f.fund(member, 100_000)
	}
	loanID := f.newLoan(f.aliceM, 100_000)

	var wg sync.WaitGroup
	var ok, exceeded atomic.Int64
	for _, actor := range []uuid.UUID{f.bob, f.owner, f.admin} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.Loans.CreateGuarantee(ctx, actor, loanID, 40_000)
			if err == nil {
				ok.Add(1)
				return
			}
			wantCode(t, err, "guarantee_exceeds_outstanding")
			exceeded.Add(1)
		}()
	}
	wg.Wait()
	if ok.Load() != 2 || exceeded.Load() != 1 {
		t.Errorf("accepted = %d, rejected = %d, want 2 and 1", ok.Load(), exceeded.Load())
	}
	var total int64
	for _, g := range f.guaranteesOf(loanID) {
		total += g.AmountZat
	}
	if total != 80_000 {
		t.Errorf("pledged total = %d, want 80000", total)
	}
	f.assertBooks(loanID)
}

// Одновременные залоги одного участника по разным займам не выходят за его вклад.
func TestConcurrentGuaranteesNeverExceedEquity(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 100_000)
	var loanIDs []uuid.UUID
	for range 6 {
		loanIDs = append(loanIDs, f.newLoan(f.aliceM, 50_000))
	}

	var wg sync.WaitGroup
	var ok, exceeded atomic.Int64
	for _, loanID := range loanIDs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.Loans.CreateGuarantee(ctx, f.bob, loanID, 30_000)
			if err == nil {
				ok.Add(1)
				return
			}
			wantCode(t, err, "guarantee_exceeds_equity")
			exceeded.Add(1)
		}()
	}
	wg.Wait()
	if ok.Load() != 3 || exceeded.Load() != 3 {
		t.Errorf("accepted = %d, rejected = %d, want 3 and 3 for equity 100000 and pledges of 30000", ok.Load(), exceeded.Load())
	}
	if pledged, err := f.svc.Loans.ActivePledged(ctx, f.fundID, f.bobM); err != nil || pledged != 90_000 {
		t.Errorf("pledged = %d, err %v, want 90000", pledged, err)
	}
	f.assertBooks(loanIDs...)
}

// Частичный возврат оставляет залоги на месте; полный возврат снимает все и возвращает деньги в свободные.
func TestGuaranteesAreReleasedWhenTheLoanIsFullyRepaid(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 100_000)
	f.fund(f.ownerM, 100_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	available := f.balance(ledgerdomain.AccAvailable)
	bobs := f.guarantee(f.bob, loanID, 60_000)
	owners := f.guarantee(f.owner, loanID, 40_000)
	if got := f.balance(ledgerdomain.AccAvailable); got != available-100_000 {
		t.Fatalf("available after pledges = %d, want %d", got, available-100_000)
	}

	f.payOff(loanID, 40_000)
	for _, g := range f.guaranteesOf(loanID) {
		if g.Status != loans.GuaranteeActive || g.ClosedAt != nil {
			t.Errorf("guarantee %s after a partial repayment = %+v, want still active", g.ID, g)
		}
	}
	if f.hold(bobs) != 60_000 || f.hold(owners) != 40_000 {
		t.Error("a partial repayment must not unlock the guarantees")
	}

	deposits := f.balance(ledgerdomain.AccAvailable)
	f.payOff(loanID, 60_000)
	for _, g := range f.guaranteesOf(loanID) {
		if g.Status != loans.GuaranteeReleased || g.CoveredZat != 0 || g.ClosedAt == nil {
			t.Errorf("guarantee %s after the full repayment = %+v, want released", g.ID, g)
		}
	}
	if f.hold(bobs) != 0 || f.hold(owners) != 0 {
		t.Errorf("holds after release = %d and %d, want 0", f.hold(bobs), f.hold(owners))
	}
	// Свободные деньги вернули залоги и приняли последний платёж заёмщика.
	if got := f.balance(ledgerdomain.AccAvailable); got != deposits+100_000+60_000 {
		t.Errorf("available = %d, want %d", got, deposits+100_000+60_000)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'guarantee.released'", f.fundID); n != 2 {
		t.Errorf("guarantee.released audit entries = %d, want 2", n)
	}
	if pledged, err := f.svc.Loans.ActivePledged(ctx, f.fundID, f.bobM); err != nil || pledged != 0 {
		t.Errorf("pledged after release = %d, err %v", pledged, err)
	}
	f.assertBooks(loanID)
}

func TestWriteOffWithoutGuaranteesPostsOffTheDebt(t *testing.T) {
	f := newFixture(t)
	loanID := f.newLoan(f.aliceM, 100_000)
	f.payOff(loanID, 30_000)
	available, external := f.balance(ledgerdomain.AccAvailable), f.balance(ledgerdomain.AccExternal)

	proposalID := f.proposal(f.ownerM, 70_000)
	if err := f.writeOff(loanID, proposalID); err != nil {
		t.Fatal(err)
	}
	l := f.loan(loanID)
	if l.Status != loans.WrittenOff || l.Outstanding() != 0 || l.RepaidZat != 30_000 || l.WrittenOffZat != 70_000 ||
		l.WriteoffProposalID == nil || *l.WriteoffProposalID != proposalID {
		t.Errorf("loan = %+v, want written off for 70000 by the proposal", l)
	}
	if got := f.receivable(loanID); got != 0 {
		t.Errorf("receivable = %d, want 0", got)
	}
	// Долг списан без движения денег: свободные не меняются, убыток виден на внешнем счёте.
	if got := f.balance(ledgerdomain.AccAvailable); got != available {
		t.Errorf("available = %d, want %d unchanged", got, available)
	}
	if got := f.balance(ledgerdomain.AccExternal); got != external+70_000 {
		t.Errorf("external = %d, want %d", got, external+70_000)
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND idempotency_key = $2 AND kind = 'writeoff'",
		f.fundID, "loan-writeoff:"+proposalID.String()); n != 1 {
		t.Errorf("write-off postings = %d, want 1", n)
	}
	events := f.events("loan.written_off")
	if len(events) != 1 || events[0]["loan_id"] != loanID.String() || events[0]["written_off_zat"] != "70000" || events[0]["covered_zat"] != "0" {
		t.Errorf("loan.written_off events = %v", events)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.written_off'", f.fundID); n != 1 {
		t.Errorf("loan.written_off audit entries = %d, want 1", n)
	}
	// Заёмщик остался должен фонду: вклад 30000 меньше займа, чистый вклад не уходит ниже нуля, покрытия нет.
	if alice := f.contributions()[f.aliceM]; alice.DepositsZat != 30_000 || alice.BorrowedZat != 100_000 || alice.CoverReceivedZat != 0 || alice.NetZat != 0 {
		t.Errorf("borrower contribution = %+v, want deposits 30000, borrowed 100000 and net 0", alice)
	}
	f.assertBooks(loanID)
}

// Потеря покрывается гарантиями в порядке выдачи, но не больше остатка; блокировка снимается с каждой
// гарантии целиком. Покрытие меняет вклады: гарант платит, заёмщик получает ту же сумму.
func TestWriteOffCoversTheLossFromGuaranteesInCreationOrder(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 500_000)
	f.fund(f.ownerM, 300_000)
	f.fund(f.aliceM, 80_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	bobs := f.guarantee(f.bob, loanID, 60_000)
	owners := f.guarantee(f.owner, loanID, 40_000)
	// После частичного возврата остаток 50000 меньше суммы залогов: второй гарант уже не нужен.
	f.payOff(loanID, 50_000)
	available := f.balance(ledgerdomain.AccAvailable)

	proposalID := f.proposal(f.ownerM, 50_000)
	if err := f.writeOff(loanID, proposalID); err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]loans.Guarantee{}
	for _, g := range f.guaranteesOf(loanID) {
		byID[g.ID] = g
	}
	if g := byID[bobs.ID]; g.Status != loans.GuaranteeCalled || g.CoveredZat != 50_000 || g.ClosedAt == nil {
		t.Errorf("first guarantee = %+v, want called for 50000", g)
	}
	if g := byID[owners.ID]; g.Status != loans.GuaranteeReleased || g.CoveredZat != 0 || g.ClosedAt == nil {
		t.Errorf("second guarantee = %+v, want released without cover", g)
	}
	// Блокировки сняты целиком, в свободные вернулись оба залога.
	if f.hold(bobs) != 0 || f.hold(owners) != 0 {
		t.Errorf("holds = %d and %d, want 0 and 0", f.hold(bobs), f.hold(owners))
	}
	if got := f.balance(ledgerdomain.AccAvailable); got != available+100_000 {
		t.Errorf("available = %d, want %d", got, available+100_000)
	}
	events := f.events("loan.written_off")
	if len(events) != 1 || events[0]["written_off_zat"] != "50000" || events[0]["covered_zat"] != "50000" {
		t.Errorf("loan.written_off events = %v", events)
	}

	c := f.contributions()
	if bob := c[f.bobM]; bob.DepositsZat != 500_000 || bob.CoverPaidZat != 50_000 || bob.NetZat != 450_000 {
		t.Errorf("guarantor contribution = %+v, want net 450000", bob)
	}
	if owner := c[f.ownerM]; owner.CoverPaidZat != 0 || owner.NetZat != 300_000 {
		t.Errorf("released guarantor contribution = %+v, want net 300000", owner)
	}
	// Заёмщик: 80000 своих + 50000 возврата - 100000 займа + 50000 покрытия.
	if alice := c[f.aliceM]; alice.DepositsZat != 130_000 || alice.BorrowedZat != 100_000 || alice.CoverReceivedZat != 50_000 || alice.NetZat != 80_000 {
		t.Errorf("borrower contribution = %+v, want net 80000", alice)
	}
	if pledged, err := f.svc.Loans.ActivePledged(ctx, f.fundID, f.bobM); err != nil || pledged != 0 {
		t.Errorf("pledged after write-off = %d, err %v", pledged, err)
	}
	f.assertBooks(loanID)
}

// Залоги меньше потери: покрыта вся сумма залогов, остальное убыток фонда.
func TestWriteOffWithGuaranteesBelowTheLoss(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 100_000)
	f.fund(f.ownerM, 100_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	bobs := f.guarantee(f.bob, loanID, 30_000)
	owners := f.guarantee(f.owner, loanID, 20_000)

	if err := f.writeOff(loanID, f.proposal(f.ownerM, 100_000)); err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]loans.Guarantee{}
	for _, x := range f.guaranteesOf(loanID) {
		got[x.ID] = x
	}
	for _, g := range []loans.Guarantee{bobs, owners} {
		if x := got[g.ID]; x.Status != loans.GuaranteeCalled || x.CoveredZat != g.AmountZat {
			t.Errorf("guarantee of %d = %+v, want called for its whole amount", g.AmountZat, x)
		}
		if f.hold(g) != 0 {
			t.Errorf("hold of %d = %d, want 0", g.AmountZat, f.hold(g))
		}
	}
	events := f.events("loan.written_off")
	if len(events) != 1 || events[0]["written_off_zat"] != "100000" || events[0]["covered_zat"] != "50000" {
		t.Errorf("loan.written_off events = %v", events)
	}
	c := f.contributions()
	if c[f.bobM].NetZat != 70_000 || c[f.ownerM].NetZat != 80_000 || c[f.aliceM].CoverReceivedZat != 50_000 {
		t.Errorf("contributions after cover: bob %+v, owner %+v, alice %+v", c[f.bobM], c[f.ownerM], c[f.aliceM])
	}
	f.assertBooks(loanID)
}

func TestWriteOffIsExactlyOnceUnderReplayAndConcurrency(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 100_000)
	loanID := f.newLoan(f.aliceM, 100_000)
	f.guarantee(f.bob, loanID, 40_000)
	proposalID := f.proposal(f.ownerM, 100_000)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.writeOff(loanID, proposalID)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent write-off of one proposal: %v", err)
		}
	}
	if err := f.writeOff(loanID, proposalID); err != nil {
		t.Errorf("sequential replay: %v", err)
	}

	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 1 {
		t.Errorf("write-off postings = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'loan.written_off'", f.fundID); n != 1 {
		t.Errorf("loan.written_off audit entries = %d, want 1", n)
	}
	if got := f.events("loan.written_off"); len(got) != 1 {
		t.Errorf("loan.written_off events = %d, want 1", len(got))
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND idempotency_key LIKE 'guarantee:%:unlock'", f.fundID); n != 1 {
		t.Errorf("guarantee unlock postings = %d, want 1", n)
	}
	if l := f.loan(loanID); l.WrittenOffZat != 100_000 {
		t.Errorf("written off = %d, want 100000", l.WrittenOffZat)
	}
	// Другая заявка по уже списанному займу ничего не меняет и отклоняется.
	wantCode(t, f.writeOff(loanID, f.proposal(f.ownerM, 100_000)), "loan_not_active")
	f.assertBooks(loanID)
}

// Две разные заявки о списании одного займа: списывает ровно одна, вторая получает отказ.
func TestConcurrentWriteOffsOfOneLoanPostOnce(t *testing.T) {
	f := newFixture(t)
	loanID := f.newLoan(f.aliceM, 100_000)
	proposals := []uuid.UUID{f.proposal(f.ownerM, 100_000), f.proposal(f.ownerM, 100_000), f.proposal(f.ownerM, 100_000)}

	var wg sync.WaitGroup
	var ok, refused atomic.Int64
	for _, proposalID := range proposals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.writeOff(loanID, proposalID); err != nil {
				wantCode(t, err, "loan_not_active")
				refused.Add(1)
				return
			}
			ok.Add(1)
		}()
	}
	wg.Wait()
	if ok.Load() != 1 || refused.Load() != 2 {
		t.Errorf("written off by %d proposals, refused %d, want 1 and 2", ok.Load(), refused.Load())
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 1 {
		t.Errorf("write-off postings = %d, want 1", n)
	}
	f.assertBooks(loanID)
}

// Возврат и списание одного займа гонятся: выигрывает ровно один, учёт сходится при любом исходе.
func TestRepaymentRacingWriteOffHasASingleWinner(t *testing.T) {
	f := newFixture(t)
	f.fund(f.bobM, 1_000_000)
	const rounds = 6
	type round struct {
		loanID    uuid.UUID
		guarantee loans.Guarantee
		tx        string
		proposal  uuid.UUID
	}
	var all []round
	for i := range rounds {
		loanID := f.newLoan(f.aliceM, 100_000)
		r := round{loanID: loanID, guarantee: f.guarantee(f.bob, loanID, 70_000), tx: txid(3_000_000 + i), proposal: f.proposal(f.ownerM, 100_000)}
		f.deposit(f.aliceM, r.tx, 0, 100_000, "confirmed")
		all = append(all, r)
	}

	var wg sync.WaitGroup
	repayErrs := make([]error, rounds)
	writeOffErrs := make([]error, rounds)
	for i, r := range all {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, repayErrs[i] = f.repay(f.alice, r.loanID, r.tx, 0, 100_000)
		}()
		go func() {
			defer wg.Done()
			writeOffErrs[i] = f.writeOff(r.loanID, r.proposal)
		}()
	}
	wg.Wait()

	var ids []uuid.UUID
	for i, r := range all {
		ids = append(ids, r.loanID)
		l := f.loan(r.loanID)
		switch l.Status {
		case loans.Repaid:
			if repayErrs[i] != nil || l.WrittenOffZat != 0 {
				t.Errorf("round %d: repaid loan with repayment err %v and written off %d", i, repayErrs[i], l.WrittenOffZat)
			}
			wantCode(t, writeOffErrs[i], "loan_not_active")
			if g := f.guaranteesOf(r.loanID)[0]; g.Status != loans.GuaranteeReleased || g.CoveredZat != 0 {
				t.Errorf("round %d: guarantee after repayment = %+v, want released", i, g)
			}
		case loans.WrittenOff:
			if writeOffErrs[i] != nil || l.RepaidZat != 0 {
				t.Errorf("round %d: written-off loan with err %v and repaid %d", i, writeOffErrs[i], l.RepaidZat)
			}
			wantCode(t, repayErrs[i], "repayment_exceeds_outstanding")
			if g := f.guaranteesOf(r.loanID)[0]; g.Status != loans.GuaranteeCalled || g.CoveredZat != 70_000 {
				t.Errorf("round %d: guarantee after write-off = %+v, want called for 70000", i, g)
			}
		default:
			t.Errorf("round %d: loan ended as %s", i, l.Status)
		}
		if f.hold(r.guarantee) != 0 {
			t.Errorf("round %d: guarantee hold = %d, want 0", i, f.hold(r.guarantee))
		}
	}
	f.assertBooks(ids...)
}

func TestWriteOffRefusesLoansOfOtherFundsAndClosedLoans(t *testing.T) {
	f := newFixture(t)
	loanID := f.newLoan(f.aliceM, 10_000)
	f.payOff(loanID, 10_000)

	wantCode(t, f.writeOff(loanID, f.proposal(f.ownerM, 10_000)), "loan_not_active")
	wantCode(t, f.writeOff(uuid.New(), f.proposal(f.ownerM, 10_000)), "not_found")
	foreign := loansapp.WriteOffInput{FundID: uuid.New(), ProposalID: f.proposal(f.ownerM, 1), LoanID: loanID}
	err := f.svc.DB.Do(ctx, func(ctx context.Context) error { return f.svc.Loans.WriteOff(ctx, foreign) })
	if err == nil {
		t.Error("write-off through another fund succeeded")
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 0 {
		t.Errorf("write-off postings = %d, want 0", n)
	}
	if loan, err := f.svc.Loans.Find(ctx, f.fundID, loanID); err != nil || loan.ID != loanID {
		t.Errorf("Find = %+v, err %v", loan, err)
	}
	if _, err := f.svc.Loans.Find(ctx, uuid.New(), loanID); err == nil {
		t.Error("Find returned a loan through another fund")
	}
}

// Списанный заём закрыт для возвратов: остаток нулевой.
func TestWrittenOffLoanRejectsRepayments(t *testing.T) {
	f := newFixture(t)
	loanID := f.newLoan(f.aliceM, 10_000)
	if err := f.writeOff(loanID, f.proposal(f.ownerM, 10_000)); err != nil {
		t.Fatal(err)
	}
	f.deposit(f.aliceM, txid(7), 0, 10_000, "confirmed")
	_, err := f.repay(f.alice, loanID, txid(7), 0, 1_000)
	wantCode(t, err, "repayment_exceeds_outstanding")
	if l := f.loan(loanID); l.RepaidZat != 0 || l.Status != loans.WrittenOff {
		t.Errorf("loan after a rejected repayment = %+v", l)
	}
	f.assertBooks(loanID)
}

// База держит согласованность займа и гарантий независимо от приложения: статус всегда соответствует суммам.
func TestDatabaseKeepsLoansAndGuaranteesConsistent(t *testing.T) {
	f := newFixture(t)
	loanID := f.newLoan(f.aliceM, 100_000)
	spare := f.proposal(f.ownerM, 1)

	violation := func(name string, err error) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || (pgErr.Code != "23514" && pgErr.Code != "23503") {
			t.Errorf("%s: err = %v, want a check or foreign key violation", name, err)
		}
	}
	update := func(set string, args ...any) error {
		_, err := f.svc.DB.Pool().Exec(ctx, "UPDATE loans SET "+set+" WHERE id = $1", append([]any{loanID}, args...)...)
		return err
	}
	violation("written off without the amount", update("status = 'written_off', writeoff_proposal_id = $2", spare))
	violation("written-off amount without the status", update("written_off_zat = 10"))
	violation("written off without a deciding proposal", update("status = 'written_off', written_off_zat = principal_zat"))
	violation("written off for less than the debt", update("status = 'written_off', written_off_zat = 10, writeoff_proposal_id = $2", spare))
	violation("repaid amount without the status", update("repaid_zat = principal_zat"))
	violation("repaid and written off above the principal", update("repaid_zat = 60000, written_off_zat = 60000, status = 'written_off', writeoff_proposal_id = $2", spare))
	violation("unknown status", update("status = 'forgiven'"))
	if err := update("written_off_zat = principal_zat, status = 'written_off', writeoff_proposal_id = $2", spare); err != nil {
		t.Errorf("a consistent write-off was refused: %v", err)
	}

	insert := func(amount, covered int64, status string, closed bool) error {
		closedAt := "NULL"
		if closed {
			closedAt = "now()"
		}
		_, err := f.svc.DB.Pool().Exec(ctx, `INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat, covered_zat, status, closed_at)
			VALUES ($1, $2, $3, $4, $5, $6, `+closedAt+`)`, loanID, f.fundID, f.bobM, amount, covered, status)
		return err
	}
	violation("zero amount", insert(0, 0, "active", false))
	violation("covered above the amount", insert(100, 101, "called", true))
	violation("called without cover", insert(100, 0, "called", true))
	violation("active with cover", insert(100, 10, "active", false))
	violation("active but closed", insert(100, 0, "active", true))
	violation("released but open", insert(100, 0, "released", false))
	violation("released with cover", insert(100, 10, "released", true))
	violation("unknown status", insert(100, 0, "lost", true))
	for name, err := range map[string]error{
		"active": insert(100, 0, "active", false), "released": insert(100, 0, "released", true), "called": insert(100, 100, "called", true),
	} {
		if err != nil {
			t.Errorf("valid %s guarantee refused: %v", name, err)
		}
	}
	_, err := f.svc.DB.Pool().Exec(ctx, `INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat) VALUES ($1, $2, $3, 100)`, uuid.New(), f.fundID, f.bobM)
	violation("guarantee of an unknown loan", err)
	other := uuid.New()
	f.exec("INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'o@x.test', 'o', 'h')", other)
	var otherFund uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "INSERT INTO funds (name, threshold, created_by) VALUES ('Другой', 2, $1) RETURNING id", other).Scan(&otherFund); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.DB.Pool().Exec(ctx, `INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat) VALUES ($1, $2, $3, 100)`, loanID, otherFund, f.bobM)
	violation("guarantee of a loan through another fund", err)
}
