package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/postgres/sqlcgen"
)

func (r *Repository) MemberDepositsBetween(ctx context.Context, fundID uuid.UUID, from, to time.Time) (map[uuid.UUID]int64, error) {
	rows, err := r.q(ctx).SumMemberDepositsBetween(ctx, sqlcgen.SumMemberDepositsBetweenParams{FundID: fundID, FromAt: &from, ToAt: &to})
	if err != nil {
		return nil, fmt.Errorf("sum member deposits: %w", err)
	}
	out := make(map[uuid.UUID]int64, len(rows))
	for _, row := range rows {
		if row.MemberID.Valid {
			out[row.MemberID.UUID] = row.Total
		}
	}
	return out, nil
}
