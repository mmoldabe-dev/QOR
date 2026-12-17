package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestOpenInvalidURLDoesNotLeakIt(t *testing.T) {
	url := "postgres://user:secret-pass@host:notaport/db"
	_, err := Open(context.Background(), url, discardLogger())
	if err == nil {
		t.Fatal("Open() accepted invalid URL")
	}
	if strings.Contains(err.Error(), "secret-pass") {
		t.Errorf("error leaks password: %q", err)
	}
}

func TestWaitForConnectionSucceedsImmediately(t *testing.T) {
	calls := 0
	err := waitForConnection(context.Background(), func(context.Context) error {
		calls++
		return nil
	}, discardLogger())
	if err != nil || calls != 1 {
		t.Errorf("err = %v, calls = %d, want nil and 1", err, calls)
	}
}

func TestWaitForConnectionRetriesAndRecovers(t *testing.T) {
	calls := 0
	err := waitForConnection(context.Background(), func(context.Context) error {
		calls++
		if calls < 2 {
			return syscall.ECONNREFUSED
		}
		return nil
	}, discardLogger())
	if err != nil || calls != 2 {
		t.Errorf("err = %v, calls = %d, want nil and 2", err, calls)
	}
}

func TestWaitForConnectionStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := waitForConnection(ctx, func(context.Context) error {
		calls++
		cancel()
		return syscall.ECONNREFUSED
	}, discardLogger())

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1: no retries after cancel", calls)
	}
}

func TestWaitForConnectionGivesUpAfterMaxAttempts(t *testing.T) {
	if testing.Short() {
		t.Skip("занимает около 4 секунд из-за паузы между попытками")
	}
	calls := 0
	start := time.Now()
	err := waitForConnection(context.Background(), func(context.Context) error {
		calls++
		return syscall.ECONNREFUSED
	}, discardLogger())

	if err == nil || !strings.Contains(err.Error(), "connection_refused") {
		t.Errorf("err = %v, want connection_refused", err)
	}
	if calls != maxConnectAttempts {
		t.Errorf("calls = %d, want %d", calls, maxConnectAttempts)
	}
	if time.Since(start) < (maxConnectAttempts-1)*connectRetryDelay {
		t.Error("retries were made without delay")
	}
}

func TestConnectionFailureReason(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{"timeout", fmt.Errorf("ping: %w", context.DeadlineExceeded), "timeout"},
		{"refused", fmt.Errorf("dial: %w", syscall.ECONNREFUSED), "connection_refused"},
		{"sqlstate", &pgconn.PgError{Code: "28P01", Message: "password authentication failed for user x"}, "SQLSTATE 28P01"},
		{"other", errors.New("host=secret-host"), "connection_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := connectionFailureReason(test.err)
			if got != test.want {
				t.Errorf("reason = %q, want %q", got, test.want)
			}
		})
	}
}

func TestIsRetryable(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want bool
	}{
		{"refused", syscall.ECONNREFUSED, true},
		{"timeout", context.DeadlineExceeded, true},
		{"starting up", &pgconn.PgError{Code: "57P03"}, true},
		{"wrong password", &pgconn.PgError{Code: "28P01"}, false},
		{"no such database", &pgconn.PgError{Code: "3D000"}, false},
		{"permission", &pgconn.PgError{Code: "42501"}, false},
	} {
		if got := isRetryable(test.err); got != test.want {
			t.Errorf("%s: isRetryable = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestWaitForConnectionDoesNotRetryWrongPassword(t *testing.T) {
	calls := 0
	err := waitForConnection(context.Background(), func(context.Context) error {
		calls++
		return &pgconn.PgError{Code: "28P01", Message: "password authentication failed"}
	}, discardLogger())
	if err == nil || calls != 1 {
		t.Errorf("err = %v, calls = %d, want error after exactly 1 call", err, calls)
	}
}
