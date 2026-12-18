package httpapi_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

type closingBody struct {
	Status    string   `json:"status"`
	Blockers  []string `json:"blockers"`
	PoolZat   string   `json:"pool_zat"`
	MaxFeeZat string   `json:"max_fee_zat"`
	Payouts   []struct {
		MemberID  uuid.UUID `json:"member_id"`
		NetZat    string    `json:"net_zat"`
		PayoutZat string    `json:"payout_zat"`
		Address   *string   `json:"address"`
	} `json:"payouts"`
}

type outputBody struct {
	MemberID  uuid.UUID `json:"member_id"`
	Address   string    `json:"address"`
	AmountZat string    `json:"amount_zat"`
}

type payoutProposal struct {
	ID               uuid.UUID    `json:"id"`
	Kind             string       `json:"kind"`
	Status           string       `json:"status"`
	AmountZat        string       `json:"amount_zat"`
	MaxFeeZat        string       `json:"max_fee_zat"`
	Recipient        *string      `json:"recipient"`
	Outputs          []outputBody `json:"outputs"`
	SigningSessionID *uuid.UUID   `json:"signing_session_id"`
	Txid             *string      `json:"txid"`
}

// Закрытие фонда по контракту: начало, адреса выплат, заявка на выплату, подпись с несколькими выходами,
// подтверждение и закрытый фонд.
func TestFundClosingOverHTTP(t *testing.T) {
	for _, fundType := range []string{"permanent", "family", "temporary"} {
		t.Run(fundType, func(t *testing.T) { testFundClosingOverHTTP(t, fundType) })
	}
}

func testFundClosingOverHTTP(t *testing.T, fundType string) {
	fake := walletfake.New()
	e := setupWith(t, fake)
	bg := context.Background()
	owner, alice, bob, stranger := e.register("owner"), e.register("alice"), e.register("bob"), e.register("stranger")
	createBody := map[string]any{"name": "Trip", "type": fundType, "threshold": 2}
	if fundType == "temporary" {
		createBody["ends_at"] = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	}
	res := e.call("POST", "/api/v1/funds", createBody, owner, key())
	if res.status != 201 {
		t.Fatalf("create fund: %d %s", res.status, res.body)
	}
	var fund fundBody
	res.json(t, &fund)
	e.join(owner, alice, fund.ID)
	e.join(owner, bob, fund.ID)
	fundPath := "/api/v1/funds/" + fund.ID.String()
	ownerM, aliceM := e.memberID(fund.ID, "owner@x.test"), e.memberID(fund.ID, "alice@x.test")

	pool := e.svc.DB.Pool()
	for _, sql := range []string{
		`UPDATE fund_members m SET frost_identifier = s.n FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM fund_members) s WHERE m.id = s.id`,
		"UPDATE funds SET status = 'active'",
	} {
		if _, err := pool.Exec(bg, sql); err != nil {
			t.Fatal(err)
		}
	}
	id := fund.ID.String()
	if _, err := fake.RegisterFundWallet(bg, walletdomain.RegisterFundWalletRequest{RequestID: id, FundID: id, GroupPublicPackage: []byte("group-package"), Threshold: 2}); err != nil {
		t.Fatal(err)
	}
	if err := fake.SimulateDeposit(bg, id, "utest1deposit", "seed-tx", 900_000); err != nil {
		t.Fatal(err)
	}
	if err := fake.SimulateDepositConfirmed(bg, id, "utest1deposit", "seed-tx", 900_000, 10); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Ledger.Deposit(bg, fund.ID, "seed", 900_000); err != nil {
		t.Fatal(err)
	}
	// Вклады участников берутся из подтверждённых пополнений на их адреса.
	for i, deposit := range []struct {
		member uuid.UUID
		amount int64
	}{{ownerM, 600_000}, {aliceM, 300_000}} {
		if _, err := pool.Exec(bg, `INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status, confirmations)
			VALUES ($1, $2, 0, 'incoming', $3, 'utest1member', $4, 'confirmed', 3)`, fund.ID, string(rune('a'+i))+"tx", deposit.amount, deposit.member); err != nil {
			t.Fatal(err)
		}
	}

	// До начала закрытия расчёт читает любой участник; чужой получает 404.
	var view closingBody
	res = e.call("GET", fundPath+"/closing", nil, bob, nil)
	if res.status != 200 {
		t.Fatalf("get closing: %d %s", res.status, res.body)
	}
	res.json(t, &view)
	if view.Status != "active" || view.PoolZat != "900000" || view.MaxFeeZat != "25000" || len(view.Payouts) != 3 || view.Blockers == nil || len(view.Blockers) != 0 {
		t.Errorf("closing view = %+v (%s)", view, res.body)
	}
	if res = e.call("GET", fundPath+"/closing", nil, stranger, nil); res.status != 404 {
		t.Errorf("closing view for a stranger: %d", res.status)
	}

	// Начало закрытия: только владелец, ключ идемпотентности обязателен, повтор возвращает тот же ответ.
	if res = e.call("POST", fundPath+"/close", map[string]any{}, alice, key()); res.status != 403 || problemCode(t, res) != "forbidden" {
		t.Errorf("start by a member: %d %s", res.status, res.body)
	}
	if res = e.call("POST", fundPath+"/close", map[string]any{}, stranger, key()); res.status != 404 {
		t.Errorf("start by a stranger: %d", res.status)
	}
	if res = e.call("POST", fundPath+"/close", map[string]any{}, owner, nil); res.status != 400 {
		t.Errorf("start without a key: %d %s", res.status, res.body)
	}
	startKey := key()
	res = e.call("POST", fundPath+"/close", map[string]any{}, owner, startKey)
	if res.status != 200 {
		t.Fatalf("start closing: %d %s", res.status, res.body)
	}
	res.json(t, &view)
	if view.Status != "closing" || len(view.Blockers) != 1 || view.Blockers[0] != "payout_address_missing" {
		t.Errorf("view after start = %+v", view)
	}
	if res = e.call("POST", fundPath+"/close", map[string]any{}, owner, startKey); res.status != 200 {
		t.Errorf("start replay: %d %s", res.status, res.body)
	}
	// Повторное начало закрытия с новым ключом идемпотентно: есть что платить, возвращается текущее состояние.
	res = e.call("POST", fundPath+"/close", map[string]any{}, owner, key())
	if res.status != 200 {
		t.Fatalf("second start: %d %s", res.status, res.body)
	}
	res.json(t, &view)
	if view.Status != "closing" {
		t.Errorf("view after the second start = %+v", view)
	}
	var events int
	if err := pool.QueryRow(bg, "SELECT count(*) FROM outbox WHERE type = 'fund.closing'").Scan(&events); err != nil || events != 1 {
		t.Errorf("fund.closing events = %d, err %v, want 1", events, err)
	}

	// Адреса выплат: свой у каждого, проверка формата, чужие не читаются.
	if res = e.call("GET", fundPath+"/payout-address", nil, owner, nil); res.status != 404 || problemCode(t, res) != "payout_address_not_set" {
		t.Errorf("address before it is set: %d %s", res.status, res.body)
	}
	if res = e.call("PUT", fundPath+"/payout-address", map[string]any{"address": "mainnet"}, owner, nil); res.status != 422 || problemCode(t, res) != "invalid_recipient" {
		t.Errorf("invalid address: %d %s", res.status, res.body)
	}
	if res = e.call("PUT", fundPath+"/payout-address", map[string]any{"address": "utest1ownerpayout"}, stranger, nil); res.status != 404 {
		t.Errorf("address by a stranger: %d", res.status)
	}
	for cookie, address := range map[string]string{owner: "utest1ownerpayout", alice: "utest1alicepayout"} {
		res = e.call("PUT", fundPath+"/payout-address", map[string]any{"address": address}, cookie, nil)
		var got struct{ Address string }
		res.json(t, &got)
		if res.status != 200 || got.Address != address {
			t.Errorf("set address: %d %s", res.status, res.body)
		}
	}
	var mine struct{ Address string }
	e.call("GET", fundPath+"/payout-address", nil, alice, nil).json(t, &mine)
	if mine.Address != "utest1alicepayout" {
		t.Errorf("alice reads %q", mine.Address)
	}
	if res = e.call("GET", fundPath+"/closing", nil, bob, nil); res.status != 200 {
		t.Fatalf("closing view: %d", res.status)
	}
	res.json(t, &view)
	if len(view.Blockers) != 0 || view.Payouts[0].Address == nil || *view.Payouts[0].Address != "utest1ownerpayout" || view.Payouts[2].Address != nil {
		t.Errorf("view with addresses = %+v (%s)", view, res.body)
	}

	// Заявка на выплату: ошибки ввода и прав, затем создание с выходами и без получателя.
	payoutBody := map[string]any{"max_fee_zat": "20000", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	payoutPath := fundPath + "/closing/payout"
	if res = e.call("POST", payoutPath, payoutBody, alice, key()); res.status != 403 {
		t.Errorf("payout by a member: %d %s", res.status, res.body)
	}
	if res = e.call("POST", payoutPath, map[string]any{"max_fee_zat": "-1", "expires_at": payoutBody["expires_at"]}, owner, key()); res.status != 422 || problemCode(t, res) != "invalid_fee_limit" {
		t.Errorf("negative fee: %d %s", res.status, res.body)
	}
	if res = e.call("POST", payoutPath, map[string]any{"max_fee_zat": "20000", "expires_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}, owner, key()); res.status != 400 {
		t.Errorf("expired deadline: %d %s", res.status, res.body)
	}
	payoutKey := key()
	res = e.call("POST", payoutPath, payoutBody, owner, payoutKey)
	if res.status != 201 {
		t.Fatalf("create payout: %d %s", res.status, res.body)
	}
	var p payoutProposal
	res.json(t, &p)
	if p.Kind != "closing" || p.Status != "voting" || p.AmountZat != "880000" || p.MaxFeeZat != "20000" || p.Recipient != nil || len(p.Outputs) != 2 ||
		p.Outputs[0] != (outputBody{MemberID: ownerM, Address: "utest1ownerpayout", AmountZat: "586667"}) ||
		p.Outputs[1] != (outputBody{MemberID: aliceM, Address: "utest1alicepayout", AmountZat: "293333"}) {
		t.Errorf("payout proposal = %+v (%s)", p, res.body)
	}
	var again payoutProposal
	e.call("POST", payoutPath, payoutBody, owner, payoutKey).json(t, &again)
	if again.ID != p.ID {
		t.Errorf("replay created another proposal %s", again.ID)
	}
	if res = e.call("POST", payoutPath, payoutBody, owner, key()); res.status != 409 || problemCode(t, res) != "payout_in_progress" {
		t.Errorf("second payout: %d %s", res.status, res.body)
	}
	if res = e.call("PUT", fundPath+"/payout-address", map[string]any{"address": "utest1other"}, alice, nil); res.status != 409 || problemCode(t, res) != "payout_in_progress" {
		t.Errorf("address change during the payout: %d %s", res.status, res.body)
	}
	// Обычным путём заявку closing создать нельзя, а выплату нельзя править.
	generic := map[string]any{"kind": "closing", "amount_zat": "1000", "max_fee_zat": "100", "recipient": "utest1x", "purpose": "Подделка", "expires_at": payoutBody["expires_at"]}
	if res = e.call("POST", fundPath+"/proposals", generic, owner, key()); res.status != 400 {
		t.Errorf("generic closing proposal: %d %s", res.status, res.body)
	}
	proposalPath := "/api/v1/proposals/" + p.ID.String()
	if res = e.call("PATCH", proposalPath, map[string]any{"version": 1, "amount_zat": "1000"}, owner, nil); res.status != 400 {
		t.Errorf("edit of a payout: %d %s", res.status, res.body)
	}

	// Владелец получает выплату, даже если его доля недоступна: порог набирают два других подписанта.
	votes := proposalPath + "/votes"
	if res = e.call("POST", votes, map[string]any{"proposal_version": 1, "decision": "approve", "commitment": "AQIDBA=="}, bob, key()); res.status != 200 {
		t.Fatalf("bob vote: %d %s", res.status, res.body)
	}
	res = e.call("POST", votes, map[string]any{"proposal_version": 1, "decision": "approve", "commitment": "BQYHCA=="}, alice, key())
	if res.status != 200 {
		t.Fatalf("alice vote: %d %s", res.status, res.body)
	}
	res.json(t, &p)
	if p.Status != "approved" || p.SigningSessionID == nil || len(p.Outputs) != 2 {
		t.Fatalf("approved payout = %+v", p)
	}
	sessionPath := "/api/v1/signing/" + p.SigningSessionID.String()
	assertIntent := func(label string, raw []byte) {
		t.Helper()
		var body struct {
			Intent map[string]json.RawMessage `json:"intent"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if _, ok := body.Intent["recipient"]; ok {
			t.Errorf("%s: intent of a multi-output payment has a recipient: %s", label, raw)
		}
		if _, ok := body.Intent["amount_zat"]; ok {
			t.Errorf("%s: intent of a multi-output payment has an amount: %s", label, raw)
		}
		var outputs []outputBody
		if err := json.Unmarshal(body.Intent["outputs"], &outputs); err != nil || len(outputs) != 2 || outputs[0].AmountZat != "586667" || outputs[1].AmountZat != "293333" {
			t.Errorf("%s: intent outputs = %s", label, body.Intent["outputs"])
		}
		if string(body.Intent["max_fee_zat"]) != `"20000"` || string(body.Intent["network"]) != `"testnet"` {
			t.Errorf("%s: intent = %s", label, raw)
		}
	}
	res = e.call("GET", sessionPath, nil, bob, nil)
	if res.status != 200 {
		t.Fatalf("get session: %d %s", res.status, res.body)
	}
	assertIntent("session", res.body)
	if err := e.svc.Signing.Process(bg); err != nil {
		t.Fatal(err)
	}
	res = e.call("GET", sessionPath+"/package", nil, alice, nil)
	if res.status != 200 {
		t.Fatalf("get package: %d %s", res.status, res.body)
	}
	assertIntent("package", res.body)
	for cookie, share := range map[string]string{bob: "AQIDBA==", alice: "CQoLDA=="} {
		if res = e.call("POST", sessionPath+"/shares", map[string]any{"signature_share": share}, cookie, key()); res.status != 200 {
			t.Fatalf("share: %d %s", res.status, res.body)
		}
	}
	if err := e.svc.Signing.Process(bg); err != nil {
		t.Fatal(err)
	}
	e.call("GET", proposalPath, nil, owner, nil).json(t, &p)
	if p.Status != "broadcast" || p.Txid == nil {
		t.Fatalf("broadcast payout = %+v", p)
	}
	if err := e.svc.Signing.OnTxConfirmed(bg, fund.ID, *p.Txid, 880_000, 10_000); err != nil {
		t.Fatal(err)
	}

	// Фонд закрыт: записи отвергаются, чтение работает.
	var got fundBody
	e.call("GET", fundPath, nil, bob, nil).json(t, &got)
	if got.Status != "closed" {
		t.Fatalf("fund status = %s, want closed", got.Status)
	}
	e.call("GET", fundPath+"/closing", nil, bob, nil).json(t, &view)
	if view.Status != "closed" || len(view.Blockers) != 0 || len(view.Payouts) != 0 || view.PoolZat != "10000" {
		t.Errorf("view of a closed fund = %+v", view)
	}
	for name, call := range map[string]response{
		"start":   e.call("POST", fundPath+"/close", map[string]any{}, owner, key()),
		"payout":  e.call("POST", payoutPath, payoutBody, owner, key()),
		"address": e.call("PUT", fundPath+"/payout-address", map[string]any{"address": "utest1ownerpayout"}, owner, nil),
		"spend": e.call("POST", fundPath+"/proposals", map[string]any{"amount_zat": "1000", "max_fee_zat": "100", "recipient": "utest1x", "purpose": "Билеты",
			"expires_at": payoutBody["expires_at"]}, owner, key()),
		"invite": e.call("POST", fundPath+"/invites", map[string]string{"role": "member"}, owner, key()),
		"pot":    e.call("POST", fundPath+"/pots", map[string]any{"name": "Новая"}, owner, key()),
	} {
		if call.status != 409 {
			t.Errorf("%s in a closed fund: %d %s", name, call.status, call.body)
		}
	}
	var list struct {
		Items []payoutProposal `json:"items"`
	}
	if res = e.call("GET", fundPath+"/proposals", nil, bob, nil); res.status != 200 {
		t.Fatalf("list: %d", res.status)
	}
	res.json(t, &list)
	if len(list.Items) != 1 || list.Items[0].Status != "confirmed" || len(list.Items[0].Outputs) != 2 {
		t.Errorf("proposal list = %+v", list.Items)
	}
}

// До создания ключа закрытие и запись адресов выплаты недоступны.
func TestClosingRequiresActiveFund(t *testing.T) {
	e := setup(t)
	owner := e.register("owner")
	fund := e.createFund(owner)
	fundPath := "/api/v1/funds/" + fund.ID.String()
	if res := e.call("POST", fundPath+"/close", map[string]any{}, owner, key()); res.status != 409 || problemCode(t, res) != "fund_state_conflict" {
		t.Errorf("start: %d %s", res.status, res.body)
	}
	body := map[string]any{"max_fee_zat": "20000", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	if res := e.call("POST", fundPath+"/closing/payout", body, owner, key()); res.status != 409 || problemCode(t, res) != "fund_state_conflict" {
		t.Errorf("payout: %d %s", res.status, res.body)
	}
	if res := e.call("PUT", fundPath+"/payout-address", map[string]any{"address": "utest1ownerpayout"}, owner, nil); res.status != 409 || problemCode(t, res) != "fund_state_conflict" {
		t.Errorf("address: %d %s", res.status, res.body)
	}
}

// Пустой фонд закрывается тем же вызовом, что начинает закрытие: платить нечего, выплаты не будет.
func TestClosingEmptyFundOverHTTP(t *testing.T) {
	e := setup(t)
	bg := context.Background()
	owner := e.register("owner")
	res := e.call("POST", "/api/v1/funds", map[string]any{
		"name": "Trip", "type": "temporary", "threshold": 2, "ends_at": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
	}, owner, key())
	if res.status != 201 {
		t.Fatalf("create fund: %d %s", res.status, res.body)
	}
	var fund fundBody
	res.json(t, &fund)
	if _, err := e.svc.DB.Pool().Exec(bg, "UPDATE funds SET status = 'active'"); err != nil {
		t.Fatal(err)
	}
	fundPath := "/api/v1/funds/" + fund.ID.String()

	closeKey := key()
	res = e.call("POST", fundPath+"/close", map[string]any{}, owner, closeKey)
	var view closingBody
	res.json(t, &view)
	if res.status != 200 || view.Status != "closed" || view.PoolZat != "0" || len(view.Payouts) != 0 || view.Blockers == nil || len(view.Blockers) != 0 {
		t.Fatalf("close of an empty fund: %d %s", res.status, res.body)
	}
	if res = e.call("POST", fundPath+"/close", map[string]any{}, owner, closeKey); res.status != 200 {
		t.Errorf("replay: %d %s", res.status, res.body)
	}
	if res = e.call("POST", fundPath+"/close", map[string]any{}, owner, key()); res.status != 409 || problemCode(t, res) != "fund_state_conflict" {
		t.Errorf("close of a closed fund: %d %s", res.status, res.body)
	}
	var got fundBody
	e.call("GET", fundPath, nil, owner, nil).json(t, &got)
	if got.Status != "closed" {
		t.Errorf("fund status = %s", got.Status)
	}
	var data string
	if err := e.svc.DB.Pool().QueryRow(bg, "SELECT data::text FROM outbox WHERE type = 'fund.closed'").Scan(&data); err != nil || data != "{}" {
		t.Errorf("fund.closed data = %q, err %v", data, err)
	}
}
