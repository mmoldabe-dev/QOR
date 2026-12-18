package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type source struct {
	calls atomic.Int32
	fetch func(context.Context) (string, error)
}

func (s *source) Fetch(ctx context.Context) (string, error) {
	s.calls.Add(1)
	return s.fetch(ctx)
}

func newService(t *testing.T, src *source) (*app.Service, *clock) {
	t.Helper()
	clk := &clock{t: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	svc, err := app.New(app.Options{Source: src, Fallback: "20000.0", Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Now: clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	return svc, clk
}

func constant(value string) *source {
	return &source{fetch: func(context.Context) (string, error) { return value, nil }}
}

func TestLiveRateIsCachedForTTL(t *testing.T) {
	src := constant("18250.37")
	svc, clk := newService(t, src)
	started := clk.Now()

	clk.Advance(time.Second)
	got := svc.Get(context.Background())
	if got.Value != "18250.37" || got.Source != domain.SourceLive || !got.UpdatedAt.Equal(started.Add(time.Second)) {
		t.Fatalf("first = %+v", got)
	}
	clk.Advance(app.TTL - 2*time.Second)
	svc.Get(context.Background())
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("calls within TTL = %d, want 1", n)
	}
	clk.Advance(2 * time.Second)
	svc.Get(context.Background())
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls after TTL = %d, want 2", n)
	}
}

func TestFallbackWhenProviderFailsFromStart(t *testing.T) {
	src := &source{fetch: func(context.Context) (string, error) { return "", errors.New("status 500") }}
	svc, clk := newService(t, src)
	started := clk.Now()

	got := svc.Get(context.Background())
	if got.Value != "20000" || got.Source != domain.SourceFallback || !got.UpdatedAt.Equal(started) {
		t.Fatalf("rate = %+v", got)
	}
	// Сбой не повторяется на каждый запрос, но через RetryAfter провайдер опрашивается снова.
	svc.Get(context.Background())
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("calls during backoff = %d, want 1", n)
	}
	clk.Advance(app.RetryAfter)
	svc.Get(context.Background())
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls after backoff = %d, want 2", n)
	}
}

func TestStaleLiveRateServedWhenProviderFails(t *testing.T) {
	var fail atomic.Bool
	src := &source{fetch: func(context.Context) (string, error) {
		if fail.Load() {
			return "", errors.New("timeout")
		}
		return "18250.37", nil
	}}
	svc, clk := newService(t, src)
	fetchedAt := svc.Get(context.Background()).UpdatedAt

	fail.Store(true)
	clk.Advance(app.TTL)
	got := svc.Get(context.Background())
	if got.Value != "18250.37" || got.Source != domain.SourceLive || !got.UpdatedAt.Equal(fetchedAt) {
		t.Fatalf("stale rate = %+v", got)
	}

	fail.Store(false)
	clk.Advance(app.RetryAfter)
	src.fetch = func(context.Context) (string, error) { return "19000", nil }
	if got := svc.Get(context.Background()); got.Value != "19000" {
		t.Fatalf("recovered rate = %+v", got)
	}
}

func TestInvalidProviderPayloadFallsBack(t *testing.T) {
	// Адаптер отклоняет мусор ошибкой; сервис обязан превратить её в fallback, а не в 5xx.
	src := &source{fetch: func(context.Context) (string, error) { return "", domain.ErrInvalidRate }}
	svc, _ := newService(t, src)
	if got := svc.Get(context.Background()); got.Source != domain.SourceFallback || got.Value != "20000" {
		t.Fatalf("rate = %+v", got)
	}
}

func TestConcurrentRequestsShareOneFetch(t *testing.T) {
	release := make(chan struct{})
	src := &source{fetch: func(context.Context) (string, error) {
		<-release
		return "18250.37", nil
	}}
	svc, _ := newService(t, src)

	const clients = 20
	var wg sync.WaitGroup
	results := make([]domain.Rate, clients)
	for i := range clients {
		wg.Go(func() { results[i] = svc.Get(context.Background()) })
	}
	// Первый запрос уже внутри Fetch и ждёт; остальные присоединяются к нему.
	for src.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if n := src.calls.Load(); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}
	for i, r := range results {
		if r.Value != "18250.37" {
			t.Errorf("client %d got %+v", i, r)
		}
	}
}

func TestFetchSurvivesCallerCancellationAndIsBounded(t *testing.T) {
	src := &source{fetch: func(ctx context.Context) (string, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("fetch context has no deadline")
		}
		if ctx.Err() != nil {
			t.Error("fetch context cancelled with its caller")
		}
		return "18250.37", nil
	}}
	svc, _ := newService(t, src)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := svc.Get(ctx); got.Source != domain.SourceLive {
		t.Fatalf("rate = %+v", got)
	}
}

func TestInvalidFallbackRejected(t *testing.T) {
	for _, bad := range []string{"", "abc", "0", "-1"} {
		if _, err := app.New(app.Options{Source: constant("1"), Fallback: bad}); err == nil {
			t.Errorf("fallback %q accepted", bad)
		}
	}
}
