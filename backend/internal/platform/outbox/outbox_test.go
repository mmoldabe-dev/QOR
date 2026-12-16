package outbox_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type collector struct {
	mu     sync.Mutex
	events []outbox.Event
}

func (c *collector) Deliver(_ context.Context, e outbox.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, e)
}

func setup(t *testing.T) (*outbox.Store, *db.DB, uuid.UUID) {
	t.Helper()
	database := db.New(pgtest.New(t))
	var owner, fundID uuid.UUID
	if err := database.Pool().QueryRow(ctx, `INSERT INTO users (email, name, password_hash) VALUES ('o@x.test','o','h') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := database.Pool().QueryRow(ctx, `INSERT INTO funds (name, type, threshold, created_by) VALUES ('f','permanent',2,$1) RETURNING id`, owner).Scan(&fundID); err != nil {
		t.Fatal(err)
	}
	return outbox.NewStore(database), database, fundID
}

func TestRelayDeliversOnceInOrder(t *testing.T) {
	store, _, fundID := setup(t)
	for _, kind := range []string{"a.one", "a.two", "a.three"} {
		if err := store.Publish(ctx, fundID, kind, map[string]string{"k": kind}, nil); err != nil {
			t.Fatal(err)
		}
	}
	target := &collector{}
	n, err := store.Relay(ctx, 2, target)
	if err != nil || n != 2 {
		t.Fatalf("first relay: %d, %v", n, err)
	}
	if n, err = store.Relay(ctx, 10, target); err != nil || n != 1 {
		t.Fatalf("second relay: %d, %v", n, err)
	}
	if n, _ = store.Relay(ctx, 10, target); n != 0 {
		t.Errorf("third relay delivered %d, want 0", n)
	}
	var got []string
	for _, e := range target.events {
		got = append(got, e.Type)
	}
	if len(got) != 3 || got[0] != "a.one" || got[1] != "a.two" || got[2] != "a.three" {
		t.Errorf("delivered %v, want order a.one a.two a.three", got)
	}
}

func TestRolledBackTransactionPublishesNothing(t *testing.T) {
	store, database, fundID := setup(t)
	boom := errors.New("boom")
	err := database.Do(ctx, func(ctx context.Context) error {
		if err := store.Publish(ctx, fundID, "x.event", nil, nil); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	target := &collector{}
	if n, _ := store.Relay(ctx, 10, target); n != 0 {
		t.Errorf("event of a rolled back transaction was delivered (%d)", n)
	}
}

func TestParallelRelaysDoNotDuplicate(t *testing.T) {
	store, _, fundID := setup(t)
	const total = 40
	for range total {
		if err := store.Publish(ctx, fundID, "x.event", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	target := &collector{}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				n, err := store.Relay(ctx, 5, target)
				if err != nil {
					t.Error(err)
					return
				}
				if n == 0 {
					return
				}
			}
		}()
	}
	wg.Wait()
	seen := map[uuid.UUID]bool{}
	for _, e := range target.events {
		if seen[e.ID] {
			t.Errorf("event %s delivered twice", e.ID)
		}
		seen[e.ID] = true
	}
	if len(seen) != total {
		t.Errorf("delivered %d events, want %d", len(seen), total)
	}
}
