// Package postgres хранит разделённые расходы и расчёты долгов в PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

type Repository struct{ db *db.DB }

func NewRepository(database *db.DB) *Repository { return &Repository{db: database} }

var _ app.Repository = (*Repository)(nil)

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(r.db.Q(ctx)) }

func (r *Repository) LockDebts(ctx context.Context, fundID uuid.UUID) error {
	if err := r.q(ctx).LockFundDebts(ctx, fundID.String()); err != nil {
		return fmt.Errorf("lock fund debts: %w", err)
	}
	return nil
}

// InsertSplit вызывается внутри транзакции: расход и доли пишутся вместе.
func (r *Repository) InsertSplit(ctx context.Context, split domain.Split) (domain.Split, error) {
	q := r.q(ctx)
	row, err := q.InsertSplit(ctx, sqlcgen.InsertSplitParams{
		FundID: split.FundID, Title: split.Title, TotalZat: split.TotalZat,
		PaidByMemberID: split.PaidByMemberID, CreatedByMemberID: split.CreatedByMemberID,
	})
	if err != nil {
		return domain.Split{}, fmt.Errorf("insert split: %w", err)
	}
	for i, share := range split.Shares {
		err := q.InsertSplitShare(ctx, sqlcgen.InsertSplitShareParams{SplitID: row.ID, MemberID: share.MemberID, ShareZat: share.ShareZat, Ord: int16(i)})
		if err != nil {
			return domain.Split{}, fmt.Errorf("insert split share: %w", err)
		}
	}
	return toSplit(row, split.Shares), nil
}

func (r *Repository) List(ctx context.Context, fundID uuid.UUID, after *app.Cursor, limit int32) ([]domain.Split, error) {
	q := r.q(ctx)
	params := sqlcgen.ListSplitsParams{FundID: fundID, PageSize: limit}
	if after != nil {
		params.AfterCreatedAt = &after.At
		params.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := q.ListSplits(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list splits: %w", err)
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	shareRows, err := q.ListSplitShares(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list split shares: %w", err)
	}
	shares := make(map[uuid.UUID][]domain.Share, len(rows))
	for _, sh := range shareRows {
		shares[sh.SplitID] = append(shares[sh.SplitID], domain.Share{MemberID: sh.MemberID, ShareZat: sh.ShareZat})
	}
	out := make([]domain.Split, len(rows))
	for i, row := range rows {
		out[i] = toSplit(row, shares[row.ID])
	}
	return out, nil
}

func (r *Repository) Balances(ctx context.Context, fundID uuid.UUID) ([]domain.Balance, error) {
	rows, err := r.q(ctx).ListDebtBalances(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("list debt balances: %w", err)
	}
	out := make([]domain.Balance, len(rows))
	for i, row := range rows {
		out[i] = domain.Balance{MemberID: row.MemberID, NetZat: row.NetZat}
	}
	return out, nil
}

func (r *Repository) InsertSettlement(ctx context.Context, s domain.Settlement) (domain.Settlement, error) {
	row, err := r.q(ctx).InsertDebtSettlement(ctx, sqlcgen.InsertDebtSettlementParams{
		FundID: s.FundID, FromMemberID: s.FromMemberID, ToMemberID: s.ToMemberID, AmountZat: s.AmountZat,
	})
	if err != nil {
		return domain.Settlement{}, fmt.Errorf("insert debt settlement: %w", err)
	}
	return domain.Settlement{ID: row.ID, FundID: row.FundID, FromMemberID: row.FromMemberID, ToMemberID: row.ToMemberID, AmountZat: row.AmountZat, CreatedAt: row.CreatedAt}, nil
}

func toSplit(row sqlcgen.Split, shares []domain.Share) domain.Split {
	return domain.Split{
		ID: row.ID, FundID: row.FundID, Title: row.Title, TotalZat: row.TotalZat, PaidByMemberID: row.PaidByMemberID,
		CreatedByMemberID: row.CreatedByMemberID, Shares: shares, CreatedAt: row.CreatedAt,
	}
}
