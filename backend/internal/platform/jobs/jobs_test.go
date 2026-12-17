package jobs_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/jobs"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

type counter struct{ n atomic.Int64 }

func (c *counter) Deliver(context.Context, outbox.Event) { c.n.Add(1) }

func TestRiverRelaysOutboxAndPurgesSessions(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.New(t)
	database := db.New(pool)
	var owner, fundID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, name, password_hash) VALUES ('o@x.test','o','h') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO funds (name, type, threshold, created_by) VALUES ('f','permanent',2,$1) RETURNING id`, owner).Scan(&fundID); err != nil {
		t.Fatal(err)
	}
	store := outbox.NewStore(database)
	for range 3 {
		if err := store.Publish(ctx, fundID, "x.event", nil, nil); err != nil {
			t.Fatal(err)
		}
	}

	var delivered counter
	var purged atomic.Int64
	client, err := jobs.New(jobs.Deps{
		Pool: pool, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Outbox: store, Target: &delivered,
		PurgeSessions: func(context.Context) error { purged.Add(1); return nil }, MaintainProposals: func(context.Context) error { return nil },
		MaintainSigning: func(context.Context) error { return nil }, RelayInterval: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := client.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for (delivered.n.Load() < 3 || purged.Load() < 1) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if delivered.n.Load() != 3 || purged.Load() < 1 {
		t.Errorf("delivered %d events, purge ran %d times; want 3 and at least 1", delivered.n.Load(), purged.Load())
	}
}
