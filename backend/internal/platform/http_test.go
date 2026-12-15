package platform

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOperationalEndpoints(t *testing.T) {
	for _, test := range []struct {
		name     string
		path     string
		dbErr    error
		wantCode int
		wantBody string
		wantPing bool
	}{
		{"liveness ignores database", "/healthz", errors.New("connection refused"), 200, "ok\n", false},
		{"ready", "/readyz", nil, 200, "ok\n", true},
		{"database unavailable", "/readyz", errors.New("connection refused"), 503, "database unavailable\n", true},
		{"metrics", "/metrics", nil, 200, "go_goroutines", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			pinged := false
			handler, err := NewHTTPHandler(slog.New(slog.NewJSONHandler(io.Discard, nil)), func(ctx context.Context) error {
				pinged = true
				if _, ok := ctx.Deadline(); !ok {
					t.Error("database readiness check has no deadline")
				}
				return test.dbErr
			})
			if err != nil {
				t.Fatal(err)
			}

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			if recorder.Code != test.wantCode {
				t.Errorf("status = %d, want %d", recorder.Code, test.wantCode)
			}
			if !strings.Contains(recorder.Body.String(), test.wantBody) {
				t.Errorf("response does not contain %q", test.wantBody)
			}
			if pinged != test.wantPing {
				t.Errorf("database ping = %t, want %t", pinged, test.wantPing)
			}
			if recorder.Header().Get("X-Request-ID") == "" {
				t.Error("response has no request ID")
			}
		})
	}
}
