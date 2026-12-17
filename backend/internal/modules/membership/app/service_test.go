package app_test

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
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
	owner  uuid.UUID
	alice  membership.Member
	bob    membership.Member
	carol  membership.Member
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc}
	owner, _, err := svc.Identity.Register(ctx, "owner@x.test", "owner", "correct horse battery", "10.4.4.1")
	if err != nil {
		t.Fatal(err)
	}
	f.owner = owner.ID
	fund, err := svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.alice, f.bob, f.carol = f.join("alice"), f.join("bob"), f.join("carol")
	return f
}

func (f *fixture) join(name string) membership.Member {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.4.4."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner, f.fundID, membership.MemberRole, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	member, err := f.svc.Members.Accept(ctx, user.ID, invite.Token)
	if err != nil {
		f.t.Fatal(err)
	}
	return member
}

func (f *fixture) setRole(m membership.Member, role membership.Role) error {
	_, err := f.svc.Members.UpdateRole(ctx, f.owner, f.fundID, m.ID, role)
	return err
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func TestRoleOfCeremonyParticipantIsLocked(t *testing.T) {
	f := newFixture(t)
	owner, err := f.svc.Members.Require(ctx, f.fundID, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Keygen.Start(ctx, f.owner, f.fundID, []uuid.UUID{owner.ID, f.alice.ID, f.bob.ID})
	if err != nil {
		t.Fatal(err)
	}

	for _, role := range []membership.Role{membership.Restricted, membership.Admin} {
		wantCode(t, f.setRole(f.alice, role), "signer_roster_locked")
	}
	// Тот, кого нет в составе церемонии, меняется как обычно.
	if err := f.setRole(f.carol, membership.Restricted); err != nil {
		t.Errorf("non-participant: %v", err)
	}

	// Когда церемония закрыта, участники снова свободны.
	if _, err := f.svc.DB.Pool().Exec(ctx, "UPDATE keygen_sessions SET status = 'failed' WHERE id = $1", v.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.setRole(f.alice, membership.Admin); err != nil {
		t.Errorf("after the ceremony: %v", err)
	}
}

func TestSignerCannotBecomeRestricted(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.DB.Pool().Exec(ctx, "UPDATE fund_members SET frost_identifier = 2 WHERE id = $1", f.alice.ID); err != nil {
		t.Fatal(err)
	}
	wantCode(t, f.setRole(f.alice, membership.Restricted), "signer_roster_locked")
	if err := f.setRole(f.alice, membership.Admin); err != nil {
		t.Errorf("signer to admin: %v", err)
	}
	if err := f.setRole(f.bob, membership.Restricted); err != nil {
		t.Errorf("non-signer to restricted: %v", err)
	}
}

func TestAssignSignersIsAllOrNothing(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Members.AssignSigners(ctx, f.fundID, []membershipapp.SignerAssignment{{MemberID: f.alice.ID, Identifier: 1}}); err != nil {
		t.Fatal(err)
	}
	// Идентификатор выдаётся один раз и не переиспользуется в фонде.
	err := f.svc.Members.AssignSigners(ctx, f.fundID, []membershipapp.SignerAssignment{
		{MemberID: f.bob.ID, Identifier: 2},
		{MemberID: f.alice.ID, Identifier: 3},
	})
	wantCode(t, err, "membership_conflict")
	err = f.svc.Members.AssignSigners(ctx, f.fundID, []membershipapp.SignerAssignment{{MemberID: f.carol.ID, Identifier: 1}})
	wantCode(t, err, "membership_conflict")

	if n, err := f.svc.Members.SignerCount(ctx, f.fundID); err != nil || n != 1 {
		t.Errorf("signers = %d, %v, want only alice", n, err)
	}
}
