package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
)

func (r *Repository) OpenDeadlines(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]app.Deadline, error) {
	rows, err := r.q(ctx).ListOpenDeadlines(ctx, sqlcgen.ListOpenDeadlinesParams{FundID: fundID, FromAt: from, ToAt: to})
	if err != nil {
		return nil, fmt.Errorf("list open proposal deadlines: %w", err)
	}
	out := make([]app.Deadline, len(rows))
	for i, row := range rows {
		out[i] = app.Deadline{ProposalID: row.ID, Purpose: row.Purpose, ExpiresAt: row.ExpiresAt}
	}
	return out, nil
}
