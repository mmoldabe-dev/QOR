package fake

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

const fundID = "fund-1"

func newFundedProvider(t *testing.T, funds domain.Zatoshi) (*Provider, string) {
	t.Helper()
	p := New()
	ctx := context.Background()
	if _, err := p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{RequestID: "r1", FundID: fundID, GroupPublicPackage: []byte("key")}); err != nil {
		t.Fatal(err)
	}
	address, err := p.MemberAddress(ctx, fundID, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if funds > 0 {
		if err := p.SimulateDeposit(ctx, fundID, address, "dep", funds); err != nil {
			t.Fatal(err)
		}
		if err := p.SimulateDepositConfirmed(ctx, fundID, address, "dep", funds, 3); err != nil {
			t.Fatal(err)
		}
	}
	return p, address
}

func buildReq(requestID string, amount domain.Zatoshi, address string) domain.BuildSigningPackageRequest {
	return domain.BuildSigningPackageRequest{
		RequestID:   requestID,
		FundID:      fundID,
		Outputs:     []domain.Output{{Address: address, Amount: amount}},
		Commitments: []domain.SignerCommitment{{MemberID: "m1", Data: []byte("c1")}, {MemberID: "m2", Data: []byte("c2")}},
		MaxFee:      20_000,
	}
}

func shares(ids ...string) []domain.SignatureShare {
	out := make([]domain.SignatureShare, 0, len(ids))
	for _, id := range ids {
		out = append(out, domain.SignatureShare{MemberID: id, Data: []byte("s-" + id)})
	}
	return out
}

func TestRegisterFundWalletIsIdempotent(t *testing.T) {
	p, _ := newFundedProvider(t, 0)
	ctx := context.Background()

	again, err := p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{RequestID: "r2", FundID: fundID, GroupPublicPackage: []byte("key")})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{RequestID: "r1", FundID: fundID, GroupPublicPackage: []byte("key")})
	if again.Address != first.Address {
		t.Error("repeat registration returned another address")
	}

	_, err = p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{RequestID: "r3", FundID: fundID, GroupPublicPackage: []byte("other")})
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("different key for the same fund: err = %v, want ErrConflict", err)
	}
}

func TestMemberAddressesAreDistinctAndStable(t *testing.T) {
	p, a1 := newFundedProvider(t, 0)
	ctx := context.Background()
	a2, err := p.MemberAddress(ctx, fundID, "m2")
	if err != nil {
		t.Fatal(err)
	}
	if a1 == a2 {
		t.Error("members share an address")
	}
	if again, _ := p.MemberAddress(ctx, fundID, "m1"); again != a1 {
		t.Error("member address is not stable")
	}
	if _, err := p.MemberAddress(ctx, "unknown", "m1"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown fund: err = %v, want ErrNotFound", err)
	}
}

func TestValidateAddress(t *testing.T) {
	p := New()
	for _, bad := range []string{"", "utest1", "t1abc", "bitcoin"} {
		if err := p.ValidateAddress(context.Background(), bad); !errors.Is(err, domain.ErrInvalidAddress) {
			t.Errorf("%q: err = %v, want ErrInvalidAddress", bad, err)
		}
	}
	if err := p.ValidateAddress(context.Background(), "utest1abc"); err != nil {
		t.Errorf("valid address rejected: %v", err)
	}
}

func TestSpendFlowAndIdempotency(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000)
	ctx := context.Background()

	pkg, err := p.BuildSigningPackage(ctx, buildReq("b1", 400_000, address))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := p.BuildSigningPackage(ctx, buildReq("b1", 400_000, address)); err != nil || again.PackageID != pkg.PackageID {
		t.Errorf("repeat build: %v, %+v", err, again)
	}
	if _, err := p.BuildSigningPackage(ctx, buildReq("b1", 500_000, address)); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("same request id with other amount: err = %v, want ErrConflict", err)
	}

	req := domain.AggregateRequest{RequestID: "a1", FundID: fundID, PackageID: pkg.PackageID, Shares: shares("m2", "m1")}
	result, err := p.AggregateAndBroadcast(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.AggregateAndBroadcast(ctx, req)
	if err != nil || again.TxID != result.TxID {
		t.Errorf("repeat aggregate: %v, %+v: want the same txid", err, again)
	}

	// Другой RequestID на тот же пакет не должен отправить деньги второй раз.
	req.RequestID = "a2"
	if _, err := p.AggregateAndBroadcast(ctx, req); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("second broadcast of one package: err = %v, want ErrConflict", err)
	}

	balance, _ := p.Balance(ctx, fundID)
	if want := domain.Zatoshi(1_000_000) - 400_000 - FakeFee; balance.Confirmed != want {
		t.Errorf("confirmed = %d, want %d", balance.Confirmed, want)
	}
	status, _ := p.TransactionStatus(ctx, result.TxID)
	if status.State != domain.TxBroadcast {
		t.Errorf("state = %s, want broadcast", status.State)
	}
	if err := p.SimulateTxConfirmed(ctx, result.TxID, 3); err != nil {
		t.Fatal(err)
	}
	if status, _ = p.TransactionStatus(ctx, result.TxID); status.State != domain.TxConfirmed {
		t.Errorf("state = %s, want confirmed", status.State)
	}
}

func TestFailedTxReturnsFunds(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000)
	ctx := context.Background()
	pkg, _ := p.BuildSigningPackage(ctx, buildReq("b1", 400_000, address))
	result, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a1", FundID: fundID, PackageID: pkg.PackageID, Shares: shares("m1", "m2")})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SimulateTxFailed(ctx, result.TxID); err != nil {
		t.Fatal(err)
	}
	if balance, _ := p.Balance(ctx, fundID); balance.Confirmed != 1_000_000 {
		t.Errorf("confirmed = %d, want funds returned", balance.Confirmed)
	}
	if err := p.SimulateTxFailed(ctx, result.TxID); err == nil {
		t.Error("finished transaction was finished twice")
	}
}

func TestBuildAndAggregateErrors(t *testing.T) {
	p, address := newFundedProvider(t, 100_000)
	ctx := context.Background()

	if _, err := p.BuildSigningPackage(ctx, buildReq("b1", 100_000, address)); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Errorf("amount + fee above balance: err = %v, want ErrInsufficientFunds", err)
	}
	if _, err := p.BuildSigningPackage(ctx, buildReq("b2", 0, address)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("zero amount: err = %v, want ErrInvalidInput", err)
	}
	if _, err := p.BuildSigningPackage(ctx, buildReq("b3", 1, "bitcoin")); !errors.Is(err, domain.ErrInvalidAddress) {
		t.Errorf("bad address: err = %v, want ErrInvalidAddress", err)
	}
	dup := buildReq("b4", 1, address)
	dup.Commitments = append(dup.Commitments, dup.Commitments[0])
	if _, err := p.BuildSigningPackage(ctx, dup); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("duplicate signer: err = %v, want ErrInvalidInput", err)
	}

	pkg, err := p.BuildSigningPackage(ctx, buildReq("b5", 1_000, address))
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]domain.SignatureShare{
		"missing signer": shares("m1"),
		"foreign signer": shares("m1", "m3"),
		"empty":          nil,
	} {
		_, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a-" + name, FundID: fundID, PackageID: pkg.PackageID, Shares: got})
		if !errors.Is(err, domain.ErrInvalidShare) {
			t.Errorf("%s: err = %v, want ErrInvalidShare", name, err)
		}
	}
	_, err = p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a-x", FundID: fundID, PackageID: "unknown", Shares: shares("m1", "m2")})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown package: err = %v, want ErrNotFound", err)
	}
}

func TestConcurrentAggregateBroadcastsOnce(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000)
	ctx := context.Background()
	pkg, _ := p.BuildSigningPackage(ctx, buildReq("b1", 100_000, address))

	var wg sync.WaitGroup
	txids := make(chan string, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a1", FundID: fundID, PackageID: pkg.PackageID, Shares: shares("m1", "m2")})
			if err != nil {
				t.Errorf("aggregate: %v", err)
				return
			}
			txids <- r.TxID
		}()
	}
	wg.Wait()
	close(txids)

	seen := map[string]bool{}
	for id := range txids {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Errorf("got %d distinct txids, want 1", len(seen))
	}
	if balance, _ := p.Balance(ctx, fundID); balance.Confirmed != 1_000_000-100_000-FakeFee {
		t.Errorf("money was spent more than once: confirmed = %d", balance.Confirmed)
	}
}

func TestWatchTransactionsDeliversEventsAndClosesOnCancel(t *testing.T) {
	p, address := newFundedProvider(t, 0)
	ctx, cancel := context.WithCancel(context.Background())
	events, err := p.WatchTransactions(ctx, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := p.SimulateDeposit(context.Background(), fundID, address, "tx1", 500); err != nil {
		t.Fatal(err)
	}
	if err := p.SimulateDepositConfirmed(context.Background(), fundID, address, "tx1", 500, 3); err != nil {
		t.Fatal(err)
	}
	for _, want := range []domain.EventKind{domain.EventDepositDetected, domain.EventDepositConfirmed} {
		select {
		case event := <-events:
			if event.Kind != want || event.FundID != fundID || event.Address != address || event.Amount != 500 {
				t.Errorf("event = %+v, want kind %s", event, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("no %s event", want)
		}
	}

	cancel()
	select {
	case _, open := <-events:
		if open {
			t.Error("unexpected event after cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("channel is not closed after cancel")
	}
}

func TestPublishDoesNotHangOnSlowSubscriber(t *testing.T) {
	p, address := newFundedProvider(t, 0)
	subCtx, cancelSub := context.WithCancel(context.Background())
	if _, err := p.WatchTransactions(subCtx, ""); err != nil { // никто не читает канал
		t.Fatal(err)
	}
	go func() { time.Sleep(50 * time.Millisecond); cancelSub() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range subscriberQueue * 2 {
			if err := p.SimulateDeposit(context.Background(), fundID, address, "tx", domain.Zatoshi(i+1)); err != nil {
				t.Errorf("simulate deposit: %v", err)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("publisher is stuck after subscriber went away")
	}
}

func TestSameRequestIDForBuildAndAggregateDoesNotConflict(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000)
	ctx := context.Background()
	pkg, err := p.BuildSigningPackage(ctx, buildReq("same-id", 1_000, address))
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "same-id", FundID: fundID, PackageID: pkg.PackageID, Shares: shares("m1", "m2")})
	if err != nil {
		t.Errorf("aggregate with the id used by build: %v", err)
	}
}

func TestWatchTransactionsResumesAfterCursor(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000) // события deposit_detected и deposit_confirmed
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	all, err := p.WatchTransactions(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	first, second := <-all, <-all
	if first.Kind != domain.EventDepositDetected || second.Kind != domain.EventDepositConfirmed || first.Cursor >= second.Cursor {
		t.Fatalf("events = %+v, %+v", first, second)
	}
	if err := p.SimulateDeposit(ctx, fundID, address, "dep2", 5); err != nil {
		t.Fatal(err)
	}
	third := <-all

	resumed, err := p.WatchTransactions(ctx, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-resumed; got.Cursor != second.Cursor {
		t.Errorf("first resumed event = %+v, want cursor %s", got, second.Cursor)
	}
	if got := <-resumed; got.Cursor != third.Cursor || got.TxID != "dep2" {
		t.Errorf("second resumed event = %+v", got)
	}
}

func TestFeeLimitAndCancelSigningPackage(t *testing.T) {
	p, address := newFundedProvider(t, 1_000_000)
	ctx := context.Background()

	low := buildReq("low", 1000, address)
	low.MaxFee = FakeFee - 1
	if _, err := p.BuildSigningPackage(ctx, low); !errors.Is(err, domain.ErrFeeLimitExceeded) {
		t.Errorf("fee over limit: %v", err)
	}

	pkg, err := p.BuildSigningPackage(ctx, buildReq("b1", 1000, address))
	if err != nil || len(pkg.VerificationPayload) == 0 || pkg.ExpiryHeight == 0 {
		t.Fatalf("build: %+v, %v", pkg, err)
	}
	for range 2 { // отмена идемпотентна
		if err := p.CancelSigningPackage(ctx, fundID, pkg.PackageID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a1", FundID: fundID, PackageID: pkg.PackageID, Shares: shares("m1", "m2")}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("aggregate cancelled package: %v", err)
	}

	sent, err := p.BuildSigningPackage(ctx, buildReq("b2", 1000, address))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{RequestID: "a2", FundID: fundID, PackageID: sent.PackageID, Shares: shares("m1", "m2")}); err != nil {
		t.Fatal(err)
	}
	if err := p.CancelSigningPackage(ctx, fundID, sent.PackageID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("cancel broadcast package: %v", err)
	}
}
