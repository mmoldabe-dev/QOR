package platform

import (
	"bytes"
	"context"
	"errors"
	"github.com/prometheus/client_golang/prometheus"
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
			}, Options{})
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

func TestRequestLogHidesQueryAndKeepsRoute(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	handler, err := NewHTTPHandler(logger, func(context.Context) error { return nil }, Options{})
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz?token=secret-token", nil))

	out := logs.String()
	if strings.Contains(out, "secret-token") {
		t.Errorf("request log leaks query: %s", out)
	}
	for _, want := range []string{`"route":"/healthz"`, `"status":200`, `"request_id":"` + recorder.Header().Get("X-Request-ID") + `"`} {
		if !strings.Contains(out, want) {
			t.Errorf("request log has no %s: %s", want, out)
		}
	}
}

func TestUnknownRouteAndWrongMethod(t *testing.T) {
	handler, err := NewHTTPHandler(slog.New(slog.NewJSONHandler(io.Discard, nil)), func(context.Context) error { return nil }, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/nope", http.StatusNotFound},
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(test.method, test.path, nil))
		if recorder.Code != test.want {
			t.Errorf("%s %s = %d, want %d", test.method, test.path, recorder.Code, test.want)
		}
	}
}

func TestHTTPMetrics(t *testing.T) {
	handler, err := NewHTTPHandler(slog.New(slog.NewJSONHandler(io.Discard, nil)), func(context.Context) error { return nil }, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/healthz", "/healthz", "/random/secret-token-1", "/random/secret-token-2"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	out := recorder.Body.String()

	for _, want := range []string{
		`http_requests_total{method="GET",route="/healthz",status="200"} 2`,
		`http_requests_total{method="GET",route="unmatched",status="404"} 2`,
		`http_request_duration_seconds_count{method="GET",route="/healthz"} 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics have no %q", want)
		}
	}
	if strings.Contains(out, "secret-token") {
		t.Error("metrics leak request path")
	}
}

func TestServerErrorsAreLoggedAtInfoLevel(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	panicking := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	metrics, err := newHTTPMetrics(prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	handler := observeRequests(panicking, logger, metrics)

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/boom", nil))
	if !strings.Contains(logs.String(), `"status":500`) {
		t.Errorf("5xx is not logged at INFO: %q", logs.String())
	}

	logs.Reset()
	ok := observeRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), logger, metrics)
	ok.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/fine", nil))
	if logs.Len() != 0 {
		t.Errorf("successful request is logged at INFO: %q", logs.String())
	}
}
