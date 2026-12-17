package grpc

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	grpclib "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	zcashv1 "github.com/mmoldabe-dev/QOR/backend/internal/gen/zcash/v1"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

// scriptedServer это сервер zcash-svc, поведение которого задаёт тест.
type scriptedServer struct {
	zcashv1.UnimplementedZcashServiceServer
	register  func(context.Context, *zcashv1.RegisterFundWalletRequest) (*zcashv1.RegisterFundWalletResponse, error)
	member    func(context.Context, *zcashv1.GetMemberAddressRequest) (*zcashv1.GetMemberAddressResponse, error)
	balance   func(context.Context, *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error)
	validate  func(context.Context, *zcashv1.ValidateAddressRequest) (*zcashv1.ValidateAddressResponse, error)
	build     func(context.Context, *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error)
	cancel    func(context.Context, *zcashv1.CancelSigningPackageRequest) (*zcashv1.CancelSigningPackageResponse, error)
	aggregate func(context.Context, *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error)
	txStatus  func(context.Context, *zcashv1.GetTransactionStatusRequest) (*zcashv1.GetTransactionStatusResponse, error)
	watch     func(*zcashv1.WatchTransactionsRequest, grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error
}

func (s *scriptedServer) RegisterFundWallet(ctx context.Context, r *zcashv1.RegisterFundWalletRequest) (*zcashv1.RegisterFundWalletResponse, error) {
	return s.register(ctx, r)
}

func (s *scriptedServer) GetMemberAddress(ctx context.Context, r *zcashv1.GetMemberAddressRequest) (*zcashv1.GetMemberAddressResponse, error) {
	return s.member(ctx, r)
}

func (s *scriptedServer) GetBalance(ctx context.Context, r *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
	return s.balance(ctx, r)
}

func (s *scriptedServer) ValidateAddress(ctx context.Context, r *zcashv1.ValidateAddressRequest) (*zcashv1.ValidateAddressResponse, error) {
	return s.validate(ctx, r)
}

func (s *scriptedServer) BuildSigningPackage(ctx context.Context, r *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error) {
	return s.build(ctx, r)
}

func (s *scriptedServer) CancelSigningPackage(ctx context.Context, r *zcashv1.CancelSigningPackageRequest) (*zcashv1.CancelSigningPackageResponse, error) {
	return s.cancel(ctx, r)
}

func (s *scriptedServer) AggregateAndBroadcast(ctx context.Context, r *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error) {
	return s.aggregate(ctx, r)
}

func (s *scriptedServer) GetTransactionStatus(ctx context.Context, r *zcashv1.GetTransactionStatusRequest) (*zcashv1.GetTransactionStatusResponse, error) {
	return s.txStatus(ctx, r)
}

func (s *scriptedServer) WatchTransactions(r *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
	return s.watch(r, stream)
}

// fixture поднимает сервер на bufconn и возвращает провайдера с быстрыми повторами.
func fixture(t *testing.T, srv *scriptedServer, mutate ...func(*Options)) (*Provider, *bytes.Buffer) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	gs := grpclib.NewServer()
	zcashv1.RegisterZcashServiceServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	conn, err := grpclib.NewClient("passthrough:///bufnet",
		grpclib.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpclib.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	logs := &bytes.Buffer{}
	opts := Options{
		Timeout: 2 * time.Second, SigningTimeout: 2 * time.Second, MaxAttempts: 3,
		BaseBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	}
	for _, m := range mutate {
		m(&opts)
	}
	return New(conn, opts), logs
}

func reasonErr(code codes.Code, reason zcashv1.ErrorReason, members ...string) error {
	st, err := status.New(code, "payload-bytes-must-not-leak").WithDetails(&zcashv1.ErrorDetail{Reason: reason, MemberIds: members})
	if err != nil {
		panic(err)
	}
	return st.Err()
}

func TestRoundTrips(t *testing.T) {
	birthday := uint32(3_000_000)
	var gotRegister *zcashv1.RegisterFundWalletRequest
	var gotBuild *zcashv1.BuildSigningPackageRequest
	var gotAggregate *zcashv1.AggregateAndBroadcastRequest
	var gotCancel *zcashv1.CancelSigningPackageRequest
	srv := &scriptedServer{
		register: func(_ context.Context, r *zcashv1.RegisterFundWalletRequest) (*zcashv1.RegisterFundWalletResponse, error) {
			gotRegister = r
			return &zcashv1.RegisterFundWalletResponse{Address: "utest1fund", Ufvk: "uviewtest1", BirthdayHeight: 3_000_001}, nil
		},
		member: func(_ context.Context, r *zcashv1.GetMemberAddressRequest) (*zcashv1.GetMemberAddressResponse, error) {
			return &zcashv1.GetMemberAddressResponse{Address: "utest1" + r.GetFundId() + r.GetMemberId()}, nil
		},
		balance: func(context.Context, *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
			return &zcashv1.GetBalanceResponse{ConfirmedZat: 5_000_000_000, PendingIncomingZat: 7, PendingChangeZat: 9, SyncedHeight: 42}, nil
		},
		build: func(_ context.Context, r *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error) {
			gotBuild = r
			return &zcashv1.BuildSigningPackageResponse{PackageId: "pkg-1", Package: []byte{1, 2}, VerificationPayload: []byte{3}, FeeZat: 2000, ExpiryHeight: 3_000_040}, nil
		},
		cancel: func(_ context.Context, r *zcashv1.CancelSigningPackageRequest) (*zcashv1.CancelSigningPackageResponse, error) {
			gotCancel = r
			return &zcashv1.CancelSigningPackageResponse{}, nil
		},
		aggregate: func(_ context.Context, r *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error) {
			gotAggregate = r
			return &zcashv1.AggregateAndBroadcastResponse{Txid: strings.Repeat("ab", 32)}, nil
		},
		txStatus: func(_ context.Context, r *zcashv1.GetTransactionStatusRequest) (*zcashv1.GetTransactionStatusResponse, error) {
			switch r.GetTxid() {
			case "confirmed":
				return &zcashv1.GetTransactionStatusResponse{State: zcashv1.TransactionState_TRANSACTION_STATE_CONFIRMED, Confirmations: 12}, nil
			case "failed":
				return &zcashv1.GetTransactionStatusResponse{State: zcashv1.TransactionState_TRANSACTION_STATE_FAILED, FailureReason: zcashv1.TransactionFailureReason_TRANSACTION_FAILURE_REASON_EXPIRED}, nil
			case "failed-no-reason":
				return &zcashv1.GetTransactionStatusResponse{State: zcashv1.TransactionState_TRANSACTION_STATE_FAILED}, nil
			case "unspecified":
				return &zcashv1.GetTransactionStatusResponse{}, nil
			default:
				return &zcashv1.GetTransactionStatusResponse{State: zcashv1.TransactionState_TRANSACTION_STATE_BROADCAST}, nil
			}
		},
	}
	p, _ := fixture(t, srv)
	ctx := t.Context()

	wallet, err := p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{
		RequestID: "fund-1", FundID: "fund-1", GroupPublicPackage: []byte("group"), Threshold: 2,
		Signers: []domain.FundSigner{{MemberID: "m1", FrostIdentifier: 1}, {MemberID: "m2", FrostIdentifier: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if wallet != (domain.FundWallet{Address: "utest1fund", UFVK: "uviewtest1", BirthdayHeight: 3_000_001}) {
		t.Errorf("wallet = %+v", wallet)
	}
	if gotRegister.GetRequestId() != "fund-1" || gotRegister.GetThreshold() != 2 || string(gotRegister.GetGroupPublicPackage()) != "group" ||
		len(gotRegister.GetSigners()) != 2 || gotRegister.GetSigners()[1].GetMemberId() != "m2" || gotRegister.GetSigners()[1].GetFrostIdentifier() != 2 {
		t.Errorf("register request = %v", gotRegister)
	}
	if gotRegister.BirthdayHeight != nil {
		t.Errorf("birthday_height = %d for a new fund, want unset", *gotRegister.BirthdayHeight)
	}
	if _, err := p.RegisterFundWallet(ctx, domain.RegisterFundWalletRequest{RequestID: "fund-1", FundID: "fund-1", BirthdayHeight: &birthday}); err != nil {
		t.Fatal(err)
	}
	if gotRegister.BirthdayHeight == nil || *gotRegister.BirthdayHeight != birthday {
		t.Errorf("birthday_height = %v, want %d", gotRegister.BirthdayHeight, birthday)
	}

	if addr, err := p.MemberAddress(ctx, "f", "m"); err != nil || addr != "utest1fm" {
		t.Errorf("MemberAddress = %q, %v", addr, err)
	}
	balance, err := p.Balance(ctx, "f")
	if err != nil {
		t.Fatal(err)
	}
	if balance != (domain.Balance{Confirmed: 5_000_000_000, PendingIncoming: 7, PendingChange: 9, SyncedHeight: 42}) {
		t.Errorf("balance = %+v", balance)
	}

	pkg, err := p.BuildSigningPackage(ctx, domain.BuildSigningPackageRequest{
		RequestID: "req-1", FundID: "f",
		Outputs:     []domain.Output{{Address: "utest1a", Amount: 150_000_000}},
		Commitments: []domain.SignerCommitment{{MemberID: "m1", Data: []byte{9}}},
		MaxFee:      16_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pkg.PackageID != "pkg-1" || !bytes.Equal(pkg.Data, []byte{1, 2}) || !bytes.Equal(pkg.VerificationPayload, []byte{3}) || pkg.Fee != 2000 || pkg.ExpiryHeight != 3_000_040 {
		t.Errorf("package = %+v", pkg)
	}
	if gotBuild.GetRequestId() != "req-1" || gotBuild.GetMaxFeeZat() != 16_000 || gotBuild.GetOutputs()[0].GetAmountZat() != 150_000_000 ||
		gotBuild.GetOutputs()[0].GetAddress() != "utest1a" || gotBuild.GetCommitments()[0].GetMemberId() != "m1" || !bytes.Equal(gotBuild.GetCommitments()[0].GetData(), []byte{9}) {
		t.Errorf("build request = %v", gotBuild)
	}

	if err := p.CancelSigningPackage(ctx, "f", "pkg-1"); err != nil {
		t.Fatal(err)
	}
	if gotCancel.GetFundId() != "f" || gotCancel.GetPackageId() != "pkg-1" {
		t.Errorf("cancel request = %v", gotCancel)
	}

	res, err := p.AggregateAndBroadcast(ctx, domain.AggregateRequest{
		RequestID: "agg-1", FundID: "f", PackageID: "pkg-1",
		Shares: []domain.SignatureShare{{MemberID: "m1", Data: []byte{7}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TxID != strings.Repeat("ab", 32) {
		t.Errorf("txid = %q", res.TxID)
	}
	if gotAggregate.GetRequestId() != "agg-1" || gotAggregate.GetPackageId() != "pkg-1" || gotAggregate.GetShares()[0].GetMemberId() != "m1" || !bytes.Equal(gotAggregate.GetShares()[0].GetData(), []byte{7}) {
		t.Errorf("aggregate request = %v", gotAggregate)
	}

	for txid, want := range map[string]domain.TransactionStatus{
		"x":         {State: domain.TxBroadcast},
		"confirmed": {State: domain.TxConfirmed, Confirmations: 12},
		"failed":    {State: domain.TxFailed, FailureReason: domain.FailureExpired},
	} {
		got, err := p.TransactionStatus(ctx, txid)
		if err != nil || got != want {
			t.Errorf("TransactionStatus(%q) = %+v, %v; want %+v", txid, got, err, want)
		}
	}
	for _, txid := range []string{"failed-no-reason", "unspecified"} {
		if _, err := p.TransactionStatus(ctx, txid); !errors.Is(err, ErrProtocol) {
			t.Errorf("TransactionStatus(%q) error = %v, want ErrProtocol", txid, err)
		}
	}
}

func TestValidateAddress(t *testing.T) {
	statuses := map[string]zcashv1.AddressStatus{
		"valid":       zcashv1.AddressStatus_ADDRESS_STATUS_VALID,
		"malformed":   zcashv1.AddressStatus_ADDRESS_STATUS_MALFORMED,
		"network":     zcashv1.AddressStatus_ADDRESS_STATUS_WRONG_NETWORK,
		"unsupported": zcashv1.AddressStatus_ADDRESS_STATUS_UNSUPPORTED_RECEIVER,
		"unspecified": zcashv1.AddressStatus_ADDRESS_STATUS_UNSPECIFIED,
	}
	p, _ := fixture(t, &scriptedServer{validate: func(_ context.Context, r *zcashv1.ValidateAddressRequest) (*zcashv1.ValidateAddressResponse, error) {
		return &zcashv1.ValidateAddressResponse{Status: statuses[r.GetAddress()]}, nil
	}})

	if err := p.ValidateAddress(t.Context(), "valid"); err != nil {
		t.Errorf("valid address: %v", err)
	}
	for _, addr := range []string{"malformed", "network", "unsupported"} {
		if err := p.ValidateAddress(t.Context(), addr); !errors.Is(err, domain.ErrInvalidAddress) {
			t.Errorf("%s: error = %v, want ErrInvalidAddress", addr, err)
		}
	}
	// Неизвестный статус нельзя принять за валидный адрес и нельзя выдать за плохой адрес пользователя.
	err := p.ValidateAddress(t.Context(), "unspecified")
	if !errors.Is(err, ErrProtocol) || errors.Is(err, domain.ErrInvalidAddress) {
		t.Errorf("unspecified: error = %v, want ErrProtocol only", err)
	}
}

func TestErrorReasonMapping(t *testing.T) {
	R := zcashv1.ErrorReason_value
	cases := []struct {
		reason zcashv1.ErrorReason
		code   codes.Code
		want   error // nil: ошибки порта нет
	}{
		{zcashv1.ErrorReason_ERROR_REASON_INVALID_INPUT, codes.InvalidArgument, domain.ErrInvalidInput},
		{zcashv1.ErrorReason_ERROR_REASON_INVALID_ADDRESS, codes.InvalidArgument, domain.ErrInvalidAddress},
		{zcashv1.ErrorReason_ERROR_REASON_INVALID_COMMITMENT, codes.InvalidArgument, domain.ErrInvalidInput},
		{zcashv1.ErrorReason_ERROR_REASON_INVALID_SIGNATURE_SHARE, codes.InvalidArgument, domain.ErrInvalidShare},
		{zcashv1.ErrorReason_ERROR_REASON_FUND_NOT_FOUND, codes.NotFound, domain.ErrNotFound},
		{zcashv1.ErrorReason_ERROR_REASON_PACKAGE_NOT_FOUND, codes.NotFound, domain.ErrNotFound},
		{zcashv1.ErrorReason_ERROR_REASON_TRANSACTION_NOT_FOUND, codes.NotFound, domain.ErrNotFound},
		{zcashv1.ErrorReason_ERROR_REASON_REQUEST_CONFLICT, codes.AlreadyExists, domain.ErrConflict},
		{zcashv1.ErrorReason_ERROR_REASON_INSUFFICIENT_FUNDS, codes.FailedPrecondition, domain.ErrInsufficientFunds},
		{zcashv1.ErrorReason_ERROR_REASON_TOO_MANY_NOTES, codes.FailedPrecondition, domain.ErrInsufficientFunds},
		{zcashv1.ErrorReason_ERROR_REASON_FEE_LIMIT_EXCEEDED, codes.FailedPrecondition, domain.ErrFeeLimitExceeded},
		{zcashv1.ErrorReason_ERROR_REASON_COMMITMENT_REUSED, codes.FailedPrecondition, domain.ErrInvalidInput},
		{zcashv1.ErrorReason_ERROR_REASON_PACKAGE_CLOSED, codes.FailedPrecondition, domain.ErrNotFound},
		{zcashv1.ErrorReason_ERROR_REASON_PACKAGE_ALREADY_SUBMITTED, codes.FailedPrecondition, domain.ErrConflict},
		{zcashv1.ErrorReason_ERROR_REASON_WALLET_SYNCING, codes.FailedPrecondition, nil},
		{zcashv1.ErrorReason_ERROR_REASON_UNSPECIFIED, codes.Internal, nil},
		{zcashv1.ErrorReason(999), codes.InvalidArgument, nil},
	}
	// Таблица обязана покрывать каждую причину из errors.proto, чтобы новая не осталась без решения.
	covered := map[zcashv1.ErrorReason]bool{zcashv1.ErrorReason_ERROR_REASON_NETWORK_UNAVAILABLE: true}
	for _, c := range cases {
		covered[c.reason] = true
	}
	for _, v := range R {
		if !covered[zcashv1.ErrorReason(v)] {
			t.Errorf("reason %s is not covered by the mapping test", zcashv1.ErrorReason(v))
		}
	}

	var attempts atomic.Int32
	var current error
	p, _ := fixture(t, &scriptedServer{cancel: func(context.Context, *zcashv1.CancelSigningPackageRequest) (*zcashv1.CancelSigningPackageResponse, error) {
		attempts.Add(1)
		return nil, current
	}})
	for _, c := range cases {
		attempts.Store(0)
		current = reasonErr(c.code, c.reason, "member-7")
		err := p.CancelSigningPackage(t.Context(), "f", "p")
		if err == nil {
			t.Fatalf("%s: no error", c.reason)
		}
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Reason != c.reason || apiErr.Code != c.code || len(apiErr.MemberIDs) != 1 || apiErr.MemberIDs[0] != "member-7" {
			t.Errorf("%s: error = %#v", c.reason, err)
		}
		if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: errors.Is(%v) = false, error %v", c.reason, c.want, err)
		}
		if c.want == nil {
			for _, sentinel := range []error{domain.ErrInvalidAddress, domain.ErrInsufficientFunds, domain.ErrNotFound, domain.ErrConflict, domain.ErrInvalidShare, domain.ErrInvalidInput, domain.ErrFeeLimitExceeded} {
				if errors.Is(err, sentinel) {
					t.Errorf("%s: unexpectedly matches %v", c.reason, sentinel)
				}
			}
		}
		if strings.Contains(err.Error(), "payload-bytes-must-not-leak") {
			t.Errorf("%s: error leaks the status message: %v", c.reason, err)
		}
		if got := attempts.Load(); got != 1 {
			t.Errorf("%s: %d attempts, want 1 (not retryable)", c.reason, got)
		}
	}
}

func TestUnavailableRetriedWithSameRequestID(t *testing.T) {
	var ids []string
	var calls atomic.Int32
	srv := &scriptedServer{
		aggregate: func(_ context.Context, r *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error) {
			ids = append(ids, r.GetRequestId())
			if calls.Add(1) < 3 {
				return nil, reasonErr(codes.Unavailable, zcashv1.ErrorReason_ERROR_REASON_NETWORK_UNAVAILABLE)
			}
			return &zcashv1.AggregateAndBroadcastResponse{Txid: "tx"}, nil
		},
		build: func(_ context.Context, r *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error) {
			ids = append(ids, r.GetRequestId())
			if calls.Add(1) < 2 {
				return nil, status.Error(codes.Unavailable, "down")
			}
			return &zcashv1.BuildSigningPackageResponse{PackageId: "pkg", Package: []byte{1}, VerificationPayload: []byte{2}}, nil
		},
	}
	p, _ := fixture(t, srv)

	res, err := p.AggregateAndBroadcast(t.Context(), domain.AggregateRequest{RequestID: "agg-9", FundID: "f", PackageID: "p"})
	if err != nil || res.TxID != "tx" {
		t.Fatalf("AggregateAndBroadcast = %+v, %v", res, err)
	}
	if len(ids) != 3 || ids[0] != "agg-9" || ids[1] != "agg-9" || ids[2] != "agg-9" {
		t.Errorf("request ids across retries = %v, want three identical", ids)
	}

	ids, calls = nil, atomic.Int32{}
	if _, err := p.BuildSigningPackage(t.Context(), domain.BuildSigningPackageRequest{RequestID: "build-9", FundID: "f"}); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "build-9" || ids[1] != "build-9" {
		t.Errorf("request ids across retries = %v", ids)
	}
}

func TestRetriesAreBounded(t *testing.T) {
	var calls atomic.Int32
	p, _ := fixture(t, &scriptedServer{aggregate: func(context.Context, *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error) {
		calls.Add(1)
		return nil, status.Error(codes.Unavailable, "down")
	}}, func(o *Options) { o.MaxAttempts = 4 })

	_, err := p.AggregateAndBroadcast(t.Context(), domain.AggregateRequest{RequestID: "r", FundID: "f", PackageID: "p"})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != codes.Unavailable {
		t.Fatalf("error = %v, want *Error with UNAVAILABLE", err)
	}
	// Исход неизвестен: ошибка не должна выглядеть ни окончательным отказом, ни ошибкой порта.
	for _, sentinel := range []error{domain.ErrInsufficientFunds, domain.ErrNotFound, domain.ErrConflict, domain.ErrFeeLimitExceeded, domain.ErrInvalidInput, domain.ErrInvalidShare} {
		if errors.Is(err, sentinel) {
			t.Errorf("transient error matches terminal %v", sentinel)
		}
	}
	if got := calls.Load(); got != 4 {
		t.Errorf("%d attempts, want 4", got)
	}
}

func TestInvalidArgumentIsNotRetried(t *testing.T) {
	for _, reason := range []zcashv1.ErrorReason{
		zcashv1.ErrorReason_ERROR_REASON_INVALID_INPUT,
		zcashv1.ErrorReason_ERROR_REASON_INVALID_COMMITMENT,
		zcashv1.ErrorReason_ERROR_REASON_INVALID_SIGNATURE_SHARE,
	} {
		var calls atomic.Int32
		p, _ := fixture(t, &scriptedServer{build: func(context.Context, *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error) {
			calls.Add(1)
			return nil, reasonErr(codes.InvalidArgument, reason)
		}})
		if _, err := p.BuildSigningPackage(t.Context(), domain.BuildSigningPackageRequest{RequestID: "r"}); err == nil {
			t.Fatalf("%s: no error", reason)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("%s: %d attempts, want 1", reason, got)
		}
	}
}

func TestPerAttemptDeadline(t *testing.T) {
	var calls atomic.Int32
	p, _ := fixture(t, &scriptedServer{balance: func(ctx context.Context, _ *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
		if calls.Add(1) == 1 {
			<-ctx.Done() // первая попытка зависает до дедлайна
			return nil, ctx.Err()
		}
		return &zcashv1.GetBalanceResponse{ConfirmedZat: 1}, nil
	}}, func(o *Options) { o.Timeout = 50 * time.Millisecond })

	b, err := p.Balance(t.Context(), "f")
	if err != nil || b.Confirmed != 1 {
		t.Fatalf("Balance = %+v, %v; want success on the second attempt", b, err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d attempts, want 2", calls.Load())
	}

	calls.Store(0)
	p2, _ := fixture(t, &scriptedServer{balance: func(ctx context.Context, _ *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
		calls.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	}}, func(o *Options) { o.Timeout = 30 * time.Millisecond; o.MaxAttempts = 2 })
	_, err = p2.Balance(t.Context(), "f")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != codes.DeadlineExceeded {
		t.Fatalf("error = %v, want DEADLINE_EXCEEDED", err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d attempts, want 2", calls.Load())
	}
}

func TestCallerCancelStopsRetries(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	p, _ := fixture(t, &scriptedServer{balance: func(context.Context, *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
		calls.Add(1)
		cancel()
		return nil, status.Error(codes.Unavailable, "down")
	}}, func(o *Options) { o.MaxAttempts = 10; o.BaseBackoff = time.Hour; o.MaxBackoff = time.Hour })

	_, err := p.Balance(ctx, "f")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls.Load() != 1 {
		t.Errorf("%d attempts after cancel, want 1", calls.Load())
	}
}

func TestProtocolViolationsInUnaryResponses(t *testing.T) {
	good := &zcashv1.BuildSigningPackageResponse{PackageId: "p", Package: []byte{1}, VerificationPayload: []byte{2}, FeeZat: 2000}
	clone := func(mutate func(*zcashv1.BuildSigningPackageResponse)) *zcashv1.BuildSigningPackageResponse {
		r := &zcashv1.BuildSigningPackageResponse{PackageId: good.PackageId, Package: good.Package, VerificationPayload: good.VerificationPayload, FeeZat: good.FeeZat}
		mutate(r)
		return r
	}
	builds := map[string]*zcashv1.BuildSigningPackageResponse{
		"empty package id":           clone(func(r *zcashv1.BuildSigningPackageResponse) { r.PackageId = "" }),
		"empty package":              clone(func(r *zcashv1.BuildSigningPackageResponse) { r.Package = nil }),
		"empty verification payload": clone(func(r *zcashv1.BuildSigningPackageResponse) { r.VerificationPayload = []byte{} }),
		"negative fee":               clone(func(r *zcashv1.BuildSigningPackageResponse) { r.FeeZat = -5 }),
	}
	var build *zcashv1.BuildSigningPackageResponse
	var register *zcashv1.RegisterFundWalletResponse
	var member *zcashv1.GetMemberAddressResponse
	var aggregate *zcashv1.AggregateAndBroadcastResponse
	p, _ := fixture(t, &scriptedServer{
		balance: func(context.Context, *zcashv1.GetBalanceRequest) (*zcashv1.GetBalanceResponse, error) {
			return &zcashv1.GetBalanceResponse{ConfirmedZat: 10, PendingChangeZat: -1}, nil
		},
		build: func(context.Context, *zcashv1.BuildSigningPackageRequest) (*zcashv1.BuildSigningPackageResponse, error) {
			return build, nil
		},
		register: func(context.Context, *zcashv1.RegisterFundWalletRequest) (*zcashv1.RegisterFundWalletResponse, error) {
			return register, nil
		},
		member: func(context.Context, *zcashv1.GetMemberAddressRequest) (*zcashv1.GetMemberAddressResponse, error) {
			return member, nil
		},
		aggregate: func(context.Context, *zcashv1.AggregateAndBroadcastRequest) (*zcashv1.AggregateAndBroadcastResponse, error) {
			return aggregate, nil
		},
	})

	if _, err := p.Balance(t.Context(), "f"); !errors.Is(err, ErrProtocol) {
		t.Errorf("negative balance: %v", err)
	}
	build = good
	if _, err := p.BuildSigningPackage(t.Context(), domain.BuildSigningPackageRequest{}); err != nil {
		t.Fatalf("valid package rejected: %v", err)
	}
	for name, resp := range builds {
		build = resp
		if pkg, err := p.BuildSigningPackage(t.Context(), domain.BuildSigningPackageRequest{}); !errors.Is(err, ErrProtocol) {
			t.Errorf("build, %s: package %+v, error %v; want ErrProtocol", name, pkg, err)
		}
	}

	for name, resp := range map[string]*zcashv1.RegisterFundWalletResponse{
		"empty address": {Ufvk: "uview"},
		"empty ufvk":    {Address: "utest1"},
	} {
		register = resp
		if _, err := p.RegisterFundWallet(t.Context(), domain.RegisterFundWalletRequest{}); !errors.Is(err, ErrProtocol) {
			t.Errorf("register, %s: %v", name, err)
		}
	}
	member = &zcashv1.GetMemberAddressResponse{}
	if _, err := p.MemberAddress(t.Context(), "f", "m"); !errors.Is(err, ErrProtocol) {
		t.Errorf("empty member address: %v", err)
	}
	aggregate = &zcashv1.AggregateAndBroadcastResponse{}
	if _, err := p.AggregateAndBroadcast(t.Context(), domain.AggregateRequest{}); !errors.Is(err, ErrProtocol) {
		t.Errorf("empty txid: %v", err)
	}
}

func event(cursor string, kind zcashv1.TransactionEventKind, amount int64) *zcashv1.WatchTransactionsResponse {
	return &zcashv1.WatchTransactionsResponse{Event: &zcashv1.TransactionEvent{
		Cursor: cursor, Kind: kind, FundId: "fund", Txid: "tx-" + cursor, OutputIndex: 1, Address: "utest1x", AmountZat: amount, Confirmations: 3,
	}}
}

func drain(t *testing.T, ch <-chan domain.TransactionEvent) []domain.TransactionEvent {
	t.Helper()
	var got []domain.TransactionEvent
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return got
			}
			got = append(got, ev)
		case <-timeout:
			t.Fatal("event channel was not closed")
		}
	}
}

func TestWatchForwardsEventsInOrderFromCursor(t *testing.T) {
	var afterCursor atomic.Value
	deposit := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED
	p, logs := fixture(t, &scriptedServer{watch: func(r *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		afterCursor.Store(r.GetAfterCursor())
		for _, resp := range []*zcashv1.WatchTransactionsResponse{
			event("c1", deposit, 100),
			event("c2", zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_CONFIRMED, 100),
			{Event: &zcashv1.TransactionEvent{
				Cursor: "c3", Kind: zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_FAILED, FundId: "fund", Txid: "t3", AmountZat: 50, FeeZat: 2000,
				FailureReason: zcashv1.TransactionFailureReason_TRANSACTION_FAILURE_REASON_REJECTED_BY_NETWORK,
			}},
			event("c4", zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_CONFIRMED, 7),
		} {
			if err := stream.Send(resp); err != nil {
				return err
			}
		}
		return nil // конец потока
	}})

	ch, err := p.WatchTransactions(t.Context(), "c0")
	if err != nil {
		t.Fatal(err)
	}
	got := drain(t, ch)
	if afterCursor.Load() != "c0" {
		t.Errorf("after_cursor = %v, want c0", afterCursor.Load())
	}
	want := []domain.TransactionEvent{
		{Cursor: "c1", Kind: domain.EventDepositDetected, FundID: "fund", TxID: "tx-c1", OutputIndex: 1, Address: "utest1x", Amount: 100, Confirmations: 3},
		{Cursor: "c2", Kind: domain.EventDepositConfirmed, FundID: "fund", TxID: "tx-c2", OutputIndex: 1, Address: "utest1x", Amount: 100, Confirmations: 3},
		{Cursor: "c3", Kind: domain.EventTxFailed, FundID: "fund", TxID: "t3", Amount: 50, Fee: 2000, FailureReason: domain.FailureRejected},
		{Cursor: "c4", Kind: domain.EventTxConfirmed, FundID: "fund", TxID: "tx-c4", OutputIndex: 1, Address: "utest1x", Amount: 7, Confirmations: 3},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if logs.Len() != 0 {
		t.Errorf("clean stream end logged: %s", logs)
	}
}

func TestWatchResumesFromLastCursor(t *testing.T) {
	deposit := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED
	all := []*zcashv1.WatchTransactionsResponse{event("c1", deposit, 1), event("c2", deposit, 2), event("c3", deposit, 3)}
	var connections atomic.Int32
	p, logs := fixture(t, &scriptedServer{watch: func(r *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		start := 0
		for i, resp := range all {
			if resp.GetEvent().GetCursor() == r.GetAfterCursor() {
				start = i + 1
			}
		}
		for i, resp := range all[start:] {
			if err := stream.Send(resp); err != nil {
				return err
			}
			// Первое соединение обрывается после второго события.
			if connections.Load() == 0 && start+i == 1 {
				connections.Add(1)
				return status.Error(codes.Unavailable, "restart")
			}
		}
		return nil
	}})

	first := drain(t, watch(t, p, t.Context(), ""))
	if len(first) != 2 || first[1].Cursor != "c2" {
		t.Fatalf("first connection delivered %+v", first)
	}
	if !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("broken stream was not logged: %q", logs)
	}
	second := drain(t, watch(t, p, t.Context(), first[len(first)-1].Cursor))
	if len(second) != 1 || second[0].Cursor != "c3" {
		t.Errorf("resumed connection delivered %+v, want only c3", second)
	}
}

func watch(t *testing.T, p *Provider, ctx context.Context, cursor string) <-chan domain.TransactionEvent {
	t.Helper()
	ch, err := p.WatchTransactions(ctx, cursor)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func TestWatchContextCancelClosesChannelAndStream(t *testing.T) {
	serverDone := make(chan struct{})
	p, logs := fixture(t, &scriptedServer{watch: func(_ *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		defer close(serverDone)
		if err := stream.Send(event("c1", zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED, 1)); err != nil {
			return err
		}
		<-stream.Context().Done()
		return stream.Context().Err()
	}})

	ctx, cancel := context.WithCancel(t.Context())
	ch, err := p.WatchTransactions(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if ev := <-ch; ev.Cursor != "c1" {
		t.Fatalf("first event = %+v", ev)
	}
	cancel()
	if rest := drain(t, ch); len(rest) != 0 {
		t.Errorf("events after cancel: %+v", rest)
	}
	select {
	case <-serverDone:
	case <-time.After(5 * time.Second):
		t.Error("server stream was not cancelled")
	}
	if logs.Len() != 0 {
		t.Errorf("cancel logged as failure: %s", logs)
	}
}

func TestWatchCancelWhileConsumerIsSlow(t *testing.T) {
	deposit := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED
	p, _ := fixture(t, &scriptedServer{watch: func(_ *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		for i := 0; i < 10; i++ {
			if err := stream.Send(event("c", deposit, 1)); err != nil {
				return err
			}
		}
		<-stream.Context().Done()
		return nil
	}})
	ctx, cancel := context.WithCancel(t.Context())
	ch := watch(t, p, ctx, "")
	// Никто не читает канал: горутина обязана выйти по отмене, а не повиснуть на отправке.
	time.Sleep(50 * time.Millisecond)
	cancel()
	drain(t, ch)
}

// Структурно неверное событие с валидным курсором доставляется как есть: наблюдатель откладывает
// его сам. Закрытие потока заставило бы переподключаться к тому же курсору бесконечно.
func TestWatchDeliversMalformedEventsFaithfully(t *testing.T) {
	deposit := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED
	failed := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_FAILED
	p, logs := fixture(t, &scriptedServer{watch: func(_ *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		for _, resp := range []*zcashv1.WatchTransactionsResponse{
			event("negative", deposit, -1),
			event("min", deposit, -1<<63),
			event("unknown-kind", zcashv1.TransactionEventKind(42), 1),
			event("unspecified-kind", zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_UNSPECIFIED, 1),
			{Event: &zcashv1.TransactionEvent{Cursor: "no-txid", Kind: deposit, FundId: "f", AmountZat: 1}},
			{Event: &zcashv1.TransactionEvent{Cursor: "neg-fee", Kind: zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_CONFIRMED, FundId: "f", Txid: "t", FeeZat: -1}},
			{Event: &zcashv1.TransactionEvent{Cursor: "no-reason", Kind: failed, FundId: "f", Txid: "t"}},
			{Event: &zcashv1.TransactionEvent{Cursor: "odd-reason", Kind: failed, FundId: "f", Txid: "t", FailureReason: 9}},
			event("last-ok", deposit, 5),
		} {
			if err := stream.Send(resp); err != nil {
				return err
			}
		}
		return nil
	}})

	got := drain(t, watch(t, p, t.Context(), ""))
	if len(got) != 9 {
		t.Fatalf("delivered %d events, want 9: %+v", len(got), got)
	}
	check := func(i int, cursor string, kind domain.EventKind, mutate func(*domain.TransactionEvent)) {
		t.Helper()
		if got[i].Cursor != cursor || got[i].Kind != kind {
			t.Errorf("event %d = %+v, want cursor %q kind %q", i, got[i], cursor, kind)
		}
		if mutate != nil {
			mutate(&got[i])
		}
	}
	check(0, "negative", domain.EventDepositDetected, func(e *domain.TransactionEvent) {
		if e.Amount != -1 {
			t.Errorf("negative amount = %d, want it delivered unchanged", e.Amount)
		}
	})
	check(1, "min", domain.EventDepositDetected, func(e *domain.TransactionEvent) {
		if e.Amount != math.MinInt64 {
			t.Errorf("amount = %d", e.Amount)
		}
	})
	check(2, "unknown-kind", "unknown:42", nil)
	check(3, "unspecified-kind", "unknown:0", nil)
	check(4, "no-txid", domain.EventDepositDetected, func(e *domain.TransactionEvent) {
		if e.TxID != "" {
			t.Errorf("txid = %q", e.TxID)
		}
	})
	check(5, "neg-fee", domain.EventTxConfirmed, func(e *domain.TransactionEvent) {
		if e.Fee != -1 {
			t.Errorf("fee = %d", e.Fee)
		}
	})
	check(6, "no-reason", domain.EventTxFailed, func(e *domain.TransactionEvent) {
		if e.FailureReason != "unknown:0" {
			t.Errorf("failure reason = %q", e.FailureReason)
		}
	})
	check(7, "odd-reason", domain.EventTxFailed, func(e *domain.TransactionEvent) {
		if e.FailureReason != "unknown:9" {
			t.Errorf("failure reason = %q", e.FailureReason)
		}
	})
	check(8, "last-ok", domain.EventDepositDetected, nil)
	if logs.Len() != 0 {
		t.Errorf("unexpected logs: %s", logs)
	}
}

// Без курсора поток нельзя продолжить после обрыва, поэтому такое событие закрывает поток.
func TestWatchClosesOnEventWithoutCursor(t *testing.T) {
	deposit := zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED
	for name, resp := range map[string]*zcashv1.WatchTransactionsResponse{
		"empty cursor":  event("", deposit, 1),
		"missing event": {},
	} {
		t.Run(name, func(t *testing.T) {
			p, logs := fixture(t, &scriptedServer{watch: func(_ *zcashv1.WatchTransactionsRequest, stream grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
				if err := stream.Send(event("ok", deposit, 5)); err != nil {
					return err
				}
				if err := stream.Send(resp); err != nil {
					return err
				}
				_ = stream.Send(event("after", deposit, 6))
				return nil
			}})
			got := drain(t, watch(t, p, t.Context(), ""))
			if len(got) != 1 || got[0].Cursor != "ok" {
				t.Errorf("delivered %+v, want only the event before the violation", got)
			}
			if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "protocol violation") {
				t.Errorf("violation not logged as WARN: %q", logs)
			}
		})
	}
}

func TestWatchOpenFailure(t *testing.T) {
	p, _ := fixture(t, &scriptedServer{watch: func(*zcashv1.WatchTransactionsRequest, grpclib.ServerStreamingServer[zcashv1.WatchTransactionsResponse]) error {
		return reasonErr(codes.Unavailable, zcashv1.ErrorReason_ERROR_REASON_NETWORK_UNAVAILABLE)
	}})
	// Ошибка сервера приходит при первом чтении: канал просто закрывается, курсор остаётся прежним.
	ch, err := p.WatchTransactions(t.Context(), "c")
	if err != nil {
		t.Fatal(err)
	}
	if got := drain(t, ch); len(got) != 0 {
		t.Errorf("events = %+v", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.WatchTransactions(ctx, ""); err == nil {
		t.Error("WatchTransactions with a cancelled context succeeded")
	}
}

func TestTransportCredentials(t *testing.T) {
	if _, err := transportCredentials(TLS{}); err != nil {
		t.Errorf("plaintext: %v", err)
	}
	if _, err := transportCredentials(TLS{CAFile: "ca.pem"}); err == nil {
		t.Error("CA file without TLS was accepted")
	}
	if _, err := transportCredentials(TLS{Enabled: true}); err != nil {
		t.Errorf("TLS with system roots: %v", err)
	}
	if _, err := transportCredentials(TLS{Enabled: true, CAFile: filepath.Join(t.TempDir(), "missing.pem")}); err == nil {
		t.Error("missing CA file was accepted")
	}
	bad := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(bad, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := transportCredentials(TLS{Enabled: true, CAFile: bad}); err == nil {
		t.Error("garbage CA file was accepted")
	}
}
