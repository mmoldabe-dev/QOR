package app_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	pots "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type fixture struct {
	t          *testing.T
	svc        *services.Services
	fundID     uuid.UUID
	owner      uuid.UUID
	admin      uuid.UUID
	member     uuid.UUID
	restricted uuid.UUID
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
	f.admin = f.join("admin", membership.MemberRole)
	f.exec("UPDATE fund_members SET role = 'admin' WHERE fund_id = $1 AND user_id = $2", f.fundID, f.admin)
	f.member = f.join("member", membership.MemberRole)
	f.restricted = f.join("restricted", membership.Restricted)
	f.exec("UPDATE funds SET status = 'active' WHERE id = $1", f.fundID)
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

func (f *fixture) newPot(name string) pots.Pot {
	f.t.Helper()
	p, err := f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// fill кладёт деньги в копилку: депозит и перевод по ключу ledger.
func (f *fixture) fill(p pots.Pot, amount int64) {
	f.t.Helper()
	key := uuid.NewString()
	if err := f.svc.Ledger.Deposit(ctx, f.fundID, "dep-"+key, ledgerdomain.Zatoshi(amount)); err != nil {
		f.t.Fatal(err)
	}
	if err := f.svc.Ledger.Transfer(ctx, f.fundID, "fill-"+key, ledgerdomain.AccAvailable, ledgerdomain.PotAccount(p.ID), ledgerdomain.Zatoshi(amount)); err != nil {
		f.t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Code != code {
		t.Fatalf("want error code %q, got %v", code, err)
	}
}

func TestCreateRightsAndValidation(t *testing.T) {
	f := newFixture(t)
	target := int64(500)

	p, err := f.svc.Pots.Create(ctx, f.admin, f.fundID, potsapp.CreateInput{Name: "  Отпуск ", TargetZat: &target})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Отпуск" || p.Status != pots.Active || p.BalanceZat != 0 || p.TargetZat == nil || *p.TargetZat != 500 {
		t.Fatalf("unexpected pot %+v", p)
	}

	for _, actor := range []uuid.UUID{f.member, f.restricted} {
		_, err := f.svc.Pots.Create(ctx, actor, f.fundID, potsapp.CreateInput{Name: "Другая"})
		wantCode(t, err, "forbidden")
	}
	_, err = f.svc.Pots.Create(ctx, f.user("stranger"), f.fundID, potsapp.CreateInput{Name: "Чужая"})
	wantCode(t, err, "not_found")

	zero := int64(0)
	_, err = f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: "Ноль", TargetZat: &zero})
	wantCode(t, err, "validation_failed")
	_, err = f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: "   "})
	wantCode(t, err, "validation_failed")

	// Дубликат названия без учёта регистра.
	_, err = f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: "ОТПУСК"})
	wantCode(t, err, "pot_conflict")

	f.exec("UPDATE funds SET status = 'closing' WHERE id = $1", f.fundID)
	_, err = f.svc.Pots.Create(ctx, f.owner, f.fundID, potsapp.CreateInput{Name: "Поздно"})
	wantCode(t, err, "fund_state_conflict")
}

func TestCreateOpensLedgerAccountAndWritesAuditAndEvent(t *testing.T) {
	f := newFixture(t)
	p := f.newPot("Отпуск")

	balance, err := f.svc.Ledger.Balance(ctx, f.fundID, ledgerdomain.PotAccount(p.ID))
	if err != nil || balance != 0 {
		t.Fatalf("pot account must exist with zero balance: %d %v", balance, err)
	}
	var audits, events int
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE fund_id = $1 AND action = 'pot.created'", f.fundID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM outbox WHERE fund_id = $1 AND type = 'pot.created'", f.fundID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || events != 1 {
		t.Fatalf("audit=%d events=%d", audits, events)
	}
}

func TestReadRightsAndBalances(t *testing.T) {
	f := newFixture(t)
	a, b := f.newPot("A"), f.newPot("B")
	f.fill(a, 300)
	f.fill(b, 700)

	got, err := f.svc.Pots.Get(ctx, f.restricted, a.ID)
	if err != nil || got.BalanceZat != 300 {
		t.Fatalf("restricted member must read the pot: %+v %v", got, err)
	}
	_, err = f.svc.Pots.Get(ctx, f.user("stranger"), a.ID)
	wantCode(t, err, "not_found")
	_, err = f.svc.Pots.Get(ctx, f.owner, uuid.New())
	wantCode(t, err, "not_found")

	page, err := f.svc.Pots.List(ctx, f.member, f.fundID, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != b.ID || page.Items[0].BalanceZat != 700 || page.NextCursor == nil {
		t.Fatalf("first page (newest first): %+v", page)
	}
	next, err := f.svc.Pots.List(ctx, f.member, f.fundID, &potsapp.Cursor{At: page.NextCursor.At, ID: page.NextCursor.ID}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Items) != 1 || next.Items[0].ID != a.ID || next.Items[0].BalanceZat != 300 || next.NextCursor != nil {
		t.Fatalf("second page: %+v", next)
	}
	_, err = f.svc.Pots.List(ctx, f.user("stranger2"), f.fundID, nil, 10)
	wantCode(t, err, "not_found")
}

func TestUpdate(t *testing.T) {
	f := newFixture(t)
	p := f.newPot("Отпуск")
	f.newPot("Ремонт")

	name, target := "Отпуск 2027", int64(900)
	got, err := f.svc.Pots.Update(ctx, f.admin, p.ID, potsapp.UpdateInput{Name: &name, TargetZat: &target})
	if err != nil || got.Name != name || *got.TargetZat != 900 {
		t.Fatalf("update: %+v %v", got, err)
	}
	// Изменение только цели не трогает название.
	target = 1000
	got, err = f.svc.Pots.Update(ctx, f.owner, p.ID, potsapp.UpdateInput{TargetZat: &target})
	if err != nil || got.Name != name || *got.TargetZat != 1000 {
		t.Fatalf("partial update: %+v %v", got, err)
	}

	_, err = f.svc.Pots.Update(ctx, f.member, p.ID, potsapp.UpdateInput{Name: &name})
	wantCode(t, err, "forbidden")
	_, err = f.svc.Pots.Update(ctx, f.user("stranger"), p.ID, potsapp.UpdateInput{Name: &name})
	wantCode(t, err, "not_found")
	taken := "ремонт"
	_, err = f.svc.Pots.Update(ctx, f.owner, p.ID, potsapp.UpdateInput{Name: &taken})
	wantCode(t, err, "pot_conflict")
	_, err = f.svc.Pots.Update(ctx, f.owner, p.ID, potsapp.UpdateInput{})
	wantCode(t, err, "validation_failed")

	if _, err := f.svc.Pots.Close(ctx, f.owner, p.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Pots.Update(ctx, f.owner, p.ID, potsapp.UpdateInput{Name: &name})
	wantCode(t, err, "pot_closed")
}

func TestClose(t *testing.T) {
	f := newFixture(t)
	p := f.newPot("Отпуск")
	f.fill(p, 100)

	_, err := f.svc.Pots.Close(ctx, f.member, p.ID)
	wantCode(t, err, "forbidden")
	_, err = f.svc.Pots.Close(ctx, f.owner, p.ID)
	wantCode(t, err, "pot_not_empty")

	if err := f.svc.Ledger.Transfer(ctx, f.fundID, "drain", ledgerdomain.PotAccount(p.ID), ledgerdomain.AccAvailable, 100); err != nil {
		t.Fatal(err)
	}
	closed, err := f.svc.Pots.Close(ctx, f.admin, p.ID)
	if err != nil || closed.Status != pots.Closed {
		t.Fatalf("close: %+v %v", closed, err)
	}
	_, err = f.svc.Pots.Close(ctx, f.admin, p.ID)
	wantCode(t, err, "pot_closed")

	// Закрытая копилка освобождает название.
	f.newPot("Отпуск")
}

func TestRequireIsScopedToFund(t *testing.T) {
	f := newFixture(t)
	p := f.newPot("Отпуск")

	if got, err := f.svc.Pots.Require(ctx, f.fundID, p.ID); err != nil || got.ID != p.ID || got.Status != pots.Active {
		t.Fatalf("require: %+v %v", got, err)
	}
	if _, err := f.svc.Pots.Require(ctx, uuid.New(), p.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("pot of another fund must be not found, got %v", err)
	}
	if _, err := f.svc.Pots.Require(ctx, f.fundID, uuid.New()); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("unknown pot must be not found, got %v", err)
	}
}

func TestCloseRefusedWhileProposalReferencesPot(t *testing.T) {
	f := newFixture(t)
	p := f.newPot("Отпуск")
	f.fill(p, 100)
	if err := f.svc.Ledger.Transfer(ctx, f.fundID, "drain", ledgerdomain.PotAccount(p.ID), ledgerdomain.AccAvailable, 100); err != nil {
		t.Fatal(err)
	}
	prop, err := f.svc.Proposals.Create(ctx, f.member, f.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{Kind: proposals.KindPotTransfer, AmountZat: 50, PotID: &p.ID, Direction: proposals.ToPot, Purpose: "Отпуск"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Pots.Close(ctx, f.owner, p.ID)
	wantCode(t, err, "pot_not_empty")

	if _, err := f.svc.Proposals.Cancel(ctx, f.member, prop.ID, prop.Version); err != nil {
		t.Fatal(err)
	}
	if closed, err := f.svc.Pots.Close(ctx, f.owner, p.ID); err != nil || closed.Status != pots.Closed {
		t.Fatalf("close after cancel: %+v %v", closed, err)
	}
}
