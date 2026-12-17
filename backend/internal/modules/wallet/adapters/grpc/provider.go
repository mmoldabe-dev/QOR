// Package grpc это адаптер порта PaymentProvider к Rust-сервису zcash-svc.
// Контракт и таблица ошибок: api/proto/README.md.
package grpc

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	grpclib "google.golang.org/grpc"

	zcashv1 "github.com/mmoldabe-dev/QOR/backend/internal/gen/zcash/v1"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

const (
	defaultTimeout        = 15 * time.Second
	defaultSigningTimeout = 60 * time.Second
	defaultMaxAttempts    = 3
	defaultBaseBackoff    = 200 * time.Millisecond
	defaultMaxBackoff     = 2 * time.Second
)

// Options настраивает таймауты и повторы. Нулевые поля заменяются значениями по умолчанию.
type Options struct {
	// Timeout ограничивает одну попытку обычного вызова.
	Timeout time.Duration
	// SigningTimeout ограничивает одну попытку BuildSigningPackage и AggregateAndBroadcast:
	// сервис выбирает ноты, строит и проверяет транзакцию, это дольше обычного чтения.
	SigningTimeout time.Duration
	// MaxAttempts это общее число попыток вызова, включая первую.
	MaxAttempts int
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	Logger      *slog.Logger
}

// Provider реализует domain.PaymentProvider поверх gRPC.
type Provider struct {
	client zcashv1.ZcashServiceClient
	opts   Options
}

var _ domain.PaymentProvider = (*Provider)(nil)

func New(conn grpclib.ClientConnInterface, opts Options) *Provider {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.SigningTimeout <= 0 {
		opts.SigningTimeout = defaultSigningTimeout
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = defaultMaxAttempts
	}
	if opts.BaseBackoff <= 0 {
		opts.BaseBackoff = defaultBaseBackoff
	}
	if opts.MaxBackoff < opts.BaseBackoff {
		opts.MaxBackoff = max(defaultMaxBackoff, opts.BaseBackoff)
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Provider{client: zcashv1.NewZcashServiceClient(conn), opts: opts}
}

// invoke выполняет унарный вызов с таймаутом на попытку. Все вызовы сервиса идемпотентны
// по request_id (или по природе: чтение, отмена), поэтому UNAVAILABLE и DEADLINE_EXCEEDED
// повторяются с тем же запросом. Остальные коды окончательны. Отмена ctx прерывает всё.
func invoke[Resp any](ctx context.Context, p *Provider, method string, timeout time.Duration, rpc func(context.Context) (*Resp, error)) (*Resp, error) {
	for attempt := 1; ; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		resp, err := rpc(callCtx)
		cancel()
		if err == nil {
			return resp, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("zcash-svc %s: %w", method, ctxErr)
		}
		if attempt >= p.opts.MaxAttempts || !retryable(err) {
			return nil, newError(method, err)
		}
		if err := p.backoff(ctx, attempt); err != nil {
			return nil, fmt.Errorf("zcash-svc %s: %w", method, err)
		}
	}
}

// backoff ждёт экспоненциально растущую паузу с джиттером, чтобы повторы нескольких
// вызовов не били в сервис синхронно.
func (p *Provider) backoff(ctx context.Context, attempt int) error {
	d := p.opts.BaseBackoff
	for i := 1; i < attempt && d < p.opts.MaxBackoff; i++ {
		d *= 2
	}
	d = min(d, p.opts.MaxBackoff)
	d = d/2 + rand.N(d/2+1)
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *Provider) RegisterFundWallet(ctx context.Context, req domain.RegisterFundWalletRequest) (domain.FundWallet, error) {
	const method = "RegisterFundWallet"
	pb := registerRequestToProto(req)
	resp, err := invoke(ctx, p, method, p.opts.Timeout, func(ctx context.Context) (*zcashv1.RegisterFundWalletResponse, error) {
		return p.client.RegisterFundWallet(ctx, pb)
	})
	if err != nil {
		return domain.FundWallet{}, err
	}
	if resp.GetAddress() == "" || resp.GetUfvk() == "" {
		return domain.FundWallet{}, protocolError(method, "empty address or ufvk")
	}
	return domain.FundWallet{Address: resp.GetAddress(), UFVK: resp.GetUfvk(), BirthdayHeight: resp.GetBirthdayHeight()}, nil
}

func (p *Provider) MemberAddress(ctx context.Context, fundID, memberID string) (string, error) {
	const method = "GetMemberAddress"
	pb := &zcashv1.GetMemberAddressRequest{FundId: fundID, MemberId: memberID}
	resp, err := invoke(ctx, p, method, p.opts.Timeout, func(ctx context.Context) (*zcashv1.GetMemberAddressResponse, error) {
		return p.client.GetMemberAddress(ctx, pb)
	})
	if err != nil {
		return "", err
	}
	if resp.GetAddress() == "" {
		return "", protocolError(method, "empty address")
	}
	return resp.GetAddress(), nil
}

func (p *Provider) Balance(ctx context.Context, fundID string) (domain.Balance, error) {
	const method = "GetBalance"
	pb := &zcashv1.GetBalanceRequest{FundId: fundID}
	resp, err := invoke(ctx, p, method, p.opts.Timeout, func(ctx context.Context) (*zcashv1.GetBalanceResponse, error) {
		return p.client.GetBalance(ctx, pb)
	})
	if err != nil {
		return domain.Balance{}, err
	}
	var b domain.Balance
	if b.Confirmed, err = toZatoshi(method, "confirmed_zat", resp.GetConfirmedZat()); err != nil {
		return domain.Balance{}, err
	}
	if b.PendingIncoming, err = toZatoshi(method, "pending_incoming_zat", resp.GetPendingIncomingZat()); err != nil {
		return domain.Balance{}, err
	}
	if b.PendingChange, err = toZatoshi(method, "pending_change_zat", resp.GetPendingChangeZat()); err != nil {
		return domain.Balance{}, err
	}
	b.SyncedHeight = resp.GetSyncedHeight()
	return b, nil
}

func (p *Provider) ValidateAddress(ctx context.Context, address string) error {
	const method = "ValidateAddress"
	pb := &zcashv1.ValidateAddressRequest{Address: address}
	resp, err := invoke(ctx, p, method, p.opts.Timeout, func(ctx context.Context) (*zcashv1.ValidateAddressResponse, error) {
		return p.client.ValidateAddress(ctx, pb)
	})
	if err != nil {
		return err
	}
	switch st := resp.GetStatus(); st {
	case zcashv1.AddressStatus_ADDRESS_STATUS_VALID:
		return nil
	case zcashv1.AddressStatus_ADDRESS_STATUS_MALFORMED,
		zcashv1.AddressStatus_ADDRESS_STATUS_WRONG_NETWORK,
		zcashv1.AddressStatus_ADDRESS_STATUS_UNSUPPORTED_RECEIVER:
		return fmt.Errorf("zcash-svc %s: %s: %w", method, st, domain.ErrInvalidAddress)
	default:
		return protocolError(method, "unknown address status")
	}
}

func (p *Provider) BuildSigningPackage(ctx context.Context, req domain.BuildSigningPackageRequest) (domain.SigningPackage, error) {
	const method = "BuildSigningPackage"
	pb := buildRequestToProto(req)
	resp, err := invoke(ctx, p, method, p.opts.SigningTimeout, func(ctx context.Context) (*zcashv1.BuildSigningPackageResponse, error) {
		return p.client.BuildSigningPackage(ctx, pb)
	})
	if err != nil {
		return domain.SigningPackage{}, err
	}
	// Без package и verification_payload браузеру нечего подписывать и проверять.
	if resp.GetPackageId() == "" || len(resp.GetPackage()) == 0 || len(resp.GetVerificationPayload()) == 0 {
		return domain.SigningPackage{}, protocolError(method, "empty package_id, package or verification_payload")
	}
	fee, err := toZatoshi(method, "fee_zat", resp.GetFeeZat())
	if err != nil {
		return domain.SigningPackage{}, err
	}
	return domain.SigningPackage{
		PackageID:           resp.GetPackageId(),
		Data:                resp.GetPackage(),
		VerificationPayload: resp.GetVerificationPayload(),
		Fee:                 fee,
		ExpiryHeight:        resp.GetExpiryHeight(),
	}, nil
}

func (p *Provider) CancelSigningPackage(ctx context.Context, fundID, packageID string) error {
	pb := &zcashv1.CancelSigningPackageRequest{FundId: fundID, PackageId: packageID}
	_, err := invoke(ctx, p, "CancelSigningPackage", p.opts.Timeout, func(ctx context.Context) (*zcashv1.CancelSigningPackageResponse, error) {
		return p.client.CancelSigningPackage(ctx, pb)
	})
	return err
}

// AggregateAndBroadcast: таймаут или UNAVAILABLE не значат, что деньги не ушли, сервис мог
// успеть отправить транзакцию. Поэтому внутри повторяем тот же request_id, а исчерпав
// попытки, возвращаем *Error без превращения в ошибку порта: вызывающий обязан повторить
// позже с тем же request_id и ни в коем случае не освобождать резерв.
func (p *Provider) AggregateAndBroadcast(ctx context.Context, req domain.AggregateRequest) (domain.AggregateResult, error) {
	const method = "AggregateAndBroadcast"
	pb := aggregateRequestToProto(req)
	resp, err := invoke(ctx, p, method, p.opts.SigningTimeout, func(ctx context.Context) (*zcashv1.AggregateAndBroadcastResponse, error) {
		return p.client.AggregateAndBroadcast(ctx, pb)
	})
	if err != nil {
		return domain.AggregateResult{}, err
	}
	if resp.GetTxid() == "" {
		return domain.AggregateResult{}, protocolError(method, "empty txid")
	}
	return domain.AggregateResult{TxID: resp.GetTxid()}, nil
}

func (p *Provider) TransactionStatus(ctx context.Context, txid string) (domain.TransactionStatus, error) {
	const method = "GetTransactionStatus"
	pb := &zcashv1.GetTransactionStatusRequest{Txid: txid}
	resp, err := invoke(ctx, p, method, p.opts.Timeout, func(ctx context.Context) (*zcashv1.GetTransactionStatusResponse, error) {
		return p.client.GetTransactionStatus(ctx, pb)
	})
	if err != nil {
		return domain.TransactionStatus{}, err
	}
	var st domain.TransactionStatus
	switch resp.GetState() {
	case zcashv1.TransactionState_TRANSACTION_STATE_BROADCAST:
		st.State = domain.TxBroadcast
	case zcashv1.TransactionState_TRANSACTION_STATE_CONFIRMED:
		st.State = domain.TxConfirmed
	case zcashv1.TransactionState_TRANSACTION_STATE_FAILED:
		st.State = domain.TxFailed
		// Неизвестную причину не пропускаем: по FAILED решается возврат резерва.
		st.FailureReason = failureReasonFromProto(resp.GetFailureReason())
		if st.FailureReason != domain.FailureRejected && st.FailureReason != domain.FailureExpired {
			return domain.TransactionStatus{}, protocolError(method, "unknown failure reason")
		}
	default:
		return domain.TransactionStatus{}, protocolError(method, "unknown transaction state")
	}
	st.Confirmations = clampCount(resp.GetConfirmations())
	return st, nil
}
