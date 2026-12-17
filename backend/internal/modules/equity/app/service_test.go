package app_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"

	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type fixture struct {
	t      *testing.T
	svc    *services.Services
	fundID uuid.UUID
	// Пользователи и их участники: owner, alice, bob и eve с ролью member, carol restricted, dave выйдет из фонда.
	owner, alice, bob, carol, dave, eve, stranger uuid.UUID
	ownerM, aliceM, bobM, carolM, daveM, eveM     uuid.UUID
}

func newFixture(t *testing.T) *fixture {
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
	f.alice, f.bob, f.carol = f.join("alice", membership.MemberRole), f.join("bob", membership.MemberRole), f.join("carol", membership.Restricted)
	f.dave, f.eve = f.join("dave", membership.MemberRole), f.join("eve", membership.MemberRole)
	f.stranger = f.user("stranger")
	f.ownerM, f.aliceM, f.bobM, f.carolM, f.daveM, f.eveM = f.member(f.owner), f.member(f.alice), f.member(f.bob), f.member(f.carol), f.member(f.dave), f.member(f.eve)
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.5.5."+name)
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

func (f *fixture) member(user uuid.UUID) uuid.UUID {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return m.ID
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// deposit добавляет строку цепочки: входящее пополнение на адрес участника.
func (f *fixture) deposit(fundID, member uuid.UUID, amount int64, status string) {
	f.t.Helper()
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status)
		VALUES ($1, $2, 0, 'incoming', $3, 'utest1member', $4, $5)`, fundID, uuid.NewString()+uuid.NewString()[:28], amount, member, status)
}

// loan добавляет заём заёмщику; writtenOff > 0 делает его списанным на эту сумму.
func (f *fixture) loan(borrower uuid.UUID, principal, writtenOff int64) uuid.UUID {
	f.t.Helper()
	proposal := func() uuid.UUID {
		var id uuid.UUID
		err := f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO proposals (fund_id, author_member_id, status, amount_zat, max_fee_zat, recipient, purpose, expires_at)
			VALUES ($1, $2, 'confirmed', $3, 0, 'utest1recipient', 'Заём', now() + interval '1 hour') RETURNING id`, f.fundID, f.ownerM, principal).Scan(&id)
		if err != nil {
			f.t.Fatal(err)
		}
		return id
	}
	var id uuid.UUID
	var err error
	if writtenOff > 0 {
		err = f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat, written_off_zat, status, writeoff_proposal_id)
			VALUES ($1, $2, $3, $4, $5, 'written_off', $6) RETURNING id`, f.fundID, proposal(), borrower, principal, writtenOff, proposal()).Scan(&id)
	} else {
		err = f.svc.DB.Pool().QueryRow(ctx, `INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat)
			VALUES ($1, $2, $3, $4) RETURNING id`, f.fundID, proposal(), borrower, principal).Scan(&id)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// guarantee добавляет гарантию: covered > 0 делает её called, closed без покрытия released, иначе active.
func (f *fixture) guarantee(loanID, guarantor uuid.UUID, amount, covered int64, closed bool) {
	f.t.Helper()
	status, closedAt := "active", "NULL"
	switch {
	case covered > 0:
		status, closedAt = "called", "now()"
	case closed:
		status, closedAt = "released", "now()"
	}
	f.exec(`INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat, status, covered_zat, closed_at)
		VALUES ($1, $2, $3, $4, $5, $6, `+closedAt+`)`, loanID, f.fundID, guarantor, amount, status, covered)
}

func (f *fixture) contributions() []equityapp.Contribution {
	f.t.Helper()
	rows, err := f.svc.Equity.List(ctx, f.owner, f.fundID)
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func byMember(rows []equityapp.Contribution) map[uuid.UUID]equityapp.Contribution {
	out := make(map[uuid.UUID]equityapp.Contribution, len(rows))
	for _, c := range rows {
		out[c.MemberID] = c
	}
	return out
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

// Вклад складывается из подтверждённых пополнений, займов и покрытия; отрицательный вклад считается нулевым,
// а участники без движений, включая ограниченного, присутствуют в списке в порядке вступления.
func TestContributionsFollowTheFormula(t *testing.T) {
	f := newFixture(t)
	// alice: 300+200 подтверждено, 900 ждёт подтверждения и в вклад не идёт; заняла 100, по займу покрыто 30.
	f.deposit(f.fundID, f.aliceM, 300, "confirmed")
	f.deposit(f.fundID, f.aliceM, 200, "confirmed")
	f.deposit(f.fundID, f.aliceM, 900, "pending")
	aliceLoan := f.loan(f.aliceM, 100, 100)
	f.guarantee(aliceLoan, f.bobM, 40, 30, false)
	f.guarantee(aliceLoan, f.ownerM, 70, 0, true)
	// bob: 200 вложил, заплатил 30 покрытия как гарант и держит активный залог 50 по чужому займу.
	f.deposit(f.fundID, f.bobM, 200, "confirmed")
	f.guarantee(f.loan(f.eveM, 10, 0), f.bobM, 50, 0, false)
	// eve: вложил 50, занял 300 и 10: долг выше вклада, вклад в расчёте нулевой, но цифры видны как есть.
	f.deposit(f.fundID, f.eveM, 50, "confirmed")
	f.loan(f.eveM, 300, 0)
	// dave вышел из фонда: в списке его нет.
	f.deposit(f.fundID, f.daveM, 1_000, "confirmed")
	f.exec("UPDATE fund_members SET left_at = now() WHERE id = $1", f.daveM)

	rows := f.contributions()
	order := make([]uuid.UUID, len(rows))
	for i, c := range rows {
		order[i] = c.MemberID
	}
	if want := []uuid.UUID{f.ownerM, f.aliceM, f.bobM, f.carolM, f.eveM}; !slices.Equal(order, want) {
		t.Fatalf("members = %v, want active members in joining order %v", order, want)
	}
	got := byMember(rows)
	for name, tc := range map[string]struct {
		member uuid.UUID
		want   equityapp.Contribution
	}{
		"alice borrower with cover": {f.aliceM, equityapp.Contribution{MemberID: f.aliceM, DepositsZat: 500, BorrowedZat: 100, CoverReceivedZat: 30, NetZat: 430}},
		"bob guarantor":             {f.bobM, equityapp.Contribution{MemberID: f.bobM, DepositsZat: 200, CoverPaidZat: 30, NetZat: 170}},
		"eve debt above deposits":   {f.eveM, equityapp.Contribution{MemberID: f.eveM, DepositsZat: 50, BorrowedZat: 310, NetZat: 0}},
		"carol restricted":          {f.carolM, equityapp.Contribution{MemberID: f.carolM}},
		"owner released guarantor":  {f.ownerM, equityapp.Contribution{MemberID: f.ownerM}},
	} {
		if got[tc.member] != tc.want {
			t.Errorf("%s: contribution = %+v, want %+v", name, got[tc.member], tc.want)
		}
	}
}

func TestListContributionsIsForMembersOfTheFundOnly(t *testing.T) {
	f := newFixture(t)
	f.deposit(f.fundID, f.aliceM, 100, "confirmed")

	// Ограниченный участник тоже видит вклады, посторонний и неизвестный фонд неразличимы.
	rows, err := f.svc.Equity.List(ctx, f.carol, f.fundID)
	if err != nil || byMember(rows)[f.aliceM].NetZat != 100 {
		t.Errorf("restricted member: %+v, err %v", rows, err)
	}
	if _, err := f.svc.Equity.List(ctx, f.stranger, f.fundID); err == nil {
		t.Error("a stranger read the contributions")
	} else {
		wantCode(t, err, "not_found")
	}
	if _, err := f.svc.Equity.List(ctx, f.owner, uuid.New()); err == nil {
		t.Error("contributions of an unknown fund returned")
	} else {
		wantCode(t, err, "not_found")
	}

	// Вклады другого фонда того же пользователя не смешиваются.
	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Другой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	otherMember, err := f.svc.Members.Require(ctx, other.ID, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	f.deposit(other.ID, otherMember.ID, 7_000, "confirmed")
	if c := byMember(f.contributions())[f.ownerM]; c.DepositsZat != 0 {
		t.Errorf("deposits of another fund leaked into this one: %+v", c)
	}
	otherRows, err := f.svc.Equity.List(ctx, f.owner, other.ID)
	if err != nil || len(otherRows) != 1 || otherRows[0].MemberID != otherMember.ID || otherRows[0].NetZat != 7_000 {
		t.Errorf("contributions of the other fund = %+v, err %v", otherRows, err)
	}
}

// Свободная часть вклада это чистый вклад без активных залогов; закрытые гарантии залогом не считаются.
func TestFreeEquityNetsActivePledgesAndClampsAtZero(t *testing.T) {
	f := newFixture(t)
	f.deposit(f.fundID, f.bobM, 200, "confirmed")
	free := func(member uuid.UUID) int64 {
		t.Helper()
		got, err := f.svc.Equity.FreeEquity(ctx, f.fundID, member)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := free(f.bobM); got != 200 {
		t.Errorf("free equity without pledges = %d, want 200", got)
	}
	if got := free(f.carolM); got != 0 {
		t.Errorf("free equity without a contribution = %d, want 0", got)
	}

	loanID := f.loan(f.eveM, 1_000, 0)
	f.guarantee(loanID, f.bobM, 50, 0, false)
	f.guarantee(loanID, f.bobM, 20, 0, false)
	f.guarantee(loanID, f.bobM, 90, 0, true) // снятая гарантия
	if got := free(f.bobM); got != 130 {
		t.Errorf("free equity with 70 pledged = %d, want 130", got)
	}

	// Покрытие уменьшило вклад ниже суммы активных залогов: свободной части нет, но она не отрицательна.
	closed := f.loan(f.aliceM, 500, 500)
	f.guarantee(closed, f.bobM, 150, 150, false)
	if got := free(f.bobM); got != 0 {
		t.Errorf("free equity below the pledges = %d, want 0 (net 50, pledged 70)", got)
	}
}
