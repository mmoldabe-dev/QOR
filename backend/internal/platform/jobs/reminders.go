package jobs

import (
	"context"
	"time"

	"github.com/riverqueue/river"
)

type FireRemindersArgs struct{}

func (FireRemindersArgs) Kind() string { return "fire_reminders" }

type FireRemindersWorker struct {
	river.WorkerDefaults[FireRemindersArgs]
	Fire func(ctx context.Context) error
}

// Work рассылает наступившие напоминания календаря. Повтор безопасен: отправленные помечены.
func (w *FireRemindersWorker) Work(ctx context.Context, _ *river.Job[FireRemindersArgs]) error {
	return w.Fire(ctx)
}

const remindersInterval = time.Minute
