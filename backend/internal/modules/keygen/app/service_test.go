package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	keygenapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/app"
	keygen "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

// fakeWallets подменяет регистрацию кошелька: считает вызовы и отдаёт заданную ошибку.
type fakeWallets struct {
	mu    sync.Mutex
	err   error
	calls []keygenapp.RegisterWalletInput
}

func (w *fakeWallets) RegisterFundWallet(_ context.Context, in keygenapp.RegisterWalletInput) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, in)
	return w.err
}

func (w *fakeWallets) setErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = err
}

func (w *fakeWallets) callCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.calls)
}

type fixture struct {
	t       *testing.T
	svc     *services.Services
	keygen  *keygenapp.Service
	wallets *fakeWallets
	fundID  uuid.UUID
	owner   uuid.UUID
	// users и members в одном порядке: owner, alice, bob, carol (restricted).
	users   []uuid.UUID
	members []uuid.UUID
}

const participants = 3 // owner, alice, bob

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	wallets := &fakeWallets{}
	f := &fixture{t: t, svc: svc, wallets: wallets, keygen: services.NewKeygen(svc, wallets)}
	owner := f.user("owner")
	f.owner = owner
	fund, err := svc.Funds.Create(ctx, owner, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.users = []uuid.UUID{owner, f.join("alice", membership.MemberRole), f.join("bob", membership.MemberRole), f.join("carol", membership.Restricted)}
	for _, u := range f.users {
		m, err := svc.Members.Require(ctx, f.fundID, u)
		if err != nil {
			t.Fatal(err)
		}
		f.members = append(f.members, m.ID)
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

// roster это состав по умолчанию: owner, alice, bob.
func (f *fixture) roster() []uuid.UUID { return f.members[:participants] }

func (f *fixture) start() keygen.View {
	f.t.Helper()
	v, err := f.keygen.Start(ctx, f.users[0], f.fundID, f.roster())
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) round1(session uuid.UUID, i int) (keygen.View, error) {
	return f.keygen.SubmitRound1(ctx, f.users[i], session, keygenapp.Round1Input{
		PublicPackage: []byte(fmt.Sprintf("round1-of-%d", i)), TransportPublicKey: []byte(fmt.Sprintf("transport-of-%d", i)),
	})
}

// packagesFrom собирает пакеты участника i всем остальным участникам состава по умолчанию.
func (f *fixture) packagesFrom(i int) []keygen.Envelope {
	var out []keygen.Envelope
	for j := range participants {
		if j != i {
			out = append(out, keygen.Envelope{RecipientMemberID: f.members[j], EncryptedPackage: []byte(fmt.Sprintf("%d-to-%d", i, j))})
		}
	}
	return out
}

func (f *fixture) round2(session uuid.UUID, i int) (keygen.View, error) {
	return f.keygen.SubmitRound2(ctx, f.users[i], session, f.packagesFrom(i))
}

var groupPackage = []byte("group-public-package")

func (f *fixture) finalize(session uuid.UUID, i int, pkg []byte) (keygenapp.FinalizeResult, error) {
	return f.keygen.Finalize(ctx, f.users[i], session, pkg)
}

func (f *fixture) must(v keygen.View, err error) keygen.View {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) get(session uuid.UUID, i int) keygen.View {
	f.t.Helper()
	return f.must(f.keygen.Get(ctx, f.users[i], session))
}

// toFinalizing проводит всех участников через первые два раунда.
func (f *fixture) toFinalizing() uuid.UUID {
	f.t.Helper()
	id := f.start().ID
	for i := range participants {
		f.must(f.round1(id, i))
	}
	for i := range participants {
		f.must(f.round2(id, i))
	}
	return id
}

// toRegistering доводит церемонию до registering_wallet без вызова кошелька.
func (f *fixture) toRegistering() uuid.UUID {
	f.t.Helper()
	id := f.toFinalizing()
	for i := range participants {
		if _, err := f.finalize(id, i, groupPackage); err != nil {
			f.t.Fatal(err)
		}
	}
	return id
}

type outboxEvent struct {
	Data      json.RawMessage
	MemberIDs []uuid.UUID
}

func (f *fixture) events(eventType string) []outboxEvent {
	f.t.Helper()
	rows, err := f.svc.DB.Pool().Query(ctx, "SELECT data, COALESCE(member_ids, '{}') FROM outbox WHERE fund_id = $1 AND type = $2 ORDER BY id", f.fundID, eventType)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxEvent
	for rows.Next() {
		var e outboxEvent
		if err := rows.Scan(&e.Data, &e.MemberIDs); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *fixture) fundStatus() string {
	f.t.Helper()
	var status string
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT status FROM funds WHERE id = $1", f.fundID).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func (f *fixture) identifier(member uuid.UUID) *int32 {
	f.t.Helper()
	var id *int32
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT frost_identifier FROM fund_members WHERE id = $1", member).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Code != code {
		t.Errorf("err = %v, want code %q", err, code)
	}
}

func wantRoundEvent(t *testing.T, e outboxEvent, session uuid.UUID, round int) {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal(e.Data, &data); err != nil {
		t.Fatal(err)
	}
	// Схема keygen.round_ready запрещает лишние поля.
	if len(data) != 2 || data["keygen_session_id"] != session.String() || data["round"] != float64(round) {
		t.Errorf("round_ready data = %s, want session %s round %d", e.Data, session, round)
	}
}

// concurrently запускает функции одновременно и возвращает их ошибки по порядку.
func concurrently(fns ...func() error) []error {
	errs := make([]error, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

func TestHappyPathThreeParticipantsThresholdTwo(t *testing.T) {
	f := newFixture(t)
	v := f.start()
	if v.Status != keygen.Round1 || v.Threshold != 2 || len(v.Participants) != 3 || len(v.MyReceived) != 0 || v.MyRound1Submitted {
		t.Fatalf("started = %+v", v)
	}
	for i, p := range v.Participants {
		if p.MemberID != f.members[i] || p.Identifier != int32(i+1) {
			t.Errorf("participant %d = %+v, want member %s identifier %d", i, p, f.members[i], i+1)
		}
	}
	if d := v.ExpiresAt.Sub(v.CreatedAt); d < keygen.TTL-time.Minute || d > keygen.TTL+time.Minute {
		t.Errorf("ttl = %s, want %s", d, keygen.TTL)
	}

	// Первый раунд: чужие пакеты скрыты, пока не отправили все.
	v = f.must(f.round1(v.ID, 0))
	if !v.MyRound1Submitted || v.Status != keygen.Round1 || v.Participants[0].Round1Package != nil {
		t.Errorf("after first round1 = %+v", v)
	}
	f.must(f.round1(v.ID, 1))
	if got := f.events("keygen.round_ready"); len(got) != 0 {
		t.Fatalf("round_ready before all submitted: %d", len(got))
	}
	v = f.must(f.round1(v.ID, 2))
	if v.Status != keygen.Round2 {
		t.Fatalf("status = %s, want round2", v.Status)
	}
	for i, p := range v.Participants {
		if string(p.Round1Package) != fmt.Sprintf("round1-of-%d", i) || string(p.TransportPublicKey) != fmt.Sprintf("transport-of-%d", i) {
			t.Errorf("participant %d round1 data = %q %q", i, p.Round1Package, p.TransportPublicKey)
		}
	}
	ready := f.events("keygen.round_ready")
	if len(ready) != 1 {
		t.Fatalf("round_ready events = %d, want 1", len(ready))
	}
	wantRoundEvent(t, ready[0], v.ID, 1)

	// Второй раунд: шифротексты видны только адресату и только когда сдали все.
	v = f.must(f.round2(v.ID, 0))
	f.must(f.round2(v.ID, 1))
	if v = f.get(v.ID, 2); len(v.MyReceived) != 0 || v.Status != keygen.Round2 {
		t.Fatalf("packages visible before round2 is complete: %+v", v)
	}
	v = f.must(f.round2(v.ID, 2))
	if v.Status != keygen.Finalizing {
		t.Fatalf("status = %s, want finalizing", v.Status)
	}
	ready = f.events("keygen.round_ready")
	if len(ready) != 2 {
		t.Fatalf("round_ready events = %d, want 2", len(ready))
	}
	wantRoundEvent(t, ready[1], v.ID, 2)
	if len(ready[1].MemberIDs) != 3 {
		t.Errorf("round_ready recipients = %v, want the 3 participants", ready[1].MemberIDs)
	}
	for i := range participants {
		got := f.get(v.ID, i).MyReceived
		if len(got) != 2 {
			t.Fatalf("participant %d received %d packages, want 2", i, len(got))
		}
		for _, env := range got {
			sender := indexOf(f.members, env.SenderMemberID)
			if sender == i || string(env.EncryptedPackage) != fmt.Sprintf("%d-to-%d", sender, i) {
				t.Errorf("participant %d got %q from %d", i, env.EncryptedPackage, sender)
			}
		}
	}

	// Финализация и регистрация кошелька.
	f.must2(f.finalize(v.ID, 0, groupPackage))
	res := f.must2(f.finalize(v.ID, 1, groupPackage))
	if res.View.Status != keygen.Finalizing || !res.View.MyFinalized {
		t.Fatalf("after two finalizes = %+v", res.View)
	}
	res = f.must2(f.finalize(v.ID, 2, groupPackage))
	if res.View.Status != keygen.RegisteringWallet || f.fundStatus() != "keygen" {
		t.Fatalf("after last finalize status = %s, fund = %s", res.View.Status, f.fundStatus())
	}
	if f.wallets.callCount() != 0 {
		t.Fatal("wallet registered inside the finalize transaction")
	}
	if err := f.keygen.Register(ctx, v.ID); err != nil {
		t.Fatal(err)
	}

	if got := f.get(v.ID, 1); got.Status != keygen.Completed {
		t.Errorf("status = %s, want completed", got.Status)
	}
	if f.fundStatus() != "active" {
		t.Errorf("fund status = %s, want active", f.fundStatus())
	}
	for i, m := range f.members[:participants] {
		if id := f.identifier(m); id == nil || *id != int32(i+1) {
			t.Errorf("member %d identifier = %v, want %d", i, id, i+1)
		}
	}
	if id := f.identifier(f.members[3]); id != nil {
		t.Errorf("non-participant got identifier %d", *id)
	}
	if n, err := f.svc.Members.SignerCount(ctx, f.fundID); err != nil || n != 3 {
		t.Errorf("signers = %d, %v", n, err)
	}
	if f.wallets.callCount() != 1 {
		t.Fatalf("wallet calls = %d, want 1", f.wallets.callCount())
	}
	call := f.wallets.calls[0]
	if call.FundID != f.fundID || call.Threshold != 2 || !bytes.Equal(call.GroupPublicPackage, groupPackage) || len(call.Signers) != 3 {
		t.Errorf("wallet request = %+v", call)
	}
	for i, s := range call.Signers {
		if s.MemberID != f.members[i] || s.FrostIdentifier != uint32(i+1) {
			t.Errorf("wallet signer %d = %+v", i, s)
		}
	}
	done := f.events("keygen.completed")
	if len(done) != 1 || len(done[0].MemberIDs) != 0 {
		t.Fatalf("completed events = %+v", done)
	}
	if want := fmt.Sprintf(`{"keygen_session_id": %q}`, v.ID); !jsonEqual(done[0].Data, want) {
		t.Errorf("completed data = %s, want %s", done[0].Data, want)
	}

	// Ключ создаётся один раз: новая церемония для активного фонда невозможна.
	_, err := f.keygen.Start(ctx, f.users[0], f.fundID, f.roster())
	wantCode(t, err, "keygen_round_closed")
	if v, err := f.svc.Audit.Verify(ctx, "fund:"+f.fundID.String()); err != nil || !v.Valid {
		t.Errorf("audit chain: %+v, %v", v, err)
	}
}

func (f *fixture) must2(res keygenapp.FinalizeResult, err error) keygenapp.FinalizeResult {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func indexOf(ids []uuid.UUID, id uuid.UUID) int {
	for i, v := range ids {
		if v == id {
			return i
		}
	}
	return -1
}

func jsonEqual(a json.RawMessage, b string) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal([]byte(b), &y) == nil && fmt.Sprint(x) == fmt.Sprint(y)
}

func TestStartRosterAndRights(t *testing.T) {
	f := newFixture(t)
	owner, alice, bob, carol := f.members[0], f.members[1], f.members[2], f.members[3]
	stranger := f.user("stranger")
	otherFund, err := f.svc.Funds.Create(ctx, stranger, fundsapp.CreateInput{Name: "Чужой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	strangerMember, err := f.svc.Members.Require(ctx, otherFund.ID, stranger)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		ids  []uuid.UUID
		code string
	}{
		{"restricted member", []uuid.UUID{owner, alice, carol}, "invalid_keygen_roster"},
		{"duplicate", []uuid.UUID{owner, alice, alice}, "invalid_keygen_roster"},
		{"owner missing", []uuid.UUID{alice, bob}, "invalid_keygen_roster"},
		{"below fund threshold", []uuid.UUID{owner}, "invalid_keygen_roster"},
		{"unknown member", []uuid.UUID{owner, uuid.New()}, "invalid_keygen_roster"},
		{"member of another fund", []uuid.UUID{owner, strangerMember.ID}, "invalid_keygen_roster"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := f.keygen.Start(ctx, f.users[0], f.fundID, c.ids)
			wantCode(t, err, c.code)
		})
	}

	_, err = f.keygen.Start(ctx, f.users[1], f.fundID, f.roster())
	wantCode(t, err, "forbidden")
	_, err = f.keygen.Start(ctx, stranger, f.fundID, f.roster())
	wantCode(t, err, "not_found")

	// Ни один отказ не оставил церемонию, мешающую запуску.
	v := f.start()
	_, err = f.keygen.Start(ctx, f.users[0], f.fundID, f.roster())
	wantCode(t, err, "keygen_round_closed")

	// Admin входит в состав наравне с member.
	f.exec("UPDATE keygen_sessions SET status = 'failed' WHERE id = $1", v.ID)
	f.exec("UPDATE fund_members SET role = 'admin' WHERE id = $1", alice)
	if _, err := f.keygen.Start(ctx, f.users[0], f.fundID, f.roster()); err != nil {
		t.Errorf("start with admin: %v", err)
	}
}

func TestRound1Rules(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID

	_, err := f.round2(id, 0)
	wantCode(t, err, "keygen_round_closed")
	_, err = f.finalize(id, 0, groupPackage)
	wantCode(t, err, "keygen_round_closed")

	for name, in := range map[string]keygenapp.Round1Input{
		"empty package":     {PublicPackage: nil, TransportPublicKey: []byte("k")},
		"empty transport":   {PublicPackage: []byte("p"), TransportPublicKey: nil},
		"oversized package": {PublicPackage: make([]byte, keygen.MaxPackageBytes+1), TransportPublicKey: []byte("k")},
		"oversized key":     {PublicPackage: []byte("p"), TransportPublicKey: make([]byte, keygen.MaxTransportKeyBytes+1)},
	} {
		_, err := f.keygen.SubmitRound1(ctx, f.users[0], id, in)
		if appErr, ok := apperr.As(err); !ok || appErr.Code != "invalid_keygen_package" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if f.get(id, 0).MyRound1Submitted {
		t.Fatal("rejected package was stored")
	}

	f.must(f.round1(id, 0))
	// Принятый пакет неизменяем, повторная отправка отклоняется и не подменяет пакет.
	_, err = f.keygen.SubmitRound1(ctx, f.users[0], id, keygenapp.Round1Input{PublicPackage: []byte("other"), TransportPublicKey: []byte("other")})
	wantCode(t, err, "keygen_round_closed")
	f.must(f.round1(id, 1))
	v := f.must(f.round1(id, 2))
	if string(v.Participants[0].Round1Package) != "round1-of-0" {
		t.Errorf("round1 package was replaced: %q", v.Participants[0].Round1Package)
	}
	// Первый раунд закрыт для всех.
	_, err = f.round1(id, 1)
	wantCode(t, err, "keygen_round_closed")
}

func TestRound2RejectsMalformedPackageSets(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID
	for i := range participants {
		f.must(f.round1(id, i))
	}
	good := f.packagesFrom(0)
	alice, bob := f.members[1], f.members[2]

	cases := map[string][]keygen.Envelope{
		"partial":           good[:1],
		"duplicate":         {good[0], good[0]},
		"to self":           {good[0], {RecipientMemberID: f.members[0], EncryptedPackage: []byte("x")}},
		"unknown recipient": {good[0], {RecipientMemberID: uuid.New(), EncryptedPackage: []byte("x")}},
		"non participant":   {good[0], {RecipientMemberID: f.members[3], EncryptedPackage: []byte("x")}},
		"extra":             append(append([]keygen.Envelope{}, good...), keygen.Envelope{RecipientMemberID: alice, EncryptedPackage: []byte("y")}),
		"empty":             {{RecipientMemberID: alice, EncryptedPackage: []byte("x")}, {RecipientMemberID: bob}},
		"oversized":         {{RecipientMemberID: alice, EncryptedPackage: []byte("x")}, {RecipientMemberID: bob, EncryptedPackage: make([]byte, keygen.MaxPackageBytes+1)}},
		"none":              nil,
	}
	for name, packages := range cases {
		_, err := f.keygen.SubmitRound2(ctx, f.users[0], id, packages)
		if appErr, ok := apperr.As(err); !ok || appErr.Code != "invalid_keygen_package" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if v := f.get(id, 0); v.MyRound2Submitted {
		t.Fatal("rejected round2 left the participant marked as submitted")
	}

	f.must(f.keygen.SubmitRound2(ctx, f.users[0], id, good))
	_, err := f.keygen.SubmitRound2(ctx, f.users[0], id, good)
	wantCode(t, err, "keygen_round_closed")
	if n := f.count("keygen_round2_packages WHERE session_id = '" + id.String() + "'"); n != 2 {
		t.Errorf("stored packages = %d, want 2", n)
	}
}

func (f *fixture) count(from string) int {
	f.t.Helper()
	var n int
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT count(*) FROM "+from).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestNonParticipantsAreRefused(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID
	carol := f.users[3] // член фонда, но не в составе
	stranger := f.user("stranger")

	_, err := f.keygen.Get(ctx, carol, id)
	wantCode(t, err, "forbidden")
	_, err = f.keygen.SubmitRound1(ctx, carol, id, keygenapp.Round1Input{PublicPackage: []byte("p"), TransportPublicKey: []byte("k")})
	wantCode(t, err, "forbidden")
	_, err = f.keygen.Get(ctx, stranger, id)
	wantCode(t, err, "not_found")
	_, err = f.keygen.SubmitRound1(ctx, stranger, id, keygenapp.Round1Input{PublicPackage: []byte("p"), TransportPublicKey: []byte("k")})
	wantCode(t, err, "not_found")
	_, err = f.keygen.Get(ctx, f.users[0], uuid.New())
	wantCode(t, err, "not_found")
	for i := range participants {
		if f.get(id, i).Status != keygen.Round1 {
			t.Fatal("refused request changed the session")
		}
	}
}

func TestRosterChangeBlocksTheCeremony(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID
	f.must(f.round1(id, 0))

	// Роль участника во время церемонии менять нельзя.
	_, err := f.svc.Members.UpdateRole(ctx, f.users[0], f.fundID, f.members[1], membership.Restricted)
	wantCode(t, err, "signer_roster_locked")
	_, err = f.svc.Members.UpdateRole(ctx, f.users[0], f.fundID, f.members[1], membership.Admin)
	wantCode(t, err, "signer_roster_locked")

	// Если состав всё же изменился (например, участник вышел), шаги отклоняются.
	f.exec("UPDATE fund_members SET left_at = now() WHERE id = $1", f.members[2])
	_, err = f.round1(id, 1)
	wantCode(t, err, "keygen_roster_changed")
	if f.get(id, 1).MyRound1Submitted {
		t.Error("package accepted after the roster changed")
	}

	g := newFixture(t)
	id = g.start().ID
	g.exec("UPDATE fund_members SET role = 'restricted' WHERE id = $1", g.members[1])
	_, err = g.round1(id, 0)
	wantCode(t, err, "keygen_roster_changed")
}

func TestFinalizeMismatchFailsTheCeremony(t *testing.T) {
	f := newFixture(t)
	id := f.toFinalizing()
	f.must2(f.finalize(id, 0, groupPackage))

	res, err := f.finalize(id, 1, []byte("different-group-package"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.ResultConflict || res.View.Status != keygen.Failed {
		t.Fatalf("result = %+v", res)
	}
	if got := f.get(id, 2); got.Status != keygen.Failed || f.fundStatus() != "keygen" {
		t.Errorf("status = %s, fund = %s", got.Status, f.fundStatus())
	}
	_, err = f.finalize(id, 2, groupPackage)
	wantCode(t, err, "keygen_round_closed")
	if f.wallets.callCount() != 0 {
		t.Error("wallet registered for a failed ceremony")
	}
	if n, _ := f.svc.Members.SignerCount(ctx, f.fundID); n != 0 {
		t.Errorf("signers after failure = %d", n)
	}

	// После провала фонд можно запустить заново.
	if v := f.start(); v.ID == id || v.Status != keygen.Round1 {
		t.Errorf("new session = %+v", v)
	}
}

func TestFinalizeRejectsBadPackageAndRepeat(t *testing.T) {
	f := newFixture(t)
	id := f.toFinalizing()
	_, err := f.finalize(id, 0, nil)
	wantCode(t, err, "invalid_keygen_package")
	_, err = f.finalize(id, 0, make([]byte, keygen.MaxPackageBytes+1))
	wantCode(t, err, "invalid_keygen_package")
	f.must2(f.finalize(id, 0, groupPackage))
	_, err = f.finalize(id, 0, groupPackage)
	wantCode(t, err, "keygen_round_closed")
}

func TestMaintainExpiresStaleCeremonies(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID
	f.must(f.round1(id, 0))
	other := newFixture(t)
	otherID := other.toFinalizing()

	f.exec("UPDATE keygen_sessions SET expires_at = now() - interval '1 second' WHERE id = $1", id)
	other.exec("UPDATE keygen_sessions SET expires_at = now() + interval '1 hour' WHERE id = $1", otherID)

	// До задания просроченная церемония уже не принимает шаги.
	_, err := f.round1(id, 1)
	wantCode(t, err, "keygen_round_closed")
	if err := f.keygen.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := other.keygen.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.get(id, 0); got.Status != keygen.Expired {
		t.Errorf("status = %s, want expired", got.Status)
	}
	if got := other.get(otherID, 0); got.Status != keygen.Finalizing {
		t.Errorf("fresh session status = %s, want finalizing", got.Status)
	}
	if f.fundStatus() != "keygen" {
		t.Errorf("fund status = %s", f.fundStatus())
	}
	// Повторный запуск задания безопасен, а фонд свободен для новой церемонии.
	if err := f.keygen.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if v := f.start(); v.ID == id {
		t.Error("new ceremony reused the expired session")
	}
}

func TestStartExpiresStaleCeremonyBeforeTheJobRuns(t *testing.T) {
	f := newFixture(t)
	old := f.start().ID
	f.exec("UPDATE keygen_sessions SET expires_at = now() - interval '1 second' WHERE id = $1", old)
	v := f.start()
	if v.ID == old || f.get(old, 0).Status != keygen.Expired {
		t.Errorf("new = %s, old status = %s", v.ID, f.get(old, 0).Status)
	}
}

func TestWalletFailureKeepsCeremonyRetriable(t *testing.T) {
	f := newFixture(t)
	id := f.toRegistering()
	f.exec("UPDATE keygen_sessions SET expires_at = now() - interval '1 hour' WHERE id = $1", id)

	// Временный отказ: церемония остаётся в registering_wallet, фонд не активируется.
	f.wallets.setErr(apperr.New(apperr.Unavailable, "service_unavailable", "provider is down"))
	if err := f.keygen.Register(ctx, id); err == nil {
		t.Fatal("transient wallet failure was swallowed")
	}
	if err := f.keygen.Maintain(ctx); err == nil {
		t.Fatal("maintain hid the wallet failure")
	}
	if got := f.get(id, 0); got.Status != keygen.RegisteringWallet || f.fundStatus() != "keygen" {
		t.Fatalf("status = %s, fund = %s", got.Status, f.fundStatus())
	}
	if n, _ := f.svc.Members.SignerCount(ctx, f.fundID); n != 0 {
		t.Errorf("signers before registration = %d", n)
	}
	if len(f.events("keygen.completed")) != 0 {
		t.Error("completed event published before the wallet exists")
	}
	// Регистрация не истекает по сроку церемонии: доли участников уже подтверждены.
	if f.get(id, 0).Status != keygen.RegisteringWallet {
		t.Error("registering session expired")
	}

	f.wallets.setErr(nil)
	if err := f.keygen.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.get(id, 0); got.Status != keygen.Completed || f.fundStatus() != "active" {
		t.Fatalf("after retry status = %s, fund = %s", got.Status, f.fundStatus())
	}
	for _, call := range f.wallets.calls {
		if call.FundID != f.fundID || !bytes.Equal(call.GroupPublicPackage, groupPackage) {
			t.Errorf("retry changed the request: %+v", call)
		}
	}
	if len(f.events("keygen.completed")) != 1 {
		t.Error("completed event count != 1")
	}
}

func TestWalletRejectionFailsTheCeremony(t *testing.T) {
	f := newFixture(t)
	id := f.toRegistering()
	f.wallets.setErr(apperr.New(apperr.Conflict, "keygen_result_conflict", "different package"))
	if err := f.keygen.Register(ctx, id); err == nil {
		t.Fatal("rejection was swallowed")
	}
	if got := f.get(id, 0); got.Status != keygen.Failed || f.fundStatus() != "keygen" {
		t.Errorf("status = %s, fund = %s", got.Status, f.fundStatus())
	}
	if n, _ := f.svc.Members.SignerCount(ctx, f.fundID); n != 0 {
		t.Errorf("signers after rejection = %d", n)
	}
	// Окончательный отказ не повторяется заданием.
	f.wallets.setErr(nil)
	if err := f.keygen.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if f.wallets.callCount() != 1 {
		t.Errorf("wallet calls = %d, want 1", f.wallets.callCount())
	}
}

func TestConcurrentLastSubmissionsTransitionOnce(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID

	f.must(f.round1(id, 0))
	errs := concurrently(
		func() error { _, err := f.round1(id, 1); return err },
		func() error { _, err := f.round1(id, 2); return err },
	)
	assertNoErrors(t, "round1", errs)
	if got := f.get(id, 0); got.Status != keygen.Round2 {
		t.Fatalf("status = %s, want round2", got.Status)
	}

	f.must(f.round2(id, 0))
	errs = concurrently(
		func() error { _, err := f.round2(id, 1); return err },
		func() error { _, err := f.round2(id, 2); return err },
	)
	assertNoErrors(t, "round2", errs)
	if got := f.get(id, 0); got.Status != keygen.Finalizing {
		t.Fatalf("status = %s, want finalizing", got.Status)
	}
	if n := len(f.events("keygen.round_ready")); n != 2 {
		t.Errorf("round_ready events = %d, want one per round", n)
	}

	f.must2(f.finalize(id, 0, groupPackage))
	errs = concurrently(
		func() error { _, err := f.finalize(id, 1, groupPackage); return err },
		func() error { _, err := f.finalize(id, 2, groupPackage); return err },
	)
	assertNoErrors(t, "finalize", errs)
	if got := f.get(id, 0); got.Status != keygen.RegisteringWallet {
		t.Fatalf("status = %s, want registering_wallet", got.Status)
	}

	// Запрос участника и фоновое задание регистрируют кошелёк одновременно: завершение одно.
	errs = concurrently(
		func() error { return f.keygen.Register(ctx, id) },
		func() error { return f.keygen.Register(ctx, id) },
		func() error { return f.keygen.Maintain(ctx) },
		func() error { return f.keygen.Register(ctx, id) },
	)
	assertNoErrors(t, "register", errs)
	if got := f.get(id, 0); got.Status != keygen.Completed || f.fundStatus() != "active" {
		t.Fatalf("status = %s, fund = %s", got.Status, f.fundStatus())
	}
	if n := len(f.events("keygen.completed")); n != 1 {
		t.Errorf("completed events = %d, want 1", n)
	}
	if n, _ := f.svc.Members.SignerCount(ctx, f.fundID); n != 3 {
		t.Errorf("signers = %d, want 3", n)
	}
}

func TestConcurrentDuplicateSubmissionsAcceptOne(t *testing.T) {
	f := newFixture(t)
	id := f.start().ID
	errs := concurrently(
		func() error { _, err := f.round1(id, 0); return err },
		func() error { _, err := f.round1(id, 0); return err },
		func() error { _, err := f.round1(id, 0); return err },
	)
	accepted := 0
	for _, err := range errs {
		if err == nil {
			accepted++
		} else {
			wantCode(t, err, "keygen_round_closed")
		}
	}
	if accepted != 1 {
		t.Errorf("accepted = %d, want 1", accepted)
	}

	g := newFixture(t)
	errs = concurrently(
		func() error { _, err := g.keygen.Start(ctx, g.users[0], g.fundID, g.roster()); return err },
		func() error { _, err := g.keygen.Start(ctx, g.users[0], g.fundID, g.roster()); return err },
	)
	started := 0
	for _, err := range errs {
		if err == nil {
			started++
		}
	}
	if started != 1 || g.count("keygen_sessions") != 1 {
		t.Errorf("started = %d, sessions = %d, want 1", started, g.count("keygen_sessions"))
	}
}

func assertNoErrors(t *testing.T, what string, errs []error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestStartRequiresAtLeastFundThreshold(t *testing.T) {
	f := newFixture(t)
	// Порог 3 из трёх участников: состав из двух не соберёт ключ, которым можно расходовать.
	f.exec("UPDATE funds SET threshold = 3 WHERE id = $1", f.fundID)
	_, err := f.keygen.Start(ctx, f.users[0], f.fundID, f.members[:2])
	wantCode(t, err, "invalid_keygen_roster")
	if _, err := f.keygen.Start(ctx, f.users[0], f.fundID, f.roster()); err != nil {
		t.Errorf("start with threshold-sized roster: %v", err)
	}
}
