package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mmoldabe-dev/QOR/backend/internal/apiserver/httpapi"
	ratesdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

type fixedRate ratesdomain.Rate

func (f fixedRate) Get(context.Context) ratesdomain.Rate { return ratesdomain.Rate(f) }

// Курс публичный: тест не требует базы и сессии.
func TestZecKztRateIsPublic(t *testing.T) {
	updated := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	api := httpapi.New(httpapi.Options{
		Services: &services.Services{},
		Rates:    fixedRate{Value: "18250.37", Source: ratesdomain.SourceLive, UpdatedAt: updated},
		Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
		Origin:   origin,
	})
	router := chi.NewRouter()
	api.Mount(router)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/rates/zec-kzt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("Cache-Control = %q", got)
	}
	var body struct {
		Rate      string    `json:"rate"`
		Source    string    `json:"source"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Rate != "18250.37" || body.Source != "live" || !body.UpdatedAt.Equal(updated) {
		t.Errorf("body = %+v", body)
	}
}
