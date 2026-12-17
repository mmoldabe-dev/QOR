package app_test

import (
	"context"
	"math"
	"os"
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
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

const recipient = "utest1recipientaddress"

type fixture struct {
	t       *testing.T
	svc     *services.Services
	fundID  uuid.UUID
	owner   uuid.UUID
	signers []uuid.UUID // owner и два участника с долей ключа
}

// newFixture создаёт активный фонд с порогом 2 и тремя подписантами. Создание ключа ещё
// не реализовано, поэтому подписанты и статус фонда выставляются напрямую в БД.
func newFixture(t *testing.T, balance int64) *fixture {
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
	f.signers = []uuid.UUID{f.owner, f.join("alice", membership.MemberRole), f.join("bob", membership.MemberRole)}
	for i, id := range f.signers {
		f.exec("UPDATE fund_members SET frost_identifier = $1 WHERE fund_id = $2 AND user_id = $3", i+1, f.fundID, id)
	}
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", f.fundID)
	if balance > 0 {
		f.deposit("seed", balance)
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
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.2.2."+name)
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

func (f *fixture) deposit(key string, amount int64) {
	f.t.Helper()
	if err := f.svc.Ledger.Deposit(ctx, f.fundID, key, ledgerdomain.Zatoshi(amount)); err != nil {
		f.t.Fatal(err)
	}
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

func (f *fixture) create(author uuid.UUID, amount, fee int64) proposals.Proposal {
	f.t.Helper()
	p, err := f.svc.Proposals.Create(ctx, author, f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: amount, MaxFeeZat: fee, Recipient: recipient, Purpose: "Жильё"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// commitmentFor даёт свежий commitment под голос: один и тот же нельзя использовать дважды.
func commitmentFor(voter uuid.UUID, p proposals.Proposal) []byte {
	return []byte("commitment-" + voter.String() + "-" + p.ID.String() + "-" + string(rune('0'+p.Version)))
}

func (f *fixture) approve(voter uuid.UUID, p proposals.Proposal) (proposals.Proposal, error) {
	return f.svc.Proposals.Vote(ctx, voter, p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Approve, Commitment: commitmentFor(voter, p)})
}

func (f *fixture) reject(voter uuid.UUID, p proposals.Proposal) (proposals.Proposal, error) {
	return f.svc.Proposals.Vote(ctx, voter, p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Reject})
}

func (f *fixture) mustApprove(voter uuid.UUID, p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	got, err := f.approve(voter, p)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *fixture) mustReject(voter uuid.UUID, p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	got, err := f.reject(voter, p)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func (f *fixture) get(p proposals.Proposal) proposals.Proposal {
	f.t.Helper()
	got, err := f.svc.Proposals.Get(ctx, f.owner, p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func TestThresholdApprovalReservesAmountWithFee(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 15_000)
	if p.Status != proposals.Voting || p.Votes.Eligible != 3 || p.Votes.Threshold != 2 || p.Version != 1 {
		t.Fatalf("created = %+v", p)
	}

	p1 := f.mustApprove(f.signers[0], p)
	if p1.Status != proposals.Voting || p1.Votes.Approvals != 1 || p1.Votes.MyDecision == nil || *p1.Votes.MyDecision != proposals.Approve {
		t.Errorf("after first approval = %+v", p1)
	}
	if f.balance("hold:outgoing") != 0 {
		t.Error("money reserved before the threshold")
	}

	p2 := f.mustApprove(f.signers[1], p)
	if p2.Status != proposals.Approved || p2.Votes.Approvals != 2 {
		t.Errorf("after threshold = %+v", p2)
	}
	if hold, avail := f.balance("hold:outgoing"), f.balance("fund:available"); hold != 115_000 || avail != 885_000 {
		t.Errorf("hold = %d, available = %d, want 115000 and 885000", hold, avail)
	}
	if _, err := f.approve(f.signers[2], p); err == nil {
		t.Error("vote after approval accepted")
	} else {
		wantCode(t, err, "proposal_state_conflict")
	}
}

func TestInsufficientFundsKeepsVotesAndRetryReserves(t *testing.T) {
	f := newFixture(t, 50_000)
	p := f.create(f.signers[0], 100_000, 10_000)
	f.mustApprove(f.signers[0], p)
	got := f.mustApprove(f.signers[1], p)
	if got.Status != proposals.InsufficientFunds || got.Votes.Approvals != 2 {
		t.Fatalf("status = %s, approvals = %d, want insufficient_funds and 2", got.Status, got.Votes.Approvals)
	}
	if f.balance("hold:outgoing") != 0 {
		t.Error("reserved despite shortage")
	}

	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.get(p).Status != proposals.InsufficientFunds {
		t.Errorf("retry without money: err = %v, status = %s", err, f.get(p).Status)
	}
	f.deposit("top-up", 100_000)
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(p).Status != proposals.Approved || f.balance("hold:outgoing") != 110_000 || f.balance("fund:available") != 40_000 {
		t.Errorf("after top-up: status = %s, hold = %d, available = %d", f.get(p).Status, f.balance("hold:outgoing"), f.balance("fund:available"))
	}
	// Повторный проход не резервирует второй раз.
	if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil || f.balance("hold:outgoing") != 110_000 {
		t.Errorf("second retry: err = %v, hold = %d", err, f.balance("hold:outgoing"))
	}
}

func TestVoteRules(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 1_000)
	f.mustApprove(f.signers[1], p)

	_, err := f.approve(f.signers[1], p)
	wantCode(t, err, "vote_already_cast")

	stale := p
	stale.Version = 2
	_, err = f.approve(f.signers[2], stale)
	wantCode(t, err, "proposal_changed")

	// Участник без доли ключа не голосует.
	nonSigner := f.join("carol", membership.MemberRole)
	_, err = f.approve(nonSigner, p)
	wantCode(t, err, "forbidden")
	// Чужой не видит заявку.
	_, err = f.approve(f.user("stranger"), p)
	wantCode(t, err, "not_found")

	_, err = f.svc.Proposals.Vote(ctx, f.signers[2], p.ID, proposalsapp.VoteInput{Version: 1, Decision: proposals.Approve})
	wantCode(t, err, "invalid_commitment")
	_, err = f.svc.Proposals.Vote(ctx, f.signers[2], p.ID, proposalsapp.VoteInput{Version: 1, Decision: proposals.Reject, Commitment: []byte{1, 2, 3}})
	wantCode(t, err, "invalid_commitment")
}

func TestRejectedWhenThresholdUnreachable(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 1_000)
	if got := f.mustReject(f.signers[1], p); got.Status != proposals.Voting {
		t.Fatalf("one rejection of three: status = %s", got.Status)
	}
	got := f.mustReject(f.signers[2], p)
	if got.Status != proposals.Rejected || got.Votes.Rejections != 2 {
		t.Errorf("after two rejections = %+v", got)
	}
	if f.balance("hold:outgoing") != 0 {
		t.Error("money reserved for a rejected proposal")
	}
}

func TestUpdateResetsVotesAndBumpsVersion(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[1], 100_000, 1_000)
	f.mustApprove(f.signers[0], p)

	purpose := "Аванс"
	_, err := f.svc.Proposals.Update(ctx, f.signers[0], p.ID, proposalsapp.UpdateInput{Version: 1, Purpose: &purpose})
	wantCode(t, err, "forbidden") // чужая заявка

	same := "Жильё"
	unchanged, err := f.svc.Proposals.Update(ctx, f.signers[1], p.ID, proposalsapp.UpdateInput{Version: 1, Purpose: &same})
	if err != nil || unchanged.Version != 1 || unchanged.Votes.Approvals != 1 {
		t.Fatalf("no-op update: %+v, %v", unchanged, err)
	}

	updated, err := f.svc.Proposals.Update(ctx, f.signers[1], p.ID, proposalsapp.UpdateInput{Version: 1, Purpose: &purpose})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Purpose != "Аванс" || updated.Status != proposals.Voting || updated.Votes.Approvals != 0 || updated.Votes.MyDecision != nil {
		t.Errorf("updated = %+v", updated)
	}
	_, err = f.svc.Proposals.Update(ctx, f.signers[1], p.ID, proposalsapp.UpdateInput{Version: 1, Purpose: &same})
	wantCode(t, err, "proposal_changed")
	_, err = f.approve(f.signers[2], p) // голос за версию 1
	wantCode(t, err, "proposal_changed")

	// Тот же участник голосует за новую версию заново.
	got := f.mustApprove(f.signers[0], updated)
	if got.Votes.Approvals != 1 {
		t.Errorf("approvals of v2 = %d, want 1", got.Votes.Approvals)
	}
}

func TestUpdateFromInsufficientFundsReturnsToVoting(t *testing.T) {
	f := newFixture(t, 50_000)
	p := f.create(f.signers[0], 100_000, 0)
	f.mustApprove(f.signers[0], p)
	f.mustApprove(f.signers[1], p)
	amount := int64(20_000)
	got, err := f.svc.Proposals.Update(ctx, f.signers[0], p.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount})
	if err != nil || got.Status != proposals.Voting || got.Version != 2 || got.Votes.Approvals != 0 {
		t.Errorf("updated = %+v, %v", got, err)
	}
}

func TestCancelRules(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 1_000)

	_, err := f.svc.Proposals.Cancel(ctx, f.signers[1], p.ID, 1)
	wantCode(t, err, "forbidden")
	_, err = f.svc.Proposals.Cancel(ctx, f.signers[0], p.ID, 2)
	wantCode(t, err, "proposal_changed")
	got, err := f.svc.Proposals.Cancel(ctx, f.signers[0], p.ID, 1)
	if err != nil || got.Status != proposals.Cancelled {
		t.Fatalf("cancel: %+v, %v", got, err)
	}
	_, err = f.approve(f.signers[1], p)
	wantCode(t, err, "proposal_state_conflict")

	// Одобренную заявку отменить нельзя, резерв остаётся.
	q := f.create(f.signers[0], 100_000, 1_000)
	f.mustApprove(f.signers[0], q)
	f.mustApprove(f.signers[1], q)
	_, err = f.svc.Proposals.Cancel(ctx, f.signers[0], q.ID, 1)
	wantCode(t, err, "proposal_state_conflict")
	if f.balance("hold:outgoing") != 101_000 {
		t.Errorf("hold = %d, want 101000", f.balance("hold:outgoing"))
	}
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t, 1_000_000)
	restricted := f.join("viewer", membership.Restricted)
	valid := proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: 1000, MaxFeeZat: 10, Recipient: recipient, Purpose: "Жильё"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	cases := []struct {
		name   string
		actor  uuid.UUID
		mutate func(*proposalsapp.CreateInput)
		code   string
	}{
		{"restricted member", restricted, func(*proposalsapp.CreateInput) {}, "forbidden"},
		{"stranger", uuid.New(), func(*proposalsapp.CreateInput) {}, "not_found"},
		{"zero amount", f.owner, func(in *proposalsapp.CreateInput) { in.Terms.AmountZat = 0 }, "invalid_amount"},
		{"negative fee", f.owner, func(in *proposalsapp.CreateInput) { in.Terms.MaxFeeZat = -1 }, "invalid_fee_limit"},
		{"overflow", f.owner, func(in *proposalsapp.CreateInput) { in.Terms.AmountZat, in.Terms.MaxFeeZat = 1, math.MaxInt64 }, "invalid_fee_limit"},
		{"bad recipient", f.owner, func(in *proposalsapp.CreateInput) { in.Terms.Recipient = "t1notatestnetunified" }, "invalid_recipient"},
		{"blank purpose", f.owner, func(in *proposalsapp.CreateInput) { in.Terms.Purpose = "  " }, "validation_failed"},
		{"expired", f.owner, func(in *proposalsapp.CreateInput) { in.ExpiresAt = time.Now().Add(-time.Minute) }, "validation_failed"},
	}
	for _, c := range cases {
		in := valid
		c.mutate(&in)
		_, err := f.svc.Proposals.Create(ctx, c.actor, f.fundID, in)
		t.Run(c.name, func(t *testing.T) { wantCode(t, err, c.code) })
	}

	// Фонд без ключа расходов не принимает.
	f.exec("UPDATE funds SET status = 'keygen' WHERE id = $1", f.fundID)
	_, err := f.svc.Proposals.Create(ctx, f.owner, f.fundID, valid)
	wantCode(t, err, "fund_state_conflict")
}

func TestExpireDueClosesOnlyExpiredOpenProposals(t *testing.T) {
	f := newFixture(t, 1_000_000)
	stale := f.create(f.signers[0], 100_000, 0)
	fresh := f.create(f.signers[0], 100_000, 0)
	approved := f.create(f.signers[0], 100_000, 0)
	f.mustApprove(f.signers[0], approved)
	f.mustApprove(f.signers[1], approved)
	f.exec("UPDATE proposals SET expires_at = now() - interval '1 minute' WHERE id = ANY($1)", []uuid.UUID{stale.ID, approved.ID})

	if _, err := f.approve(f.signers[1], stale); err == nil {
		t.Error("vote after the deadline accepted")
	} else {
		wantCode(t, err, "proposal_state_conflict")
	}
	if err := f.svc.Proposals.ExpireDue(ctx); err != nil {
		t.Fatal(err)
	}
	if f.get(stale).Status != proposals.Expired || f.get(fresh).Status != proposals.Voting || f.get(approved).Status != proposals.Approved {
		t.Errorf("statuses: stale = %s, fresh = %s, approved = %s", f.get(stale).Status, f.get(fresh).Status, f.get(approved).Status)
	}
}

func TestListPaginatesNewestFirstWithMyDecision(t *testing.T) {
	f := newFixture(t, 1_000_000)
	var created []proposals.Proposal
	for range 3 {
		created = append(created, f.create(f.signers[0], 1000, 0))
	}
	f.mustApprove(f.signers[1], created[2])

	page, err := f.svc.Proposals.List(ctx, f.signers[1], f.fundID, nil, 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("page 1: %+v, %v", page, err)
	}
	if page.Items[0].ID != created[2].ID || page.Items[1].ID != created[1].ID {
		t.Errorf("order = %v, %v", page.Items[0].ID, page.Items[1].ID)
	}
	if d := page.Items[0].Votes.MyDecision; d == nil || *d != proposals.Approve || page.Items[1].Votes.MyDecision != nil {
		t.Errorf("my decisions = %v, %v", page.Items[0].Votes.MyDecision, page.Items[1].Votes.MyDecision)
	}
	next, err := f.svc.Proposals.List(ctx, f.signers[1], f.fundID, &proposalsapp.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}, 2)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != created[0].ID || next.NextCursor != nil {
		t.Errorf("page 2: %+v, %v", next, err)
	}
	if _, err := f.svc.Proposals.List(ctx, uuid.New(), f.fundID, nil, 2); err == nil {
		t.Error("stranger lists proposals")
	}
}

// Две заявки на 60% баланса каждая: параллельные одобрения не должны уйти в минус.
func TestConcurrentApprovalsNeverOverspend(t *testing.T) {
	f := newFixture(t, 100_000)
	a := f.create(f.signers[0], 60_000, 0)
	b := f.create(f.signers[0], 60_000, 0)

	var wg sync.WaitGroup
	for _, p := range []proposals.Proposal{a, b} {
		for _, voter := range f.signers[:2] {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := f.approve(voter, p); err != nil {
					t.Errorf("vote: %v", err)
				}
			}()
		}
	}
	wg.Wait()

	statuses := map[proposals.Status]int{f.get(a).Status: 1}
	statuses[f.get(b).Status]++
	if statuses[proposals.Approved] != 1 || statuses[proposals.InsufficientFunds] != 1 {
		t.Errorf("statuses = %v, want one approved and one insufficient_funds", statuses)
	}
	if hold, avail := f.balance("hold:outgoing"), f.balance("fund:available"); hold != 60_000 || avail != 40_000 {
		t.Errorf("hold = %d, available = %d", hold, avail)
	}
}

// Отмена и последний голос идут наперегонки: итог один из двух, и резерв всегда ему соответствует.
func TestCancelRacesWithApproval(t *testing.T) {
	f := newFixture(t, 1_000_000)
	approvedCount := int64(0)
	for i := range 6 {
		p := f.create(f.signers[0], 10_000, 0)
		f.mustApprove(f.signers[1], p)
		var voteErr, cancelErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, voteErr = f.approve(f.signers[2], p) }()
		go func() { defer wg.Done(); _, cancelErr = f.svc.Proposals.Cancel(ctx, f.signers[0], p.ID, 1) }()
		wg.Wait()

		got := f.get(p)
		switch got.Status {
		case proposals.Approved:
			approvedCount++
			if cancelErr == nil || voteErr != nil {
				t.Errorf("round %d: approved but vote err = %v, cancel err = %v", i, voteErr, cancelErr)
			}
		case proposals.Cancelled:
			if voteErr == nil || cancelErr != nil {
				t.Errorf("round %d: cancelled but vote err = %v, cancel err = %v", i, voteErr, cancelErr)
			}
		default:
			t.Errorf("round %d: status = %s", i, got.Status)
		}
		if hold := f.balance("hold:outgoing"); hold != 10_000*approvedCount {
			t.Errorf("round %d: hold = %d, want %d", i, hold, 10_000*approvedCount)
		}
	}
}

type sessionRow struct {
	Status    string
	Attempt   int
	Version   int32
	Recipient string
	Amount    int64
	MaxFee    int64
	Deadline  time.Time
}

func (f *fixture) sessions(p proposals.Proposal) []sessionRow {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, `SELECT status, attempt, proposal_version, recipient, amount_zat, max_fee_zat, deadline
		FROM signing_sessions WHERE proposal_id = $1 ORDER BY attempt`, p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []sessionRow
	for rows.Next() {
		var r sessionRow
		if err := rows.Scan(&r.Status, &r.Attempt, &r.Version, &r.Recipient, &r.Amount, &r.MaxFee, &r.Deadline); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// memberOf возвращает идентификатор участника фонда для пользователя.
func (f *fixture) memberOf(user uuid.UUID) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1 AND user_id = $2", f.fundID, user).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// Одобрение создаёт сессию подписи: подписанты это проголосовавшие за, commitments берутся из их голосов.
func TestApprovalStartsSigningSessionForApprovers(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 15_000)
	if rows := f.sessions(p); len(rows) != 0 {
		t.Fatalf("session exists while voting: %+v", rows)
	}
	if got := f.get(p); got.Signing.SessionID != nil || got.Signing.ExpiresAt != nil || got.Signing.Txid != nil {
		t.Errorf("signing info while voting: %+v", got.Signing)
	}
	f.mustReject(f.signers[2], p)
	for i, commitment := range [][]byte{{9, 9, 9, 1}, {9, 9, 9, 2}} {
		if _, err := f.svc.Proposals.Vote(ctx, f.signers[i], p.ID, proposalsapp.VoteInput{Version: 1, Decision: proposals.Approve, Commitment: commitment}); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.get(p); got.Status != proposals.Approved {
		t.Fatalf("status = %s", got.Status)
	}

	rows := f.sessions(p)
	if len(rows) != 1 {
		t.Fatalf("sessions = %+v, want exactly one", rows)
	}
	if s := rows[0]; s.Status != "preparing_package" || s.Attempt != 1 || s.Version != 1 || s.Recipient != recipient || s.Amount != 100_000 || s.MaxFee != 15_000 {
		t.Errorf("session = %+v", s)
	}
	if d := time.Until(rows[0].Deadline); d < 14*time.Minute || d > 16*time.Minute {
		t.Errorf("deadline in %v, want about 15 minutes", d)
	}
	signers, err := f.svc.DB.Pool().Query(ctx, "SELECT member_id, commitment FROM signing_signers ORDER BY commitment")
	if err != nil {
		t.Fatal(err)
	}
	defer signers.Close()
	want := []struct {
		member     uuid.UUID
		commitment []byte
	}{{f.memberOf(f.signers[0]), []byte{9, 9, 9, 1}}, {f.memberOf(f.signers[1]), []byte{9, 9, 9, 2}}}
	for i := 0; signers.Next(); i++ {
		var member uuid.UUID
		var commitment []byte
		if err := signers.Scan(&member, &commitment); err != nil {
			t.Fatal(err)
		}
		if i >= len(want) || member != want[i].member || string(commitment) != string(want[i].commitment) {
			t.Errorf("signer %d = %s %v, want %+v", i, member, commitment, want)
		}
	}

	// Идентификатор сессии получают только подписанты; срок виден всем участникам.
	for i, wantSession := range []bool{true, true, false} {
		got, err := f.svc.Proposals.Get(ctx, f.signers[i], p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if (got.Signing.SessionID != nil) != wantSession || got.Signing.ExpiresAt == nil || got.Signing.Txid != nil {
			t.Errorf("member %d sees %+v", i, got.Signing)
		}
	}
	page, err := f.svc.Proposals.List(ctx, f.signers[0], f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Signing.SessionID == nil {
		t.Errorf("list = %+v, %v", page, err)
	}
}

func TestApprovalAfterTopUpStartsExactlyOneSession(t *testing.T) {
	f := newFixture(t, 50_000)
	p := f.create(f.signers[0], 100_000, 10_000)
	f.mustApprove(f.signers[0], p)
	f.mustApprove(f.signers[1], p)
	if got := f.get(p); got.Status != proposals.InsufficientFunds || len(f.sessions(p)) != 0 {
		t.Fatalf("status = %s, sessions = %d: a session must not start before the reserve", got.Status, len(f.sessions(p)))
	}
	if got := f.get(p); got.Signing.SessionID != nil || got.Signing.ExpiresAt != nil {
		t.Errorf("signing info before approval: %+v", got.Signing)
	}
	f.deposit("top-up", 100_000)
	for range 2 {
		if err := f.svc.Proposals.RetryInsufficient(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.get(p); got.Status != proposals.Approved || len(f.sessions(p)) != 1 {
		t.Errorf("status = %s, sessions = %d, want approved and one session", got.Status, len(f.sessions(p)))
	}
}

// Статусы ветки подписи достижимы только через Advance, и только по допустимым переходам.
func TestAdvanceFollowsSigningBranch(t *testing.T) {
	f := newFixture(t, 1_000_000)
	p := f.create(f.signers[0], 100_000, 15_000)
	err := f.svc.Proposals.Advance(ctx, p.ID, []proposals.Status{proposals.Voting}, proposals.Signing)
	wantCode(t, err, "proposal_state_conflict") // голосование в подпись не переходит
	f.mustApprove(f.signers[0], p)
	f.mustApprove(f.signers[1], p)

	for _, step := range []struct {
		from []proposals.Status
		to   proposals.Status
		ok   bool
	}{
		{[]proposals.Status{proposals.Approved}, proposals.Confirmed, false},
		{[]proposals.Status{proposals.Signing}, proposals.Broadcast, false}, // статус другой
		{[]proposals.Status{proposals.Approved}, proposals.Signing, true},
		{[]proposals.Status{proposals.Approved}, proposals.Signing, false},
		{[]proposals.Status{proposals.Signing, proposals.Approved}, proposals.Approved, true},
		{[]proposals.Status{proposals.Approved}, proposals.Signing, true},
		{[]proposals.Status{proposals.Signing}, proposals.Broadcast, true},
		{[]proposals.Status{proposals.Broadcast}, proposals.Confirmed, true},
		{[]proposals.Status{proposals.Confirmed}, proposals.Failed, false}, // исход окончателен
		{[]proposals.Status{proposals.Confirmed}, proposals.Approved, false},
	} {
		err := f.svc.Proposals.Advance(ctx, p.ID, step.from, step.to)
		if step.ok && err != nil {
			t.Fatalf("advance %v -> %s: %v", step.from, step.to, err)
		}
		if !step.ok {
			wantCode(t, err, "proposal_state_conflict")
		}
	}
	if got := f.get(p); got.Status != proposals.Confirmed {
		t.Errorf("status = %s", got.Status)
	}
}

// Те же nonces под другим сообщением раскрывают долю ключа: commitment участника годится для
// одного голоса за всё время, в какой бы заявке и версии он ни повторился.
func TestCommitmentReuseIsRejectedAtVoteTime(t *testing.T) {
	f := newFixture(t, 1_000_000)
	a := f.create(f.signers[0], 100_000, 1_000)
	b := f.create(f.signers[0], 100_000, 1_000)
	shared := []byte("shared-nonce-commitment")
	vote := func(voter uuid.UUID, p proposals.Proposal, commitment []byte) error {
		_, err := f.svc.Proposals.Vote(ctx, voter, p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Approve, Commitment: commitment})
		return err
	}
	if err := vote(f.signers[0], a, shared); err != nil {
		t.Fatal(err)
	}
	// Другая заявка того же участника: отклоняется только этот голос, голоса не остаётся.
	wantCode(t, vote(f.signers[0], b, shared), "invalid_commitment")
	if got := f.get(b); got.Votes.Approvals != 0 {
		t.Errorf("rejected vote was recorded: %+v", got.Votes)
	}
	// Другие голосующие и сам участник со свежим commitment не затронуты.
	if err := vote(f.signers[1], b, shared); err != nil {
		t.Errorf("another member may use the same bytes: %v", err)
	}
	if err := vote(f.signers[0], b, []byte("fresh-commitment")); err != nil {
		t.Fatal(err)
	}
	if got := f.get(b); got.Status != proposals.Approved || got.Votes.Approvals != 2 {
		t.Errorf("proposal b = %+v", got)
	}
	// Новая версия той же заявки это другое сообщение: тот же commitment снова нельзя.
	c := f.create(f.signers[2], 100_000, 1_000)
	if err := vote(f.signers[2], c, []byte("c-v1")); err != nil {
		t.Fatal(err)
	}
	amount := int64(200_000)
	updated, err := f.svc.Proposals.Update(ctx, f.signers[2], c.ID, proposalsapp.UpdateInput{Version: 1, AmountZat: &amount})
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, vote(f.signers[2], updated, []byte("c-v1")), "invalid_commitment")
	if err := vote(f.signers[2], updated, []byte("c-v2")); err != nil {
		t.Errorf("fresh commitment for the new version: %v", err)
	}
}
