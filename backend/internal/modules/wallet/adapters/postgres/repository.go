// Package postgres хранит кошельки фондов, адреса, операции цепочки и позицию потока в PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) Wallet(ctx context.Context, fundID uuid.UUID) (*app.Wallet, error) {
	row, err := r.q(ctx).GetWallet(ctx, fundID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get wallet: %w", err)
	}
	return &app.Wallet{FundID: row.FundID, Address: row.Address, UFVK: row.Ufvk, BirthdayHeight: uint32(row.BirthdayHeight), PackageHash: row.GroupPackageHash}, nil
}

func (r *Repository) InsertWallet(ctx context.Context, w app.Wallet) (bool, error) {
	n, err := r.q(ctx).InsertWallet(ctx, sqlcgen.InsertWalletParams{
		FundID: w.FundID, Address: w.Address, Ufvk: w.UFVK, BirthdayHeight: int64(w.BirthdayHeight), GroupPackageHash: w.PackageHash,
	})
	if err != nil {
		return false, fmt.Errorf("insert wallet: %w", err)
	}
	return n > 0, nil
}

func (r *Repository) WalletFunds(ctx context.Context) ([]uuid.UUID, error) {
	ids, err := r.q(ctx).ListWalletFunds(ctx)
	if err != nil {
		return nil, fmt.Errorf("list wallet funds: %w", err)
	}
	return ids, nil
}

func (r *Repository) MemberAddress(ctx context.Context, fundID, memberID uuid.UUID) (string, error) {
	address, err := r.q(ctx).GetMemberAddress(ctx, sqlcgen.GetMemberAddressParams{FundID: fundID, MemberID: memberID})
	if db.IsNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get member address: %w", err)
	}
	return address, nil
}

func (r *Repository) InsertMemberAddress(ctx context.Context, fundID, memberID uuid.UUID, address string) error {
	if err := r.q(ctx).InsertMemberAddress(ctx, sqlcgen.InsertMemberAddressParams{FundID: fundID, MemberID: memberID, Address: address}); err != nil {
		return fmt.Errorf("insert member address: %w", err)
	}
	return nil
}

func (r *Repository) MemberByAddress(ctx context.Context, fundID uuid.UUID, address string) (*uuid.UUID, error) {
	id, err := r.q(ctx).GetMemberByAddress(ctx, sqlcgen.GetMemberByAddressParams{FundID: fundID, Address: address})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get member by address: %w", err)
	}
	return &id, nil
}

func (r *Repository) PendingIncoming(ctx context.Context, fundID uuid.UUID) (int64, error) {
	total, err := r.q(ctx).SumPendingIncoming(ctx, fundID)
	if err != nil {
		return 0, fmt.Errorf("sum pending incoming: %w", err)
	}
	return total, nil
}

func (r *Repository) ListTransactions(ctx context.Context, fundID, viewer uuid.UUID, after *app.Cursor, limit int32) ([]app.Transaction, error) {
	params := sqlcgen.ListTransactionsParams{FundID: fundID, MemberID: uuid.NullUUID{UUID: viewer, Valid: true}, PageSize: limit}
	if after != nil {
		params.AfterDetectedAt = &after.At
		params.AfterTxid = &after.TxID
	}
	rows, err := r.q(ctx).ListTransactions(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	out := make([]app.Transaction, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Transaction{
			TxID: row.Txid, Direction: row.Direction, AmountZat: row.AmountZat, FeeZat: row.FeeZat, Confirmations: row.Confirmations,
			Status: row.Status, DetectedAt: row.DetectedAt, MyDepositZat: row.MyDepositZat,
		})
	}
	return out, nil
}

func (r *Repository) ChainRow(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (*app.ChainRow, error) {
	row, err := r.q(ctx).GetChainTransaction(ctx, sqlcgen.GetChainTransactionParams{FundID: fundID, Txid: txid, OutputIndex: outputIndex})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get chain transaction: %w", err)
	}
	return &app.ChainRow{ID: row.ID, Status: row.Status, Confirmations: row.Confirmations}, nil
}

func (r *Repository) IncomingRow(ctx context.Context, fundID uuid.UUID, txid string, outputIndex int32) (*app.IncomingRow, error) {
	row, err := r.q(ctx).GetIncomingDeposit(ctx, sqlcgen.GetIncomingDepositParams{FundID: fundID, Txid: txid, OutputIndex: outputIndex})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get incoming deposit: %w", err)
	}
	out := app.IncomingRow{FundID: fundID, TxID: txid, OutputIndex: outputIndex, AmountZat: row.AmountZat, Status: row.Status}
	if row.MemberID.Valid {
		out.MemberID = &row.MemberID.UUID
	}
	return &out, nil
}

func (r *Repository) InsertIncoming(ctx context.Context, row app.IncomingRow) error {
	member := uuid.NullUUID{}
	if row.MemberID != nil {
		member = uuid.NullUUID{UUID: *row.MemberID, Valid: true}
	}
	err := r.q(ctx).InsertIncoming(ctx, sqlcgen.InsertIncomingParams{
		FundID: row.FundID, Txid: row.TxID, OutputIndex: row.OutputIndex, AmountZat: row.AmountZat, Address: &row.Address,
		MemberID: member, Status: row.Status, Confirmations: row.Confirmations,
	})
	if err != nil {
		return fmt.Errorf("insert incoming transaction: %w", err)
	}
	return nil
}

func (r *Repository) ConfirmIncoming(ctx context.Context, id, amountZat int64, confirmations int32) error {
	if err := r.q(ctx).ConfirmIncoming(ctx, sqlcgen.ConfirmIncomingParams{ID: id, AmountZat: amountZat, Confirmations: confirmations}); err != nil {
		return fmt.Errorf("confirm incoming transaction: %w", err)
	}
	return nil
}

func (r *Repository) SetConfirmations(ctx context.Context, id int64, confirmations int32) error {
	if err := r.q(ctx).SetConfirmations(ctx, sqlcgen.SetConfirmationsParams{ID: id, Confirmations: confirmations}); err != nil {
		return fmt.Errorf("set confirmations: %w", err)
	}
	return nil
}

func (r *Repository) UpsertOutgoing(ctx context.Context, row app.OutgoingRow) error {
	err := r.q(ctx).UpsertOutgoing(ctx, sqlcgen.UpsertOutgoingParams{
		FundID: row.FundID, Txid: row.TxID, OutputIndex: row.OutputIndex, AmountZat: row.AmountZat, FeeZat: row.FeeZat,
		Status: row.Status, Confirmations: row.Confirmations,
	})
	if err != nil {
		return fmt.Errorf("upsert outgoing transaction: %w", err)
	}
	return nil
}

func (r *Repository) Cursor(ctx context.Context, name string) (string, error) {
	cursor, err := r.q(ctx).GetWatcherCursor(ctx, name)
	if db.IsNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get watcher cursor: %w", err)
	}
	return cursor, nil
}

func (r *Repository) SaveCursor(ctx context.Context, name, cursor string) error {
	if err := r.q(ctx).SaveWatcherCursor(ctx, sqlcgen.SaveWatcherCursorParams{Name: name, Cursor: cursor}); err != nil {
		return fmt.Errorf("save watcher cursor: %w", err)
	}
	return nil
}

func (r *Repository) InsertParkedEvent(ctx context.Context, e app.ParkedEvent) error {
	err := r.q(ctx).InsertParkedEvent(ctx, sqlcgen.InsertParkedEventParams{
		Cursor: e.Cursor, FundID: e.FundID, Txid: e.TxID, Kind: e.Kind, ErrorCode: e.ErrorCode, Payload: e.Payload,
	})
	if err != nil {
		return fmt.Errorf("insert parked event: %w", err)
	}
	return nil
}
