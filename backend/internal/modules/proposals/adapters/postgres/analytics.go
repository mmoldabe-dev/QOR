package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
)

var _ app.RecipientsRepository = (*Repository)(nil)

func (r *Repository) TopRecipients(ctx context.Context, fundID uuid.UUID, from, to time.Time, limit int32) ([]app.Recipient, error) {
	rows, err := r.q(ctx).TopRecipientsBetween(ctx, sqlcgen.TopRecipientsBetweenParams{FundID: fundID, FromAt: from, ToAt: to, MaxRows: limit})
	if err != nil {
		return nil, fmt.Errorf("top recipients: %w", err)
	}
	out := make([]app.Recipient, len(rows))
	for i, row := range rows {
		out[i] = app.Recipient{Address: row.Recipient, TotalZat: row.TotalZat, Count: int(row.Cnt)}
	}
	return out, nil
}
