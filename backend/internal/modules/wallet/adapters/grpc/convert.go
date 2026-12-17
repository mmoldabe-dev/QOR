package grpc

import (
	"math"
	"strconv"

	zcashv1 "github.com/mmoldabe-dev/QOR/backend/internal/gen/zcash/v1"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
)

func toZatoshi(method, field string, v int64) (domain.Zatoshi, error) {
	if v < 0 {
		return 0, protocolError(method, field+" is negative")
	}
	return domain.Zatoshi(v), nil
}

func clampCount(v uint32) int {
	return int(min(uint64(v), math.MaxInt))
}

func registerRequestToProto(req domain.RegisterFundWalletRequest) *zcashv1.RegisterFundWalletRequest {
	signers := make([]*zcashv1.FundSigner, len(req.Signers))
	for i, s := range req.Signers {
		signers[i] = &zcashv1.FundSigner{MemberId: s.MemberID, FrostIdentifier: s.FrostIdentifier}
	}
	return &zcashv1.RegisterFundWalletRequest{
		RequestId:          req.RequestID,
		FundId:             req.FundID,
		GroupPublicPackage: req.GroupPublicPackage,
		Threshold:          req.Threshold,
		Signers:            signers,
		BirthdayHeight:     req.BirthdayHeight,
	}
}

func buildRequestToProto(req domain.BuildSigningPackageRequest) *zcashv1.BuildSigningPackageRequest {
	outputs := make([]*zcashv1.Output, len(req.Outputs))
	for i, o := range req.Outputs {
		outputs[i] = &zcashv1.Output{Address: o.Address, AmountZat: int64(o.Amount)}
	}
	commitments := make([]*zcashv1.SignerCommitment, len(req.Commitments))
	for i, c := range req.Commitments {
		commitments[i] = &zcashv1.SignerCommitment{MemberId: c.MemberID, Data: c.Data}
	}
	return &zcashv1.BuildSigningPackageRequest{
		RequestId:   req.RequestID,
		FundId:      req.FundID,
		Outputs:     outputs,
		Commitments: commitments,
		MaxFeeZat:   int64(req.MaxFee),
	}
}

func aggregateRequestToProto(req domain.AggregateRequest) *zcashv1.AggregateAndBroadcastRequest {
	shares := make([]*zcashv1.SignatureShare, len(req.Shares))
	for i, s := range req.Shares {
		shares[i] = &zcashv1.SignatureShare{MemberId: s.MemberID, Data: s.Data}
	}
	return &zcashv1.AggregateAndBroadcastRequest{
		RequestId: req.RequestID,
		FundId:    req.FundID,
		PackageId: req.PackageID,
		Shares:    shares,
	}
}

// failureReasonFromProto не знает причину: отдаёт unknown:<n>, чтобы потребитель не принял её за известную.
func failureReasonFromProto(r zcashv1.TransactionFailureReason) domain.FailureReason {
	switch r {
	case zcashv1.TransactionFailureReason_TRANSACTION_FAILURE_REASON_REJECTED_BY_NETWORK:
		return domain.FailureRejected
	case zcashv1.TransactionFailureReason_TRANSACTION_FAILURE_REASON_EXPIRED:
		return domain.FailureExpired
	default:
		return domain.FailureReason("unknown:" + strconv.Itoa(int(r)))
	}
}

// eventFromProto переносит событие как есть, даже если его содержимое нарушает контракт
// (отрицательная сумма, пустой txid, неизвестный enum): такие события наблюдатель
// сам откладывает, а закрытие потока заставило бы его бесконечно переподключаться к тому же
// курсору. Ошибкой считается только событие без курсора: от него нельзя продолжить поток.
func eventFromProto(method string, ev *zcashv1.TransactionEvent) (domain.TransactionEvent, error) {
	if ev.GetCursor() == "" {
		return domain.TransactionEvent{}, protocolError(method, "event without cursor")
	}
	out := domain.TransactionEvent{
		Cursor:        ev.GetCursor(),
		FundID:        ev.GetFundId(),
		TxID:          ev.GetTxid(),
		OutputIndex:   ev.GetOutputIndex(),
		Address:       ev.GetAddress(),
		Amount:        domain.Zatoshi(ev.GetAmountZat()),
		Fee:           domain.Zatoshi(ev.GetFeeZat()),
		Confirmations: clampCount(ev.GetConfirmations()),
	}
	switch kind := ev.GetKind(); kind {
	case zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_DETECTED:
		out.Kind = domain.EventDepositDetected
	case zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_DEPOSIT_CONFIRMED:
		out.Kind = domain.EventDepositConfirmed
	case zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_CONFIRMED:
		out.Kind = domain.EventTxConfirmed
	case zcashv1.TransactionEventKind_TRANSACTION_EVENT_KIND_TX_FAILED:
		out.Kind = domain.EventTxFailed
		out.FailureReason = failureReasonFromProto(ev.GetFailureReason())
	default:
		out.Kind = domain.EventKind("unknown:" + strconv.Itoa(int(kind)))
	}
	return out, nil
}
