package coingecko_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/adapters/coingecko"
)

func fetch(t *testing.T, handler http.HandlerFunc) (string, error) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return coingecko.New(srv.URL, srv.Client()).Fetch(context.Background())
}

func body(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(s)) }
}

func TestFetchParsesNumberWithoutFloat(t *testing.T) {
	// 18250.123456789 в float64 стало бы 18250.123456789001...; число остаётся строкой.
	got, err := fetch(t, body(`{"zcash":{"kzt":18250.123456789}}`))
	if err != nil || got != "18250.12345679" {
		t.Fatalf("Fetch = %q, %v", got, err)
	}
}

func TestFetchRejectsBadResponses(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"status 500":   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"status 429":   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
		"not json":     body(`<html>`),
		"missing key":  body(`{"zcash":{"usd":1}}`),
		"string value": body(`{"zcash":{"kzt":"abc"}}`),
		"zero":         body(`{"zcash":{"kzt":0}}`),
		"negative":     body(`{"zcash":{"kzt":-1}}`),
		"huge":         body(`{"zcash":{"kzt":1e30}}`),
		"oversized":    body(`{"zcash":{"kzt":1},"pad":"` + strings.Repeat("a", 8<<10) + `"}`),
	}
	for name, h := range cases {
		if got, err := fetch(t, h); err == nil {
			t.Errorf("%s: Fetch = %q, want error", name, got)
		}
	}
}

func TestFetchHonorsContextDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := coingecko.New(srv.URL, srv.Client()).Fetch(ctx); err == nil {
		t.Fatal("Fetch succeeded despite deadline")
	}
}
