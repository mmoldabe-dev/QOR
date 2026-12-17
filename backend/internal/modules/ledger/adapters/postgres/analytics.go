package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
)

var _ app.AnalyticsRepository = (*Repository)(nil)

func (r *Repository) FundTotalBefore(ctx context.Context, fundID uuid.UUID, before time.Time) (int64, error) {
	total, err := r.q(ctx).AnalyticsFundTotalBefore(ctx, sqlcgen.AnalyticsFundTotalBeforeParams{FundID: fundID, BeforeAt: before})
	if err != nil {
		return 0, fmt.Errorf("analytics fund total: %w", err)
	}
	return total, nil
}

func (r *Repository) SeriesRows(ctx context.Context, fundID uuid.UUID, from, to time.Time, bucket app.Bucket) ([]app.SeriesRow, error) {
	rows, err := r.q(ctx).AnalyticsSeries(ctx, sqlcgen.AnalyticsSeriesParams{Bucket: string(bucket), FundID: fundID, FromAt: from, ToAt: to})
	if err != nil {
		return nil, fmt.Errorf("analytics series: %w", err)
	}
	out := make([]app.SeriesRow, len(rows))
	for i, row := range rows {
		out[i] = app.SeriesRow{Start: row.PeriodStart, InflowZat: row.InflowZat, OutflowZat: row.OutflowZat, FeesZat: row.FeesZat, DeltaZat: row.DeltaZat}
	}
	return out, nil
}
