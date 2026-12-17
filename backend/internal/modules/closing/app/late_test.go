package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
)

// Пополнение пришло между созданием выплаты и подтверждением: выплата завершена, но делить есть что,
// поэтому фонд остаётся в closing, и владелец создаёт вторую выплату из нового остатка.
func TestDepositDuringPayoutKeepsFundClosingUntilSecondPayout(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)
	first := f.approve(f.mustPayout(maxFee))
	txid := f.broadcast(first)

	f.deposit(alice, 200_000)
	f.confirmChain(first, txid)
	if f.fundStatus() != "closing" || len(f.events("fund.closed")) != 0 {
		t.Fatalf("fund status = %s after a payout with a late deposit, want closing", f.fundStatus())
	}
	// Остаток: 10 000 неиспользованной комиссии и новое пополнение.
	f.wantBooks(210_000, 0, -1_100_000+880_000, actualFee)
	wantBlockers(t, f.closingView().Blockers)

	second := f.mustPayout(maxFee)
	if second.ID == first.ID || second.AmountZat != 210_000-maxFee || sumOutputs(second.Outputs) != second.AmountZat {
		t.Fatalf("second payout = %+v", second)
	}
	second = f.approve(second)
	f.confirmChain(second, f.broadcast(second))
	eventually(t, "fund to be closed", func() bool { return f.fundStatus() == "closed" })
	if closed := f.events("fund.closed"); len(closed) != 1 || closed[0].Data["payout_proposal_id"] != second.ID.String() {
		t.Errorf("fund.closed events = %+v, want one for the second payout", closed)
	}
	if got := f.balance(ledgerdomain.AccAvailable); got != 10_000 {
		t.Errorf("dust left in the fund = %d, want 10000", got)
	}
}

// Пополнение, которое ещё не подтверждено, откладывает закрытие без выплаты.
func TestPendingDepositDelaysImmediateClose(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	tx := fmt.Sprintf("%064x", 77)
	if err := f.fake.SimulateDeposit(ctx, f.fundID.String(), f.deposits[owner], tx, 10_000); err != nil {
		t.Fatal(err)
	}
	eventually(t, "pending deposit to be recorded", func() bool {
		return f.count("SELECT count(*) FROM chain_transactions WHERE fund_id = $1 AND status = 'pending'", f.fundID) == 1
	})

	if view := f.start(); view.Status != "closing" {
		t.Fatalf("status with a pending deposit = %s, want closing", view.Status)
	}
	if view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID); err != nil || view.Status != "closing" {
		t.Fatalf("repeated start with a pending deposit: %+v, %v", view, err)
	}

	if err := f.fake.SimulateDepositConfirmed(ctx, f.fundID.String(), f.deposits[owner], tx, 10_000, 3); err != nil {
		t.Fatal(err)
	}
	eventually(t, "deposit to reach the ledger", func() bool { return f.balance(ledgerdomain.AccAvailable) == 10_000 })
	view, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	if err != nil || view.Status != "closed" {
		t.Fatalf("start after the deposit confirmed: %+v, %v", view, err)
	}
	f.wantClosedWithoutPayout(true)
	f.wantBooks(10_000, 0, -10_000, 0)
}

// Новые адреса пополнения закрывающийся и закрытый фонд не выдаёт, а на уже выданный деньги всё ещё зачисляются.
func TestDepositAddressIsRefusedWhileClosing(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	f.start()
	if address, err := f.svc.Wallet.DepositAddress(ctx, f.users[owner], f.fundID); address != "" {
		t.Errorf("address = %q, err %v", address, err)
	} else {
		wantCode(t, err, "fund_state_conflict")
	}
	f.deposit(alice, 5_000) // уже известный адрес
	f.exec("UPDATE funds SET status = 'closed' WHERE id = $1", f.fundID)
	_, err := f.svc.Wallet.DepositAddress(ctx, f.users[alice], f.fundID)
	wantCode(t, err, "fund_state_conflict")
	f.deposit(alice, 5_000) // пополнение после закрытия зачисляется и остаётся пылью
	f.wantBooks(110_000, 0, -110_000, 0)
}

// Закрытие по расписанию доводится до конца без человека: заявка в полёте вернула одну пыль.
func TestScheduledClosingFinishesWhenInFlightProposalLeavesDust(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	p := f.approve(f.mustSpend(80_000)) // свободно 5 000
	f.endNow(1)

	f.startDue()
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status = %s, want closing: a proposal is in flight", f.fundStatus())
	}
	f.startDue()
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status = %s while the proposal is still in flight", f.fundStatus())
	}

	f.confirmChain(p, f.broadcast(p)) // свободно 10 000: пыль
	f.startDue()
	f.wantClosedWithoutPayout(false)
	if n := f.count("SELECT count(*) FROM scheduled_closings"); n != 0 {
		t.Errorf("scheduled closing marks left = %d", n)
	}
}

// Фонд, закрытие которого начал владелец, по расписанию не закрывается: там решает человек.
func TestScheduledJobDoesNotCloseOwnerStartedFund(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	p := f.approve(f.mustSpend(80_000))
	f.start()
	f.endNow(1)
	f.confirmChain(p, f.broadcast(p))
	f.startDue()
	if f.fundStatus() != "closing" {
		t.Errorf("fund status = %s, want closing", f.fundStatus())
	}
}

// Заблокированный фонд при очередном запуске не берёт блокировку строки фонда: причина уже в аудите.
func TestScheduledJobDoesNotLockFundsThatCannotProgress(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	f.openPot("Билеты")
	f.endNow(1)
	f.startDue() // пишет причину в аудит под блокировкой

	holdLock := func(fundID uuid.UUID) func() {
		tx, err := f.svc.DB.Pool().Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM funds WHERE id = $1 FOR UPDATE", fundID); err != nil {
			t.Fatal(err)
		}
		return func() { _ = tx.Rollback(ctx) }
	}
	runStartDue := func(label string) {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := f.svc.Closing.StartDue(short); err != nil {
			t.Errorf("%s: StartDue waited for the fund lock: %v", label, err)
		}
	}

	release := holdLock(f.fundID)
	runStartDue("blocked fund")
	release()
	if n := len(f.audit("fund.closing_blocked")); n != 1 {
		t.Errorf("closing_blocked audit entries = %d, want 1", n)
	}

	// Фонд, закрытие которого начато по расписанию, но платить ещё есть что, тоже не блокируется.
	f.exec("UPDATE pots SET status = 'closed', closed_at = now() WHERE fund_id = $1", f.fundID)
	f.startDue()
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status = %s, want closing", f.fundStatus())
	}
	release = holdLock(f.fundID)
	runStartDue("closing fund with a payable pool")
	release()
}
