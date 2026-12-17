package app_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/domain"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

func setup(t *testing.T) *services.Services {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func newUser(t *testing.T, svc *services.Services, name string) uuid.UUID {
	t.Helper()
	user, _, err := svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.1.1."+name)
	if err != nil {
		t.Fatal(err)
	}
	return user.ID
}

func newFund(t *testing.T, svc *services.Services, owner uuid.UUID) domain.Fund {
	t.Helper()
	fund, err := svc.Funds.Create(ctx, owner, app.CreateInput{Name: "Поездка", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	return fund
}

func wantKind(t *testing.T, err error, kind apperr.Kind) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Kind != kind {
		t.Errorf("err = %v, want kind %d", err, kind)
	}
}

func TestCreateFundSetsUpOwnerLedgerAndAudit(t *testing.T) {
	svc := setup(t)
	owner := newUser(t, svc, "owner")
	fund := newFund(t, svc, owner)

	if fund.Status != domain.StatusKeygen || fund.Type != domain.Permanent || fund.MyRole != "owner" || fund.Threshold != 2 {
		t.Errorf("fund = %+v", fund)
	}
	got, err := svc.Funds.Get(ctx, owner, fund.ID)
	if err != nil || got.MyRole != "owner" {
		t.Errorf("owner reads the fund: %v, %+v", err, got)
	}
	balances, err := svc.Ledger.Balances(ctx, fund.ID)
	if err != nil || len(balances) != 4 {
		t.Errorf("ledger accounts = %d, err = %v, want 4", len(balances), err)
	}
	check, err := svc.Audit.Verify(ctx, "fund:"+fund.ID.String())
	if err != nil || !check.Valid || check.Entries != 1 {
		t.Errorf("audit = %+v, err = %v, want 1 valid entry", check, err)
	}
}

func TestCreateFundValidation(t *testing.T) {
	svc := setup(t)
	owner := newUser(t, svc, "owner")
	future, past := time.Now().Add(48*time.Hour), time.Now().Add(-time.Hour)

	for name, in := range map[string]app.CreateInput{
		"empty name":             {Name: "  ", Threshold: 2},
		"long name":              {Name: strings.Repeat("я", 101), Threshold: 2},
		"threshold 1":            {Name: "F", Threshold: 1},
		"unknown type":           {Name: "F", Type: "weird", Threshold: 2},
		"temporary without date": {Name: "F", Type: domain.Temporary, Threshold: 2},
		"temporary past date":    {Name: "F", Type: domain.Temporary, Threshold: 2, EndsAt: &past},
		"permanent with date":    {Name: "F", Type: domain.Permanent, Threshold: 2, EndsAt: &future},
	} {
		_, err := svc.Funds.Create(ctx, owner, in)
		wantKind(t, err, apperr.Validation)
		if err == nil {
			t.Errorf("%s: fund was created", name)
		}
	}
	if fund, err := svc.Funds.Create(ctx, owner, app.CreateInput{Name: "Trip", Type: domain.Temporary, Threshold: 3, EndsAt: &future}); err != nil || fund.EndsAt == nil {
		t.Errorf("valid temporary fund: %v, %+v", err, fund)
	}
}

func TestStrangerCannotSeeFund(t *testing.T) {
	svc := setup(t)
	owner, stranger := newUser(t, svc, "owner"), newUser(t, svc, "stranger")
	fund := newFund(t, svc, owner)

	for name, err := range map[string]error{
		"get": func() error { _, err := svc.Funds.Get(ctx, stranger, fund.ID); return err }(),
		"update": func() error {
			n := "x"
			_, err := svc.Funds.Update(ctx, stranger, fund.ID, app.UpdateInput{Name: &n})
			return err
		}(),
		"invite": func() error {
			_, err := svc.Members.CreateInvite(ctx, stranger, fund.ID, membership.MemberRole, uuid.NewString())
			return err
		}(),
		"members": func() error { _, err := svc.Members.List(ctx, stranger, fund.ID, nil, 10); return err }(),
		"missing": func() error { _, err := svc.Funds.Get(ctx, owner, uuid.New()); return err }(),
	} {
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Errorf("%s: err = %v, want not found (same answer for a missing and a foreign fund)", name, err)
		}
	}
}

func TestListFundsPaginatesOnlyOwnFunds(t *testing.T) {
	svc := setup(t)
	owner, other := newUser(t, svc, "owner"), newUser(t, svc, "other")
	var ids []uuid.UUID
	for range 3 {
		ids = append(ids, newFund(t, svc, owner).ID)
	}
	newFund(t, svc, other)

	first, err := svc.Funds.List(ctx, owner, nil, 2)
	if err != nil || len(first.Items) != 2 || first.NextCursor == nil {
		t.Fatalf("first page: %v, %d items, cursor %v", err, len(first.Items), first.NextCursor)
	}
	second, err := svc.Funds.List(ctx, owner, first.NextCursor, 2)
	if err != nil || len(second.Items) != 1 || second.NextCursor != nil {
		t.Fatalf("second page: %v, %d items, cursor %v", err, len(second.Items), second.NextCursor)
	}
	seen := map[uuid.UUID]bool{}
	for _, f := range append(first.Items, second.Items...) {
		seen[f.ID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Errorf("fund %s is missing from the pages", id)
		}
	}
	if len(seen) != 3 {
		t.Errorf("got %d distinct funds, want 3 (another user's fund leaked or duplicates)", len(seen))
	}
}

func TestUpdateFundPermissionsAndState(t *testing.T) {
	svc := setup(t)
	owner, admin := newUser(t, svc, "owner"), newUser(t, svc, "admin")
	fund := newFund(t, svc, owner)
	joinAs(t, svc, owner, admin, fund.ID, membership.MemberRole)

	name := "  Новое имя "
	updated, err := svc.Funds.Update(ctx, owner, fund.ID, app.UpdateInput{Name: &name})
	if err != nil || updated.Name != "Новое имя" {
		t.Fatalf("owner renames: %v, %+v", err, updated)
	}
	if _, err := svc.Funds.Update(ctx, admin, fund.ID, app.UpdateInput{Name: &name}); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("member renames: err = %v, want forbidden", err)
	}
	future := time.Now().Add(time.Hour)
	_, err = svc.Funds.Update(ctx, owner, fund.ID, app.UpdateInput{EndsAt: &future})
	wantKind(t, err, apperr.Validation) // у постоянного фонда даты окончания нет
	_, err = svc.Funds.Update(ctx, owner, fund.ID, app.UpdateInput{})
	wantKind(t, err, apperr.Validation)

	if _, err := svc.DB.Pool().Exec(ctx, `UPDATE funds SET status = 'closed' WHERE id = $1`, fund.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Funds.Update(ctx, owner, fund.ID, app.UpdateInput{Name: &name}); !errors.Is(err, domain.ErrFundConflict) {
		t.Errorf("update of a closed fund: err = %v, want ErrFundConflict", err)
	}
}

// joinAs приглашает пользователя ролью member и принимает приглашение, затем при необходимости меняет роль.
func joinAs(t *testing.T, svc *services.Services, owner, user, fundID uuid.UUID, role membership.Role) {
	t.Helper()
	invite, err := svc.Members.CreateInvite(ctx, owner, fundID, membership.MemberRole, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	member, err := svc.Members.Accept(ctx, user, invite.Token)
	if err != nil {
		t.Fatal(err)
	}
	if role != membership.MemberRole {
		if _, err := svc.Members.UpdateRole(ctx, owner, fundID, member.ID, role); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInviteFlow(t *testing.T) {
	svc := setup(t)
	owner, alice, bob, carol := newUser(t, svc, "owner"), newUser(t, svc, "alice"), newUser(t, svc, "bob"), newUser(t, svc, "carol")
	fund := newFund(t, svc, owner)

	invite, err := svc.Members.CreateInvite(ctx, owner, fund.ID, membership.Restricted, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if len(invite.Token) < 32 {
		t.Errorf("token length = %d, want at least 32", len(invite.Token))
	}
	var storedPlain int
	if err := svc.DB.Pool().QueryRow(ctx, `SELECT count(*) FROM invites WHERE token_hash = convert_to($1,'UTF8')`, invite.Token).Scan(&storedPlain); err != nil || storedPlain != 0 {
		t.Errorf("invite token is stored in plain text: %v, %d", err, storedPlain)
	}

	member, err := svc.Members.Accept(ctx, alice, invite.Token)
	if err != nil || member.Role != membership.Restricted || member.UserID != alice {
		t.Fatalf("accept: %v, %+v", err, member)
	}
	again, err := svc.Members.Accept(ctx, alice, invite.Token)
	if err != nil || again.ID != member.ID {
		t.Errorf("repeat accept by the same user: %v, %+v", err, again)
	}
	if _, err := svc.Members.Accept(ctx, bob, invite.Token); !errors.Is(err, membership.ErrInviteExpired) {
		t.Errorf("accept of a used invite by another user: err = %v, want ErrInviteExpired", err)
	}
	if _, err := svc.Members.Accept(ctx, bob, "unknown-token-unknown-token-unknown-token"); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("unknown token: err = %v, want not found", err)
	}

	// Событие о вступлении записано в outbox той же транзакцией.
	var events int
	if err := svc.DB.Pool().QueryRow(ctx, `SELECT count(*) FROM outbox WHERE fund_id = $1 AND type = 'member.joined'`, fund.ID).Scan(&events); err != nil || events != 1 {
		t.Errorf("member.joined events = %d, err = %v, want 1", events, err)
	}

	// Ограниченный участник приглашать не может, обычный тоже, admin может.
	if _, err := svc.Members.CreateInvite(ctx, alice, fund.ID, membership.MemberRole, uuid.NewString()); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("restricted invites: err = %v, want forbidden", err)
	}
	if _, err := svc.Members.UpdateRole(ctx, owner, fund.ID, member.ID, membership.Admin); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Members.CreateInvite(ctx, alice, fund.ID, membership.MemberRole, uuid.NewString()); err != nil {
		t.Errorf("admin invites: %v", err)
	}
	_, err = svc.Members.CreateInvite(ctx, owner, fund.ID, membership.Admin, uuid.NewString())
	wantKind(t, err, apperr.Validation) // приглашать сразу админом нельзя

	// Просроченное приглашение.
	expired, _ := svc.Members.CreateInvite(ctx, owner, fund.ID, membership.MemberRole, uuid.NewString())
	if _, err := svc.DB.Pool().Exec(ctx, `UPDATE invites SET created_at = now() - interval '9 days', expires_at = now() - interval '2 days' WHERE id = $1`, expired.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Members.Accept(ctx, carol, expired.Token); !errors.Is(err, membership.ErrInviteExpired) {
		t.Errorf("expired invite: err = %v, want ErrInviteExpired", err)
	}

	// В закрытый фонд приглашать и вступать нельзя.
	pending, _ := svc.Members.CreateInvite(ctx, owner, fund.ID, membership.MemberRole, uuid.NewString())
	if _, err := svc.DB.Pool().Exec(ctx, `UPDATE funds SET status = 'closed' WHERE id = $1`, fund.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Members.Accept(ctx, carol, pending.Token); !errors.Is(err, membership.ErrFundClosed) {
		t.Errorf("join a closed fund: err = %v, want fund conflict", err)
	}
	if _, err := svc.Members.CreateInvite(ctx, owner, fund.ID, membership.MemberRole, uuid.NewString()); !errors.Is(err, membership.ErrFundClosed) {
		t.Errorf("invite to a closed fund: err = %v, want fund conflict", err)
	}
}

func TestExistingMemberKeepsRoleOnAnotherInvite(t *testing.T) {
	svc := setup(t)
	owner, user := newUser(t, svc, "owner"), newUser(t, svc, "user")
	fund := newFund(t, svc, owner)
	joinAs(t, svc, owner, user, fund.ID, membership.Admin)

	invite, _ := svc.Members.CreateInvite(ctx, owner, fund.ID, membership.Restricted, uuid.NewString())
	member, err := svc.Members.Accept(ctx, user, invite.Token)
	if err != nil || member.Role != membership.Admin {
		t.Errorf("accept by an existing member: %v, role %s, want admin kept", err, member.Role)
	}
	// Владелец принимает приглашение в свой фонд и тоже остаётся владельцем.
	if m, err := svc.Members.Accept(ctx, owner, invite.Token); err != nil || m.Role != membership.Owner {
		t.Errorf("owner accepts an invite: %v, %+v", err, m)
	}
}

func TestUpdateMemberRole(t *testing.T) {
	svc := setup(t)
	owner, user, other := newUser(t, svc, "owner"), newUser(t, svc, "user"), newUser(t, svc, "other")
	fund := newFund(t, svc, owner)
	joinAs(t, svc, owner, user, fund.ID, membership.MemberRole)
	joinAs(t, svc, owner, other, fund.ID, membership.MemberRole)

	members, err := svc.Members.List(ctx, owner, fund.ID, nil, 10)
	if err != nil || len(members.Items) != 3 || members.Items[0].UserID != owner {
		t.Fatalf("members: %v, %+v", err, members.Items)
	}
	target := members.Items[1]

	if _, err := svc.Members.UpdateRole(ctx, user, fund.ID, target.ID, membership.Admin); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("member changes a role: err = %v, want forbidden", err)
	}
	if _, err := svc.Members.UpdateRole(ctx, owner, fund.ID, members.Items[0].ID, membership.Admin); !errors.Is(err, membership.ErrMembershipConflict) {
		t.Errorf("owner role change: err = %v, want conflict", err)
	}
	_, err = svc.Members.UpdateRole(ctx, owner, fund.ID, target.ID, membership.Owner)
	wantKind(t, err, apperr.Validation)
	if _, err := svc.Members.UpdateRole(ctx, owner, fund.ID, uuid.New(), membership.Admin); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("unknown member: err = %v, want not found", err)
	}
	if got, err := svc.Members.UpdateRole(ctx, owner, fund.ID, target.ID, membership.Restricted); err != nil || got.Role != membership.Restricted {
		t.Errorf("change role: %v, %+v", err, got)
	}

	page1, _ := svc.Members.List(ctx, owner, fund.ID, nil, 2)
	if len(page1.Items) != 2 || page1.NextCursor == nil {
		t.Fatalf("first page of members: %+v", page1)
	}
	page2, _ := svc.Members.List(ctx, owner, fund.ID, page1.NextCursor, 2)
	if len(page2.Items) != 1 || page2.Items[0].UserID != other {
		t.Errorf("second page of members: %+v", page2)
	}
}
