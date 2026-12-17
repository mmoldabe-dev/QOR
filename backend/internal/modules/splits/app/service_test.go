package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	splitsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type person struct {
	user   uuid.UUID
	member uuid.UUID
}

type fixture struct {
	t                                *testing.T
	svc                              *services.Services
	fundID                           uuid.UUID
	owner, admin, member, restricted person
	outsider                         uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc}
	ownerUser := f.user("owner")
	fund, err := svc.Funds.Create(ctx, ownerUser, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.owner = f.person(ownerUser)
	f.admin = f.join("admin", membership.MemberRole)
	if _, err := svc.Members.UpdateRole(ctx, f.owner.user, f.fundID, f.admin.member, membership.Admin); err != nil {
		t.Fatal(err)
	}
	f.member = f.join("member", membership.MemberRole)
	f.restricted = f.join("restricted", membership.Restricted)
	f.outsider = f.user("outsider")
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.3.3."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) person(user uuid.UUID) person {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return person{user: user, member: m.ID}
}

func (f *fixture) join(name string, role membership.Role) person {
	f.t.Helper()
	user := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner.user, f.fundID, role, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, user, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return f.person(user)
}

func (f *fixture) equal(author person, total int64, payer person, holders ...person) (domain.Split, error) {
	ids := make([]uuid.UUID, len(holders))
	for i, h := range holders {
		ids[i] = h.member
	}
	return f.svc.Splits.Create(ctx, author.user, f.fundID, splitsapp.CreateInput{Title: "Ужин", TotalZat: total, PaidByMemberID: payer.member, MemberIDs: ids})
}

func (f *fixture) mustEqual(author person, total int64, payer person, holders ...person) domain.Split {
	f.t.Helper()
	s, err := f.equal(author, total, payer, holders...)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixture) debts(user uuid.UUID) splitsapp.Summary {
	f.t.Helper()
	d, err := f.svc.Splits.Debts(ctx, user, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func owed(t *testing.T, s splitsapp.Summary, m person) (owed, owes int64) {
	t.Helper()
	for _, b := range s.Balances {
		if b.MemberID == m.member {
			return b.Owed(), b.Owes()
		}
	}
	return 0, 0
}

func TestCreateEqualSplitRoundsAndRecordsEverythingAtomically(t *testing.T) {
	f := newFixture(t)
	// Плательщик не держатель доли: ему ничего не должны за себя.
	s := f.mustEqual(f.member, 10_000_000, f.admin, f.owner, f.member, f.restricted)
	want := []int64{3333334, 3333333, 3333333}
	for i, sh := range s.Shares {
		if sh.ShareZat != want[i] {
			t.Fatalf("share %d = %d", i, sh.ShareZat)
		}
	}
	if s.Shares[0].MemberID != f.owner.member || s.CreatedByMemberID != f.member.member || s.PaidByMemberID != f.admin.member {
		t.Fatalf("unexpected split %+v", s)
	}
	d := f.debts(f.restricted.user)
	if o, _ := owed(t, d, f.admin); o != 10_000_000 {
		t.Fatalf("payer owed = %d", o)
	}
	if _, w := owed(t, d, f.owner); w != 3333334 {
		t.Fatalf("owner owes = %d", w)
	}
	if len(d.Transfers) != 3 {
		t.Fatalf("transfers = %+v", d.Transfers)
	}
	if f.count("SELECT count(*) FROM audit_log WHERE action = 'split.created'") != 1 {
		t.Error("audit entry missing")
	}
	var data []byte
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT data FROM outbox WHERE type = 'split.created'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(data, &event); err != nil || event["total_zat"] != "10000000" || event["split_id"] != s.ID.String() || len(event) != 4 {
		t.Fatalf("event = %s, %v", data, err)
	}
}

func TestCreateExplicitSharesKeepsInputOrder(t *testing.T) {
	f := newFixture(t)
	in := splitsapp.CreateInput{Title: "Аренда", TotalZat: 100, PaidByMemberID: f.owner.member, Shares: []domain.Share{
		{MemberID: f.member.member, ShareZat: 70}, {MemberID: f.admin.member, ShareZat: 0}, {MemberID: f.owner.member, ShareZat: 30},
	}}
	s, err := f.svc.Splits.Create(ctx, f.admin.user, f.fundID, in)
	if err != nil {
		t.Fatal(err)
	}
	for i, sh := range s.Shares {
		if sh != in.Shares[i] {
			t.Fatalf("share %d = %+v", i, sh)
		}
	}
	page, err := f.svc.Splits.List(ctx, f.restricted.user, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Shares) != 3 || page.Items[0].Shares[0].ShareZat != 70 {
		t.Fatalf("list: %+v, %v", page, err)
	}
	d := f.debts(f.owner.user)
	if o, _ := owed(t, d, f.owner); o != 70 {
		t.Fatalf("owner owed %d", o)
	}
	if _, w := owed(t, d, f.member); w != 70 {
		t.Fatalf("member owes %d", w)
	}
}

func TestCreateRejectsInconsistentSplits(t *testing.T) {
	f := newFixture(t)
	both := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member,
		MemberIDs: []uuid.UUID{f.owner.member}, Shares: []domain.Share{{MemberID: f.owner.member, ShareZat: 10}}}
	neither := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member}
	sumMismatch := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member, Shares: []domain.Share{{MemberID: f.owner.member, ShareZat: 9}}}
	dupes := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member, MemberIDs: []uuid.UUID{f.owner.member, f.owner.member}}
	allZero := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member, Shares: []domain.Share{{MemberID: f.owner.member, ShareZat: 0}}}
	unknownHolder := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member, MemberIDs: []uuid.UUID{f.owner.member, uuid.New()}}
	unknownPayer := splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: uuid.New(), MemberIDs: []uuid.UUID{f.owner.member}}
	for name, in := range map[string]splitsapp.CreateInput{
		"both": both, "neither": neither, "sum mismatch": sumMismatch, "duplicates": dupes, "all zero": allZero,
		"unknown holder": unknownHolder, "unknown payer": unknownPayer,
	} {
		if _, err := f.svc.Splits.Create(ctx, f.owner.user, f.fundID, in); !errors.Is(err, domain.ErrInvalidSplit) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Участник чужого фонда не может быть ни плательщиком, ни держателем доли.
	other := newFixture(t)
	if _, err := f.svc.Splits.Create(ctx, f.owner.user, f.fundID, splitsapp.CreateInput{
		Title: "x", TotalZat: 10, PaidByMemberID: other.owner.member, MemberIDs: []uuid.UUID{f.owner.member}}); !errors.Is(err, domain.ErrInvalidSplit) {
		t.Errorf("foreign payer: %v", err)
	}
	if _, err := f.svc.Splits.Create(ctx, f.owner.user, f.fundID, splitsapp.CreateInput{TotalZat: 10, PaidByMemberID: f.owner.member, MemberIDs: []uuid.UUID{f.owner.member}}); err == nil {
		t.Error("empty title accepted")
	} else if got, ok := apperr.As(err); !ok || got.Kind != apperr.Validation {
		t.Errorf("empty title: %v", err)
	}
	if f.count("SELECT count(*) FROM splits") != 0 || f.count("SELECT count(*) FROM outbox WHERE type = 'split.created'") != 0 {
		t.Error("rejected split left traces")
	}
}

func TestAuthorizationMatrix(t *testing.T) {
	f := newFixture(t)
	f.mustEqual(f.owner, 100, f.owner, f.owner, f.member)

	for name, p := range map[string]person{"owner": f.owner, "admin": f.admin, "member": f.member} {
		if _, err := f.equal(p, 10, p, p); err != nil {
			t.Errorf("%s create: %v", name, err)
		}
	}
	if _, err := f.equal(f.restricted, 10, f.restricted, f.restricted); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("restricted create: %v", err)
	}
	// Ограниченный участник может быть держателем доли и плательщиком, а читать может всё.
	if _, err := f.equal(f.owner, 10, f.restricted, f.restricted, f.owner); err != nil {
		t.Errorf("restricted as payer: %v", err)
	}
	if _, err := f.svc.Splits.List(ctx, f.restricted.user, f.fundID, nil, 10); err != nil {
		t.Errorf("restricted list: %v", err)
	}
	if _, err := f.svc.Splits.Debts(ctx, f.restricted.user, f.fundID); err != nil {
		t.Errorf("restricted debts: %v", err)
	}

	// Посторонний видит фонд как несуществующий.
	if _, err := f.svc.Splits.Create(ctx, f.outsider, f.fundID, splitsapp.CreateInput{Title: "x", TotalZat: 10, PaidByMemberID: f.owner.member, MemberIDs: []uuid.UUID{f.owner.member}}); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider create: %v", err)
	}
	if _, err := f.svc.Splits.List(ctx, f.outsider, f.fundID, nil, 10); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider list: %v", err)
	}
	if _, err := f.svc.Splits.Debts(ctx, f.outsider, f.fundID); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider debts: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.outsider, f.fundID, f.member.member, 1); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("outsider settle: %v", err)
	}
}

func TestListSplitsNewestFirstWithCursor(t *testing.T) {
	f := newFixture(t)
	var created []uuid.UUID
	for range 5 {
		created = append(created, f.mustEqual(f.owner, 10, f.owner, f.owner, f.member).ID)
	}
	var got []uuid.UUID
	var after *splitsapp.Cursor
	for pages := 0; pages < 5; pages++ {
		page, err := f.svc.Splits.List(ctx, f.member.user, f.fundID, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range page.Items {
			got = append(got, s.ID)
		}
		if page.NextCursor == nil {
			break
		}
		after = page.NextCursor
	}
	if len(got) != 5 {
		t.Fatalf("got %d items", len(got))
	}
	for i := range got {
		if got[i] != created[len(created)-1-i] {
			t.Fatalf("item %d out of order", i)
		}
	}
}

func TestSettlementRulesAndBound(t *testing.T) {
	f := newFixture(t)
	// Участник должен владельцу 100, админ владельцу 50.
	f.mustEqual(f.owner, 300, f.owner, f.member, f.admin, f.owner)

	// Только кредитор записывает расчёт: должник не может "списать" свой долг.
	if _, err := f.svc.Splits.Settle(ctx, f.member.user, f.fundID, f.owner.member, 10); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("debtor settles as creditor: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.owner.member, 10); !errors.Is(err, domain.ErrSelfSettlement) {
		t.Errorf("self: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 101); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("above debt: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.restricted.member, 1); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("no debt: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 0); err == nil {
		t.Error("zero amount accepted")
	}
	if f.count("SELECT count(*) FROM debt_settlements") != 0 {
		t.Fatal("rejected settlements left rows")
	}

	st, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 60)
	if err != nil {
		t.Fatal(err)
	}
	if st.FromMemberID != f.member.member || st.ToMemberID != f.owner.member || st.AmountZat != 60 {
		t.Fatalf("settlement %+v", st)
	}
	d := f.debts(f.owner.user)
	if _, w := owed(t, d, f.member); w != 40 {
		t.Errorf("member owes %d, want 40", w)
	}
	if o, _ := owed(t, d, f.owner); o != 140 {
		t.Errorf("owner owed %d, want 140", o)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 41); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("above remaining: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 40); err != nil {
		t.Errorf("exact remainder: %v", err)
	}
	if f.count("SELECT count(*) FROM audit_log WHERE action = 'debt.settled'") != 2 || f.count("SELECT count(*) FROM outbox WHERE type = 'debt.settled'") != 2 {
		t.Error("audit/outbox rows missing")
	}

	// Ограниченный участник только читает и пополняет: записывать расчёты он не вправе.
	f.mustEqual(f.owner, 300, f.restricted, f.owner)
	if _, err := f.svc.Splits.Settle(ctx, f.restricted.user, f.fundID, f.owner.member, 200); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("restricted creditor: %v", err)
	}
}

func TestSettlementBoundIsCappedByCreditorClaim(t *testing.T) {
	f := newFixture(t)
	// member должен 100 админу; админ должен 30 владельцу: у админа нетто +70.
	f.mustEqual(f.admin, 100, f.admin, f.member)
	f.mustEqual(f.owner, 30, f.owner, f.admin)
	if _, err := f.svc.Splits.Settle(ctx, f.admin.user, f.fundID, f.member.member, 71); !errors.Is(err, domain.ErrAmountExceedsDebt) {
		t.Errorf("above creditor's net claim: %v", err)
	}
	if _, err := f.svc.Splits.Settle(ctx, f.admin.user, f.fundID, f.member.member, 70); err != nil {
		t.Errorf("net claim: %v", err)
	}
}

func TestParallelSettlementsNeverExceedDebt(t *testing.T) {
	f := newFixture(t)
	f.mustEqual(f.owner, 100, f.owner, f.member)

	const workers = 12
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		success int
		other   []error
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 30)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, domain.ErrAmountExceedsDebt):
			default:
				other = append(other, err)
			}
		}()
	}
	wg.Wait()
	if len(other) != 0 {
		t.Fatalf("unexpected errors: %v", other)
	}
	if success != 3 {
		t.Fatalf("%d settlements succeeded, want 3", success)
	}
	if _, w := owed(t, f.debts(f.owner.user), f.member); w != 10 {
		t.Fatalf("member owes %d, want 10", w)
	}
}

func TestSplitTablesAreAppendOnly(t *testing.T) {
	f := newFixture(t)
	f.mustEqual(f.owner, 10, f.owner, f.owner, f.member)
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 5); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"UPDATE splits SET total_zat = 1", "DELETE FROM splits",
		"UPDATE split_shares SET share_zat = 0", "DELETE FROM split_shares",
		"UPDATE debt_settlements SET amount_zat = 1", "DELETE FROM debt_settlements",
		"TRUNCATE splits CASCADE", "TRUNCATE debt_settlements", "TRUNCATE split_shares",
	} {
		if _, err := f.svc.DB.Pool().Exec(ctx, sql); err == nil {
			t.Errorf("%q succeeded", sql)
		}
	}
}

func TestSplitsDoNotTouchLedger(t *testing.T) {
	f := newFixture(t)
	before := f.count("SELECT count(*) FROM ledger_transactions")
	f.mustEqual(f.owner, 10, f.owner, f.owner, f.member)
	if _, err := f.svc.Splits.Settle(ctx, f.owner.user, f.fundID, f.member.member, 5); err != nil {
		t.Fatal(err)
	}
	if after := f.count("SELECT count(*) FROM ledger_transactions"); after != before {
		t.Fatalf("ledger transactions %d -> %d", before, after)
	}
}
