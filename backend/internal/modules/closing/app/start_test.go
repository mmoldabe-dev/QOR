package app_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
)

// insertLoan создаёт заём заёмщику bob напрямую: активный с остатком долга или погашенный.
func (f *fixture) insertLoan(repaid bool) uuid.UUID {
	f.t.Helper()
	var proposalID, loanID uuid.UUID
	err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, kind, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'spend', 'confirmed', 100000, 10000, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`,
		f.fundID, f.members[owner]).Scan(&proposalID)
	if err != nil {
		f.t.Fatal(err)
	}
	status, paid := "active", 0
	if repaid {
		status, paid = "repaid", 100000
	}
	err = f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat, repaid_zat, status)
		VALUES ($1, $2, $3, 100000, $4, $5) RETURNING id`, f.fundID, proposalID, f.members[bob], paid, status).Scan(&loanID)
	if err != nil {
		f.t.Fatal(err)
	}
	return loanID
}

func (f *fixture) insertGuarantee(loanID uuid.UUID) {
	f.t.Helper()
	f.exec(`INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat) VALUES ($1, $2, $3, 1000)`, loanID, f.fundID, f.members[alice])
}

func (f *fixture) startErr() error {
	_, err := f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
	return err
}

// Каждое препятствие проверяется отдельно: остальные условия выполнены, фонд остаётся active и ничего не пишет.
func TestStartIsBlockedByEachPrecondition(t *testing.T) {
	untouched := func(f *fixture, step string) {
		t.Helper()
		if status := f.fundStatus(); status != "active" {
			t.Errorf("%s: fund status = %s, want active", step, status)
		}
		if n := len(f.events("fund.closing")); n != 0 {
			t.Errorf("%s: %d fund.closing events", step, n)
		}
		if n := len(f.audit("fund.closing")); n != 0 {
			t.Errorf("%s: %d fund.closing audit entries", step, n)
		}
	}

	t.Run("open pot", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.openPot("Билеты")
		wantBlockedBy(t, f.startErr(), closing.PotsNotEmpty)
		untouched(f, "open pot")
		wantBlockers(t, f.closingView().Blockers, closing.PotsNotEmpty)
	})

	t.Run("pot with money", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, 50_000)
		pot := f.openPot("Билеты")
		if err := f.svc.Ledger.Transfer(ctx, f.fundID, "to-pot", ledgerdomain.AccAvailable, ledgerdomain.PotAccount(pot), 10_000); err != nil {
			t.Fatal(err)
		}
		wantBlockedBy(t, f.startErr(), closing.PotsNotEmpty)
		// Деньги вернулись, но копилка не закрыта: препятствие остаётся.
		if err := f.svc.Ledger.Transfer(ctx, f.fundID, "from-pot", ledgerdomain.PotAccount(pot), ledgerdomain.AccAvailable, 10_000); err != nil {
			t.Fatal(err)
		}
		wantBlockedBy(t, f.startErr(), closing.PotsNotEmpty)
		untouched(f, "pot with money")
	})

	t.Run("outstanding loan", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.insertLoan(false)
		wantBlockedBy(t, f.startErr(), closing.LoansOutstanding)
		untouched(f, "outstanding loan")
		wantBlockers(t, f.closingView().Blockers, closing.LoansOutstanding)
	})

	t.Run("active guarantee", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.insertGuarantee(f.insertLoan(true))
		wantBlockedBy(t, f.startErr(), closing.GuaranteesActive)
		untouched(f, "active guarantee")
		wantBlockers(t, f.closingView().Blockers, closing.GuaranteesActive)
	})

	t.Run("all at once", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.openPot("Билеты")
		f.insertGuarantee(f.insertLoan(false))
		wantBlockedBy(t, f.startErr(), closing.LoansOutstanding, closing.PotsNotEmpty, closing.GuaranteesActive)
		wantBlockers(t, f.closingView().Blockers, closing.LoansOutstanding, closing.PotsNotEmpty, closing.GuaranteesActive)
	})

	t.Run("repaid loan and closed empty pot do not block", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		pot := f.openPot("Билеты")
		if _, err := f.svc.Pots.Close(ctx, f.users[owner], pot); err != nil {
			t.Fatal(err)
		}
		f.insertLoan(true)
		f.deposit(owner, 100_000)
		view := f.start()
		// Закрытие началось; выплате пока мешает только отсутствие адреса.
		if view.Status != "closing" {
			t.Errorf("view = %+v", view)
		}
		wantBlockers(t, view.Blockers, closing.PayoutAddressMissing)
	})
}

func TestStartRequiresTemporaryFundOwnerAndActiveStatus(t *testing.T) {
	for _, fundType := range []fundsdomain.Type{fundsdomain.Permanent, fundsdomain.Family} {
		f := newFixture(t, fundType)
		wantCode(t, f.startErr(), "closing_not_allowed")
		if f.fundStatus() != "active" {
			t.Errorf("%s fund changed status", fundType)
		}
	}

	f := newFixture(t, fundsdomain.Temporary)
	stranger := f.user("stranger")
	_, err := f.svc.Closing.Start(ctx, f.users[alice], f.fundID)
	wantCode(t, err, "forbidden")
	_, err = f.svc.Closing.Start(ctx, stranger, f.fundID)
	wantCode(t, err, "not_found")
	_, err = f.svc.Closing.Start(ctx, f.users[owner], uuid.New())
	wantCode(t, err, "not_found")
	if f.fundStatus() != "active" {
		t.Fatal("a rejected start changed the fund")
	}

	// Фонд ещё без ключа: закрывать нечего.
	f.exec("UPDATE funds SET status = 'keygen' WHERE id = $1", f.fundID)
	wantCode(t, f.startErr(), "fund_state_conflict")
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", f.fundID)

	f.deposit(owner, 100_000)
	f.start()
	// Повторное начало закрытия идемпотентно: есть что платить, фонд остаётся в closing, ничего не пишется заново.
	if err := f.startErr(); err != nil {
		t.Errorf("repeated start: %v", err)
	}
	if n, m := len(f.events("fund.closing")), len(f.audit("fund.closing")); n != 1 || m != 1 {
		t.Errorf("fund.closing events = %d, audit entries = %d, want 1 and 1", n, m)
	}
	if f.fundStatus() != "closing" {
		t.Errorf("fund status = %s, want closing", f.fundStatus())
	}
	// Закрытому фонду закрытие уже не начать.
	f.exec("UPDATE funds SET status = 'closed' WHERE id = $1", f.fundID)
	wantCode(t, f.startErr(), "fund_state_conflict")
}

func TestStartCancelsOpenProposalsAndPublishes(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	voting := f.mustSpend(10_000)
	waiting := f.mustSpend(500_000) // больше остатка: ждёт денег
	if _, err := f.vote(owner, waiting, proposals.Approve); err != nil {
		t.Fatal(err)
	}
	if got, err := f.vote(alice, waiting, proposals.Approve); err != nil || got.Status != proposals.InsufficientFunds {
		t.Fatalf("waiting proposal = %+v, err %v", got.Status, err)
	}
	var transitions []proposals.Status
	var mu sync.Mutex
	f.svc.Proposals.OnTransition = func(s proposals.Status) {
		mu.Lock()
		transitions = append(transitions, s)
		mu.Unlock()
	}

	view := f.start()
	if view.Status != "closing" || f.fundStatus() != "closing" {
		t.Fatalf("status after start = %s / %s", view.Status, f.fundStatus())
	}
	for _, p := range []proposals.Proposal{voting, waiting} {
		if got := f.get(p); got.Status != proposals.Cancelled {
			t.Errorf("proposal %s status = %s, want cancelled", p.ID, got.Status)
		}
	}
	// Отмена системная: в журнале нет пользователя, причина названа; событие то же, что у обычной отмены.
	cancelled := f.audit("proposal.cancelled")
	if len(cancelled) != 2 {
		t.Fatalf("proposal.cancelled audit entries = %d, want 2", len(cancelled))
	}
	for _, e := range cancelled {
		if e.Actor != nil || !strings.Contains(e.Payload, `"reason":"fund_closing"`) {
			t.Errorf("cancel audit = %+v", e)
		}
	}
	if n := len(f.events("proposal.cancelled")); n != 2 {
		t.Errorf("proposal.cancelled events = %d, want 2", n)
	}
	mu.Lock()
	if len(transitions) != 2 || transitions[0] != proposals.Cancelled {
		t.Errorf("metric transitions = %v, want two cancellations", transitions)
	}
	mu.Unlock()

	closed := f.events("fund.closing")
	if len(closed) != 1 || closed[0].Data["initiated_by"] != "owner" || len(closed[0].MemberIDs) != 0 || len(closed[0].Data) != 1 {
		t.Errorf("fund.closing events = %+v", closed)
	}
	entries := f.audit("fund.closing")
	if len(entries) != 1 || entries[0].Actor == nil || *entries[0].Actor != f.users[owner] {
		t.Errorf("fund.closing audit = %+v", entries)
	}
	// Деньги и учёт не тронуты: резервов не было.
	f.wantBooks(100_000, 0, -100_000, 0)
}

// Закрывающийся фонд не принимает новых заявок, голосов за обычные заявки и вообще никаких изменений денег и состава.
func TestClosingFundRejectsNewWork(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 100_000)
	f.start()
	assertFrozen(t, f, "closing")
}

// assertFrozen проверяет, что фонд отвергает все изменения денег, заявок и состава; чтение работает.
func assertFrozen(t *testing.T, f *fixture, status string) {
	t.Helper()
	// Голос за обычную заявку отвергается, даже если она осталась открытой (гонка с началом закрытия исключена блокировкой,
	// строка нужна, чтобы проверить сам запрет).
	var orphan uuid.UUID
	err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
		VALUES ($1, $2, 'voting', 1000, 100, 'utest1recipient', 'Осталась', now() + interval '1 hour') RETURNING id`, f.fundID, f.members[owner]).Scan(&orphan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Proposals.Vote(ctx, f.users[alice], orphan, proposalsapp.VoteInput{Version: 1, Decision: proposals.Approve, Commitment: []byte("orphan-commitment")}); err != nil {
		wantCode(t, err, "fund_state_conflict")
	} else {
		t.Error("a vote on a non-closing proposal was accepted")
	}

	_, err = f.spend(1_000)
	wantCode(t, err, "fund_state_conflict")
	_, err = f.svc.Pots.Create(ctx, f.users[owner], f.fundID, potsapp.CreateInput{Name: "Новая"})
	wantCode(t, err, "fund_state_conflict")
	name := "Другое имя"
	_, err = f.svc.Funds.Update(ctx, f.users[owner], f.fundID, fundsapp.UpdateInput{Name: &name})
	wantCode(t, err, "fund_conflict")
	_, err = f.svc.Members.CreateInvite(ctx, f.users[owner], f.fundID, membership.MemberRole, "late-invite")
	wantCode(t, err, "fund_conflict")
	_, err = f.svc.Members.UpdateRole(ctx, f.users[owner], f.fundID, f.members[bob], membership.Admin)
	wantCode(t, err, "fund_conflict")

	// Чтение работает.
	if fund, err := f.svc.Funds.Get(ctx, f.users[alice], f.fundID); err != nil || fund.Status != status {
		t.Errorf("fund = %+v, err %v", fund, err)
	}
	if page, err := f.svc.Proposals.List(ctx, f.users[alice], f.fundID, nil, 50); err != nil || len(page.Items) == 0 {
		t.Errorf("proposal list = %d items, err %v", len(page.Items), err)
	}
	if view, err := f.svc.Closing.Get(ctx, f.users[alice], f.fundID); err != nil || view.Status != status {
		t.Errorf("closing view = %+v, err %v", view, err)
	}
}

// Заявки в полёте (одобрены, подписываются, отправлены) доводятся до конца и при закрытии.
func TestInFlightProposalsFinishDuringClosing(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 1_000_000)
	p := f.approve(f.mustSpend(100_000))
	f.wantBooks(1_000_000-115_000, 115_000, -1_000_000, 0)

	view := f.start() // заявка в полёте закрытию не мешает
	if view.Status != "closing" {
		t.Fatalf("status = %s", view.Status)
	}
	if got := f.get(p); got.Status != proposals.Approved {
		t.Fatalf("in-flight proposal status after start = %s, want approved", got.Status)
	}
	// Пока заявка в полёте, выплату создать нельзя.
	wantBlockers(t, f.closingView().Blockers, closing.ProposalsInFlight, closing.PayoutAddressMissing)
	f.addressesExcept()
	_, err := f.payout(maxFee)
	wantBlockedBy(t, err, closing.ProposalsInFlight)

	txid := f.broadcast(p)
	f.confirmChain(p, txid)
	// Платёж и комиссия списаны, неиспользованный остаток комиссии вернулся; фонд остаётся в closing.
	f.wantBooks(1_000_000-100_000-actualFee, 0, -1_000_000+100_000, actualFee)
	if f.fundStatus() != "closing" {
		t.Errorf("fund status = %s, want closing", f.fundStatus())
	}
	wantBlockers(t, f.closingView().Blockers)
}

// Гонка начала закрытия и создания заявок: после начала открытых заявок не остаётся, фонд ровно один раз closing.
func TestConcurrentStartAndProposalCreation(t *testing.T) {
	for round := range 3 {
		t.Run(fmt.Sprint("round ", round), func(t *testing.T) {
			f := newFixture(t, fundsdomain.Temporary)
			f.deposit(owner, 100_000)

			const creators = 8
			var wg sync.WaitGroup
			errs := make([]error, creators)
			startErrs := make([]error, 2)
			gate := make(chan struct{})
			for i := range creators {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-gate
					_, errs[i] = f.spend(int64(1_000 + i))
				}()
			}
			for i := range startErrs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-gate
					_, startErrs[i] = f.svc.Closing.Start(ctx, f.users[owner], f.fundID)
				}()
			}
			close(gate)
			wg.Wait()

			// Оба начала проходят: победитель начинает закрытие, второй повторяет его идемпотентно.
			for _, err := range startErrs {
				if err != nil {
					t.Errorf("start: %v", err)
				}
			}
			for _, err := range errs {
				if err != nil {
					wantCode(t, err, "fund_state_conflict")
				}
			}
			if n := f.count("SELECT count(*) FROM proposals WHERE fund_id = $1 AND status IN ('voting', 'insufficient_funds')", f.fundID); n != 0 {
				t.Errorf("%d proposals are still open after closing started", n)
			}
			if got, want := f.count("SELECT count(*) FROM proposals WHERE fund_id = $1 AND status = 'cancelled'", f.fundID), countOK(errs); got != want {
				t.Errorf("cancelled proposals = %d, want %d (every created proposal)", got, want)
			}
			if n := len(f.events("fund.closing")); n != 1 {
				t.Errorf("fund.closing events = %d, want 1", n)
			}
		})
	}
}

func countOK(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}
