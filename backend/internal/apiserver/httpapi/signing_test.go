package httpapi_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"

	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

type signingSession struct {
	ID                    uuid.UUID   `json:"id"`
	ProposalID            uuid.UUID   `json:"proposal_id"`
	ProposalVersion       int         `json:"proposal_version"`
	Status                string      `json:"status"`
	SignerMemberIDs       []uuid.UUID `json:"signer_member_ids"`
	Deadline              time.Time   `json:"deadline"`
	MyCommitmentSubmitted bool        `json:"my_commitment_submitted"`
	MyShareSubmitted      bool        `json:"my_share_submitted"`
	Intent                struct {
		Network   string `json:"network"`
		Recipient string `json:"recipient"`
		AmountZat string `json:"amount_zat"`
		MaxFeeZat string `json:"max_fee_zat"`
	} `json:"intent"`
}

type proposalSigning struct {
	ID               uuid.UUID  `json:"id"`
	Status           string     `json:"status"`
	SigningSessionID *uuid.UUID `json:"signing_session_id"`
	SigningExpiresAt *time.Time `json:"signing_expires_at"`
	Txid             *string    `json:"txid"`
}

// Путь подписи по контракту: голоса, сессия, пакет, доли, отправка, подтверждение.
func TestSigningOverHTTP(t *testing.T) {
	fake := walletfake.New()
	e := setupWith(t, fake)
	bg := context.Background()
	owner, alice, bob, stranger := e.register("owner"), e.register("alice"), e.register("bob"), e.register("stranger")
	fund := e.createFund(owner)
	e.join(owner, alice, fund.ID)
	e.join(owner, bob, fund.ID)
	// Создание ключа здесь не нужно: подписантов и активный фонд выставляем в БД, кошелёк в провайдере.
	pool := e.svc.DB.Pool()
	for _, sql := range []string{
		`UPDATE fund_members m SET frost_identifier = s.n FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM fund_members) s WHERE m.id = s.id`,
		"UPDATE funds SET status = 'active'",
	} {
		if _, err := pool.Exec(bg, sql); err != nil {
			t.Fatal(err)
		}
	}
	fundID := fund.ID.String()
	if _, err := fake.RegisterFundWallet(bg, walletdomain.RegisterFundWalletRequest{RequestID: fundID, FundID: fundID, GroupPublicPackage: []byte("group-package"), Threshold: 2}); err != nil {
		t.Fatal(err)
	}
	if err := fake.SimulateDeposit(bg, fundID, "utest1deposit", "seed-tx", 1_000_000); err != nil {
		t.Fatal(err)
	}
	if err := fake.SimulateDepositConfirmed(bg, fundID, "utest1deposit", "seed-tx", 1_000_000, 10); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Ledger.Deposit(bg, fund.ID, "seed", 1_000_000); err != nil {
		t.Fatal(err)
	}

	create := map[string]any{"amount_zat": "100000", "max_fee_zat": "15000", "recipient": "utest1recipient", "purpose": "Жильё", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	res := e.call("POST", "/api/v1/funds/"+fundID+"/proposals", create, owner, key())
	if res.status != 201 {
		t.Fatalf("create: %d %s", res.status, res.body)
	}
	var p proposalSigning
	res.json(t, &p)
	votes := "/api/v1/proposals/" + p.ID.String() + "/votes"
	if res = e.call("POST", votes, map[string]any{"proposal_version": 1, "decision": "approve", "commitment": "AQIDBA=="}, owner, key()); res.status != 200 {
		t.Fatalf("owner vote: %d %s", res.status, res.body)
	}
	if res = e.call("POST", votes, map[string]any{"proposal_version": 1, "decision": "approve", "commitment": "BQYHCA=="}, alice, key()); res.status != 200 {
		t.Fatalf("alice vote: %d %s", res.status, res.body)
	}
	res.json(t, &p)
	if p.Status != "approved" || p.SigningSessionID == nil || p.SigningExpiresAt == nil || p.Txid != nil {
		t.Fatalf("approved proposal = %+v", p)
	}
	sessionPath := "/api/v1/signing/" + p.SigningSessionID.String()

	// Выбранный подписант видит сессию с намерением платежа, не выбранный участник не видит её идентификатор.
	var bobView proposalSigning
	e.call("GET", "/api/v1/proposals/"+p.ID.String(), nil, bob, nil).json(t, &bobView)
	if bobView.SigningSessionID != nil || bobView.SigningExpiresAt == nil {
		t.Errorf("bob sees %+v", bobView)
	}
	var session signingSession
	res = e.call("GET", sessionPath, nil, owner, nil)
	if res.status != 200 {
		t.Fatalf("get session: %d %s", res.status, res.body)
	}
	res.json(t, &session)
	if session.ID != *p.SigningSessionID || session.ProposalID != p.ID || session.Status != "preparing_package" || len(session.SignerMemberIDs) != 2 ||
		!session.MyCommitmentSubmitted || session.MyShareSubmitted || session.Intent.Network != "testnet" ||
		session.Intent.Recipient != "utest1recipient" || session.Intent.AmountZat != "100000" || session.Intent.MaxFeeZat != "15000" {
		t.Errorf("session = %+v", session)
	}
	if res = e.call("GET", sessionPath, nil, bob, nil); res.status != 403 || problemCode(t, res) != "forbidden" {
		t.Errorf("non-signer member: %d %s", res.status, res.body)
	}
	if res = e.call("GET", sessionPath, nil, stranger, nil); res.status != 404 {
		t.Errorf("non-member: %d %s", res.status, res.body)
	}
	if res = e.call("GET", "/api/v1/signing/"+uuid.NewString(), nil, owner, nil); res.status != 404 {
		t.Errorf("unknown session: %d %s", res.status, res.body)
	}
	if res = e.call("GET", sessionPath+"/package", nil, owner, nil); res.status != 409 || problemCode(t, res) != "signing_round_not_ready" {
		t.Errorf("package before it is ready: %d %s", res.status, res.body)
	}
	shares := sessionPath + "/shares"
	if res = e.call("POST", shares, map[string]any{"signature_share": "AQIDBA=="}, owner, key()); res.status != 409 || problemCode(t, res) != "signing_round_not_ready" {
		t.Errorf("share before the package: %d %s", res.status, res.body)
	}
	if err := e.svc.Signing.Process(bg); err != nil {
		t.Fatal(err)
	}

	res = e.call("GET", sessionPath+"/package", nil, alice, nil)
	if res.status != 200 {
		t.Fatalf("get package: %d %s", res.status, res.body)
	}
	var pkg struct {
		SessionID           uuid.UUID `json:"session_id"`
		ProposalVersion     int       `json:"proposal_version"`
		FeeZat              string    `json:"fee_zat"`
		VerificationPayload string    `json:"verification_payload"`
		Package             string    `json:"package"`
	}
	res.json(t, &pkg)
	if pkg.SessionID != session.ID || pkg.FeeZat != "10000" || pkg.VerificationPayload == "" || pkg.Package == "" || pkg.ProposalVersion != 1 {
		t.Errorf("package = %+v", pkg)
	}
	if res = e.call("GET", sessionPath+"/package", nil, bob, nil); res.status != 403 {
		t.Errorf("package for a non-signer: %d", res.status)
	}

	// Доли: идемпотентный повтор возвращает то же, другое тело с тем же ключом это конфликт ключа,
	// другая доля с новым ключом это неизменяемость, пустая доля это ошибка формата.
	shareKey := key()
	res = e.call("POST", shares, map[string]any{"signature_share": "AQIDBA=="}, owner, shareKey)
	if res.status != 200 {
		t.Fatalf("owner share: %d %s", res.status, res.body)
	}
	res.json(t, &session)
	if session.Status != "collecting_shares" || !session.MyShareSubmitted {
		t.Errorf("after first share = %+v", session)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": "AQIDBA=="}, owner, shareKey); res.status != 200 {
		t.Errorf("idempotent replay: %d %s", res.status, res.body)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": "BQYHCA=="}, owner, shareKey); res.status != 409 || problemCode(t, res) != "idempotency_key_reused" {
		t.Errorf("key reuse with another body: %d %s", res.status, res.body)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": "BQYHCA=="}, owner, key()); res.status != 409 || problemCode(t, res) != "share_already_submitted" {
		t.Errorf("another share from the same signer: %d %s", res.status, res.body)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": ""}, alice, key()); res.status != 422 || problemCode(t, res) != "invalid_signature_share" {
		t.Errorf("empty share: %d %s", res.status, res.body)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": "AQIDBA=="}, bob, key()); res.status != 403 {
		t.Errorf("share from a non-signer: %d", res.status)
	}
	if res = e.call("POST", shares, nil, alice, key()); res.status != 400 {
		t.Errorf("share without a body: %d %s", res.status, res.body)
	}
	if res = e.call("POST", shares, map[string]any{"signature_share": "CQoLDA=="}, alice, key()); res.status != 200 {
		t.Fatalf("alice share: %d %s", res.status, res.body)
	}
	res.json(t, &session)
	if session.Status != "broadcasting" {
		t.Errorf("after the last share = %+v", session)
	}
	if res = e.call("POST", sessionPath+"/commitments", map[string]any{"commitment": "AQIDBA=="}, alice, key()); res.status != 409 || problemCode(t, res) != "signing_session_closed" {
		t.Errorf("commitment into a closed session: %d %s", res.status, res.body)
	}

	if err := e.svc.Signing.Process(bg); err != nil {
		t.Fatal(err)
	}
	res = e.call("GET", "/api/v1/proposals/"+p.ID.String(), nil, owner, nil)
	p = proposalSigning{}
	res.json(t, &p)
	if p.Status != "broadcast" || p.Txid == nil || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(*p.Txid) || p.SigningExpiresAt != nil {
		t.Fatalf("broadcast proposal = %+v", p)
	}
	if err := e.svc.Signing.OnTxConfirmed(bg, fund.ID, *p.Txid, 100_000, 10_000); err != nil {
		t.Fatal(err)
	}
	res = e.call("GET", "/api/v1/funds/"+fundID+"/proposals", nil, bob, nil)
	if res.status != 200 {
		t.Fatalf("list: %d %s", res.status, res.body)
	}
	var page struct {
		Items []proposalSigning `json:"items"`
	}
	res.json(t, &page)
	if len(page.Items) != 1 || page.Items[0].Status != "confirmed" || page.Items[0].Txid == nil || *page.Items[0].Txid != *p.Txid || page.Items[0].SigningSessionID != nil {
		t.Errorf("list = %+v", page.Items)
	}
}
