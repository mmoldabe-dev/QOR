package services_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

const recipient = "utest1recipientaddress"

type e2e struct {
	t      *testing.T
	svc    *services.Services
	fake   *walletfake.Provider
	fundID uuid.UUID
	users  []uuid.UUID
}

// newE2E собирает фонд с кошельком и запущенным watcher: деньги идут по всему пути
// провайдер -> watcher -> ledger -> заявка -> подпись -> сеть -> watcher -> ledger.
func newE2E(t *testing.T) *e2e {
	t.Helper()
	ctx := context.Background()
	fake := walletfake.New()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), fake)
	if err != nil {
		t.Fatal(err)
	}
	e := &e2e{t: t, svc: svc, fake: fake}
	for _, name := range []string{"owner", "alice", "bob"} {
		user, _, err := svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.3.3."+name)
		if err != nil {
			t.Fatal(err)
		}
		e.users = append(e.users, user.ID)
	}
	fund, err := svc.Funds.Create(ctx, e.users[0], fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	e.fundID = fund.ID
	var signers []walletapp.Signer
	for i, id := range e.users {
		if i > 0 {
			invite, err := svc.Members.CreateInvite(ctx, e.users[0], fund.ID, membership.MemberRole, "invite-"+id.String())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Members.Accept(ctx, id, invite.Token); err != nil {
				t.Fatal(err)
			}
		}
		var memberID uuid.UUID
		if err := svc.DB.Pool().QueryRow(ctx, "UPDATE fund_members SET frost_identifier = $1 WHERE fund_id = $2 AND user_id = $3 RETURNING id", i+1, fund.ID, id).Scan(&memberID); err != nil {
			t.Fatal(err)
		}
		signers = append(signers, walletapp.Signer{MemberID: memberID, FrostIdentifier: uint32(i + 1)})
	}
	if _, err := svc.DB.Pool().Exec(ctx, "UPDATE funds SET status = 'active' WHERE id = $1", fund.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Wallet.RegisterFundWallet(ctx, walletapp.RegisterWalletInput{FundID: fund.ID, GroupPublicPackage: []byte("group"), Threshold: 2, Signers: signers}); err != nil {
		t.Fatal(err)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { svc.Watcher.Run(watchCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return e
}

func (e *e2e) eventually(what string, ok func() bool) {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	e.t.Fatalf("timeout waiting for %s", what)
}

func (e *e2e) balance(account string) int64 {
	e.t.Helper()
	balances, err := e.svc.Ledger.Balances(context.Background(), e.fundID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, b := range balances {
		if b.Code == account {
			return int64(b.Balance)
		}
	}
	return 0
}

func (e *e2e) deposit(txid string, amount int64) {
	e.t.Helper()
	ctx := context.Background()
	address, err := e.fake.MemberAddress(ctx, e.fundID.String(), e.users[0].String())
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.fake.SimulateDeposit(ctx, e.fundID.String(), address, txid, int64Zat(amount)); err != nil {
		e.t.Fatal(err)
	}
	if err := e.fake.SimulateDepositConfirmed(ctx, e.fundID.String(), address, txid, int64Zat(amount), 3); err != nil {
		e.t.Fatal(err)
	}
}

// spend проводит заявку до отправки в сеть и возвращает её и txid.
func (e *e2e) spend(amount, maxFee int64) (proposals.Proposal, string) {
	e.t.Helper()
	ctx := context.Background()
	p, err := e.svc.Proposals.Create(ctx, e.users[0], e.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: amount, MaxFeeZat: maxFee, Recipient: recipient, Purpose: "Жильё"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, voter := range e.users[:2] {
		if p, err = e.svc.Proposals.Vote(ctx, voter, p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Approve, Commitment: []byte{1, 2, 3, 4}}); err != nil {
			e.t.Fatal(err)
		}
	}
	if p.Status != proposals.Approved {
		e.t.Fatalf("status after votes = %s", p.Status)
	}
	if err := e.svc.Signing.Process(ctx); err != nil {
		e.t.Fatal(err)
	}
	var sessionID uuid.UUID
	if err := e.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM signing_sessions WHERE proposal_id = $1", p.ID).Scan(&sessionID); err != nil {
		e.t.Fatal(err)
	}
	for _, signer := range e.users[:2] {
		if _, err := e.svc.Signing.SubmitShare(ctx, signer, sessionID, []byte("share-"+signer.String())); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := e.svc.Signing.Process(ctx); err != nil {
		e.t.Fatal(err)
	}
	var txid string
	if err := e.svc.DB.Pool().QueryRow(ctx, "SELECT txid FROM signing_sessions WHERE id = $1", sessionID).Scan(&txid); err != nil || txid == "" {
		e.t.Fatalf("txid = %q, err = %v", txid, err)
	}
	return p, txid
}

func (e *e2e) status(p proposals.Proposal) proposals.Status {
	e.t.Helper()
	got, err := e.svc.Proposals.Get(context.Background(), e.users[0], p.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return got.Status
}

func TestSpendConfirmedEndToEnd(t *testing.T) {
	e := newE2E(t)
	e.deposit("dep1", 1_000_000)
	e.eventually("deposit credited", func() bool { return e.balance("fund:available") == 1_000_000 })

	p, txid := e.spend(100_000, 15_000)
	if e.status(p) != proposals.Broadcast || e.balance("hold:outgoing") != 115_000 {
		t.Fatalf("after broadcast: status = %s, hold = %d", e.status(p), e.balance("hold:outgoing"))
	}
	if err := e.fake.SimulateTxConfirmed(context.Background(), txid, 3); err != nil {
		t.Fatal(err)
	}
	e.eventually("proposal confirmed", func() bool { return e.status(p) == proposals.Confirmed })

	// Из резерва ушли сумма и фактическая комиссия 10 000, остаток комиссии вернулся.
	if hold, avail := e.balance("hold:outgoing"), e.balance("fund:available"); hold != 0 || avail != 1_000_000-100_000-10_000 {
		t.Errorf("hold = %d, available = %d, want 0 and 890000", hold, avail)
	}
}

func TestSpendRejectedByNetworkReleasesReserve(t *testing.T) {
	e := newE2E(t)
	e.deposit("dep1", 1_000_000)
	e.eventually("deposit credited", func() bool { return e.balance("fund:available") == 1_000_000 })

	p, txid := e.spend(100_000, 15_000)
	if err := e.fake.SimulateTxFailed(context.Background(), txid); err != nil {
		t.Fatal(err)
	}
	e.eventually("proposal failed", func() bool { return e.status(p) == proposals.Failed })
	if hold, avail := e.balance("hold:outgoing"), e.balance("fund:available"); hold != 0 || avail != 1_000_000 {
		t.Errorf("hold = %d, available = %d, want 0 and 1000000", hold, avail)
	}
}

func TestInsufficientProposalIsApprovedAfterDeposit(t *testing.T) {
	e := newE2E(t)
	ctx := context.Background()
	p, err := e.svc.Proposals.Create(ctx, e.users[0], e.fundID, proposalsapp.CreateInput{
		Terms:     proposals.Terms{AmountZat: 100_000, MaxFeeZat: 15_000, Recipient: recipient, Purpose: "Жильё"},
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, voter := range e.users[:2] {
		if p, err = e.svc.Proposals.Vote(ctx, voter, p.ID, proposalsapp.VoteInput{Version: p.Version, Decision: proposals.Approve, Commitment: []byte{1, 2, 3, 4}}); err != nil {
			t.Fatal(err)
		}
	}
	if p.Status != proposals.InsufficientFunds {
		t.Fatalf("status = %s, want insufficient_funds", p.Status)
	}
	// Пополнение проходит через watcher и будит повторный резерв без участия пользователя.
	e.deposit("dep1", 500_000)
	e.eventually("proposal approved by deposit", func() bool { return e.status(p) == proposals.Approved })
	if e.balance("hold:outgoing") != 115_000 {
		t.Errorf("hold = %d, want 115000", e.balance("hold:outgoing"))
	}
}

func int64Zat(v int64) walletdomain.Zatoshi { return walletdomain.Zatoshi(v) }
