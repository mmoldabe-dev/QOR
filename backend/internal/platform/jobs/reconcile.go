package jobs

import (
	"context"
	"time"

	"github.com/riverqueue/river"
)

type ReconcileWalletsArgs struct{}

func (ReconcileWalletsArgs) Kind() string { return "reconcile_wallets" }

type ReconcileWalletsWorker struct {
	river.WorkerDefaults[ReconcileWalletsArgs]
	Reconcile func(ctx context.Context) error
}

// Work сверяет ledger с блокчейном по всем фондам: только метрика и лог, без исправлений.
func (w *ReconcileWalletsWorker) Work(ctx context.Context, _ *river.Job[ReconcileWalletsArgs]) error {
	return w.Reconcile(ctx)
}

const reconcileInterval = 5 * time.Minute
