package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Bucket это размер периода аналитики. Границы по UTC: день, неделя ISO с понедельника, календарный месяц.
type Bucket string

const (
	BucketDay   Bucket = "day"
	BucketWeek  Bucket = "week"
	BucketMonth Bucket = "month"
)

var (
	ErrInvalidBucket = errors.New("invalid analytics bucket")
	ErrInvalidRange  = errors.New("analytics range must be non-empty")
)

// SeriesRow это суммы проводок за период, как их отдаёт хранилище; пустые периоды в нём отсутствуют.
type SeriesRow struct {
	Start                          time.Time
	InflowZat, OutflowZat, FeesZat int64
	// DeltaZat это изменение денег фонда (свободные, резерв, копилки, гарантии).
	DeltaZat int64
}

// Period это итоги периода. BalanceZat это деньги фонда на конец периода (либо на to для последнего).
type Period struct {
	Start                                      time.Time
	InflowZat, OutflowZat, FeesZat, BalanceZat int64
}

type AnalyticsRepository interface {
	// FundTotalBefore возвращает деньги фонда по проводкам, созданным строго раньше before.
	FundTotalBefore(ctx context.Context, fundID uuid.UUID, before time.Time) (int64, error)
	// SeriesRows возвращает непустые периоды проводок из [from, to) по возрастанию начала.
	SeriesRows(ctx context.Context, fundID uuid.UUID, from, to time.Time, bucket Bucket) ([]SeriesRow, error)
}

// Analytics читает учёт для отчётов и ничего не меняет.
type Analytics struct{ repo AnalyticsRepository }

func NewAnalytics(repo AnalyticsRepository) *Analytics { return &Analytics{repo: repo} }

// Series возвращает все периоды, пересекающие [from, to), включая пустые. Суммы считаются только внутри
// [from, to), поэтому остаток периода равен остатку предыдущего плюс его поток, а остаток до from
// входит в первый период.
func (a *Analytics) Series(ctx context.Context, fundID uuid.UUID, from, to time.Time, bucket Bucket) ([]Period, error) {
	if !from.Before(to) {
		return nil, ErrInvalidRange
	}
	first := BucketStart(from, bucket)
	if first.IsZero() {
		return nil, ErrInvalidBucket
	}
	balance, err := a.repo.FundTotalBefore(ctx, fundID, from)
	if err != nil {
		return nil, err
	}
	rows, err := a.repo.SeriesRows(ctx, fundID, from, to, bucket)
	if err != nil {
		return nil, err
	}
	byStart := make(map[time.Time]SeriesRow, len(rows))
	for _, row := range rows {
		byStart[row.Start.UTC()] = row
	}
	var out []Period
	for start := first; start.Before(to); start = nextBucket(start, bucket) {
		row := byStart[start]
		balance += row.DeltaZat
		out = append(out, Period{Start: start, InflowZat: row.InflowZat, OutflowZat: row.OutflowZat, FeesZat: row.FeesZat, BalanceZat: balance})
	}
	return out, nil
}

// BucketStart возвращает начало периода, в который попадает t (UTC), либо нулевое время для неизвестного размера.
func BucketStart(t time.Time, bucket Bucket) time.Time {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	switch bucket {
	case BucketDay:
		return day
	case BucketWeek:
		// Weekday: воскресенье 0, поэтому понедельник отстоит на (weekday+6)%7 дней.
		return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
	case BucketMonth:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return time.Time{}
}

func nextBucket(start time.Time, bucket Bucket) time.Time {
	switch bucket {
	case BucketWeek:
		return start.AddDate(0, 0, 7)
	case BucketMonth:
		return start.AddDate(0, 1, 0)
	}
	return start.AddDate(0, 0, 1)
}
