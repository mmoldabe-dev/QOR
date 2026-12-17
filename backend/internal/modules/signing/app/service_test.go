package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	signing "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

const recipient = "utest1recipientaddress"

// Комиссия FakePaymentProvider 10 000, лимит заявки в тестах 15 000: из резерва возвращается 5 000.
const (
	amount    = 100_000
	maxFee    = 15_000
	actualFee = int64(walletfake.FakeFee)
	reserved  = amount + maxFee
)

type fixture struct {
	t        *testing.T
	svc      *services.Services
	fake     *walletfake.Provider
	provider *flakyProvider
	fundID   uuid.UUID
	// users: владелец, alice и bob. У всех доля ключа, но подписантами становятся проголосовавшие:
	// users[0] и users[1]. bob участник фонда, не выбранный подписант.
	users   []uuid.UUID
	members []uuid.UUID
}

// newFixture создаёт активный фонд с порогом 2 и тремя подписантами. ledgerBalance это учёт
// фонда, chainBalance деньги в кошельке провайдера: в норме они равны.
func newFixture(t *testing.T, ledgerBalance, chainBalance int64) *fixture {
	t.Helper()
	fake := walletfake.New()
	provider := &flakyProvider{PaymentProvider: fake}
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), provider)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc, fake: fake, provider: provider}
	owner := f.user("owner")
	fund, err := svc.Funds.Create(ctx, owner, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.users = []uuid.UUID{owner, f.join(owner, "alice"), f.join(owner, "bob")}
	var signers []walletdomain.FundSigner
	for i, id := range f.users {
		f.exec("UPDATE fund_members SET frost_identifier = $1 WHERE fund_id = $2 AND user_id = $3", i+1, f.fundID, id)
		var memberID uuid.UUID
		if err := svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1 AND user_id = $2", f.fundID, id).Scan(&memberID); err != nil {
			t.Fatal(err)
		}
		f.members = append(f.members, memberID)
		signers = append(signers, walletdomain.FundSigner{MemberID: memberID.String(), FrostIdentifier: uint32(i + 1)})
	}
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", f.fundID)

	_, err = fake.RegisterFundWallet(ctx, walletdomain.RegisterFundWalletRequest{
		RequestID: f.fundID.String(), FundID: f.fundID.String(), GroupPublicPackage: []byte("group-package"), Threshold: 2, Signers: signers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ledgerBalance > 0 {
		if err := svc.Ledger.Deposit(ctx, f.fundID, "seed", ledgerdomain.Zatoshi(ledgerBalance)); err != nil {
			t.Fatal(err)
		}
	}
	if chainBalance > 0 {
		z := walletdomain.Zatoshi(chainBalance)
		if err := fake.SimulateDeposit(ctx, f.fundID.String(), "utest1deposit", "seed-tx", z); err != nil {
			t.Fatal(err)
		}
		if err := fake.SimulateDepositConfirmed(ctx, f.fundID.String(), "utest1deposit", "seed-tx", z, 10); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.3.3."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) join(owner uuid.UUID, name string) uuid.UUID {
	f.t.Helper()
	id := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, owner, f.fundID, membership.MemberRole, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, id, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) balance(account string) int64 {
	f.t.Helper()
	balances, err := f.svc.Ledger.Balances(ctx, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, b := range balances {
		if b.Code == account {
			return int64(b.Balance)
		}
	}
	f.t.Fatalf("no account %s", account)
	return 0
}

// wantBalances проверяет все счета фонда сразу: сумма должна сходиться в ноль.
func (f *fixture) wantBalances(available, hold, external, fees int64) {
	f.t.Helper()
	got := [4]int64{f.balance("fund:available"), f.balance("hold:outgoing"), f.balance("external"), f.balance("fees")}
	want := [4]int64{available, hold, external, fees}
	if got != want {
		f.t.Errorf("balances available/hold/external/fees = %v, want %v", got, want)
	}
	if got[0]+got[1]+got[2]+got[3] != 0 {
		f.t.Errorf("balances do not sum to zero: %v", got)
	}
}

func (f *fixture) chainConfirmed() int64 {
	f.t.Helper()
	b, err := f.fake.Balance(ctx, f.fundID.String())
	if err != nil {
		f.t.Fatal(err)
	}
	return int64(b.Confirmed)
}

func (f *fixture) vote(user int, p proposals.Proposal, commitment string) (proposals.Proposal, error) {
	return f.svc.Proposals.Vote(ctx, f.users[user], p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Approve, Commitment: []byte(commitment)})
}

// approved создаёт заявку и набирает порог голосами owner и alice.
func (f *fixture) approved(amountZat, maxFeeZat int64) proposals.Proposal {
	f.t.Helper()
	p, err := f.svc.Proposals.Create(ctx, f.users[0], f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: amountZat, MaxFeeZat: maxFeeZat, Recipient: recipient, Purpose: "Жильё"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.vote(0, p, "vote-owner-"+p.ID.String()); err != nil {
		f.t.Fatal(err)
	}
	got, err := f.vote(1, p, "vote-alice-"+p.ID.String())
	if err != nil {
		f.t.Fatal(err)
	}
	if got.Status != proposals.Approved {
		f.t.Fatalf("status after threshold = %s", got.Status)
	}
	return got
}

func (f *fixture) get(p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	return f.getAs(0, p)
}

func (f *fixture) getAs(user int, p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	got, err := f.svc.Proposals.Get(ctx, f.users[user], p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

type sessionRow struct {
	ID        uuid.UUID
	Attempt   int
	Status    string
	Reason    string
	PackageID string
}

func (f *fixture) sessions(p proposals.Proposal) []sessionRow {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, `SELECT id, attempt, status, coalesce(failure_reason, ''), coalesce(package_id, '')
		FROM signing_sessions WHERE proposal_id = $1 ORDER BY attempt`, p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []sessionRow
	for rows.Next() {
		var r sessionRow
		if err := rows.Scan(&r.ID, &r.Attempt, &r.Status, &r.Reason, &r.PackageID); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (f *fixture) session(p proposals.Proposal) sessionRow {
	f.t.Helper()
	rows := f.sessions(p)
	if len(rows) == 0 {
		f.t.Fatal("no signing sessions")
	}
	return rows[len(rows)-1]
}

func (f *fixture) expire(sessionID uuid.UUID) {
	f.t.Helper()
	f.exec("UPDATE signing_sessions SET deadline = now() - interval '1 minute' WHERE id = $1", sessionID)
}

type event struct {
	Data      map[string]any
	MemberIDs []uuid.UUID
}

func (f *fixture) events(eventType string) []event {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT data, member_ids FROM outbox WHERE fund_id = $1 AND type = $2 ORDER BY id", f.fundID, eventType)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []event
	for rows.Next() {
		var raw []byte
		var e event
		if err := rows.Scan(&raw, &e.MemberIDs); err != nil {
			f.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &e.Data); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// wantKeys сверяет поля события со схемой: лишних и недостающих полей быть не должно.
func wantKeys(t *testing.T, e event, keys ...string) {
	t.Helper()
	var got []string
	for k := range e.Data {
		got = append(got, k)
	}
	slices.Sort(got)
	slices.Sort(keys)
	if !slices.Equal(got, keys) {
		t.Errorf("event fields = %v, want %v", got, keys)
	}
}

// due делает все сессии готовыми к очередной попытке: после сбоя у сессии пауза до следующей.
func (f *fixture) due() {
	f.t.Helper()
	f.exec("UPDATE signing_sessions SET next_attempt_at = now() - interval '1 second'")
}

func (f *fixture) processErr() error {
	f.due()
	return f.svc.Signing.Process(ctx)
}

func (f *fixture) process() {
	f.t.Helper()
	if err := f.processErr(); err != nil {
		f.t.Fatalf("process: %v", err)
	}
}

func (f *fixture) commit(sessionID uuid.UUID, user int, data string) (signingapp.View, error) {
	return f.svc.Signing.SubmitCommitment(ctx, f.users[user], sessionID, []byte(data))
}

func (f *fixture) share(sessionID uuid.UUID, user int, data string) (signingapp.View, error) {
	return f.svc.Signing.SubmitShare(ctx, f.users[user], sessionID, []byte(data))
}

func (f *fixture) mustShare(sessionID uuid.UUID, user int) signingapp.View {
	f.t.Helper()
	view, err := f.share(sessionID, user, "share-"+sessionID.String()+"-"+f.members[user].String())
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

// ready собирает пакет: после него сессия ждёт доли.
func (f *fixture) ready(p proposals.Proposal) sessionRow {
	f.t.Helper()
	f.process()
	s := f.session(p)
	if s.Status != "collecting_shares" || f.get(p).Status != proposals.Signing {
		f.t.Fatalf("after process: session %s, proposal %s", s.Status, f.get(p).Status)
	}
	return s
}

// broadcast доводит заявку до отправки в сеть и возвращает txid.
func (f *fixture) broadcast(p proposals.Proposal) string {
	f.t.Helper()
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)
	f.process()
	got := f.get(p)
	if got.Status != proposals.Broadcast || got.Signing.Txid == nil {
		f.t.Fatalf("after broadcast: status %s, txid %v", got.Status, got.Signing.Txid)
	}
	return *got.Signing.Txid
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func TestFullFlowSettlesLedgerAndConfirmsProposal(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)

	// Одобрение создало сессию: подписанты это проголосовавшие за, commitments взяты из голосов.
	s := f.session(p)
	if s.Attempt != 1 || s.Status != "preparing_package" {
		t.Fatalf("session after approval = %+v", s)
	}
	view, err := f.svc.Signing.Get(ctx, f.users[0], s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sortedIDs(view.SignerIDs), sortedIDs(f.members[:2])) || !view.MyCommitmentSubmitted || view.MyShareSubmitted {
		t.Errorf("view = %+v", view)
	}
	if view.AmountZat != amount || view.MaxFeeZat != maxFee || view.Recipient != recipient || view.ProposalVersion != 1 {
		t.Errorf("intent in view = %+v", view)
	}
	if !view.Deadline.After(time.Now().Add(signingapp.DefaultSessionTTL-time.Minute)) || view.Deadline.After(time.Now().Add(signingapp.DefaultSessionTTL+time.Minute)) {
		t.Errorf("deadline = %v, want about %v from now", view.Deadline, signingapp.DefaultSessionTTL)
	}
	// Пакет ещё не собран.
	_, err = f.svc.Signing.GetPackage(ctx, f.users[0], s.ID)
	wantCode(t, err, "signing_round_not_ready")
	_, err = f.share(s.ID, 0, "too-early")
	wantCode(t, err, "signing_round_not_ready")

	// Заявка показывает сессию только выбранным подписантам, срок и txid видят все участники.
	for user, wantSession := range []bool{true, true, false} {
		got := f.getAs(user, p)
		if (got.Signing.SessionID != nil) != wantSession || got.Signing.ExpiresAt == nil || got.Signing.Txid != nil {
			t.Errorf("user %d sees signing = %+v", user, got.Signing)
		}
		if wantSession && *got.Signing.SessionID != s.ID {
			t.Errorf("user %d sees session %s, want %s", user, got.Signing.SessionID, s.ID)
		}
	}

	f.process()
	if s = f.session(p); s.Status != "collecting_shares" || s.PackageID == "" || f.get(p).Status != proposals.Signing {
		t.Fatalf("after package: session %+v, proposal %s", s, f.get(p).Status)
	}
	ready := f.events("signing.package_ready")
	if len(ready) != 1 {
		t.Fatalf("package_ready events = %d, want 1", len(ready))
	}
	wantKeys(t, ready[0], "signing_session_id", "proposal_id", "deadline")
	if !slices.Equal(sortedIDs(ready[0].MemberIDs), sortedIDs(f.members[:2])) {
		t.Errorf("package_ready goes to %v, want only the chosen signers %v", ready[0].MemberIDs, f.members[:2])
	}
	pkg, err := f.svc.Signing.GetPackage(ctx, f.users[1], s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.FeeZat != actualFee || len(pkg.Package) == 0 || len(pkg.VerificationPayload) == 0 || pkg.AmountZat != amount || pkg.MaxFeeZat != maxFee {
		t.Errorf("package = %+v", pkg)
	}
	f.wantFrozen(p)

	first := f.mustShare(s.ID, 0)
	if first.Status != signing.CollectingShares || !first.MyShareSubmitted {
		t.Errorf("after first share = %+v", first)
	}
	last := f.mustShare(s.ID, 1)
	if last.Status != signing.Broadcasting {
		t.Errorf("after last share = %+v", last)
	}
	f.process()
	got := f.get(p)
	if got.Status != proposals.Broadcast || got.Signing.Txid == nil || got.Signing.ExpiresAt != nil {
		t.Fatalf("after broadcast: %+v", got)
	}
	txid := *got.Signing.Txid
	if f.session(p).Status != "broadcast" || f.chainConfirmed() != 1_000_000-reserved+maxFee-actualFee {
		t.Errorf("session %s, wallet balance %d", f.session(p).Status, f.chainConfirmed())
	}
	broadcast := f.events("tx.broadcast")
	if len(broadcast) != 1 || broadcast[0].Data["txid"] != txid || broadcast[0].Data["amount_zat"] != "100000" || len(broadcast[0].MemberIDs) != 0 {
		t.Errorf("tx.broadcast events = %+v", broadcast)
	}
	wantKeys(t, broadcast[0], "proposal_id", "txid", "amount_zat")
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0) // деньги ещё удерживаются
	f.wantFrozen(p)

	if err := f.fake.SimulateTxConfirmed(ctx, txid, 3); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	// Платёж и фактическая комиссия списаны, неиспользованные 5 000 вернулись в свободные деньги.
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if got = f.get(p); got.Status != proposals.Confirmed || got.Signing.Txid == nil || *got.Signing.Txid != txid {
		t.Errorf("after confirmation: %+v", got)
	}
	confirmed := f.events("tx.confirmed")
	if len(confirmed) != 1 || confirmed[0].Data["txid"] != txid || confirmed[0].Data["amount_zat"] != "100000" {
		t.Errorf("tx.confirmed events = %+v", confirmed)
	}
	wantKeys(t, confirmed[0], "proposal_id", "txid", "amount_zat")
	f.wantFrozen(p)

	// Повтор события ничего не меняет.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if n := len(f.events("tx.confirmed")); n != 1 {
		t.Errorf("tx.confirmed events after replay = %d", n)
	}
	if v, err := f.svc.Audit.Verify(ctx, "fund:"+f.fundID.String()); err != nil || !v.Valid {
		t.Errorf("audit chain: %+v, %v", v, err)
	}
}

func sortedIDs(ids []uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// wantFrozen: пока заявка в ветке подписи, её нельзя ни менять, ни отменять, ни переголосовать.
func (f *fixture) wantFrozen(p proposals.Proposal) {
	f.t.Helper()
	got := f.get(p)
	purpose := "Другое"
	_, err := f.svc.Proposals.Update(ctx, f.users[0], p.ID, proposalsapp.UpdateInput{Version: got.Version, Purpose: &purpose})
	wantCode(f.t, err, "proposal_state_conflict")
	_, err = f.svc.Proposals.Cancel(ctx, f.users[0], p.ID, got.Version)
	wantCode(f.t, err, "proposal_state_conflict")
	_, err = f.vote(2, got, "late-vote")
	wantCode(f.t, err, "proposal_state_conflict")
	if err := f.svc.Proposals.ExpireDue(ctx); err != nil {
		f.t.Fatal(err)
	}
	if after := f.get(p).Status; after != got.Status {
		f.t.Errorf("status changed from %s to %s by edits", got.Status, after)
	}
}

func TestFailedTransactionReleasesReserve(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	for _, tc := range []struct{ providerReason, eventReason string }{
		{"rejected_by_network", "rejected_by_network"},
		{"expired", "expired"},
	} {
		p := f.approved(amount, maxFee)
		txid := f.broadcast(p)
		before := len(f.events("tx.failed"))
		f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)

		if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, tc.providerReason); err != nil {
			t.Fatal(err)
		}
		f.wantBalances(1_000_000, 0, -1_000_000, 0)
		if got := f.get(p); got.Status != proposals.Failed || *got.Signing.Txid != txid {
			t.Errorf("%s: proposal = %+v", tc.providerReason, got)
		}
		failed := f.events("tx.failed")
		if len(failed) != before+1 || failed[before].Data["reason"] != tc.eventReason {
			t.Fatalf("%s: tx.failed events = %+v", tc.providerReason, failed)
		}
		wantKeys(t, failed[before], "proposal_id", "reason")

		// Повтор, а также подтверждение после отказа, ничего не меняют: резерв возвращается один раз.
		for range 2 {
			if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, tc.providerReason); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
			t.Fatal(err)
		}
		f.wantBalances(1_000_000, 0, -1_000_000, 0)
		if n := len(f.events("tx.failed")); n != before+1 {
			t.Errorf("%s: tx.failed events after replays = %d", tc.providerReason, n)
		}
		if f.get(p).Status != proposals.Failed || len(f.events("tx.confirmed")) != 0 {
			t.Errorf("%s: late confirmation changed the outcome", tc.providerReason)
		}
	}
}

func TestFailureAfterConfirmationIsIgnored(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	txid := f.broadcast(p)
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, "rejected_by_network"); err != nil {
		t.Fatal(err)
	}
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if f.get(p).Status != proposals.Confirmed || len(f.events("tx.failed")) != 0 {
		t.Errorf("proposal %s, tx.failed events %d", f.get(p).Status, len(f.events("tx.failed")))
	}
}

func TestUnknownTransactionIsIgnored(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	f.broadcast(p)
	other := strings.Repeat("ab", 32)
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, other, amount, actualFee); err != nil {
		t.Errorf("unknown txid confirmed: %v", err)
	}
	if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, other, "rejected_by_network"); err != nil {
		t.Errorf("unknown txid failed: %v", err)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	if f.get(p).Status != proposals.Broadcast {
		t.Errorf("status = %s", f.get(p).Status)
	}
	if n := len(f.events("tx.confirmed")) + len(f.events("tx.failed")); n != 0 {
		t.Errorf("%d outcome events for an unknown txid", n)
	}
}

func TestExpiryReplacesSessionWithFreshCommitments(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	first := f.ready(p)
	f.mustShare(first.ID, 0)

	// Срок вышел до отправки: подписи и пакет больше не принимаются, даже до работы фонового задания.
	f.expire(first.ID)
	_, err := f.svc.Signing.GetPackage(ctx, f.users[1], first.ID)
	wantCode(t, err, "signing_session_closed")
	_, err = f.share(first.ID, 1, "late-share")
	wantCode(t, err, "signing_session_closed")
	_, err = f.commit(first.ID, 1, "late-commitment")
	wantCode(t, err, "signing_session_closed")
	if view, err := f.svc.Signing.Get(ctx, f.users[1], first.ID); err != nil || view.Status != signing.Expired {
		t.Errorf("expired session view = %+v, %v", view, err)
	}

	// Пока отмена пакета не удалась, сессия закрыта для подписей, но заменой и возвратом резерва
	// дело не заканчивается: новый пакет собирать нельзя.
	f.provider.set(func(p *flakyProvider) { p.cancelFailures = 1 })
	if err := f.processErr(); !errors.Is(err, errUnavailable) {
		t.Fatalf("process with failing cancel: %v", err)
	}
	if rows := f.sessions(p); len(rows) != 1 || rows[0].Status != "expired" || f.get(p).Status != proposals.Signing {
		t.Fatalf("state after a failed cancel: %+v, proposal %s", rows, f.get(p).Status)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	f.process()
	rows := f.sessions(p)
	if len(rows) != 2 || rows[0].Status != "expired" || rows[0].Reason != "deadline" || rows[1].Status != "collecting_commitments" || rows[1].Attempt != 2 {
		t.Fatalf("sessions after expiry = %+v", rows)
	}
	cancels := f.provider.callsOf("cancel")
	if len(cancels) != 2 || cancels[0].requestID != first.PackageID || cancels[1].requestID != first.PackageID {
		t.Errorf("cancel calls = %+v, want two with package %s", cancels, first.PackageID)
	}
	// Заявка снова approved, резерв сохранён, подписанты узнали о новой сессии.
	if got := f.get(p); got.Status != proposals.Approved || got.Signing.SessionID == nil || *got.Signing.SessionID != rows[1].ID {
		t.Errorf("proposal after expiry = %+v", got)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	if n := len(f.events("proposal.approved")); n != 2 {
		t.Errorf("proposal.approved events = %d, want 2 (approval and replacement)", n)
	}

	second := rows[1]
	_, err = f.svc.Signing.GetPackage(ctx, f.users[0], second.ID)
	wantCode(t, err, "signing_round_not_ready")
	_, err = f.share(second.ID, 0, "too-early")
	wantCode(t, err, "signing_round_not_ready")
	// Commitment из голоса или прежней сессии использовать нельзя, свежий принимается один раз.
	_, err = f.commit(second.ID, 0, "vote-owner-"+p.ID.String())
	wantCode(t, err, "invalid_commitment")
	_, err = f.svc.Signing.SubmitCommitment(ctx, f.users[0], second.ID, nil)
	wantCode(t, err, "invalid_commitment")
	_, err = f.commit(second.ID, 2, "bob-fresh")
	wantCode(t, err, "forbidden")
	view, err := f.commit(second.ID, 0, "owner-fresh")
	if err != nil || view.Status != signing.CollectingCommitments || !view.MyCommitmentSubmitted {
		t.Fatalf("first fresh commitment: %+v, %v", view, err)
	}
	if view, err = f.commit(second.ID, 0, "owner-fresh"); err != nil || !view.MyCommitmentSubmitted {
		t.Errorf("replay of the same commitment: %+v, %v", view, err)
	}
	_, err = f.commit(second.ID, 0, "owner-another")
	wantCode(t, err, "commitment_already_submitted")
	f.process() // не все commitments: пакет не собирается
	if f.session(p).Status != "collecting_commitments" {
		t.Fatalf("session moved on without all commitments: %s", f.session(p).Status)
	}
	if view, err = f.commit(second.ID, 1, "alice-fresh"); err != nil || view.Status != signing.PreparingPackage {
		t.Fatalf("last fresh commitment: %+v, %v", view, err)
	}

	f.process()
	if s := f.session(p); s.Status != "collecting_shares" || s.PackageID == "" || s.PackageID == first.PackageID || f.get(p).Status != proposals.Signing {
		t.Fatalf("second package: %+v, proposal %s", s, f.get(p).Status)
	}
	// Для новой сессии пакет собирается с её собственным RequestID.
	builds := f.provider.callsOf("build")
	if len(builds) != 2 || builds[0].requestID == builds[1].requestID {
		t.Errorf("build calls = %+v", builds)
	}
	f.mustShare(second.ID, 0)
	f.mustShare(second.ID, 1)
	f.process()
	txid := *f.get(p).Signing.Txid
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if n := len(f.events("signing.package_ready")); n != 2 {
		t.Errorf("package_ready events = %d, want 2", n)
	}
}

func TestExhaustedAttemptsFailProposalAndReleaseOnce(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	for attempt := 1; attempt <= signingapp.DefaultMaxAttempts; attempt++ {
		s := f.session(p)
		if s.Attempt != attempt || f.get(p).Status != proposals.Approved {
			t.Fatalf("attempt %d: session %+v, proposal %s", attempt, s, f.get(p).Status)
		}
		f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
		f.expire(s.ID)
		f.process()
	}
	rows := f.sessions(p)
	if len(rows) != signingapp.DefaultMaxAttempts {
		t.Fatalf("sessions = %+v", rows)
	}
	for _, r := range rows {
		if r.Status != "expired" {
			t.Errorf("session %d is %s, want expired", r.Attempt, r.Status)
		}
	}
	if got := f.get(p); got.Status != proposals.Failed {
		t.Fatalf("proposal = %s, want failed", got.Status)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
	failed := f.events("tx.failed")
	if len(failed) != 1 || failed[0].Data["reason"] != "expired" {
		t.Errorf("tx.failed events = %+v", failed)
	}
	// Первая сессия не дошла до сборки, но могла дойти до провайдера: пакет найден повтором сборки и отменён.
	cancels := f.provider.callsOf("cancel")
	builds := f.provider.callsOf("build")
	if len(builds) != 1 || len(cancels) != 1 || cancels[0].requestID != builds[0].requestID {
		t.Errorf("builds %+v, cancels %+v", builds, cancels)
	}
	f.process()
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
	if n := len(f.events("tx.failed")); n != 1 || len(f.sessions(p)) != signingapp.DefaultMaxAttempts {
		t.Errorf("repeated processing changed state: %d events, %d sessions", n, len(f.sessions(p)))
	}
}

func TestTerminalBuildErrorsFailProposalAndReleaseReserve(t *testing.T) {
	for name, injected := range map[string]error{
		"fee_limit_exceeded":   walletdomain.ErrFeeLimitExceeded,
		"insufficient_funds":   walletdomain.ErrInsufficientFunds,
		"invalid_address":      walletdomain.ErrInvalidAddress,
		"invalid_input":        walletdomain.ErrInvalidInput,
		"wrapped_fee_exceeded": errors.Join(errors.New("build package"), walletdomain.ErrFeeLimitExceeded),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1_000_000, 1_000_000)
			f.provider.set(func(p *flakyProvider) { p.buildErr = injected })
			p := f.approved(amount, maxFee)
			f.process() // терминальный отказ это не ошибка обработки
			s := f.session(p)
			if s.Status != "failed" || s.Reason == "" || f.get(p).Status != proposals.Failed {
				t.Fatalf("session %+v, proposal %s", s, f.get(p).Status)
			}
			f.wantBalances(1_000_000, 0, -1_000_000, 0)
			failed := f.events("tx.failed")
			if len(failed) != 1 || failed[0].Data["reason"] != "signing_failed" {
				t.Errorf("tx.failed events = %+v", failed)
			}
			f.process()
			if len(f.events("tx.failed")) != 1 || len(f.provider.callsOf("build")) != 1 {
				t.Error("a failed session was processed again")
			}
		})
	}
}

// Лимит комиссии заявки ниже настоящей комиссии провайдера: отказ приходит от самого провайдера.
func TestFeeLimitBelowRealFeeFailsProposal(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, actualFee-1)
	f.process()
	if s := f.session(p); s.Status != "failed" || s.Reason != "fee_limit_exceeded" {
		t.Errorf("session = %+v", s)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
}

// В учёте деньги есть, а в кошельке провайдера нет (например, ещё не подтверждены).
func TestProviderShortOfFundsFailsProposal(t *testing.T) {
	f := newFixture(t, 1_000_000, 10_000)
	p := f.approved(amount, maxFee)
	f.process()
	if s := f.session(p); s.Status != "failed" || s.Reason != "insufficient_funds" || f.get(p).Status != proposals.Failed {
		t.Errorf("session = %+v, proposal %s", s, f.get(p).Status)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
}

func TestTransientBuildErrorsRetryWithSameRequestID(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	f.provider.set(func(p *flakyProvider) { p.buildFailures = 2 })
	for range 2 {
		if err := f.processErr(); !errors.Is(err, errUnavailable) {
			t.Fatalf("process: %v", err)
		}
		if s := f.session(p); s.Status != "preparing_package" || f.get(p).Status != proposals.Approved {
			t.Fatalf("state after transient error: %+v, proposal %s", s, f.get(p).Status)
		}
		f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
	}
	f.process()
	s := f.session(p)
	if s.Status != "collecting_shares" || f.get(p).Status != proposals.Signing {
		t.Fatalf("after recovery: %+v", s)
	}
	builds := f.provider.callsOf("build")
	if len(builds) != 3 || builds[0].requestID != builds[1].requestID || builds[1].requestID != builds[2].requestID {
		t.Errorf("build calls = %+v, want three with one request id", builds)
	}
	if n := len(f.events("signing.package_ready")); n != 1 {
		t.Errorf("package_ready events = %d", n)
	}
}

// Сбой при сборке не мешает сессии, просроченной в этот момент: пакет находится повтором сборки и отменяется.
func TestExpiryWhilePackageIsUnknownRecoversAndCancelsIt(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	first := f.session(p)
	f.provider.set(func(p *flakyProvider) { p.buildFailures = 1_000 })
	if err := f.processErr(); !errors.Is(err, errUnavailable) {
		t.Fatalf("process: %v", err)
	}
	f.expire(first.ID)
	// Пакет мог быть собран, но неизвестен: отмену нельзя пропустить, а вслепую её не сделать.
	if err := f.processErr(); !errors.Is(err, errUnavailable) {
		t.Fatalf("process with unreachable provider: %v", err)
	}
	if rows := f.sessions(p); len(rows) != 1 || rows[0].Status != "expired" || f.get(p).Status != proposals.Approved {
		t.Fatalf("sessions = %+v: no replacement may exist before the cancel", rows)
	}
	if len(f.provider.callsOf("cancel")) != 0 {
		t.Fatal("cancel called without knowing the package")
	}
	f.provider.set(func(p *flakyProvider) { p.buildFailures = 0 })
	f.process()
	rows := f.sessions(p)
	if len(rows) != 2 || rows[0].Status != "expired" || rows[1].Status != "collecting_commitments" {
		t.Fatalf("sessions = %+v", rows)
	}
	cancels := f.provider.callsOf("cancel")
	if len(cancels) != 1 || !strings.HasPrefix(cancels[0].requestID, "signing:"+first.ID.String()) {
		t.Errorf("cancel calls = %+v", cancels)
	}
}

// Ответ на отправку потерялся, а транзакция уже ушла: резерв не трогаем, повтор идёт с тем же RequestID.
func TestAggregateTimeoutKeepsBroadcastingAndRetriesSameRequest(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)

	f.provider.set(func(p *flakyProvider) { p.aggregateLost = 2 })
	for range 2 {
		if err := f.processErr(); !errors.Is(err, errUnavailable) {
			t.Fatalf("process: %v", err)
		}
		if got := f.session(p); got.Status != "broadcasting" || f.get(p).Status != proposals.Signing {
			t.Fatalf("after lost response: session %s, proposal %s", got.Status, f.get(p).Status)
		}
		f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)
		if f.chainConfirmed() != 1_000_000-reserved+maxFee-actualFee {
			t.Fatalf("wallet balance = %d: the transaction did not leave", f.chainConfirmed())
		}
	}
	// Пока отправка не подтверждена, пакет живой: ни отмены, ни замены, даже по просроченному сроку.
	f.expire(s.ID)
	f.process()
	if got := f.session(p); got.Status != "broadcast" {
		t.Fatalf("session = %s, want broadcast", got.Status)
	}
	if len(f.provider.callsOf("cancel")) != 0 || len(f.sessions(p)) != 1 {
		t.Errorf("package cancelled or session replaced after a broadcast attempt: %d cancels", len(f.provider.callsOf("cancel")))
	}
	calls := f.provider.callsOf("aggregate")
	if len(calls) != 3 || calls[0].requestID != calls[1].requestID || calls[1].requestID != calls[2].requestID {
		t.Errorf("aggregate calls = %+v, want three with one request id", calls)
	}
	if f.chainConfirmed() != 1_000_000-reserved+maxFee-actualFee {
		t.Errorf("wallet balance = %d: a second transaction was sent", f.chainConfirmed())
	}
	if n := len(f.events("tx.broadcast")); n != 1 {
		t.Errorf("tx.broadcast events = %d", n)
	}
}

func TestInvalidShareRetiresAttemptAndFailsAfterLastOne(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)
	f.provider.set(func(p *flakyProvider) { p.aggregateErr = walletdomain.ErrInvalidShare })

	// Какая доля плохая, неизвестно, а nonces повторно не годятся: попытка закрывается, подписи собираются заново.
	f.process()
	rows := f.sessions(p)
	if len(rows) != 2 || rows[0].Status != "failed" || rows[0].Reason != "invalid_signature_share" || rows[1].Status != "collecting_commitments" {
		t.Fatalf("sessions = %+v", rows)
	}
	if cancels := f.provider.callsOf("cancel"); len(cancels) != 1 || cancels[0].requestID != s.PackageID {
		t.Errorf("cancel calls = %+v", cancels)
	}
	if got := f.get(p); got.Status != proposals.Approved {
		t.Errorf("proposal = %s, want approved", got.Status)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)

	// Последняя попытка: отказ провайдера закрывает заявку и возвращает резерв.
	second := rows[1]
	f.commit2(second.ID)
	f.process()
	f.exec("UPDATE signing_sessions SET attempt = $2 WHERE id = $1", second.ID, signingapp.DefaultMaxAttempts)
	f.mustShare(second.ID, 0)
	f.mustShare(second.ID, 1)
	f.process()
	if got := f.session(p); got.Status != "failed" || f.get(p).Status != proposals.Failed {
		t.Fatalf("last attempt: session %s, proposal %s", got.Status, f.get(p).Status)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
	if failed := f.events("tx.failed"); len(failed) != 1 || failed[0].Data["reason"] != "signing_failed" {
		t.Errorf("tx.failed events = %+v", failed)
	}
}

// commit2 присылает свежие commitments обоих подписантов.
func (f *fixture) commit2(sessionID uuid.UUID) {
	f.t.Helper()
	for user := range 2 {
		if _, err := f.commit(sessionID, user, "fresh-"+sessionID.String()+"-"+f.members[user].String()); err != nil {
			f.t.Fatal(err)
		}
	}
}

// Отказ провайдера при отправке не даёт права возвращать резерв, пока пакет не отменён.
func TestReserveIsHeldUntilPackageCancelAfterAggregateRefusal(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	f.mustShare(s.ID, 0)
	f.mustShare(s.ID, 1)
	f.provider.set(func(p *flakyProvider) {
		p.aggregateErr = walletdomain.ErrInsufficientFunds
		p.cancelFailures = 1
	})
	if err := f.processErr(); !errors.Is(err, errUnavailable) {
		t.Fatalf("process: %v", err)
	}
	if got := f.session(p); got.Status != "broadcasting" || f.get(p).Status != proposals.Signing {
		t.Fatalf("state before cancel succeeded: session %s, proposal %s", got.Status, f.get(p).Status)
	}
	f.wantBalances(1_000_000-reserved, reserved, -1_000_000, 0)

	f.process()
	if got := f.session(p); got.Status != "failed" || got.Reason != "insufficient_funds" || f.get(p).Status != proposals.Failed {
		t.Fatalf("after cancel: session %+v, proposal %s", got, f.get(p).Status)
	}
	f.wantBalances(1_000_000, 0, -1_000_000, 0)
}

func TestConcurrentLastSharesAndWorkersBroadcastOnce(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)

	var wg sync.WaitGroup
	for user := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.share(s.ID, user, "share-"+f.members[user].String()); err != nil {
				t.Errorf("share of user %d: %v", user, err)
			}
		}()
	}
	wg.Wait()
	if got := f.session(p); got.Status != "broadcasting" {
		t.Fatalf("session = %s after both shares", got.Status)
	}

	// Несколько экземпляров обработки отправляют одновременно: провайдер идемпотентен, итог записывается один раз.
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.svc.Signing.Process(ctx); err != nil {
				t.Errorf("process: %v", err)
			}
		}()
	}
	wg.Wait()
	got := f.get(p)
	if got.Status != proposals.Broadcast || got.Signing.Txid == nil {
		t.Fatalf("proposal = %+v", got)
	}
	txid := *got.Signing.Txid
	if n := len(f.events("tx.broadcast")); n != 1 {
		t.Errorf("tx.broadcast events = %d, want 1", n)
	}
	if f.chainConfirmed() != 1_000_000-reserved+maxFee-actualFee {
		t.Errorf("wallet balance = %d: the transaction was sent more than once", f.chainConfirmed())
	}

	// Одно и то же подтверждение, пришедшее одновременно, списывает деньги один раз.
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
				t.Errorf("confirm: %v", err)
			}
		}()
	}
	wg.Wait()
	f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	if n := len(f.events("tx.confirmed")); n != 1 || f.get(p).Status != proposals.Confirmed {
		t.Errorf("tx.confirmed events = %d, proposal %s", n, f.get(p).Status)
	}
}

// Подтверждение и отказ приходят одновременно: исход один, резерв закрыт ровно одной операцией.
func TestConcurrentConflictingOutcomesSettleExactlyOnce(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	txid := f.broadcast(p)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, txid, amount, actualFee); err != nil {
				t.Errorf("confirm: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := f.svc.Signing.OnTxFailed(ctx, f.fundID, txid, "rejected_by_network"); err != nil {
				t.Errorf("fail: %v", err)
			}
		}()
	}
	wg.Wait()
	switch got := f.get(p).Status; got {
	case proposals.Confirmed:
		f.wantBalances(1_000_000-reserved+(maxFee-actualFee), 0, -1_000_000+amount, actualFee)
	case proposals.Failed:
		f.wantBalances(1_000_000, 0, -1_000_000, 0)
	default:
		t.Fatalf("status = %s", got)
	}
	if n := len(f.events("tx.confirmed")) + len(f.events("tx.failed")); n != 1 {
		t.Errorf("outcome events = %d, want 1", n)
	}
}

func TestSessionAccessRules(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)
	stranger := f.user("stranger")

	// Не участник фонда не узнаёт, что сессия существует.
	_, err := f.svc.Signing.Get(ctx, stranger, s.ID)
	wantCode(t, err, "not_found")
	_, err = f.svc.Signing.GetPackage(ctx, stranger, s.ID)
	wantCode(t, err, "not_found")
	_, err = f.svc.Signing.SubmitShare(ctx, stranger, s.ID, []byte("share"))
	wantCode(t, err, "not_found")
	_, err = f.svc.Signing.SubmitCommitment(ctx, stranger, s.ID, []byte("commitment"))
	wantCode(t, err, "not_found")
	_, err = f.svc.Signing.Get(ctx, f.users[0], uuid.New())
	wantCode(t, err, "not_found")

	// Участник фонда, не выбранный подписант (bob не голосовал), получает 403.
	_, err = f.svc.Signing.Get(ctx, f.users[2], s.ID)
	wantCode(t, err, "forbidden")
	_, err = f.svc.Signing.GetPackage(ctx, f.users[2], s.ID)
	wantCode(t, err, "forbidden")
	_, err = f.share(s.ID, 2, "share-bob")
	wantCode(t, err, "forbidden")
	_, err = f.commit(s.ID, 2, "commitment-bob")
	wantCode(t, err, "forbidden")
	if got := f.session(p); got.Status != "collecting_shares" {
		t.Errorf("session = %s", got.Status)
	}
}

func TestShareRules(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	p := f.approved(amount, maxFee)
	s := f.ready(p)

	_, err := f.share(s.ID, 0, "")
	wantCode(t, err, "invalid_signature_share")
	_, err = f.svc.Signing.SubmitShare(ctx, f.users[0], s.ID, make([]byte, signing.MaxPayloadBytes+1))
	wantCode(t, err, "invalid_signature_share")
	if _, err := f.share(s.ID, 0, "share-a"); err != nil {
		t.Fatal(err)
	}
	// Принятая доля неизменяема; та же доля повторно принимается без побочных эффектов.
	_, err = f.share(s.ID, 0, "share-b")
	wantCode(t, err, "share_already_submitted")
	if view, err := f.share(s.ID, 0, "share-a"); err != nil || view.Status != signing.CollectingShares || !view.MyShareSubmitted {
		t.Errorf("replay of the same share: %+v, %v", view, err)
	}
	// Commitment уже есть у каждого подписанта: тот же принимается, другой нет.
	_, err = f.commit(s.ID, 0, "another-commitment")
	wantCode(t, err, "commitment_already_submitted")
	if _, err := f.share(s.ID, 1, "share-c"); err != nil {
		t.Fatal(err)
	}
	// Все доли собраны: повтор прежней доли успешен, любая новая это закрытая сессия.
	if view, err := f.share(s.ID, 1, "share-c"); err != nil || view.Status != signing.Broadcasting {
		t.Errorf("replay after the last share: %+v, %v", view, err)
	}
	_, err = f.share(s.ID, 1, "share-d")
	wantCode(t, err, "signing_session_closed")
	_, err = f.svc.Signing.GetPackage(ctx, f.users[0], s.ID)
	wantCode(t, err, "signing_session_closed")
	f.process()
	_, err = f.share(s.ID, 0, "share-d")
	wantCode(t, err, "signing_session_closed")
	if view, err := f.share(s.ID, 0, "share-a"); err != nil || view.Status != signing.Broadcast {
		t.Errorf("replay after broadcast: %+v, %v", view, err)
	}
	_, err = f.commit(s.ID, 0, "late")
	wantCode(t, err, "signing_session_closed")
}

// Исход, не дошедший событием, применяется сверкой с провайдером; повторный запуск не опрашивает его снова.
func TestReconcileAppliesOutcomeOfStuckBroadcast(t *testing.T) {
	f := newFixture(t, 1_000_000, 1_000_000)
	confirmedProposal := f.approved(amount, maxFee)
	confirmedTx := f.broadcast(confirmedProposal)
	failedProposal := f.approved(amount, maxFee)
	failedTx := f.broadcast(failedProposal)
	waitingProposal := f.approved(amount, maxFee)
	waitingTx := f.broadcast(waitingProposal)
	freshProposal := f.approved(amount, maxFee)
	freshTx := f.broadcast(freshProposal)
	for _, tx := range []string{confirmedTx, failedTx, waitingTx} {
		f.exec("UPDATE signing_sessions SET broadcast_at = now() - interval '1 hour' WHERE txid = $1", tx)
	}
	if err := f.fake.SimulateTxConfirmed(ctx, confirmedTx, 5); err != nil {
		t.Fatal(err)
	}
	if err := f.fake.SimulateTxFailed(ctx, failedTx); err != nil {
		t.Fatal(err)
	}
	if err := f.fake.SimulateTxConfirmed(ctx, freshTx, 5); err != nil {
		t.Fatal(err)
	}

	f.process()
	if got := f.get(confirmedProposal).Status; got != proposals.Confirmed {
		t.Errorf("confirmed proposal = %s", got)
	}
	if got := f.get(failedProposal).Status; got != proposals.Failed {
		t.Errorf("failed proposal = %s", got)
	}
	// Ещё не подтверждённая транзакция остаётся как есть, как и свежая: до срока сверки событие может прийти само.
	if got := f.get(waitingProposal).Status; got != proposals.Broadcast {
		t.Errorf("waiting proposal = %s", got)
	}
	if got := f.get(freshProposal).Status; got != proposals.Broadcast {
		t.Errorf("fresh proposal = %s", got)
	}
	// Четыре заявки по 115 000. Подтверждённая списана: 100 000 платёж и 10 000 комиссия из резерва, 5 000 вернулись.
	// Отказавшая вернула весь резерв, две остальные его ещё удерживают.
	f.wantBalances(1_000_000-4*reserved+(maxFee-actualFee)+reserved, 2*reserved, -1_000_000+amount, actualFee)
	statusCalls := len(f.provider.callsOf("status"))
	if statusCalls != 3 {
		t.Errorf("status calls = %d, want 3 (one per stuck transaction)", statusCalls)
	}
	f.process()
	if n := len(f.provider.callsOf("status")); n != statusCalls {
		t.Errorf("status polled again right away: %d calls", n)
	}
	// Повтор исхода из потока событий после сверки безопасен.
	if err := f.svc.Signing.OnTxConfirmed(ctx, f.fundID, confirmedTx, amount, actualFee); err != nil {
		t.Fatal(err)
	}
	if n := len(f.events("tx.confirmed")); n != 1 {
		t.Errorf("tx.confirmed events = %d", n)
	}
}
