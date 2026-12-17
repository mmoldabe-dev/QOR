package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (f *fixture) depositLedgerTransactions() int {
	return f.count("SELECT count(*) FROM ledger_transactions WHERE fund_id = $1 AND kind = 'deposit'", f.fundID)
}

func TestDepositDetectedThenConfirmedCreditsOnce(t *testing.T) {
	f := newFixture(t).ready()
	var hooks atomic.Int32
	f.svc.Watcher.OnDeposit = func(hookCtx context.Context) error {
		// Хук идёт после коммита: зачисление уже видно из другого соединения.
		balances, err := f.svc.Ledger.Balances(hookCtx, f.fundID)
		if err != nil {
			t.Error(err)
		}
		for _, b := range balances {
			if b.Code == "fund:available" && b.Balance != 1_000_000 {
				t.Errorf("hook ran before the credit was committed: available = %d", b.Balance)
			}
		}
		hooks.Add(1)
		return nil
	}
	f.startWatcher()
	address := f.address(f.owner)

	f.detect(address, txid(1), 0, 1_000_000)
	f.waitProcessed()
	b := f.balance(f.owner)
	if b.AvailableZat != 0 || b.PendingIncomingZat != 1_000_000 {
		t.Errorf("after detection = %+v, want pending only", b)
	}
	if hooks.Load() != 0 || f.account("fund:available") != 0 {
		t.Error("detected deposit was credited or the hook ran")
	}

	f.confirm(address, txid(1), 0, 1_000_000)
	f.waitProcessed()
	b = f.balance(f.owner)
	if b.AvailableZat != 1_000_000 || b.PendingIncomingZat != 0 {
		t.Errorf("after confirmation = %+v, want available only", b)
	}
	if hooks.Load() != 1 {
		t.Errorf("deposit hook calls = %d, want 1", hooks.Load())
	}

	events := f.outbox("deposit.")
	if len(events) != 2 || events[0].Type != "deposit.detected" || events[1].Type != "deposit.confirmed" {
		t.Fatalf("outbox = %+v", events)
	}
	if got := keysOf(events[0].Data); !slices.Equal(got, []string{"amount_zat", "member_id", "txid"}) {
		t.Errorf("deposit.detected keys = %v", got)
	}
	if got := keysOf(events[1].Data); !slices.Equal(got, []string{"amount_zat", "confirmations", "member_id", "txid"}) {
		t.Errorf("deposit.confirmed keys = %v", got)
	}
	if events[1].Data["member_id"] != f.ownerMem.String() || events[1].Data["amount_zat"] != "1000000" ||
		events[1].Data["txid"] != txid(1) || events[1].Data["confirmations"] != float64(3) {
		t.Errorf("deposit.confirmed data = %v", events[1].Data)
	}

	page, err := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("transactions = %+v, %v", page, err)
	}
	if item := page.Items[0]; item.Direction != "incoming" || item.Status != "confirmed" || item.Confirmations != 3 || item.AmountZat != 1_000_000 || item.MyDepositZat != 1_000_000 {
		t.Errorf("owner view = %+v", item)
	}
	if page, _ = f.svc.Wallet.Transactions(ctx, f.alice, f.fundID, nil, 10); len(page.Items) != 1 || page.Items[0].MyDepositZat != 0 {
		t.Errorf("alice view = %+v, want the deposit without her share", page.Items)
	}
}

func TestReplayAndRestartDoNotDoubleCredit(t *testing.T) {
	f := newFixture(t).ready()
	var hooks atomic.Int32
	f.svc.Watcher.OnDeposit = func(context.Context) error { hooks.Add(1); return nil }
	address := f.address(f.owner)

	stop := f.startWatcher()
	f.deposit(address, txid(1), 400_000)
	f.waitProcessed()
	stop()

	// Перезапуск с сохранённой позицией: уже обработанное не приходит снова, новое зачисляется.
	stop = f.startWatcher()
	f.deposit(address, txid(2), 100_000)
	f.waitProcessed()
	stop()
	if f.account("fund:available") != 500_000 || f.depositLedgerTransactions() != 2 || hooks.Load() != 2 {
		t.Fatalf("after restart: available %d, deposits %d, hooks %d", f.account("fund:available"), f.depositLedgerTransactions(), hooks.Load())
	}

	// Позиция потеряна: провайдер присылает всё заново, повторов в учёте не появляется.
	f.exec("DELETE FROM watcher_cursors")
	f.startWatcher()
	f.waitProcessed()
	if got := f.account("fund:available"); got != 500_000 {
		t.Errorf("available after replay = %d, want 500000", got)
	}
	if n := f.depositLedgerTransactions(); n != 2 {
		t.Errorf("deposit ledger transactions after replay = %d, want 2", n)
	}
	if n := len(f.outbox("deposit.")); n != 4 {
		t.Errorf("deposit events after replay = %d, want 4", n)
	}
	if hooks.Load() != 2 {
		t.Errorf("deposit hook ran %d times, want 2: replay credited nothing", hooks.Load())
	}
	if n := f.count("SELECT count(*) FROM chain_transactions WHERE fund_id = $1", f.fundID); n != 2 {
		t.Errorf("chain rows = %d, want 2", n)
	}
}

func TestConfirmationWithoutDetectionCreditsOnce(t *testing.T) {
	f := newFixture(t).ready()
	var hooks atomic.Int32
	f.svc.Watcher.OnDeposit = func(context.Context) error { hooks.Add(1); return nil }
	address := f.address(f.owner)
	f.deposit(address, txid(1), 300_000)
	// Наблюдатель пропустил deposit_detected.
	f.exec("INSERT INTO watcher_cursors (name, cursor) VALUES ('zcash', $1)", fmt.Sprintf("%020d", 1))

	f.startWatcher()
	f.waitProcessed()
	if got := f.account("fund:available"); got != 300_000 {
		t.Errorf("available = %d, want 300000", got)
	}
	if events := f.outbox("deposit."); len(events) != 1 || events[0].Type != "deposit.confirmed" {
		t.Errorf("outbox = %+v, want only deposit.confirmed", events)
	}
	if hooks.Load() != 1 {
		t.Errorf("hook calls = %d, want 1", hooks.Load())
	}
	page, err := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != "confirmed" {
		t.Errorf("transactions = %+v, %v", page, err)
	}
}

func TestTwoOutputsOfOneTransaction(t *testing.T) {
	f := newFixture(t).ready()
	f.startWatcher()
	ownerAddr, aliceAddr := f.address(f.owner), f.address(f.alice)

	f.detect(ownerAddr, txid(1), 0, 300_000)
	f.detect(aliceAddr, txid(1), 1, 200_000)
	f.confirm(ownerAddr, txid(1), 0, 300_000)
	f.waitProcessed()

	b := f.balance(f.owner)
	if b.AvailableZat != 300_000 || b.PendingIncomingZat != 200_000 {
		t.Errorf("balance with one output confirmed = %+v", b)
	}
	page, err := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("transactions = %+v, %v", page, err)
	}
	if item := page.Items[0]; item.AmountZat != 500_000 || item.Status != "pending" || item.MyDepositZat != 300_000 {
		t.Errorf("record with a pending output = %+v, want pending 500000 with my part 300000", item)
	}

	f.confirm(aliceAddr, txid(1), 1, 200_000)
	f.waitProcessed()
	if b = f.balance(f.owner); b.AvailableZat != 500_000 || b.PendingIncomingZat != 0 {
		t.Errorf("balance after both outputs = %+v", b)
	}
	if n := f.depositLedgerTransactions(); n != 2 {
		t.Errorf("deposit ledger transactions = %d, want one per output", n)
	}
	ownerView, _ := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, nil, 10)
	aliceView, _ := f.svc.Wallet.Transactions(ctx, f.alice, f.fundID, nil, 10)
	if len(ownerView.Items) != 1 || len(aliceView.Items) != 1 {
		t.Fatalf("one record per txid expected: %d and %d", len(ownerView.Items), len(aliceView.Items))
	}
	if o, a := ownerView.Items[0], aliceView.Items[0]; o.Status != "confirmed" || o.AmountZat != 500_000 || o.MyDepositZat != 300_000 || a.MyDepositZat != 200_000 {
		t.Errorf("owner %+v, alice %+v", o, a)
	}
}

func TestEventsOfUnknownFundsAreSkipped(t *testing.T) {
	f := newFixture(t).ready()
	for _, foreign := range []string{uuid.NewString(), "not-a-uuid"} {
		_, err := f.provider.RegisterFundWallet(ctx, walletdomain.RegisterFundWalletRequest{RequestID: foreign, FundID: foreign, GroupPublicPackage: []byte("x"), Threshold: 2})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.provider.SimulateDeposit(ctx, foreign, "utest1foreign", txid(7), 5_000); err != nil {
			t.Fatal(err)
		}
		if err := f.provider.SimulateDepositConfirmed(ctx, foreign, "utest1foreign", txid(7), 5_000, 3); err != nil {
			t.Fatal(err)
		}
		f.events += 2
	}
	f.startWatcher()
	address := f.address(f.owner)
	f.deposit(address, txid(1), 1_000)
	f.waitProcessed()

	if got := f.account("fund:available"); got != 1_000 {
		t.Errorf("available = %d, want 1000", got)
	}
	if n := f.count("SELECT count(*) FROM chain_transactions"); n != 1 {
		t.Errorf("chain rows = %d, want only the known fund's", n)
	}
}

func TestWatcherReconnectsAfterStreamDrop(t *testing.T) {
	f := newFixture(t).ready()
	f.provider.dropAfter = 1
	var errorsSeen atomic.Int32
	f.svc.Watcher.OnError = func() { errorsSeen.Add(1) }
	address := f.address(f.owner)
	f.deposit(address, txid(1), 100_000)

	f.startWatcher()
	f.waitProcessed()

	if got := f.account("fund:available"); got != 100_000 {
		t.Errorf("available = %d, want 100000", got)
	}
	// Первое подключение с пустой позиции, второе продолжает после первого события.
	if want := []string{"", fmt.Sprintf("%020d", 1)}; !slices.Equal(f.provider.watchCursors(), want) {
		t.Errorf("stream cursors = %q, want %q", f.provider.watchCursors(), want)
	}
	if errorsSeen.Load() != 1 {
		t.Errorf("stream errors reported = %d, want 1", errorsSeen.Load())
	}
	if n := f.depositLedgerTransactions(); n != 1 {
		t.Errorf("deposit ledger transactions = %d, want 1", n)
	}
}

type outgoingSpy struct {
	failOnce  atomic.Bool
	calls     atomic.Int32
	mu        sync.Mutex
	confirmed []string
	failed    []string
	amounts   [2]int64
}

func (s *outgoingSpy) OnTxConfirmed(_ context.Context, _ uuid.UUID, txid string, amountZat, feeZat int64) error {
	s.calls.Add(1)
	if s.failOnce.CompareAndSwap(true, false) {
		return errors.New("signing store unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.confirmed = append(s.confirmed, txid)
	s.amounts = [2]int64{amountZat, feeZat}
	return nil
}

func (s *outgoingSpy) OnTxFailed(_ context.Context, _ uuid.UUID, txid, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, txid+":"+reason)
	return nil
}

func (s *outgoingSpy) snapshot() (confirmed, failed []string, amounts [2]int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.confirmed), slices.Clone(s.failed), s.amounts
}

// send собирает и отправляет платёж через провайдера и возвращает txid.
func (f *fixture) send(request string, amount int64) string {
	f.t.Helper()
	pkg, err := f.provider.BuildSigningPackage(ctx, walletdomain.BuildSigningPackageRequest{
		RequestID: request, FundID: f.fundID.String(), Outputs: []walletdomain.Output{{Address: "utest1recipient", Amount: walletdomain.Zatoshi(amount)}},
		Commitments: []walletdomain.SignerCommitment{{MemberID: "m1", Data: []byte{1}}}, MaxFee: 20_000,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	result, err := f.provider.AggregateAndBroadcast(ctx, walletdomain.AggregateRequest{
		RequestID: "agg-" + request, FundID: f.fundID.String(), PackageID: pkg.PackageID, Shares: []walletdomain.SignatureShare{{MemberID: "m1", Data: []byte{1}}},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return result.TxID
}

func TestOutgoingEventsReachHandlerInTheSameTransaction(t *testing.T) {
	f := newFixture(t).ready()
	spy := &outgoingSpy{}
	spy.failOnce.Store(true)
	f.svc.Watcher.SetOutgoingHandler(spy)
	f.startWatcher()
	f.deposit(f.address(f.owner), txid(1), 1_000_000)
	f.waitProcessed()

	sent := f.send("req-1", 100_000)
	if err := f.provider.SimulateTxConfirmed(ctx, sent, 2); err != nil {
		t.Fatal(err)
	}
	f.events++
	// Первая попытка обработчика падает: событие откатывается целиком и приходит повторно.
	f.waitProcessed()
	if spy.calls.Load() != 2 {
		t.Errorf("handler calls = %d, want 2 (failed attempt and retry)", spy.calls.Load())
	}
	if n := f.count("SELECT count(*) FROM parked_events"); n != 0 {
		t.Errorf("a transient error parked %d events", n)
	}
	confirmed, _, amounts := spy.snapshot()
	if !slices.Equal(confirmed, []string{sent}) || amounts != [2]int64{100_000, int64(10_000)} {
		t.Errorf("confirmed = %v, amount and fee = %v, want %s with 100000 and 10000", confirmed, amounts, sent)
	}

	rejected := f.send("req-2", 50_000)
	if err := f.provider.SimulateTxFailed(ctx, rejected); err != nil {
		t.Fatal(err)
	}
	f.events++
	f.waitProcessed()
	if _, failed, _ := spy.snapshot(); !slices.Equal(failed, []string{rejected + ":rejected_by_network"}) {
		t.Errorf("failed = %v", failed)
	}

	page, err := f.svc.Wallet.Transactions(ctx, f.owner, f.fundID, nil, 10)
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("transactions = %+v, %v", page, err)
	}
	failed, done := page.Items[0], page.Items[1]
	if failed.TxID != rejected || failed.Direction != "outgoing" || failed.Status != "failed" || failed.AmountZat != 50_000 || failed.FeeZat != 10_000 {
		t.Errorf("failed record = %+v", failed)
	}
	if done.TxID != sent || done.Direction != "outgoing" || done.Status != "confirmed" || done.AmountZat != 100_000 || done.FeeZat != 10_000 || done.Confirmations != 2 {
		t.Errorf("confirmed record = %+v", done)
	}
	// Деньги заявок ведёт обработчик, наблюдатель сам ledger при исходящих не трогает.
	if got := f.account("fund:available"); got != 1_000_000 {
		t.Errorf("available = %d, want untouched 1000000", got)
	}
}

// settlingHandler проводит итог через ledger: для refuseFund резерва нет, и Settle отказывает.
type settlingHandler struct {
	ledger     *ledgerapp.Service
	refuseFund uuid.UUID
	calls      atomic.Int32
}

func (h *settlingHandler) OnTxConfirmed(ctx context.Context, fundID uuid.UUID, txid string, amountZat, feeZat int64) error {
	h.calls.Add(1)
	reserved := amountZat + feeZat
	if fundID == h.refuseFund {
		reserved = amountZat // меньше суммы с комиссией
	}
	return h.ledger.Settle(ctx, fundID, "settle:"+txid, ledgerdomain.AccAvailable, ledgerdomain.Zatoshi(reserved), ledgerdomain.Zatoshi(amountZat), ledgerdomain.Zatoshi(feeZat))
}

func (h *settlingHandler) OnTxFailed(context.Context, uuid.UUID, string, string) error { return nil }

func TestRefusedOutgoingEventIsParkedOnceAndStreamContinues(t *testing.T) {
	f := newFixture(t).ready()
	// Второй фонд того же владельца: его события обязаны применяться, пока событие первого отложено.
	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Второй", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	otherMember, err := f.svc.Members.Require(ctx, other.ID, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	err = f.svc.Wallet.RegisterFundWallet(ctx, walletapp.RegisterWalletInput{
		FundID: other.ID, GroupPublicPackage: []byte("other-group"), Threshold: 2, Signers: []walletapp.Signer{{MemberID: otherMember.ID, FrostIdentifier: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherAddress, err := f.svc.Wallet.DepositAddress(ctx, f.owner, other.ID)
	if err != nil {
		t.Fatal(err)
	}

	handler := &settlingHandler{ledger: f.svc.Ledger, refuseFund: f.fundID}
	f.svc.Watcher.SetOutgoingHandler(handler)
	var hooks, parked atomic.Int32
	f.svc.Watcher.OnDeposit = func(context.Context) error { hooks.Add(1); return nil }
	f.svc.Watcher.OnParked = func(walletdomain.EventKind, string) { parked.Add(1) }
	stop := f.startWatcher()

	f.deposit(f.address(f.owner), txid(1), 1_000_000)
	sent := f.send("req-1", 100_000)
	if err := f.provider.SimulateTxConfirmed(ctx, sent, 1); err != nil {
		t.Fatal(err)
	}
	f.events++
	// События второго фонда идут после отложенного.
	if err := f.provider.SimulateDeposit(ctx, other.ID.String(), otherAddress, txid(2), 7_000); err != nil {
		t.Fatal(err)
	}
	if err := f.provider.SimulateDepositConfirmed(ctx, other.ID.String(), otherAddress, txid(2), 7_000, 3); err != nil {
		t.Fatal(err)
	}
	f.events += 2
	f.waitProcessed()

	var kind, code, fund, parkedTx, cursor string
	err = f.svc.DB.Pool().QueryRow(ctx, "SELECT kind, error_code, fund_id, txid, cursor FROM parked_events").Scan(&kind, &code, &fund, &parkedTx, &cursor)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "tx_confirmed" || code != "fee_exceeds_reserve" || fund != f.fundID.String() || parkedTx != sent || cursor != fmt.Sprintf("%020d", 3) {
		t.Errorf("parked = %s %s %s %s %s", kind, code, fund, parkedTx, cursor)
	}
	if n := f.count("SELECT count(*) FROM chain_transactions WHERE direction = 'outgoing'"); n != 0 {
		t.Errorf("parked event left an outgoing row: %d", n)
	}
	if got := f.account("fund:available"); got != 1_000_000 {
		t.Errorf("available = %d, want untouched 1000000", got)
	}
	if b, err := f.svc.Wallet.Balance(ctx, f.owner, other.ID); err != nil || b.AvailableZat != 7_000 {
		t.Errorf("other fund balance = %+v, %v, want 7000 credited", b, err)
	}
	if hooks.Load() != 2 || parked.Load() != 1 || handler.calls.Load() != 1 {
		t.Errorf("deposit hooks %d, parked hook %d, handler calls %d, want 2, 1, 1", hooks.Load(), parked.Load(), handler.calls.Load())
	}

	// Перезапуск: отложенное событие не повторяется и строка остаётся.
	stop()
	f.startWatcher()
	f.deposit(f.address(f.owner), txid(3), 500)
	f.waitProcessed()
	if n := f.count("SELECT count(*) FROM parked_events"); n != 1 {
		t.Errorf("parked rows after restart = %d, want 1", n)
	}
	if handler.calls.Load() != 1 || parked.Load() != 1 {
		t.Errorf("parked event replayed: handler calls %d, parked hook %d", handler.calls.Load(), parked.Load())
	}
	if got := f.account("fund:available"); got != 1_000_500 {
		t.Errorf("available = %d, want 1000500", got)
	}
}

func TestInvalidEventsAreParkedWithoutCrediting(t *testing.T) {
	f := newFixture(t).ready()
	address := f.address(f.owner)
	fund := f.fundID.String()
	f.provider.script = []walletdomain.TransactionEvent{
		{Cursor: fmt.Sprintf("%020d", 1), Kind: walletdomain.EventDepositConfirmed, FundID: fund, TxID: txid(1), Address: address, Amount: 0, Confirmations: 3},
		{Cursor: fmt.Sprintf("%020d", 2), Kind: walletdomain.EventDepositConfirmed, FundID: fund, TxID: "", Address: address, Amount: 100, Confirmations: 3},
		{Cursor: fmt.Sprintf("%020d", 3), Kind: walletdomain.EventTxFailed, FundID: fund, TxID: txid(3), Amount: 100, Fee: -1},
		{Cursor: fmt.Sprintf("%020d", 4), Kind: walletdomain.EventDepositConfirmed, FundID: fund, TxID: txid(4), Address: address, Amount: 5_000, Confirmations: 3},
	}
	var hooks atomic.Int32
	f.svc.Watcher.OnDeposit = func(context.Context) error { hooks.Add(1); return nil }
	f.svc.Watcher.SetOutgoingHandler(&settlingHandler{ledger: f.svc.Ledger})
	f.startWatcher()
	f.events = 4
	f.waitProcessed()

	if n := f.count("SELECT count(*) FROM parked_events WHERE error_code = 'invalid_event'"); n != 3 {
		t.Errorf("parked invalid events = %d, want 3", n)
	}
	if got := f.account("fund:available"); got != 5_000 {
		t.Errorf("available = %d, want only the valid deposit", got)
	}
	if n := f.depositLedgerTransactions(); n != 1 {
		t.Errorf("deposit ledger transactions = %d, want 1", n)
	}
	if hooks.Load() != 1 {
		t.Errorf("deposit hook ran %d times, want 1: parked events credit nothing", hooks.Load())
	}
}
