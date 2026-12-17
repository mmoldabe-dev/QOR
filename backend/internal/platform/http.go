package platform

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Options задаёт то, что приложение добавляет к служебным маршрутам.
type Options struct {
	// Registry общий для всех модулей: метрики регистрируются в нём до создания обработчика.
	Registry *prometheus.Registry
	// Mount добавляет прикладные маршруты в роутер.
	Mount func(chi.Router)
}

// NewRegistry создаёт реестр метрик с метриками Go и процесса.
func NewRegistry() (*prometheus.Registry, error) {
	registry := prometheus.NewRegistry()
	if err := registry.Register(collectors.NewGoCollector()); err != nil {
		return nil, fmt.Errorf("register Go metrics: %w", err)
	}
	if err := registry.Register(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})); err != nil {
		return nil, fmt.Errorf("register process metrics: %w", err)
	}
	return registry, nil
}

func NewHTTPHandler(logger *slog.Logger, pingDB func(context.Context) error, opts Options) (http.Handler, error) {
	registry := opts.Registry
	if registry == nil {
		var err error
		if registry, err = NewRegistry(); err != nil {
			return nil, err
		}
	}
	metrics, err := newHTTPMetrics(registry)
	if err != nil {
		return nil, err
	}

	router := chi.NewRouter()
	router.Use(recordRoute)
	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeProbe(w, http.StatusOK, "ok\n")
	})
	router.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if err := pingDB(ctx); err != nil {
			writeProbe(w, http.StatusServiceUnavailable, "database unavailable\n")
			return
		}
		writeProbe(w, http.StatusOK, "ok\n")
	})
	router.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	if opts.Mount != nil {
		opts.Mount(router)
	}
	return observeRequests(router, logger, metrics), nil
}

func writeProbe(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

type httpMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newHTTPMetrics(registry prometheus.Registerer) (*httpMetrics, error) {
	m := &httpMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Number of HTTP requests by method, route pattern and status code.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request duration by method and route pattern.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
	}
	for _, c := range []prometheus.Collector{m.requests, m.duration} {
		if err := registry.Register(c); err != nil {
			return nil, fmt.Errorf("register HTTP metrics: %w", err)
		}
	}
	return m, nil
}

type routeKey struct{}

// routeHolder хранит шаблон маршрута: chi узнаёт его только после выбора обработчика.
type routeHolder struct{ pattern string }

// recordRoute запоминает шаблон маршрута для метрик. Для неизвестных путей он пустой, и метка
// общая "unmatched", чтобы клиент не мог раздуть число серий случайными URL.
func recordRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if holder, ok := r.Context().Value(routeKey{}).(*routeHolder); ok {
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				holder.pattern = rctx.RoutePattern()
			}
		}
	})
}

func routeLabel(holder *routeHolder) string {
	if holder.pattern == "" {
		return "unmatched"
	}
	return holder.pattern
}

func observeRequests(next http.Handler, logger *slog.Logger, metrics *httpMetrics) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := rand.Text()
		w.Header().Set("X-Request-ID", requestID)
		response := &loggedResponse{ResponseWriter: w}
		holder := &routeHolder{}
		next.ServeHTTP(response, r.WithContext(context.WithValue(r.Context(), routeKey{}, holder)))

		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		route := routeLabel(holder)
		metrics.requests.WithLabelValues(r.Method, route, strconv.Itoa(status)).Inc()
		metrics.duration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())

		// Путь и query могут содержать токены. В лог пишем только шаблон маршрута.
		// Успешные запросы видны на уровне DEBUG, ошибки сервера всегда.
		level := slog.LevelDebug
		if status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		logger.Log(r.Context(), level, "http request",
			"request_id", requestID,
			"route", route,
			"method", r.Method,
			"status", status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

type loggedResponse struct {
	http.ResponseWriter
	status int
}

func (w *loggedResponse) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *loggedResponse) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *loggedResponse) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
