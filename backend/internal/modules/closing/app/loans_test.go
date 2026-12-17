package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	loans "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// loanProposal создаёт заявку на заём участнику bob.
func (f *fixture) loanProposal(amount int64) proposals.Proposal {
	f.t.Helper()
	borrower := f.members[bob]
	p, err := f.svc.Proposals.Create(ctx, f.users[owner], f.fundID, proposalsapp.CreateInput{
		Terms: proposals.Terms{
			Kind: proposals.KindLoan, AmountZat: amount, MaxFeeZat: 15_000, Recipient: "utest1borrower", BorrowerMemberID: &borrower, Purpose: "Заём",
		},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) loanOf(p proposals.Proposal) uuid.UUID {
	f.t.Helper()
	ids, err := f.svc.Loans.LoanIDs(ctx, []uuid.UUID{p.ID})
	if err != nil || ids[p.ID] == uuid.Nil {
		f.t.Fatalf("loan of proposal %s: %v, %v", p.ID, ids, err)
	}
	return ids[p.ID]
}

// slipLoan выдаёт заём в обход заявки: так выглядит заём, ставший активным уже после начала закрытия.
func (f *fixture) slipLoan(principal int64) uuid.UUID {
	f.t.Helper()
	var proposalID uuid.UUID
	err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, kind, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'spend', 'confirmed', $3, 15000, 'utest1borrower', 'Заём', now() + interval '1 hour') RETURNING id`,
		f.fundID, f.members[owner], principal).Scan(&proposalID)
	if err != nil {
		f.t.Fatal(err)
	}
	reserved := principal + 15_000
	if err := f.svc.Ledger.Reserve(ctx, f.fundID, "proposal:"+proposalID.String()+":reserve", ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(reserved)); err != nil {
		f.t.Fatal(err)
	}
	err = f.svc.DB.Do(ctx, func(ctx context.Context) error {
		return f.svc.Loans.Disburse(ctx, loansapp.DisburseInput{
			FundID: f.fundID, ProposalID: proposalID, BorrowerMemberID: f.members[bob], SourceAccount: ledgerdomain.AccAvailable,
			ReservedZat: reserved, AmountZat: principal, FeeZat: 5_000,
		})
	})
	if err != nil {
		f.t.Fatal(err)
	}
	ids, err := f.svc.Loans.LoanIDs(ctx, []uuid.UUID{proposalID})
	if err != nil || ids[proposalID] == uuid.Nil {
		f.t.Fatalf("loan of proposal %s: %v, %v", proposalID, ids, err)
	}
	return ids[proposalID]
}

func (f *fixture) loan(id uuid.UUID) loans.Loan {
	f.t.Helper()
	l, err := f.svc.Loans.Get(ctx, f.users[owner], id)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

func (f *fixture) repay(loanID uuid.UUID, amount int64) {
	f.t.Helper()
	tx := f.deposit(bob, amount)
	if _, err := f.svc.Loans.RecordRepayment(ctx, f.users[owner], loanID, loansapp.RepaymentInput{TxID: tx, AmountZat: amount}); err != nil {
		f.t.Fatal(err)
	}
}

// Заём в полёте (одобрен, подписывается, отправлен) считается займом с остатком: после подтверждения он стал бы
// активным, а закрывающийся фонд не принимает новых заявок. Заявка на голосовании не мешает: закрытие её отменяет.
func TestInFlightLoanBlocksStart(t *testing.T) {
	t.Run("voting loan is cancelled", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, 600_000)
		voting := f.loanProposal(100_000)
		f.start()
		if got := f.get(voting); got.Status != proposals.Cancelled {
			t.Errorf("voting loan status = %s, want cancelled", got.Status)
		}
	})

	t.Run("approved, signing and broadcast loan blocks until it is repaid", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, 600_000)
		p := f.approve(f.loanProposal(100_000))

		blocked := func(stage string) {
			t.Helper()
			wantBlockedBy(t, f.startErr(), closing.LoansOutstanding)
			wantBlockers(t, f.closingView().Blockers, closing.LoansOutstanding)
			if f.fundStatus() != "active" || len(f.events("fund.closing")) != 0 {
				t.Errorf("%s: a blocked start changed the fund (%s)", stage, f.fundStatus())
			}
		}
		blocked("approved")
		f.process()
		if f.get(p).Status != proposals.Signing {
			t.Fatalf("status = %s, want signing", f.get(p).Status)
		}
		blocked("signing")

		// Плановое закрытие ждёт так же и пишет причину в аудит один раз.
		f.endNow(1)
		f.startDue()
		f.startDue()
		if entries := f.audit("fund.closing_blocked"); len(entries) != 1 || !strings.Contains(entries[0].Payload, `"blockers":["loans_outstanding"]`) {
			t.Errorf("closing_blocked audit = %+v", entries)
		}
		if f.fundStatus() != "active" {
			t.Fatalf("scheduled start closed a fund with a loan in flight: %s", f.fundStatus())
		}

		for _, user := range []int{owner, alice} {
			got := f.get(p)
			if _, err := f.svc.Signing.SubmitShare(ctx, f.users[user], *got.Signing.SessionID, []byte{byte(user), 1, 2, 3}); err != nil {
				t.Fatal(err)
			}
		}
		f.process()
		if f.get(p).Status != proposals.Broadcast {
			t.Fatalf("status = %s, want broadcast", f.get(p).Status)
		}
		blocked("broadcast")

		// Сеть подтвердила: заём активен и мешает как заём с остатком, пока заёмщик его не вернул.
		f.confirmChain(p, *f.get(p).Signing.Txid)
		loanID := f.loanOf(p)
		blocked("confirmed")
		f.repay(loanID, 100_000)
		if f.loan(loanID).Status != loans.Repaid {
			t.Fatalf("loan status = %s, want repaid", f.loan(loanID).Status)
		}
		if view := f.start(); view.Status != "closing" {
			t.Errorf("status after the repayment = %s, want closing", view.Status)
		}
	})
}

// Страховка на случай займа, ставшего активным в закрывающемся фонде: списание долга и возврат работают, всё остальное закрыто.
func TestLoanWriteOffAndRepaymentWorkWhileClosing(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 600_000)
	f.deposit(alice, 300_000)
	f.start()
	loanID := f.slipLoan(100_000)
	f.addressesExcept(bob)

	wantBlockers(t, f.closingView().Blockers, closing.LoansOutstanding)
	_, err := f.payout(maxFee)
	wantBlockedBy(t, err, closing.LoansOutstanding)

	// Остальные заявки в закрывающемся фонде по-прежнему отвергаются.
	_, err = f.spend(1_000)
	wantCode(t, err, "fund_state_conflict")
	borrower, pot := f.members[bob], uuid.New()
	for name, terms := range map[string]proposals.Terms{
		"loan":          {Kind: proposals.KindLoan, AmountZat: 1_000, MaxFeeZat: 100, Recipient: "utest1x", BorrowerMemberID: &borrower, Purpose: "Заём"},
		"reimbursement": {Kind: proposals.KindReimbursement, AmountZat: 1_000, MaxFeeZat: 100, Recipient: "utest1x", Purpose: "Возмещение"},
		"pot_transfer":  {Kind: proposals.KindPotTransfer, AmountZat: 1_000, PotID: &pot, Direction: proposals.ToPot, Purpose: "В копилку"},
	} {
		_, err := f.svc.Proposals.Create(ctx, f.users[owner], f.fundID, proposalsapp.CreateInput{Terms: terms, ExpiresAt: time.Now().Add(time.Hour)})
		if err == nil {
			t.Errorf("%s was accepted in a closing fund", name)
			continue
		}
		wantCode(t, err, "fund_state_conflict")
	}

	// Возврат займа работает.
	f.repay(loanID, 40_000)
	if l := f.loan(loanID); l.Outstanding() != 60_000 || l.Status != loans.Active {
		t.Fatalf("loan after the repayment = %+v", l)
	}

	// Списание остатка: создаётся и голосуется как обычно, при пороге заём списан сразу.
	writeOff, err := f.svc.Proposals.Create(ctx, f.users[owner], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{Kind: proposals.KindLoanWriteOff, LoanID: &loanID, AmountZat: 60_000, Purpose: "Безнадёжный долг"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("write-off in a closing fund: %v", err)
	}
	purpose := "Другое назначение"
	_, err = f.svc.Proposals.Update(ctx, f.users[owner], writeOff.ID, proposalsapp.UpdateInput{Version: writeOff.Version, Purpose: &purpose})
	wantCode(t, err, "fund_state_conflict")
	if got, err := f.vote(owner, writeOff, proposals.Approve); err != nil || got.Status != proposals.Voting {
		t.Fatalf("first vote: %v, %v", got.Status, err)
	}
	got, err := f.vote(alice, f.get(writeOff), proposals.Approve)
	if err != nil || got.Status != proposals.Confirmed {
		t.Fatalf("second vote: %v, %v", got.Status, err)
	}
	if l := f.loan(loanID); l.Status != loans.WrittenOff || l.Outstanding() != 0 {
		t.Fatalf("loan after the write-off = %+v", l)
	}

	// Заём снят: выплата создаётся и использует весь свободный остаток.
	wantBlockers(t, f.closingView().Blockers)
	p := f.mustPayout(maxFee)
	if p.AmountZat+maxFee != f.balance(ledgerdomain.AccAvailable) || sumOutputs(p.Outputs) != p.AmountZat {
		t.Errorf("payout = %+v, available %d", p, f.balance(ledgerdomain.AccAvailable))
	}
}
