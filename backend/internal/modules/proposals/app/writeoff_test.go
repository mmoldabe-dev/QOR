package app_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

var writeOffSeq atomic.Int64

// newLoan выдаёт заём участнику так, как это делает подтверждение платежа: резерв под заявку и Disburse.
func (f *fixture) newLoan(borrower uuid.UUID, principal int64) uuid.UUID {
	f.t.Helper()
	const fee = 10_000
	var proposalID uuid.UUID
	err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'confirmed', $3, $4, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`,
		f.fundID, f.memberOf(f.owner), principal, fee).Scan(&proposalID)
	if err != nil {
		f.t.Fatal(err)
	}
	f.deposit("loan-seed:"+proposalID.String(), principal+fee)
	if err := f.svc.Ledger.Reserve(ctx, f.fundID, "proposal:"+proposalID.String()+":reserve", ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(principal+fee)); err != nil {
		f.t.Fatal(err)
	}
	in := loansapp.DisburseInput{
		FundID: f.fundID, ProposalID: proposalID, BorrowerMemberID: borrower, SourceAccount: ledgerdomain.AccAvailable,
		ReservedZat: principal + fee, AmountZat: principal, FeeZat: 3_000,
	}
	if err := f.svc.DB.Do(ctx, func(ctx context.Context) error { return f.svc.Loans.Disburse(ctx, in) }); err != nil {
		f.t.Fatal(err)
	}
	ids, err := f.svc.Loans.LoanIDs(ctx, []uuid.UUID{proposalID})
	if err != nil || ids[proposalID] == uuid.Nil {
		f.t.Fatalf("loan of proposal %s: %v, err %v", proposalID, ids, err)
	}
	return ids[proposalID]
}

// fundMember засчитывает участнику подтверждённое пополнение на его адрес: деньги фонда и его вклад.
func (f *fixture) fundMember(member uuid.UUID, amount int64) {
	f.t.Helper()
	n := writeOffSeq.Add(1)
	tx := fmt.Sprintf("%064x", n)
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status)
		VALUES ($1, $2, 0, 'incoming', $3, 'utest1member', $4, 'confirmed')`, f.fundID, tx, amount, member)
	f.deposit("member-deposit:"+tx, amount)
}

// fundRepayment вносит пополнение заёмщика на сумму amount и возвращает txid для зачёта в погашение.
func (f *fixture) fundRepayment(loanID uuid.UUID, amount int64) string {
	f.t.Helper()
	loan, err := f.svc.Loans.Get(ctx, f.owner, loanID)
	if err != nil {
		f.t.Fatal(err)
	}
	tx := fmt.Sprintf("%064x", writeOffSeq.Add(1))
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status)
		VALUES ($1, $2, 0, 'incoming', $3, 'utest1member', $4, 'confirmed')`, f.fundID, tx, amount, loan.BorrowerMemberID)
	f.deposit("repay-deposit:"+tx, amount)
	return tx
}

// recordRepayment засчитывает пополнение в погашение займа; безопасен для вызова из горутины.
func (f *fixture) recordRepayment(loanID uuid.UUID, tx string, amount int64) error {
	_, err := f.svc.Loans.RecordRepayment(ctx, f.owner, loanID, loansapp.RepaymentInput{TxID: tx, AmountZat: amount})
	return err
}

// repay вносит пополнение заёмщика и засчитывает его в погашение займа.
func (f *fixture) repay(loanID uuid.UUID, amount int64) error {
	f.t.Helper()
	return f.recordRepayment(loanID, f.fundRepayment(loanID, amount), amount)
}

func (f *fixture) loanOf(id uuid.UUID) loans.Loan {
	f.t.Helper()
	l, err := f.svc.Loans.Get(ctx, f.owner, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

func writeOffTerms(loanID uuid.UUID, amount int64) proposals.Terms {
	return proposals.Terms{Kind: proposals.KindLoanWriteOff, AmountZat: amount, Purpose: "Списать долг", LoanID: &loanID}
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// auditReasons возвращает причины отмены заявки из аудита.
func (f *fixture) auditReasons(proposalID uuid.UUID) []string {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, `SELECT payload::jsonb->>'reason' FROM audit_log
		WHERE fund_id = $1 AND action = 'proposal.cancelled' AND payload::jsonb->>'proposal_id' = $2 ORDER BY id`, f.fundID, proposalID.String())
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var reason *string
		if err := rows.Scan(&reason); err != nil {
			f.t.Fatal(err)
		}
		if reason != nil {
			out = append(out, *reason)
		}
	}
	return out
}

func TestLoanWriteOffCreationRules(t *testing.T) {
	f := newFixture(t, 0)
	alice := f.memberOf(f.signers[1])
	loanID := f.newLoan(alice, 100_000)

	p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
	if p.Kind != proposals.KindLoanWriteOff || p.Status != proposals.Voting || p.Version != 1 || p.AmountZat != 100_000 ||
		p.LoanID == nil || *p.LoanID != loanID || p.MaxFeeZat != 0 || p.Recipient != "" || p.DueAt != nil || p.Signing.SessionID != nil {
		t.Errorf("created = %+v", p)
	}
	if got := f.get(p); got.LoanID == nil || *got.LoanID != loanID {
		t.Errorf("stored proposal lost its loan: %+v", got)
	}

	// Другое голосование о списании того же займа не открыть; отменённое место освобождает.
	_, err := f.createTerms(f.owner, writeOffTerms(loanID, 100_000))
	wantCode(t, err, "proposal_state_conflict")
	if _, err := f.svc.Proposals.Cancel(ctx, f.owner, p.ID, p.Version); err != nil {
		t.Fatal(err)
	}

	// Сумма заявки равна остатку долга на момент создания.
	for _, amount := range []int64{99_999, 100_001} {
		_, err := f.createTerms(f.signers[1], writeOffTerms(loanID, amount))
		wantCode(t, err, "invalid_amount")
	}
	second := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
	if err := f.repay(loanID, 25_000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Proposals.Cancel(ctx, f.owner, second.ID, second.Version); err != nil {
		t.Fatal(err)
	}
	_, err = f.createTerms(f.owner, writeOffTerms(loanID, 100_000))
	wantCode(t, err, "invalid_amount")
	if p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 75_000)); p.AmountZat != 75_000 {
		t.Errorf("amount = %d, want the current outstanding 75000", p.AmountZat)
	}
}

// spareProposal создаёт строку заявки: списание ссылается на решившую его заявку по ключу.
func (f *fixture) spareProposal() uuid.UUID {
	f.t.Helper()
	return f.mustCreateTerms(f.owner, potTransfer(f.pot(uuid.NewString()), proposals.ToPot, 1)).ID
}

func TestLoanWriteOffCreationRefusesWrongLoansAndFields(t *testing.T) {
	f := newFixture(t, 0)
	alice := f.memberOf(f.signers[1])
	loanID := f.newLoan(alice, 100_000)
	repaid := f.newLoan(alice, 10_000)
	if err := f.repay(repaid, 10_000); err != nil {
		t.Fatal(err)
	}
	writtenOff := f.newLoan(alice, 20_000)
	if err := f.svc.DB.Do(ctx, func(ctx context.Context) error {
		return f.svc.Loans.WriteOff(ctx, loansapp.WriteOffInput{FundID: f.fundID, ProposalID: f.spareProposal(), LoanID: writtenOff})
	}); err != nil {
		t.Fatal(err)
	}

	// Заём чужого фонда существует, но в этом фонде его нет.
	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Другой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	var otherMember, otherProposal, foreignLoan uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1", other.ID).Scan(&otherMember); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'confirmed', 5000, 0, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`, other.ID, otherMember).Scan(&otherProposal); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat) VALUES ($1, $2, $3, 5000) RETURNING id`,
		other.ID, otherProposal, otherMember).Scan(&foreignLoan); err != nil {
		t.Fatal(err)
	}

	unknown, restricted := uuid.New(), f.join("viewer", membership.Restricted)
	for name, tc := range map[string]struct {
		author uuid.UUID
		terms  proposals.Terms
		code   string
	}{
		"unknown loan":         {f.owner, writeOffTerms(unknown, 1_000), "not_found"},
		"loan of another fund": {f.owner, writeOffTerms(foreignLoan, 5_000), "not_found"},
		"repaid loan":          {f.owner, writeOffTerms(repaid, 1_000), "proposal_state_conflict"},
		"written-off loan":     {f.owner, writeOffTerms(writtenOff, 20_000), "proposal_state_conflict"},
		"restricted member":    {restricted, writeOffTerms(loanID, 100_000), "forbidden"},
		"without a loan":       {f.owner, proposals.Terms{Kind: proposals.KindLoanWriteOff, AmountZat: 100_000, Purpose: "Списать"}, "validation_failed"},
		"with a recipient":     {f.owner, func() proposals.Terms { t := writeOffTerms(loanID, 100_000); t.Recipient = recipient; return t }(), "validation_failed"},
		"with a fee limit":     {f.owner, func() proposals.Terms { t := writeOffTerms(loanID, 100_000); t.MaxFeeZat = 5; return t }(), "validation_failed"},
		"with a pot":           {f.owner, func() proposals.Terms { t := writeOffTerms(loanID, 100_000); t.PotID = &loanID; return t }(), "validation_failed"},
		"with a borrower":      {f.owner, func() proposals.Terms { t := writeOffTerms(loanID, 100_000); t.BorrowerMemberID = &alice; return t }(), "validation_failed"},
		"with a due date": {f.owner, func() proposals.Terms {
			t := writeOffTerms(loanID, 100_000)
			d := time.Now().Add(time.Hour)
			t.DueAt = &d
			return t
		}(), "validation_failed"},
		"with an empty purpose":     {f.owner, func() proposals.Terms { t := writeOffTerms(loanID, 100_000); t.Purpose = " "; return t }(), "validation_failed"},
		"with a nonpositive amount": {f.owner, writeOffTerms(loanID, 0), "invalid_amount"},
		"loan reference on a spend": {f.owner, proposals.Terms{AmountZat: 1_000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Расход", LoanID: &loanID}, "validation_failed"},
		"loan reference on a pot move": {f.owner, func() proposals.Terms {
			t := potTransfer(f.pot("Ещё"), proposals.ToPot, 1_000)
			t.LoanID = &loanID
			return t
		}(), "validation_failed"},
	} {
		before := f.proposalCount()
		_, err := f.createTerms(tc.author, tc.terms)
		if err == nil {
			t.Errorf("%s: proposal created", name)
			continue
		}
		wantCode(t, err, tc.code)
		if after := f.proposalCount(); after != before {
			t.Errorf("%s: left %d proposals behind", name, after-before)
		}
	}

	// Закрытый фонд заявок не принимает. Закрывающийся принимает только списание долга: это запасной ход для займа,
	// ставшего активным уже после начала закрытия; остальные виды отвергаются.
	f.exec("UPDATE funds SET status = 'closed' WHERE id = $1", f.fundID)
	_, err = f.createTerms(f.owner, writeOffTerms(loanID, 100_000))
	wantCode(t, err, "fund_state_conflict")
	f.exec("UPDATE funds SET status = 'closing' WHERE id = $1", f.fundID)
	_, err = f.createTerms(f.owner, proposals.Terms{AmountZat: 1_000, MaxFeeZat: 100, Recipient: recipient, Purpose: "Расход"})
	wantCode(t, err, "fund_state_conflict")
	if _, err := f.createTerms(f.owner, writeOffTerms(loanID, 100_000)); err != nil {
		t.Errorf("write-off in a closing fund: %v", err)
	}
}

func TestLoanWriteOffCannotBeEdited(t *testing.T) {
	f := newFixture(t, 0)
	loanID := f.newLoan(f.memberOf(f.signers[1]), 100_000)
	p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
	f.mustApprove(f.signers[1], p)

	amount, fee, address := int64(50_000), int64(5), recipient
	for name, in := range map[string]proposalsapp.UpdateInput{
		"amount":    {Version: 1, AmountZat: &amount},
		"fee limit": {Version: 1, MaxFeeZat: &fee},
		"recipient": {Version: 1, Recipient: &address},
	} {
		_, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, in)
		if err == nil {
			t.Errorf("%s: update accepted", name)
			continue
		}
		wantCode(t, err, "validation_failed")
	}
	if got := f.get(p); got.Version != 1 || got.Votes.Approvals != 1 || got.AmountZat != 100_000 {
		t.Fatalf("a refused update changed the proposal: %+v", got)
	}
	// Назначение править можно: это новая версия и новые голоса.
	purpose := "Безнадёжный долг"
	got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, Purpose: &purpose})
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.Votes.Approvals != 0 || got.Purpose != purpose || got.LoanID == nil || *got.LoanID != loanID || got.AmountZat != 100_000 {
		t.Errorf("updated = %+v", got)
	}
}

// Порог голосов списывает долг сразу, без подписи: заявка confirmed, гарантия покрывает часть потери,
// все следы (проводки, события, аудит, вклады) на месте и единственные.
func TestLoanWriteOffApprovalPostsOffTheDebtWithoutSigning(t *testing.T) {
	f := newFixture(t, 0)
	alice, bob := f.memberOf(f.signers[1]), f.memberOf(f.signers[2])
	f.fundMember(bob, 100_000)
	loanID := f.newLoan(alice, 100_000)
	guarantee, err := f.svc.Loans.CreateGuarantee(ctx, f.signers[2], loanID, 40_000)
	if err != nil {
		t.Fatal(err)
	}
	available := f.balance(ledgerdomain.AccAvailable)
	p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))

	if got := f.mustApprove(f.owner, p); got.Status != proposals.Voting || f.loanOf(loanID).Status != loans.Active {
		t.Fatalf("below the threshold: proposal %s, loan %s", got.Status, f.loanOf(loanID).Status)
	}
	done := f.mustApprove(f.signers[2], p)
	if done.Status != proposals.Confirmed || done.Signing.SessionID != nil || done.Signing.Txid != nil {
		t.Fatalf("approved proposal = %+v, want confirmed without a signing session", done)
	}
	if n := f.count("SELECT count(*) FROM signing_sessions WHERE proposal_id = $1", p.ID); n != 0 {
		t.Errorf("signing sessions = %d, want 0", n)
	}
	if hold := f.balance(ledgerdomain.AccHold); hold != 0 {
		t.Errorf("outgoing hold = %d, want 0: nothing is reserved for a write-off", hold)
	}

	l := f.loanOf(loanID)
	if l.Status != loans.WrittenOff || l.Outstanding() != 0 || l.WrittenOffZat != 100_000 || l.WriteoffProposalID == nil || *l.WriteoffProposalID != p.ID {
		t.Errorf("loan = %+v", l)
	}
	if got := f.balance(ledgerdomain.LoanAccount(loanID)); got != 0 {
		t.Errorf("receivable = %d, want 0", got)
	}
	// Залог 40000 вернулся в свободные деньги, а покрытие учтено во вкладах.
	if got := f.balance(ledgerdomain.AccAvailable); got != available+40_000 {
		t.Errorf("available = %d, want %d", got, available+40_000)
	}
	if got := f.balance(ledgerdomain.GuaranteeAccount(guarantee.ID)); got != 0 {
		t.Errorf("guarantee hold = %d, want 0", got)
	}
	contributions, err := f.svc.Equity.Contributions(ctx, f.fundID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range contributions {
		switch c.MemberID {
		case bob:
			if c.CoverPaidZat != 40_000 || c.NetZat != 60_000 {
				t.Errorf("guarantor contribution = %+v, want cover 40000 and net 60000", c)
			}
		case alice:
			if c.BorrowedZat != 100_000 || c.CoverReceivedZat != 40_000 || c.NetZat != 0 {
				t.Errorf("borrower contribution = %+v, want borrowed 100000, cover 40000 and net 0", c)
			}
		}
	}

	if got := f.events("proposal.approved"); len(got) != 1 || got[0]["proposal_id"] != p.ID.String() {
		t.Errorf("proposal.approved events = %v", got)
	}
	if got := f.events("loan.written_off"); len(got) != 1 || got[0]["loan_id"] != loanID.String() || got[0]["written_off_zat"] != "100000" || got[0]["covered_zat"] != "40000" {
		t.Errorf("loan.written_off events = %v", got)
	}
	for _, signingEvent := range []string{"signing.package_ready", "tx.broadcast", "tx.confirmed"} {
		if got := f.events(signingEvent); len(got) != 0 {
			t.Errorf("%s events = %v, want none for a write-off", signingEvent, got)
		}
	}
	for _, action := range []string{"proposal.approved", "loan.written_off", "guarantee.called"} {
		if n := f.count("SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = $2", f.fundID, action); n != 1 {
			t.Errorf("%s audit entries = %d, want 1", action, n)
		}
	}
	f.wantZeroSum()

	// Голосовать после исполнения нельзя, а повторное исполнение ничего не проводит.
	_, err = f.approve(f.signers[1], p)
	wantCode(t, err, "proposal_state_conflict")
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 1 {
		t.Errorf("write-off postings = %d, want 1", n)
	}
}

// Остаток изменился или заём закрылся, пока шло голосование: за другую сумму никто не голосовал, заявка
// отменяется, причина остаётся в аудите, голос при этом принимается без ошибки.
func TestLoanWriteOffApprovalIsCancelledWhenTheDebtChanged(t *testing.T) {
	f := newFixture(t, 0)
	alice := f.memberOf(f.signers[1])

	t.Run("partial repayment", func(t *testing.T) {
		loanID := f.newLoan(alice, 100_000)
		p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
		f.mustApprove(f.owner, p)
		if err := f.repay(loanID, 30_000); err != nil {
			t.Fatal(err)
		}
		done := f.mustApprove(f.signers[2], p)
		if done.Status != proposals.Cancelled {
			t.Fatalf("status = %s, want cancelled", done.Status)
		}
		if l := f.loanOf(loanID); l.Status != loans.Active || l.Outstanding() != 70_000 {
			t.Errorf("loan after a cancelled write-off = %+v", l)
		}
		if reasons := f.auditReasons(p.ID); len(reasons) != 1 || reasons[0] != "outstanding_changed" {
			t.Errorf("audit reasons = %v", reasons)
		}
		if got := f.events("proposal.cancelled"); len(got) != 1 || got[0]["proposal_id"] != p.ID.String() {
			t.Errorf("proposal.cancelled events = %v", got)
		}
		if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 0 {
			t.Errorf("write-off postings = %d, want 0", n)
		}
		// Новая заявка на актуальную сумму проходит.
		fresh := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 70_000))
		if got := f.decide(fresh); got.Status != proposals.Confirmed || f.loanOf(loanID).Status != loans.WrittenOff {
			t.Errorf("fresh write-off: proposal %s, loan %s", got.Status, f.loanOf(loanID).Status)
		}
	})

	t.Run("loan repaid in full", func(t *testing.T) {
		loanID := f.newLoan(alice, 50_000)
		p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 50_000))
		f.mustApprove(f.owner, p)
		if err := f.repay(loanID, 50_000); err != nil {
			t.Fatal(err)
		}
		if done := f.mustApprove(f.signers[2], p); done.Status != proposals.Cancelled {
			t.Fatalf("status = %s, want cancelled", done.Status)
		}
		if reasons := f.auditReasons(p.ID); len(reasons) != 1 || reasons[0] != "loan_not_active" {
			t.Errorf("audit reasons = %v", reasons)
		}
		if l := f.loanOf(loanID); l.Status != loans.Repaid {
			t.Errorf("loan = %+v", l)
		}
	})

	t.Run("loan already written off", func(t *testing.T) {
		loanID := f.newLoan(alice, 40_000)
		p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 40_000))
		f.mustApprove(f.owner, p)
		other := f.spareProposal()
		if err := f.svc.DB.Do(ctx, func(ctx context.Context) error {
			return f.svc.Loans.WriteOff(ctx, loansapp.WriteOffInput{FundID: f.fundID, ProposalID: other, LoanID: loanID})
		}); err != nil {
			t.Fatal(err)
		}
		if done := f.mustApprove(f.signers[2], p); done.Status != proposals.Cancelled {
			t.Fatalf("status = %s, want cancelled", done.Status)
		}
		if l := f.loanOf(loanID); l.WriteoffProposalID == nil || *l.WriteoffProposalID != other {
			t.Errorf("loan = %+v, want it still written off by the first decision", l)
		}
	})
	f.wantZeroSum()
}

// Два последних голоса приходят одновременно: порог достигает один, второй получает отказ, долг списан один раз.
func TestConcurrentWriteOffApprovalsPostOnce(t *testing.T) {
	f := newFixture(t, 0)
	loanID := f.newLoan(f.memberOf(f.signers[1]), 100_000)
	p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
	f.mustApprove(f.owner, p)

	var wg sync.WaitGroup
	results := make([]error, 2)
	statuses := make([]proposals.Status, 2)
	for i, voter := range f.signers[1:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := f.approve(voter, p)
			results[i], statuses[i] = err, got.Status
		}()
	}
	wg.Wait()

	confirmed := 0
	for i, err := range results {
		switch {
		case err == nil && statuses[i] == proposals.Confirmed:
			confirmed++
		case err == nil:
			t.Errorf("voter %d got %s without an error", i, statuses[i])
		default:
			wantCode(t, err, "proposal_state_conflict")
		}
	}
	if confirmed != 1 {
		t.Errorf("confirmed by %d voters, want exactly 1", confirmed)
	}
	if n := f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'writeoff'", f.fundID); n != 1 {
		t.Errorf("write-off postings = %d, want 1", n)
	}
	if got := f.events("loan.written_off"); len(got) != 1 {
		t.Errorf("loan.written_off events = %d, want 1", len(got))
	}
	f.wantZeroSum()
}

// Последний голос и полный возврат гонятся: ровно один побеждает, заявка и заём согласованы при любом исходе.
func TestWriteOffApprovalRacingWithFullRepayment(t *testing.T) {
	f := newFixture(t, 0)
	alice := f.memberOf(f.signers[1])
	const rounds = 6
	type round struct {
		loanID   uuid.UUID
		proposal proposals.Proposal
		tx       string
	}
	var all []round
	for range rounds {
		loanID := f.newLoan(alice, 100_000)
		p := f.mustCreateTerms(f.owner, writeOffTerms(loanID, 100_000))
		f.mustApprove(f.owner, p)
		all = append(all, round{loanID: loanID, proposal: p, tx: f.fundRepayment(loanID, 100_000)})
	}

	voteErrs, repayErrs := make([]error, rounds), make([]error, rounds)
	statuses := make([]proposals.Status, rounds)
	var wg sync.WaitGroup
	for i, r := range all {
		wg.Add(2)
		go func() {
			defer wg.Done()
			got, err := f.approve(f.signers[2], r.proposal)
			voteErrs[i], statuses[i] = err, got.Status
		}()
		go func() {
			defer wg.Done()
			repayErrs[i] = f.recordRepayment(r.loanID, r.tx, 100_000)
		}()
	}
	wg.Wait()

	for i, r := range all {
		if voteErrs[i] != nil {
			t.Errorf("round %d: the vote failed: %v", i, voteErrs[i])
		}
		switch l := f.loanOf(r.loanID); l.Status {
		case loans.WrittenOff:
			if statuses[i] != proposals.Confirmed || l.RepaidZat != 0 {
				t.Errorf("round %d: loan written off with proposal %s and repaid %d", i, statuses[i], l.RepaidZat)
			}
			wantCode(t, repayErrs[i], "repayment_exceeds_outstanding")
		case loans.Repaid:
			if statuses[i] != proposals.Cancelled || repayErrs[i] != nil || l.WrittenOffZat != 0 {
				t.Errorf("round %d: loan repaid with proposal %s, repayment err %v", i, statuses[i], repayErrs[i])
			}
		default:
			t.Errorf("round %d: loan ended as %s", i, l.Status)
		}
		if got := f.balance(ledgerdomain.LoanAccount(r.loanID)); got != 0 {
			t.Errorf("round %d: receivable = %d, want 0", i, got)
		}
	}
	f.wantZeroSum()
}

// Срок возврата допустим только у займа, должен быть в будущем и доходит до заявки и её исполнителя.
func TestLoanDueDateRules(t *testing.T) {
	f := newFixture(t, 1_000_000)
	borrower := f.memberOf(f.signers[1])
	loanTerms := func(due *time.Time) proposals.Terms {
		return proposals.Terms{Kind: proposals.KindLoan, AmountZat: 10_000, MaxFeeZat: 1_000, Recipient: recipient, Purpose: "Заём", BorrowerMemberID: &borrower, DueAt: due}
	}
	past, now, future := time.Now().Add(-time.Hour), time.Now(), time.Now().Add(48*time.Hour).UTC().Truncate(time.Microsecond)

	for name, due := range map[string]*time.Time{"in the past": &past, "now": &now} {
		_, err := f.createTerms(f.owner, loanTerms(due))
		if err == nil {
			t.Errorf("due date %s accepted", name)
			continue
		}
		wantCode(t, err, "validation_failed")
	}
	spend := proposals.Terms{AmountZat: 1_000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Расход", DueAt: &future}
	_, err := f.createTerms(f.owner, spend)
	wantCode(t, err, "validation_failed")
	reimbursement := proposals.Terms{Kind: proposals.KindReimbursement, AmountZat: 1_000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Чек", DueAt: &future}
	_, err = f.createTerms(f.owner, reimbursement)
	wantCode(t, err, "validation_failed")

	p := f.mustCreateTerms(f.owner, loanTerms(&future))
	if p.DueAt == nil || !p.DueAt.Equal(future) {
		t.Fatalf("created due date = %v, want %v", p.DueAt, future)
	}
	if got := f.get(p); got.DueAt == nil || !got.DueAt.Equal(future) {
		t.Errorf("stored due date = %v", got.DueAt)
	}
	page, err := f.svc.Proposals.List(ctx, f.owner, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].DueAt == nil || !page.Items[0].DueAt.Equal(future) {
		t.Errorf("listed due date = %+v, err %v", page.Items, err)
	}
	// Исполнитель платежа получает срок вместе с условиями заём.
	if pay, err := f.svc.Proposals.Payment(ctx, p.ID); err != nil || pay.DueAt == nil || !pay.DueAt.Equal(future) || pay.Kind != proposals.KindLoan {
		t.Errorf("payment = %+v, err %v", pay, err)
	}
	// Заём без срока остаётся без срока, а правка суммы срок не трогает.
	open := f.mustCreateTerms(f.owner, loanTerms(nil))
	if open.DueAt != nil {
		t.Errorf("a loan proposal without a due date got %v", open.DueAt)
	}
	amount := int64(20_000)
	if got, err := f.svc.Proposals.Update(ctx, f.owner, p.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount}); err != nil || got.DueAt == nil || !got.DueAt.Equal(future) {
		t.Errorf("due date after an update = %+v, err %v", got.DueAt, err)
	}
}

// База не даёт записать заявку с полями чужого вида: loan_id только у списания, due_at только у займа,
// ссылка на заём своего фонда, одно голосование о списании на заём.
func TestDatabaseEnforcesWriteOffAndDueDateFields(t *testing.T) {
	f := newFixture(t, 0)
	author, other := f.memberOf(f.owner), f.memberOf(f.signers[1])
	loanID := f.newLoan(other, 100_000)
	otherLoan := f.newLoan(other, 50_000)
	foreign, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Другой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	var foreignMember uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1", foreign.ID).Scan(&foreignMember); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour)
	insert := func(fundID, authorID uuid.UUID, kind, status string, fee int64, recipient string, loan *uuid.UUID, dueAt *time.Time, borrower, payee, pot *uuid.UUID, direction *string) error {
		_, err := f.svc.DB.Pool().Exec(ctx, `INSERT INTO proposals
			(fund_id, author_member_id, kind, status, amount_zat, max_fee_zat, recipient, purpose, expires_at,
			 loan_id, due_at, borrower_member_id, payee_member_id, pot_id, direction)
			VALUES ($1, $2, $3, $4, 1000, $5, $6, 'x', now() + interval '1 hour', $7, $8, $9, $10, $11, $12)`,
			fundID, authorID, kind, status, fee, recipient, loan, dueAt, borrower, payee, pot, direction)
		return err
	}
	writeOff := func(loan *uuid.UUID, status string) error {
		return insert(f.fundID, author, "loan_writeoff", status, 0, "", loan, nil, nil, nil, nil, nil)
	}

	for name, err := range map[string]error{
		"write-off":             writeOff(&loanID, "voting"),
		"loan with a due date":  insert(f.fundID, author, "loan", "voting", 10, "addr", nil, &due, &other, nil, nil, nil),
		"loan without due date": insert(f.fundID, author, "loan", "voting", 10, "addr", nil, nil, &other, nil, nil, nil),
		"write-off of another loan while the first is cancelled": writeOff(&otherLoan, "cancelled"),
	} {
		if err != nil {
			t.Errorf("%s: valid row refused: %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"write-off without a loan":          writeOff(nil, "voting"),
		"write-off of an unknown loan":      writeOff(new(uuid.New()), "voting"),
		"write-off with a recipient":        insert(f.fundID, author, "loan_writeoff", "voting", 0, "addr", &otherLoan, nil, nil, nil, nil, nil),
		"write-off with a fee":              insert(f.fundID, author, "loan_writeoff", "voting", 5, "", &otherLoan, nil, nil, nil, nil, nil),
		"write-off with a due date":         insert(f.fundID, author, "loan_writeoff", "voting", 0, "", &otherLoan, &due, nil, nil, nil, nil),
		"write-off with a borrower":         insert(f.fundID, author, "loan_writeoff", "voting", 0, "", &otherLoan, nil, &other, nil, nil, nil),
		"write-off with a pot":              insert(f.fundID, author, "loan_writeoff", "voting", 0, "", &otherLoan, nil, nil, nil, &loanID, nil),
		"spend with a loan":                 insert(f.fundID, author, "spend", "voting", 10, "addr", &loanID, nil, nil, nil, nil, nil),
		"spend with a due date":             insert(f.fundID, author, "spend", "voting", 10, "addr", nil, &due, nil, nil, nil, nil),
		"loan with a loan reference":        insert(f.fundID, author, "loan", "voting", 10, "addr", &loanID, nil, &other, nil, nil, nil),
		"reimbursement with a due date":     insert(f.fundID, author, "reimbursement", "voting", 10, "addr", nil, &due, nil, &author, nil, nil),
		"pot transfer with a loan":          insert(f.fundID, author, "pot_transfer", "voting", 0, "", &loanID, nil, nil, nil, &loanID, new("to_pot")),
		"a second open write-off per loan":  writeOff(&loanID, "voting"),
		"write-off of a loan of other fund": insert(foreign.ID, foreignMember, "loan_writeoff", "voting", 0, "", &loanID, nil, nil, nil, nil, nil),
	} {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || (pgErr.Code != "23514" && pgErr.Code != "23503" && pgErr.Code != "23505") {
			t.Errorf("%s: err = %v, want a check, foreign key or unique violation", name, err)
		}
	}
}
