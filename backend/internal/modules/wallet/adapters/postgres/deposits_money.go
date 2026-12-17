package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

func (r *Repository) MemberDeposits(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]int64, error) {
	rows, err := r.q(ctx).SumMemberDeposits(ctx, fundID)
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
