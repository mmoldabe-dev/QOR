// Package jobs запускает фоновые задания на river: рассылку событий из outbox и очистку сессий.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
)

const relayBatch = 100

type RelayArgs struct{}

func (RelayArgs) Kind() string { return "outbox_relay" }

type RelayWorker struct {
	river.WorkerDefaults[RelayArgs]
	Store  *outbox.Store
	Target outbox.Deliverer
}

// Work рассылает события пачками, пока они есть.
func (w *RelayWorker) Work(ctx context.Context, _ *river.Job[RelayArgs]) error {
	for {
		n, err := w.Store.Relay(ctx, relayBatch, w.Target)
		if err != nil {
			return fmt.Errorf("relay outbox: %w", err)
		}
		if n < relayBatch {
			return nil
		}
	}
}

type PurgeSessionsArgs struct{}

func (PurgeSessionsArgs) Kind() string { return "purge_sessions" }

type PurgeSessionsWorker struct {
	river.WorkerDefaults[PurgeSessionsArgs]
	Purge func(ctx context.Context) error
}

func (w *PurgeSessionsWorker) Work(ctx context.Context, _ *river.Job[PurgeSessionsArgs]) error {
	return w.Purge(ctx)
}

type MaintainProposalsArgs struct{}

func (MaintainProposalsArgs) Kind() string { return "maintain_proposals" }

type MaintainProposalsWorker struct {
	river.WorkerDefaults[MaintainProposalsArgs]
	Maintain func(ctx context.Context) error
}

// Work закрывает заявки с истёкшим сроком и повторяет резерв для ждавших денег.
func (w *MaintainProposalsWorker) Work(ctx context.Context, _ *river.Job[MaintainProposalsArgs]) error {
	return w.Maintain(ctx)
}

const proposalsInterval = 30 * time.Second

type Deps struct {
	Pool          *pgxpool.Pool
	Logger        *slog.Logger
	Outbox        *outbox.Store
	Target        outbox.Deliverer
	PurgeSessions func(ctx context.Context) error
	// MaintainProposals закрывает просроченные заявки и повторяет резерв.
	MaintainProposals func(ctx context.Context) error
	RelayInterval     time.Duration
}

// New создаёт клиент river. Таблицы river должны быть уже созданы миграцией.
func New(deps Deps) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &RelayWorker{Store: deps.Outbox, Target: deps.Target})
	river.AddWorker(workers, &PurgeSessionsWorker{Purge: deps.PurgeSessions})
	river.AddWorker(workers, &MaintainProposalsWorker{Maintain: deps.MaintainProposals})

	// river не принимает уникальность короче секунды, поэтому и интервал не короче.
	interval := max(deps.RelayInterval, time.Second)
	client, err := river.NewClient(riverpgxv5.New(deps.Pool), &river.Config{
		Logger:  deps.Logger,
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(interval),
				func() (river.JobArgs, *river.InsertOpts) {
					return RelayArgs{}, &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: interval}}
				}, &river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return PurgeSessionsArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(proposalsInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return MaintainProposalsArgs{}, &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: proposalsInterval}}
				}, &river.PeriodicJobOpts{RunOnStart: true}),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}
	return client, nil
}
