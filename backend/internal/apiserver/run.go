package apiserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/mmoldabe-dev/QOR/backend/internal/apiserver/httpapi"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/config"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/jobs"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/migrate"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/postgres"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/wshub"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer pool.Close()

	if cfg.MigrateOnStart {
		if cfg.AppEnv != "local" {
			return errors.New("MIGRATE_ON_START is allowed only with APP_ENV=local")
		}
		if err := migrate.Up(ctx, pool); err != nil {
			return fmt.Errorf("apply migrations: %w", err)
		}
	}

	registry, err := platform.NewRegistry()
	if err != nil {
		return err
	}
	svc, err := services.NewServices(pool, identityapp.DefaultArgon2, []byte(cfg.SecretKey))
	if err != nil {
		return fmt.Errorf("build services: %w", err)
	}
	ledgerTx := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "ledger_transactions_total", Help: "Ledger transactions posted, by kind.",
	}, []string{"kind"})
	if err := registry.Register(ledgerTx); err != nil {
		return fmt.Errorf("register ledger metrics: %w", err)
	}
	svc.Ledger.OnPosted = func(kind string) { ledgerTx.WithLabelValues(kind).Inc() }

	hub, err := wshub.New(logger, registry)
	if err != nil {
		return fmt.Errorf("create websocket hub: %w", err)
	}
	jobClient, err := jobs.New(jobs.Deps{
		Pool: pool, Logger: logger, Outbox: svc.Outbox, Target: hub, PurgeSessions: svc.Identity.PurgeSessions,
	})
	if err != nil {
		return err
	}
	if err := jobClient.Start(ctx); err != nil {
		return fmt.Errorf("start background jobs: %w", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := jobClient.Stop(stopCtx); err != nil {
			logger.Error("stop background jobs", "error", err)
		}
	}()

	api := httpapi.New(httpapi.Options{Services: svc, Hub: hub, Logger: logger, Origin: cfg.AppOrigin})
	handler, err := platform.NewHTTPHandler(logger, pool.Ping, platform.Options{Registry: registry, Mount: api.Mount})
	if err != nil {
		return fmt.Errorf("build HTTP handler: %w", err)
	}
	server := &http.Server{
		Handler:           handler,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	var listenerConfig net.ListenConfig
	listener, err := listenerConfig.Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("listen HTTP: %w", err)
	}
	logger.Info("api listening", "addr", listener.Addr().String())

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	logger.Info("api shutting down")
	shutdownErr := shutdown(ctx, server)
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return errors.Join(shutdownErr, fmt.Errorf("serve HTTP: %w", err))
	}
	if shutdownErr != nil {
		return fmt.Errorf("shutdown HTTP: %w", shutdownErr)
	}
	logger.Info("api stopped")
	return nil
}

func shutdown(ctx context.Context, server *http.Server) error {

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return errors.Join(err, server.Close())
	}
	return nil
}
