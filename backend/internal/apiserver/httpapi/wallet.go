package httpapi

import (
	"context"
	"strconv"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func zat(value int64) api.Zatoshi { return strconv.FormatInt(value, 10) }

func (s *Server) GetFundBalance(ctx context.Context, request api.GetFundBalanceRequestObject) (api.GetFundBalanceResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	b, err := s.svc.Wallet.Balance(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	return api.GetFundBalance200JSONResponse(api.Balance{
		AvailableZat: zat(b.AvailableZat), PotsZat: zat(b.PotsZat), OutgoingHoldZat: zat(b.OutgoingHoldZat),
		GuaranteeHoldZat: zat(b.GuaranteeHoldZat), PendingIncomingZat: zat(b.PendingIncomingZat),
	}), nil
}

func (s *Server) GetDepositAddress(ctx context.Context, request api.GetDepositAddressRequestObject) (api.GetDepositAddressResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	address, err := s.svc.Wallet.DepositAddress(ctx, id, request.FundId)
	if err != nil {
		return nil, err
	}
	return api.GetDepositAddress200JSONResponse(api.DepositAddress{Network: api.DepositAddressNetworkTestnet, Address: address}), nil
}

func toChainTransaction(t walletapp.Transaction) api.ChainTransaction {
	out := api.ChainTransaction{
		Txid: t.TxID, Direction: api.ChainTransactionDirection(t.Direction), AmountZat: zat(t.AmountZat),
		Confirmations: t.Confirmations, Status: api.ChainTransactionStatus(t.Status), DetectedAt: t.DetectedAt,
	}
	if t.Direction == walletapp.DirectionOutgoing {
		fee := zat(t.FeeZat)
		out.FeeZat = &fee
	}
	if t.MyDepositZat > 0 {
		mine := zat(t.MyDepositZat)
		out.MyDepositZat = &mine
	}
	return out
}

func (s *Server) ListFundTransactions(ctx context.Context, request api.ListFundTransactionsRequestObject) (api.ListFundTransactionsResponseObject, error) {
	id, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	var after *walletapp.Cursor
	if request.Params.Cursor != nil {
		decoded, err := pagination.DecodeText(*request.Params.Cursor)
		if err != nil {
			return nil, err
		}
		if decoded != nil {
			after = &walletapp.Cursor{At: decoded.At, TxID: decoded.Key}
		}
	}
	page, err := s.svc.Wallet.Transactions(ctx, id, request.FundId, after, pagination.Limit(request.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.TransactionPage{Items: make([]api.ChainTransaction, 0, len(page.Items))}
	for _, t := range page.Items {
		out.Items = append(out.Items, toChainTransaction(t))
	}
	if page.NextCursor != nil {
		next := pagination.TextCursor{At: page.NextCursor.At, Key: page.NextCursor.TxID}.Encode()
		out.NextCursor = &next
	}
	return api.ListFundTransactions200JSONResponse(out), nil
}
