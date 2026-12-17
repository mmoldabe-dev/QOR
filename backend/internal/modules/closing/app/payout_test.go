package app_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	closingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	closing "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/domain"
	fundsdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	signing "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// funded создаёт фонд, в котором owner внёс 600 000, alice 300 000, а bob ничего, и начинает закрытие.
func fundedClosing(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 600_000)
	f.deposit(alice, 300_000)
	f.start()
	return f
}

func outputOf(p proposals.Proposal, member uuid.UUID) (proposals.Output, bool) {
	for _, o := range p.Outputs {
		if o.MemberID == member {
			return o, true
		}
	}
	return proposals.Output{}, false
}

func sumOutputs(outputs []proposals.Output) (total int64) {
	for _, o := range outputs {
		total += o.AmountZat
	}
	return total
}

func TestClosingViewPreviewsPayouts(t *testing.T) {
	f := fundedClosing(t)
	view := f.closingView()
	// Расчёт при комиссии по умолчанию: три участника, 25 000. Делится 900 000 - 25 000 = 875 000.
	if view.Status != "closing" || view.PoolZat != 900_000 || view.MaxFeeZat != 25_000 {
		t.Fatalf("view = %+v", view)
	}
	wantBlockers(t, view.Blockers, closing.PayoutAddressMissing)
	if len(view.Payouts) != 3 {
		t.Fatalf("payouts = %+v", view.Payouts)
	}
	want := []struct {
		member      int
		net, payout int64
	}{{owner, 600_000, 583_333}, {alice, 300_000, 291_667}, {bob, 0, 0}}
	var total int64
	for i, w := range want {
		got := view.Payouts[i]
		if got.MemberID != f.members[w.member] || got.NetZat != w.net || got.PayoutZat != w.payout || got.Address != "" {
			t.Errorf("payout %d = %+v, want member %d net %d payout %d", i, got, w.member, w.net, w.payout)
		}
		total += got.PayoutZat
	}
	if total != 875_000 {
		t.Errorf("payouts add up to %d, want 875000", total)
	}

	f.addressesExcept(bob)
	view = f.closingView()
	wantBlockers(t, view.Blockers)
	if view.Payouts[0].Address != "utest1ownerpayout" || view.Payouts[1].Address != "utest1alicepayout" || view.Payouts[2].Address != "" {
		t.Errorf("addresses = %+v", view.Payouts)
	}
	// Любой участник читает расчёт, посторонний нет.
	if _, err := f.svc.Closing.Get(ctx, f.users[bob], f.fundID); err != nil {
		t.Errorf("member read: %v", err)
	}
	_, err := f.svc.Closing.Get(ctx, f.user("stranger"), f.fundID)
	wantCode(t, err, "not_found")
}

func TestPayoutFlowSettlesLedgerAndClosesFund(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)
	f.wantBooks(900_000, 0, -900_000, 0)

	p := f.mustPayout(maxFee)
	// Выходы пропорциональны вкладам: 880 000 делится 2:1, лишний zatoshi у большего остатка.
	if p.Kind != proposals.KindClosing || p.Status != proposals.Voting || p.AmountZat != 880_000 || p.MaxFeeZat != maxFee ||
		p.Recipient != "" || p.Purpose != "Закрытие фонда" || p.AuthorMemberID != f.members[owner] {
		t.Fatalf("payout proposal = %+v", p)
	}
	o1, ok1 := outputOf(p, f.members[owner])
	o2, ok2 := outputOf(p, f.members[alice])
	if len(p.Outputs) != 2 || !ok1 || !ok2 || o1.AmountZat != 586_667 || o2.AmountZat != 293_333 ||
		o1.Address != "utest1ownerpayout" || o2.Address != "utest1alicepayout" || sumOutputs(p.Outputs) != p.AmountZat {
		t.Fatalf("outputs = %+v", p.Outputs)
	}
	// Заявка создана, деньги ещё не тронуты. В журнале нет адресов.
	f.wantBooks(900_000, 0, -900_000, 0)
	created := f.audit("proposal.created")
	if len(created) != 1 || created[0].Actor == nil || *created[0].Actor != f.users[owner] || strings.Contains(created[0].Payload, "utest1") ||
		!strings.Contains(created[0].Payload, `"kind":"closing"`) || !strings.Contains(created[0].Payload, `"amount_zat":"586667"`) {
		t.Errorf("proposal.created audit = %+v", created)
	}
	if n := len(f.events("proposal.created")); n != 1 {
		t.Errorf("proposal.created events = %d, want 1", n)
	}
	// Все участники видят выходы в списке, а выплату нельзя править и нельзя создать обычной заявкой.
	page, err := f.svc.Proposals.List(ctx, f.users[bob], f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Outputs) != 2 {
		t.Errorf("list = %+v, err %v", page.Items, err)
	}
	newAmount := int64(1_000)
	_, err = f.svc.Proposals.Update(ctx, f.users[owner], p.ID, proposalsapp.UpdateInput{Version: p.Version, AmountZat: &newAmount})
	wantCode(t, err, "validation_failed")
	_, err = f.svc.Proposals.Create(ctx, f.users[owner], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{Kind: proposals.KindClosing, AmountZat: 1_000, MaxFeeZat: 100, Recipient: "utest1x", Purpose: "Подделка"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	wantCode(t, err, "validation_failed")

	// Голосование как у расхода; голос участника без выхода тоже считается (порог 2 из 3 подписантов).
	if got, err := f.vote(owner, p, proposals.Approve); err != nil || got.Status != proposals.Voting {
		t.Fatalf("first vote: %v, %v", got.Status, err)
	}
	p = f.get(p)
	approved, err := f.vote(alice, p, proposals.Approve)
	if err != nil || approved.Status != proposals.Approved {
		t.Fatalf("second vote: %v, %v", approved.Status, err)
	}
	// Резерв: сумма выплаты вместе с максимальной комиссией, ровно весь свободный остаток.
	f.wantBooks(0, 900_000, -900_000, 0)

	// Сессия подписи несёт выходы и не имеет единого получателя.
	var recipient string
	var sessionAmount int64
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT recipient, amount_zat FROM signing_sessions WHERE proposal_id = $1", p.ID).Scan(&recipient, &sessionAmount); err != nil {
		t.Fatal(err)
	}
	if recipient != "" || sessionAmount != 880_000 || f.count("SELECT count(*) FROM signing_session_outputs o JOIN signing_sessions s ON s.id = o.session_id WHERE s.proposal_id = $1", p.ID) != 2 {
		t.Errorf("session recipient %q amount %d", recipient, sessionAmount)
	}
	got := f.get(p)
	view, err := f.svc.Signing.Get(ctx, f.users[owner], *got.Signing.SessionID)
	if err != nil || view.Recipient != "" || view.AmountZat != 880_000 || view.MaxFeeZat != maxFee || len(view.Outputs) != 2 {
		t.Fatalf("signing view = %+v, err %v", view, err)
	}

	f.process()
	build := f.provider.lastBuild()
	if len(build.Outputs) != 2 || build.MaxFee != maxFee ||
		build.Outputs[0] != (walletdomain.Output{Address: "utest1ownerpayout", Amount: 586_667}) ||
		build.Outputs[1] != (walletdomain.Output{Address: "utest1alicepayout", Amount: 293_333}) {
		t.Errorf("provider build outputs = %+v max fee %d", build.Outputs, build.MaxFee)
	}
	pkg, err := f.svc.Signing.GetPackage(ctx, f.users[alice], *got.Signing.SessionID)
	if err != nil || len(pkg.Outputs) != 2 || pkg.Recipient != "" || pkg.AmountZat != 880_000 || pkg.FeeZat != actualFee {
		t.Errorf("package = %+v, err %v", pkg, err)
	}
	for _, user := range []int{owner, alice} {
		share := []byte(fmt.Sprintf("share-%d", user))
		if _, err := f.svc.Signing.SubmitShare(ctx, f.users[user], *got.Signing.SessionID, share); err != nil {
			t.Fatal(err)
		}
	}
	f.process()
	got = f.get(p)
	if got.Status != proposals.Broadcast || got.Signing.Txid == nil {
		t.Fatalf("after broadcast: %s, txid %v", got.Status, got.Signing.Txid)
	}
	txid := *got.Signing.Txid
	if b := f.events("tx.broadcast"); len(b) != 1 || b[0].Data["amount_zat"] != "880000" {
		t.Errorf("tx.broadcast = %+v", b)
	}
	f.wantBooks(0, 900_000, -900_000, 0)

	// Сеть сообщает сумму или комиссию, не совпадающие с выходами: окончательный отказ, ничего не меняется.
	err = f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, 880_000-1, actualFee)
	wantCode(t, err, "tx_outcome_mismatch")
	err = f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, 880_000, maxFee+1)
	wantCode(t, err, "tx_outcome_mismatch")
	if f.fundStatus() != "closing" || f.get(p).Status != proposals.Broadcast {
		t.Fatal("a mismatching outcome changed the state")
	}
	f.wantBooks(0, 900_000, -900_000, 0)

	f.confirmChain(p, txid)
	// Выплата и комиссия списаны, неиспользованные 10 000 комиссии остались в фонде.
	f.wantBooks(10_000, 0, -20_000, actualFee)
	eventually(t, "fund to be closed", func() bool { return f.fundStatus() == "closed" })

	closed := f.events("fund.closed")
	if len(closed) != 1 || closed[0].Data["payout_proposal_id"] != p.ID.String() || len(closed[0].Data) != 1 || len(closed[0].MemberIDs) != 0 {
		t.Errorf("fund.closed events = %+v", closed)
	}
	entries := f.audit("fund.closed")
	if len(entries) != 1 || entries[0].Actor != nil || !strings.Contains(entries[0].Payload, p.ID.String()) {
		t.Errorf("fund.closed audit = %+v", entries)
	}
	if c := f.events("tx.confirmed"); len(c) != 1 || c[0].Data["amount_zat"] != "880000" {
		t.Errorf("tx.confirmed = %+v", c)
	}
	// Повтор исхода ничего не меняет: фонд закрывается один раз.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, 880_000, actualFee); err != nil {
		t.Fatal(err)
	}
	if n := len(f.events("fund.closed")); n != 1 {
		t.Errorf("fund.closed events after replay = %d", n)
	}
	f.wantBooks(10_000, 0, -20_000, actualFee)

	view2 := f.closingView()
	if view2.Status != "closed" || len(view2.Blockers) != 0 || len(view2.Payouts) != 0 || view2.PoolZat != 10_000 {
		t.Errorf("closing view of a closed fund = %+v", view2)
	}
	if v, err := f.svc.Audit.Verify(ctx, "fund:"+f.fundID.String()); err != nil || !v.Valid {
		t.Errorf("audit chain: %+v, %v", v, err)
	}

	// Закрытый фонд отвергает любые записи про деньги и состав, чтение работает.
	assertFrozen(t, f, "closed")
	wantCode(t, f.startErr(), "fund_state_conflict")
	_, err = f.payout(maxFee)
	wantCode(t, err, "fund_state_conflict")
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "utest1new"), "fund_state_conflict")
	if address, err := f.svc.Closing.GetPayoutAddress(ctx, f.users[owner], f.fundID); err != nil || address != "utest1ownerpayout" {
		t.Errorf("payout address after closing = %q, %v", address, err)
	}
}

// Отказ сети возвращает резерв, фонд остаётся в closing, и выплату можно создать заново.
func TestFailedPayoutReleasesReserveAndAllowsNewOne(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)
	first := f.approve(f.mustPayout(maxFee))
	txid := f.broadcast(first)
	f.wantBooks(0, 900_000, -900_000, 0)

	f.failChain(first, txid)
	f.wantBooks(900_000, 0, -900_000, 0)
	if f.fundStatus() != "closing" {
		t.Fatalf("fund status after failure = %s, want closing", f.fundStatus())
	}
	if e := f.events("tx.failed"); len(e) != 1 || e[0].Data["reason"] != "rejected_by_network" {
		t.Errorf("tx.failed = %+v", e)
	}
	if len(f.events("fund.closed")) != 0 {
		t.Error("a failed payout closed the fund")
	}
	wantBlockers(t, f.closingView().Blockers)

	// Новая выплата считается заново и проходит до конца.
	second := f.mustPayout(maxFee)
	if second.ID == first.ID || second.AmountZat != 880_000 {
		t.Fatalf("second payout = %+v", second)
	}
	second = f.approve(second)
	f.confirmChain(second, f.broadcast(second))
	eventually(t, "fund to be closed", func() bool { return f.fundStatus() == "closed" })
	f.wantBooks(10_000, 0, -20_000, actualFee)
}

// Отмена, отказ голосованием и истечение срока тоже оставляют фонд в closing; пока выплата открыта, вторую создать нельзя.
func TestPayoutEndedWithoutSigningAllowsNewOne(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)

	endings := map[string]func(p proposals.Proposal){
		"cancelled": func(p proposals.Proposal) {
			if _, err := f.svc.Proposals.Cancel(ctx, f.users[owner], p.ID, p.Version); err != nil {
				t.Fatal(err)
			}
		},
		"rejected": func(p proposals.Proposal) {
			for _, user := range []int{alice, bob} {
				if _, err := f.vote(user, p, proposals.Reject); err != nil {
					t.Fatal(err)
				}
			}
		},
		"expired": func(p proposals.Proposal) {
			f.exec("UPDATE proposals SET expires_at = now() - interval '1 minute' WHERE id = $1", p.ID)
			if err := f.svc.Proposals.ExpireDue(ctx); err != nil {
				t.Fatal(err)
			}
		},
	}
	for _, name := range []string{"cancelled", "rejected", "expired"} {
		p := f.mustPayout(maxFee)
		_, err := f.payout(maxFee)
		wantCode(t, err, "payout_in_progress")
		wantBlockers(t, f.closingView().Blockers, closing.PayoutInProgress)

		endings[name](p)
		if got := f.get(p); string(got.Status) != name {
			t.Fatalf("%s: status = %s", name, got.Status)
		}
		if f.fundStatus() != "closing" {
			t.Fatalf("%s: fund status = %s", name, f.fundStatus())
		}
		f.wantBooks(900_000, 0, -900_000, 0)
		wantBlockers(t, f.closingView().Blockers)
	}
	if n := f.count("SELECT count(*) FROM proposals WHERE fund_id = $1 AND kind = 'closing'", f.fundID); n != 3 {
		t.Errorf("closing proposals = %d, want 3", n)
	}
	// И после всего этого выплата проходит.
	p := f.approve(f.mustPayout(maxFee))
	f.confirmChain(p, f.broadcast(p))
	eventually(t, "fund to be closed", func() bool { return f.fundStatus() == "closed" })
}

func TestCreatePayoutRejections(t *testing.T) {
	t.Run("rights and fund type", func(t *testing.T) {
		f := fundedClosing(t)
		f.addressesExcept(bob)
		in := closingapp.PayoutInput{MaxFeeZat: maxFee, ExpiresAt: time.Now().Add(time.Hour)}
		_, err := f.svc.Closing.CreatePayout(ctx, f.users[alice], f.fundID, in)
		wantCode(t, err, "forbidden")
		_, err = f.svc.Closing.CreatePayout(ctx, f.user("stranger"), f.fundID, in)
		wantCode(t, err, "not_found")
		_, err = f.svc.Closing.CreatePayout(ctx, f.users[owner], uuid.New(), in)
		wantCode(t, err, "not_found")
		if n := f.count("SELECT count(*) FROM proposals WHERE kind = 'closing'"); n != 0 {
			t.Errorf("rejected requests left %d proposals", n)
		}

		perm := newFixture(t, fundsdomain.Permanent)
		_, err = perm.payout(maxFee)
		wantCode(t, err, "closing_not_allowed")
	})

	t.Run("fund is not closing", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, 100_000)
		_, err := f.payout(maxFee)
		wantCode(t, err, "fund_state_conflict")
	})

	t.Run("invalid input", func(t *testing.T) {
		f := fundedClosing(t)
		f.addressesExcept(bob)
		_, err := f.svc.Closing.CreatePayout(ctx, f.users[owner], f.fundID, closingapp.PayoutInput{MaxFeeZat: maxFee, ExpiresAt: time.Now().Add(-time.Minute)})
		wantCode(t, err, "validation_failed")
		_, err = f.svc.Closing.CreatePayout(ctx, f.users[owner], f.fundID, closingapp.PayoutInput{MaxFeeZat: -1, ExpiresAt: time.Now().Add(time.Hour)})
		wantCode(t, err, "validation_failed")
	})

	t.Run("member with a share has no address", func(t *testing.T) {
		f := fundedClosing(t)
		f.setAddress(owner, "utest1ownerpayout") // у alice (300 000 вклада) адреса нет
		_, err := f.payout(maxFee)
		wantCode(t, err, "payout_address_missing")
		wantBlockers(t, f.closingView().Blockers, closing.PayoutAddressMissing)
		// Участник без доли адреса не требует.
		f.setAddress(alice, "utest1alicepayout")
		if _, err := f.payout(maxFee); err != nil {
			t.Errorf("payout without the address of a member with no share: %v", err)
		}
	})

	t.Run("nothing to pay", func(t *testing.T) {
		f := newFixture(t, fundsdomain.Temporary)
		f.deposit(owner, 100_000)
		f.start()
		f.addressesExcept(alice, bob)
		// Свободные деньги ушли в резерв вне заявок (комиссии, пыль): остаётся 15 000.
		if err := f.svc.Ledger.Reserve(ctx, f.fundID, "drain", ledgerdomain.AccAvailable, 85_000); err != nil {
			t.Fatal(err)
		}
		_, err := f.payout(maxFee) // 15 000 не больше комиссии 20 000
		wantCode(t, err, "invalid_amount")
		if n := f.count("SELECT count(*) FROM proposals WHERE kind = 'closing'"); n != 0 {
			t.Errorf("proposals left behind: %d", n)
		}
		_, err = f.payout(15_000) // ровно на комиссию: делить нечего
		wantCode(t, err, "invalid_amount")
		if _, err := f.payout(14_999); err != nil { // остаётся 1 zatoshi
			t.Errorf("one zatoshi payout: %v", err)
		}
	})

	t.Run("loan completed while closing blocks the payout", func(t *testing.T) {
		f := fundedClosing(t)
		f.addressesExcept(bob)
		f.insertLoan(false) // заём из заявки, дошедшей до конца уже после начала закрытия
		_, err := f.payout(maxFee)
		wantBlockedBy(t, err, closing.LoansOutstanding)
		wantBlockers(t, f.closingView().Blockers, closing.LoansOutstanding)
	})
}

// При нулевых вкладах пул делится поровну между участниками с адресом; остаток достаётся наименьшему идентификатору.
func TestPayoutWithZeroEquitySplitsEquallyAmongMembersWithAddresses(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	// Деньги в фонде есть, но пополнений с адресов участников нет: чистые вклады нулевые.
	if err := f.svc.Ledger.Deposit(ctx, f.fundID, "seed", 900_000); err != nil {
		t.Fatal(err)
	}
	f.start()
	_, err := f.payout(maxFee)
	wantCode(t, err, "payout_address_missing")
	wantBlockers(t, f.closingView().Blockers, closing.PayoutAddressMissing)

	f.addressesExcept(bob)
	p := f.mustPayout(maxFee)
	if len(p.Outputs) != 2 || p.AmountZat != 880_000 || p.Outputs[0].AmountZat != 440_000 || p.Outputs[1].AmountZat != 440_000 {
		t.Errorf("two addresses: %+v", p.Outputs)
	}
	if _, ok := outputOf(p, f.members[bob]); ok {
		t.Error("a member without an address got an output")
	}
	if _, err := f.svc.Proposals.Cancel(ctx, f.users[owner], p.ID, p.Version); err != nil {
		t.Fatal(err)
	}

	f.setAddress(bob, "utest1bobpayout")
	p = f.mustPayout(maxFee)
	// 880 000 / 3 = 293 333 и один лишний zatoshi: его получает наименьший идентификатор участника.
	smallest := slices.MinFunc(f.members, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if len(p.Outputs) != 3 || sumOutputs(p.Outputs) != 880_000 {
		t.Fatalf("three addresses: %+v", p.Outputs)
	}
	for _, o := range p.Outputs {
		want := int64(293_333)
		if o.MemberID == smallest {
			want++
		}
		if o.AmountZat != want {
			t.Errorf("member %s got %d, want %d", o.MemberID, o.AmountZat, want)
		}
	}
}

// Адрес проверяется провайдером до транзакции; менять его можно, пока нет выплаты в голосовании или подписи.
func TestPayoutAddressRules(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 600_000)
	f.deposit(alice, 300_000)

	_, err := f.svc.Closing.GetPayoutAddress(ctx, f.users[owner], f.fundID)
	wantCode(t, err, "payout_address_not_set")
	_, err = f.svc.Closing.GetPayoutAddress(ctx, f.user("stranger"), f.fundID)
	wantCode(t, err, "not_found")
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.user("stranger2"), f.fundID, "utest1x"), "not_found")

	// Проверка адреса: формат, провайдер недоступен. Ничего не сохраняется.
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, ""), "validation_failed")
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "utest1"+strings.Repeat("a", 520)), "validation_failed")
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "mainnet-address"), "invalid_recipient")
	f.provider.failValidation(fmt.Errorf("zcash-svc is down"))
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "utest1ownerpayout"), "service_unavailable")
	f.provider.failValidation(nil)
	if n := f.count("SELECT count(*) FROM member_payout_addresses"); n != 0 {
		t.Fatalf("rejected addresses were stored: %d", n)
	}

	// У каждого участника свой адрес; новый заменяет прежний. В журнале адреса нет.
	f.setAddress(owner, "utest1ownerpayout")
	f.setAddress(alice, "utest1alicepayout")
	f.setAddress(owner, "utest1ownernew")
	if a, err := f.svc.Closing.GetPayoutAddress(ctx, f.users[owner], f.fundID); err != nil || a != "utest1ownernew" {
		t.Errorf("owner address = %q, %v", a, err)
	}
	if a, err := f.svc.Closing.GetPayoutAddress(ctx, f.users[alice], f.fundID); err != nil || a != "utest1alicepayout" {
		t.Errorf("alice address = %q, %v", a, err)
	}
	entries := f.audit("member.payout_address_set")
	if len(entries) != 3 {
		t.Fatalf("audit entries = %d, want 3", len(entries))
	}
	for _, e := range entries {
		if strings.Contains(e.Payload, "utest1") || e.Actor == nil {
			t.Errorf("audit entry = %+v", e)
		}
	}
	if len(f.events("member.payout_address_set")) != 0 {
		t.Error("the contract has no event for a payout address change")
	}

	// В закрывающемся фонде тоже можно, пока выплаты нет.
	f.start()
	f.setAddress(bob, "utest1bobpayout")
	p := f.mustPayout(maxFee)
	for _, stage := range []string{"voting", "approved", "signing", "broadcast"} {
		wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "utest1other"), "payout_in_progress")
		if a, _ := f.svc.Closing.GetPayoutAddress(ctx, f.users[owner], f.fundID); a != "utest1ownernew" {
			t.Fatalf("%s: address changed to %q", stage, a)
		}
		switch stage {
		case "voting":
			p = f.approve(p)
		case "approved":
			f.process()
		case "signing":
			p = f.get(p)
			for _, user := range []int{owner, alice} {
				if _, err := f.svc.Signing.SubmitShare(ctx, f.users[user], *p.Signing.SessionID, []byte(fmt.Sprintf("s-%d", user))); err != nil {
					t.Fatal(err)
				}
			}
			f.process()
		}
	}
	// Выплата упала: адрес снова можно менять.
	p = f.get(p)
	f.failChain(p, *p.Signing.Txid)
	f.setAddress(owner, "utest1ownerlast")
}

func TestPayoutAddressRequiresTemporaryActiveOrClosingFund(t *testing.T) {
	perm := newFixture(t, fundsdomain.Permanent)
	wantCode(t, perm.svc.Closing.SetPayoutAddress(ctx, perm.users[owner], perm.fundID, "utest1ownerpayout"), "closing_not_allowed")

	f := newFixture(t, fundsdomain.Temporary)
	f.exec("UPDATE funds SET status = 'keygen' WHERE id = $1", f.fundID)
	wantCode(t, f.svc.Closing.SetPayoutAddress(ctx, f.users[owner], f.fundID, "utest1ownerpayout"), "fund_state_conflict")
}

// Две выплаты одновременно: проходит одна, остальные получают payout_in_progress.
func TestConcurrentPayoutCreation(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)

	const callers = 6
	errs := make([]error, callers)
	ids := make([]uuid.UUID, callers)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			ids[i], errs[i] = f.svc.Closing.CreatePayout(ctx, f.users[owner], f.fundID, closingapp.PayoutInput{MaxFeeZat: maxFee, ExpiresAt: time.Now().Add(time.Hour)})
		}()
	}
	close(gate)
	wg.Wait()

	created := 0
	for _, err := range errs {
		if err == nil {
			created++
		} else {
			wantCode(t, err, "payout_in_progress")
		}
	}
	if created != 1 {
		t.Fatalf("created payouts = %d, want 1 (%v)", created, errs)
	}
	if n := f.count("SELECT count(*) FROM proposals WHERE fund_id = $1 AND kind = 'closing'", f.fundID); n != 1 {
		t.Errorf("closing proposals = %d", n)
	}
}

// Замороженные выходы всегда совпадают с адресами, которые остаются в БД: смена адреса либо успела до создания, либо отвергнута.
func TestConcurrentAddressChangeAndPayoutCreation(t *testing.T) {
	for round := range 4 {
		t.Run(fmt.Sprint("round ", round), func(t *testing.T) {
			f := fundedClosing(t)
			f.addressesExcept(bob)

			var createErr, setErr error
			var id uuid.UUID
			var wg sync.WaitGroup
			gate := make(chan struct{})
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-gate
				id, createErr = f.svc.Closing.CreatePayout(ctx, f.users[owner], f.fundID, closingapp.PayoutInput{MaxFeeZat: maxFee, ExpiresAt: time.Now().Add(time.Hour)})
			}()
			go func() {
				defer wg.Done()
				<-gate
				setErr = f.svc.Closing.SetPayoutAddress(ctx, f.users[alice], f.fundID, "utest1alicechanged")
			}()
			close(gate)
			wg.Wait()

			if createErr != nil {
				t.Fatalf("create: %v", createErr)
			}
			if setErr != nil {
				wantCode(t, setErr, "payout_in_progress")
			}
			p, err := f.svc.Proposals.Get(ctx, f.users[owner], id)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := f.svc.Closing.GetPayoutAddress(ctx, f.users[alice], f.fundID)
			if err != nil {
				t.Fatal(err)
			}
			o, ok := outputOf(p, f.members[alice])
			if !ok || o.Address != stored {
				t.Errorf("output address %q, stored address %q (set error: %v)", o.Address, stored, setErr)
			}
		})
	}
}

// Замена просроченной сессии подписи сохраняет выходы и сумму выплаты.
func TestReplacedSigningSessionKeepsOutputs(t *testing.T) {
	f := fundedClosing(t)
	f.addressesExcept(bob)
	p := f.approve(f.mustPayout(maxFee))
	f.process()

	var first uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM signing_sessions WHERE proposal_id = $1 AND attempt = 1", p.ID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE signing_sessions SET deadline = now() - interval '1 minute' WHERE id = $1", first)
	f.process()

	var second uuid.UUID
	var status string
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id, status FROM signing_sessions WHERE proposal_id = $1 AND attempt = 2", p.ID).Scan(&second, &status); err != nil {
		t.Fatalf("no replacement session: %v", err)
	}
	if status != string(signing.CollectingCommitments) {
		t.Errorf("replacement status = %s", status)
	}
	view, err := f.svc.Signing.Get(ctx, f.users[owner], second)
	if err != nil || view.Recipient != "" || view.AmountZat != 880_000 || len(view.Outputs) != 2 {
		t.Fatalf("replacement view = %+v, err %v", view, err)
	}
	for _, user := range []int{owner, alice} {
		if _, err := f.svc.Signing.SubmitCommitment(ctx, f.users[user], second, []byte(fmt.Sprintf("fresh-%d-%s", user, second))); err != nil {
			t.Fatal(err)
		}
	}
	f.process()
	if build := f.provider.lastBuild(); len(build.Outputs) != 2 || build.Outputs[0].Amount+build.Outputs[1].Amount != 880_000 {
		t.Errorf("rebuilt package outputs = %+v", build.Outputs)
	}
	got := f.get(p)
	for _, user := range []int{owner, alice} {
		if _, err := f.svc.Signing.SubmitShare(ctx, f.users[user], *got.Signing.SessionID, []byte(fmt.Sprintf("late-%d", user))); err != nil {
			t.Fatal(err)
		}
	}
	f.process()
	got = f.get(p)
	if got.Status != proposals.Broadcast {
		t.Fatalf("status = %s", got.Status)
	}
	f.confirmChain(p, *got.Signing.Txid)
	eventually(t, "fund to be closed", func() bool { return f.fundStatus() == "closed" })
	f.wantBooks(10_000, 0, -20_000, actualFee)
}

// Только вид closing меняет статус фонда при подтверждении: обычный расход после закрытия начала не закрывает фонд.
func TestOrdinaryPaymentDoesNotCloseFund(t *testing.T) {
	f := newFixture(t, fundsdomain.Temporary)
	f.deposit(owner, 1_000_000)
	p := f.approve(f.mustSpend(100_000))
	f.confirmChain(p, f.broadcast(p))
	if f.fundStatus() != "active" || len(f.events("fund.closed")) != 0 {
		t.Errorf("fund status = %s after an ordinary payment", f.fundStatus())
	}
}
