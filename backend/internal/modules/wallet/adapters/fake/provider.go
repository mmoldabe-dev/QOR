// Package fake содержит FakePaymentProvider: провайдер в памяти без блокчейна
// для тестов учёта и работы до готовности zcash-svc.
package fake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

const (
	// FakeFee это комиссия 0.0001 ZEC, как в примере учёта из ТЗ.
	FakeFee            domain.Zatoshi = 10_000
	FakeBirthdayHeight uint32         = 1000
	fakeExpiryHeight   uint32         = 2000
	addressPrefix                     = "utest1"
	subscriberQueue                   = 64
)

var _ domain.PaymentProvider = (*Provider)(nil)

type Provider struct {
	mu       sync.Mutex
	wallets  map[string]*wallet       // по fundID
	requests map[string]string        // RequestID -> отпечаток запроса
	packages map[string]*builtPackage // по PackageID
	txs      map[string]*sentTx       // по txid
	results  map[string]domain.AggregateResult
	subs     map[*subscriber]struct{}
	// log хранит все события, чтобы поток можно было продолжить после курсора.
	log []domain.TransactionEvent
}

type wallet struct {
	address   string
	groupKey  []byte
	birthday  uint32
	confirmed domain.Zatoshi
	pending   domain.Zatoshi
}

type builtPackage struct {
	fundID    string
	signers   []string
	total     domain.Zatoshi
	cancelled bool
	sent      bool
	pkg       domain.SigningPackage
}

type sentTx struct {
	fundID string
	amount domain.Zatoshi
	fee    domain.Zatoshi
	status domain.TransactionStatus
}

func (t *sentTx) total() domain.Zatoshi { return t.amount + t.fee }

type subscriber struct {
	ch   chan domain.TransactionEvent
	done chan struct{}
	wg   sync.WaitGroup
}

func New() *Provider {
	return &Provider{
		wallets:  make(map[string]*wallet),
		requests: make(map[string]string),
		packages: make(map[string]*builtPackage),
		txs:      make(map[string]*sentTx),
		results:  make(map[string]domain.AggregateResult),
		subs:     make(map[*subscriber]struct{}),
	}
}

func (p *Provider) RegisterFundWallet(ctx context.Context, req domain.RegisterFundWalletRequest) (domain.FundWallet, error) {
	if err := ctx.Err(); err != nil {
		return domain.FundWallet{}, err
	}
	if req.RequestID == "" || req.FundID == "" || len(req.GroupPublicPackage) == 0 {
		return domain.FundWallet{}, fmt.Errorf("register wallet: %w", domain.ErrInvalidInput)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if existing, ok := p.wallets[req.FundID]; ok {
		if !bytes.Equal(existing.groupKey, req.GroupPublicPackage) {
			return domain.FundWallet{}, fmt.Errorf("register wallet for fund: %w", domain.ErrConflict)
		}
		return fundWallet(req.FundID, existing), nil
	}
	birthday := FakeBirthdayHeight
	if req.BirthdayHeight != nil {
		birthday = *req.BirthdayHeight
	}
	w := &wallet{address: fakeAddress(req.FundID, ""), groupKey: slices.Clone(req.GroupPublicPackage), birthday: birthday}
	p.wallets[req.FundID] = w
	return fundWallet(req.FundID, w), nil
}

func fundWallet(fundID string, w *wallet) domain.FundWallet {
	return domain.FundWallet{Address: w.address, UFVK: "ufvk-fake-" + fundID, BirthdayHeight: w.birthday}
}

func (p *Provider) MemberAddress(ctx context.Context, fundID, memberID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if memberID == "" {
		return "", fmt.Errorf("member address: %w", domain.ErrInvalidInput)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.wallets[fundID]; !ok {
		return "", fmt.Errorf("member address: fund wallet: %w", domain.ErrNotFound)
	}
	return fakeAddress(fundID, memberID), nil
}

func (p *Provider) Balance(ctx context.Context, fundID string) (domain.Balance, error) {
	if err := ctx.Err(); err != nil {
		return domain.Balance{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	w, ok := p.wallets[fundID]
	if !ok {
		return domain.Balance{}, fmt.Errorf("balance: fund wallet: %w", domain.ErrNotFound)
	}
	return domain.Balance{Confirmed: w.confirmed, PendingIncoming: w.pending, SyncedHeight: FakeBirthdayHeight}, nil
}

func (p *Provider) WatchTransactions(ctx context.Context, afterCursor string) (<-chan domain.TransactionEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	// Повтор и регистрация подписчика идут под одной блокировкой, поэтому событие
	// не потеряется и не придёт дважды между ними.
	var replay []domain.TransactionEvent
	for _, event := range p.log {
		if event.Cursor > afterCursor {
			replay = append(replay, event)
		}
	}
	sub := &subscriber{
		ch:   make(chan domain.TransactionEvent, len(replay)+subscriberQueue),
		done: make(chan struct{}),
	}
	for _, event := range replay {
		sub.ch <- event
	}
	p.subs[sub] = struct{}{}
	p.mu.Unlock()

	go func() {
		<-ctx.Done()
		p.mu.Lock()
		delete(p.subs, sub)
		p.mu.Unlock()
		// Новых отправителей уже нет, ждём тех, кто успел начать, и только потом закрываем канал.
		close(sub.done)
		sub.wg.Wait()
		close(sub.ch)
	}()
	return sub.ch, nil
}

func (p *Provider) ValidateAddress(ctx context.Context, address string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !strings.HasPrefix(address, addressPrefix) || len(address) <= len(addressPrefix) {
		return fmt.Errorf("validate address: %w", domain.ErrInvalidAddress)
	}
	return nil
}

func (p *Provider) BuildSigningPackage(ctx context.Context, req domain.BuildSigningPackageRequest) (domain.SigningPackage, error) {
	if err := ctx.Err(); err != nil {
		return domain.SigningPackage{}, err
	}
	if req.RequestID == "" || len(req.Outputs) == 0 || len(req.Commitments) == 0 {
		return domain.SigningPackage{}, fmt.Errorf("build package: %w", domain.ErrInvalidInput)
	}

	if FakeFee > req.MaxFee {
		return domain.SigningPackage{}, fmt.Errorf("build package: %w", domain.ErrFeeLimitExceeded)
	}
	var total domain.Zatoshi
	for _, out := range req.Outputs {
		if err := p.ValidateAddress(ctx, out.Address); err != nil {
			return domain.SigningPackage{}, fmt.Errorf("build package output: %w", err)
		}
		if out.Amount <= 0 || total > (1<<62)-out.Amount {
			return domain.SigningPackage{}, fmt.Errorf("build package amount: %w", domain.ErrInvalidInput)
		}
		total += out.Amount
	}
	signers := make([]string, 0, len(req.Commitments))
	for _, c := range req.Commitments {
		if c.MemberID == "" || len(c.Data) == 0 || slices.Contains(signers, c.MemberID) {
			return domain.SigningPackage{}, fmt.Errorf("build package commitments: %w", domain.ErrInvalidInput)
		}
		signers = append(signers, c.MemberID)
	}
	slices.Sort(signers)
	fingerprint := fingerprintOf("build", req.FundID, fmt.Sprint(req.Outputs), strings.Join(signers, ","))

	p.mu.Lock()
	defer p.mu.Unlock()

	if known, ok := p.requests["build:"+req.RequestID]; ok {
		if known != fingerprint {
			return domain.SigningPackage{}, fmt.Errorf("build package: %w", domain.ErrConflict)
		}
		return p.packages[req.RequestID].pkg, nil
	}
	w, ok := p.wallets[req.FundID]
	if !ok {
		return domain.SigningPackage{}, fmt.Errorf("build package: fund wallet: %w", domain.ErrNotFound)
	}
	if w.confirmed < total+FakeFee {
		return domain.SigningPackage{}, fmt.Errorf("build package: %w", domain.ErrInsufficientFunds)
	}

	pkg := domain.SigningPackage{
		PackageID:           req.RequestID,
		Data:                []byte("fake-package:" + req.RequestID),
		VerificationPayload: []byte("fake-pczt:" + req.RequestID),
		Fee:                 FakeFee,
		ExpiryHeight:        fakeExpiryHeight,
	}
	p.requests["build:"+req.RequestID] = fingerprint
	p.packages[req.RequestID] = &builtPackage{fundID: req.FundID, signers: signers, total: total + FakeFee, pkg: pkg}
	return pkg, nil
}

func (p *Provider) AggregateAndBroadcast(ctx context.Context, req domain.AggregateRequest) (domain.AggregateResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.AggregateResult{}, err
	}
	if req.RequestID == "" || req.PackageID == "" {
		return domain.AggregateResult{}, fmt.Errorf("aggregate: %w", domain.ErrInvalidInput)
	}
	signers := make([]string, 0, len(req.Shares))
	for _, s := range req.Shares {
		if s.MemberID == "" || len(s.Data) == 0 {
			return domain.AggregateResult{}, fmt.Errorf("aggregate: %w", domain.ErrInvalidShare)
		}
		signers = append(signers, s.MemberID)
	}
	slices.Sort(signers)
	fingerprint := fingerprintOf("aggregate", req.FundID, req.PackageID, strings.Join(signers, ","))

	p.mu.Lock()
	defer p.mu.Unlock()

	if known, ok := p.requests["aggregate:"+req.RequestID]; ok {
		if known != fingerprint {
			return domain.AggregateResult{}, fmt.Errorf("aggregate: %w", domain.ErrConflict)
		}
		return p.results[req.RequestID], nil
	}
	pkg, ok := p.packages[req.PackageID]
	if !ok || pkg.fundID != req.FundID || pkg.cancelled {
		return domain.AggregateResult{}, fmt.Errorf("aggregate: signing package: %w", domain.ErrNotFound)
	}
	if !slices.Equal(signers, pkg.signers) {
		return domain.AggregateResult{}, fmt.Errorf("aggregate: shares do not match signers: %w", domain.ErrInvalidShare)
	}
	w := p.wallets[req.FundID]
	if w.confirmed < pkg.total {
		return domain.AggregateResult{}, fmt.Errorf("aggregate: %w", domain.ErrInsufficientFunds)
	}

	txid := fingerprintOf("txid", req.PackageID)
	if _, exists := p.txs[txid]; exists {
		return domain.AggregateResult{}, fmt.Errorf("aggregate: package already broadcast: %w", domain.ErrConflict)
	}
	w.confirmed -= pkg.total
	pkg.sent = true
	p.txs[txid] = &sentTx{fundID: req.FundID, amount: pkg.total - pkg.pkg.Fee, fee: pkg.pkg.Fee, status: domain.TransactionStatus{State: domain.TxBroadcast}}
	result := domain.AggregateResult{TxID: txid}
	p.requests["aggregate:"+req.RequestID] = fingerprint
	p.results[req.RequestID] = result
	return result, nil
}

func (p *Provider) CancelSigningPackage(ctx context.Context, fundID, packageID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	pkg, ok := p.packages[packageID]
	if !ok || pkg.fundID != fundID {
		return fmt.Errorf("cancel package: %w", domain.ErrNotFound)
	}
	if pkg.sent {
		return fmt.Errorf("cancel package: already broadcast: %w", domain.ErrConflict)
	}
	pkg.cancelled = true
	return nil
}

func (p *Provider) TransactionStatus(ctx context.Context, txid string) (domain.TransactionStatus, error) {
	if err := ctx.Err(); err != nil {
		return domain.TransactionStatus{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	tx, ok := p.txs[txid]
	if !ok {
		return domain.TransactionStatus{}, fmt.Errorf("transaction status: %w", domain.ErrNotFound)
	}
	return tx.status, nil
}

// SimulateDeposit имитирует входящий перевод на адрес участника. Баланс считается
// подтверждённым после SimulateDepositConfirmed.
func (p *Provider) SimulateDeposit(ctx context.Context, fundID, address, txid string, amount domain.Zatoshi) error {
	return p.SimulateDepositOutput(ctx, fundID, address, txid, 0, amount)
}

func (p *Provider) SimulateDepositConfirmed(ctx context.Context, fundID, address, txid string, amount domain.Zatoshi, confirmations int) error {
	return p.SimulateDepositOutputConfirmed(ctx, fundID, address, txid, 0, amount, confirmations)
}

// SimulateDepositOutput имитирует один выход транзакции в пользу фонда: у транзакции их может быть несколько.
func (p *Provider) SimulateDepositOutput(ctx context.Context, fundID, address, txid string, outputIndex uint32, amount domain.Zatoshi) error {
	if amount <= 0 || txid == "" {
		return fmt.Errorf("simulate deposit: %w", domain.ErrInvalidInput)
	}
	p.mu.Lock()
	w, ok := p.wallets[fundID]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("simulate deposit: fund wallet: %w", domain.ErrNotFound)
	}
	w.pending += amount
	p.mu.Unlock()

	return p.publish(ctx, domain.TransactionEvent{Kind: domain.EventDepositDetected, FundID: fundID, TxID: txid, OutputIndex: outputIndex, Address: address, Amount: amount})
}

func (p *Provider) SimulateDepositOutputConfirmed(ctx context.Context, fundID, address, txid string, outputIndex uint32, amount domain.Zatoshi, confirmations int) error {
	p.mu.Lock()
	w, ok := p.wallets[fundID]
	if !ok || w.pending < amount {
		p.mu.Unlock()
		return fmt.Errorf("simulate deposit confirmation: %w", domain.ErrNotFound)
	}
	w.pending -= amount
	w.confirmed += amount
	p.mu.Unlock()

	return p.publish(ctx, domain.TransactionEvent{Kind: domain.EventDepositConfirmed, FundID: fundID, TxID: txid, OutputIndex: outputIndex, Address: address, Amount: amount, Confirmations: confirmations})
}

// SimulateTxConfirmed подтверждает отправленную транзакцию. Деньги остаются списанными.
func (p *Provider) SimulateTxConfirmed(ctx context.Context, txid string, confirmations int) error {
	return p.finishTx(ctx, txid, domain.TxConfirmed, domain.EventTxConfirmed, confirmations)
}

// SimulateTxFailed имитирует отклонение сетью: деньги возвращаются на баланс.
func (p *Provider) SimulateTxFailed(ctx context.Context, txid string) error {
	return p.finishTx(ctx, txid, domain.TxFailed, domain.EventTxFailed, 0)
}

func (p *Provider) finishTx(ctx context.Context, txid string, state domain.TxState, kind domain.EventKind, confirmations int) error {
	p.mu.Lock()
	tx, ok := p.txs[txid]
	if !ok || tx.status.State != domain.TxBroadcast {
		p.mu.Unlock()
		return fmt.Errorf("finish transaction: %w", domain.ErrNotFound)
	}
	var reason domain.FailureReason
	if state == domain.TxFailed {
		p.wallets[tx.fundID].confirmed += tx.total()
		reason = domain.FailureRejected
	}
	tx.status = domain.TransactionStatus{State: state, Confirmations: confirmations, FailureReason: reason}
	fundID, amount, fee := tx.fundID, tx.amount, tx.fee
	p.mu.Unlock()

	return p.publish(ctx, domain.TransactionEvent{Kind: kind, FundID: fundID, TxID: txid, Amount: amount, Fee: fee, Confirmations: confirmations, FailureReason: reason})
}

// publish ждёт, пока подписчик заберёт событие, поэтому события не теряются. Выход по отмене ctx.
func (p *Provider) publish(ctx context.Context, event domain.TransactionEvent) error {
	p.mu.Lock()
	event.Cursor = fmt.Sprintf("%020d", len(p.log)+1)
	p.log = append(p.log, event)
	subs := make([]*subscriber, 0, len(p.subs))
	for sub := range p.subs {
		sub.wg.Add(1)
		subs = append(subs, sub)
	}
	p.mu.Unlock()

	for i, sub := range subs {
		select {
		case sub.ch <- event:
		case <-sub.done:
		case <-ctx.Done():
			// Освобождаем текущего и всех, до кого не дошли.
			for _, rest := range subs[i:] {
				rest.wg.Done()
			}
			return ctx.Err()
		}
		sub.wg.Done()
	}
	return nil
}

func fakeAddress(fundID, memberID string) string {
	return addressPrefix + fingerprintOf("address", fundID, memberID)[:32]
}

func fingerprintOf(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
