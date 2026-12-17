package idempotency_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type result struct{ N int64 }

func setup(t *testing.T) (*idempotency.Store, uuid.UUID) {
	t.Helper()
	database := db.New(pgtest.New(t))
	var user uuid.UUID
	if err := database.Pool().QueryRow(ctx, `INSERT INTO users (email, name, password_hash) VALUES ('o@x.test','o','h') RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	return idempotency.NewStore(database), user
}

func TestConcurrentSameKeyRunsOnce(t *testing.T) {
	store, user := setup(t)
	var calls atomic.Int64
	run := func() (result, error) {
		return idempotency.Do(ctx, store, user, "op", "key-1", "body", nil, func(context.Context) (result, error) {
			return result{N: calls.Add(1)}, nil
		})
	}
	results := make([]result, 20)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := run()
			if err != nil {
				t.Error(err)
			}
			results[i] = r
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("operation ran %d times, want 1", calls.Load())
	}
	for _, r := range results {
		if r.N != 1 {
			t.Errorf("a replay returned %+v, want the first result", r)
		}
	}
}

func TestFailedOperationIsNotRemembered(t *testing.T) {
	store, user := setup(t)
	boom := errors.New("boom")
	_, err := idempotency.Do(ctx, store, user, "op", "key-2", "body", nil, func(context.Context) (result, error) { return result{}, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	got, err := idempotency.Do(ctx, store, user, "op", "key-2", "body", nil, func(context.Context) (result, error) { return result{N: 7}, nil })
	if err != nil || got.N != 7 {
		t.Errorf("retry after failure: %+v, %v", got, err)
	}
}

func TestKeyReuseAndValidation(t *testing.T) {
	store, user := setup(t)
	ok := func(context.Context) (result, error) { return result{N: 1}, nil }
	if _, err := idempotency.Do(ctx, store, user, "op", "key-3", "a", nil, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := idempotency.Do(ctx, store, user, "op", "key-3", "b", nil, ok); !errors.Is(err, idempotency.ErrKeyReused) {
		t.Errorf("different body: %v, want ErrKeyReused", err)
	}
	// Другая операция с тем же ключом независима.
	if _, err := idempotency.Do(ctx, store, user, "other", "key-3", "b", nil, ok); err != nil {
		t.Errorf("other operation: %v", err)
	}
	for _, bad := range []string{"", "has space", "ключ", string(make([]byte, 129))} {
		if _, err := idempotency.Do(ctx, store, user, "op", bad, "a", nil, ok); err == nil {
			t.Errorf("key %q was accepted", bad)
		}
	}
	forbidden := func(context.Context) error { return apperr.ErrForbidden }
	if _, err := idempotency.Do(ctx, store, user, "op", "key-3", "a", forbidden, ok); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("replay skipped the authorization check: %v", err)
	}
}
