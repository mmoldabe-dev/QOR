package apiserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mmoldabe-dev/QOR/backend/internal/apiserver/httpapi"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	proposals "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/adapters/coingecko"
	ratesapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/app"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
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
	provider, closeProvider, err := newPaymentProvider(cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeProvider(); err != nil {
			logger.Error("close payment provider", "error", err)
		}
	}()
	svc, err := services.NewServices(pool, identityapp.DefaultArgon2, []byte(cfg.SecretKey), provider)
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
	proposalTx := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "proposal_transitions_total", Help: "Proposal status transitions, by new status.",
	}, []string{"status"})
	if err := registry.Register(proposalTx); err != nil {
		return fmt.Errorf("register proposal metrics: %w", err)
	}
	svc.Proposals.OnTransition = func(status proposals.Status) { proposalTx.WithLabelValues(string(status)).Inc() }
	signingStuck := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "signing_sessions_stuck", Help: "Signing sessions that need manual attention.",
	})
	if err := registry.Register(signingStuck); err != nil {
		return fmt.Errorf("register signing metrics: %w", err)
	}
	svc.Signing.OnStuck = func(n int) { signingStuck.Set(float64(n)) }
	chatMessages := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "chat_messages_total", Help: "Chat messages posted.",
	})
	if err := registry.Register(chatMessages); err != nil {
		return fmt.Errorf("register chat metrics: %w", err)
	}
	svc.Chat.OnPosted = chatMessages.Inc
	if err := wireWalletMetrics(svc, registry, logger); err != nil {
		return err
	}

	hub, err := wshub.New(logger, registry)
	if err != nil {
		return fmt.Errorf("create websocket hub: %w", err)
	}
	jobClient, err := jobs.New(jobs.Deps{
		Pool: pool, Logger: logger, Outbox: svc.Outbox, Target: hub, PurgeSessions: svc.Identity.PurgeSessions,
		MaintainProposals: func(ctx context.Context) error {
			return errors.Join(svc.Proposals.ExpireDue(ctx), svc.Proposals.RetryInsufficient(ctx), svc.Keygen.Maintain(ctx), svc.Closing.StartDue(ctx))
		},
		MaintainSigning:  svc.Signing.Process,
		ReconcileWallets: svc.Wallet.Reconcile,
		FireReminders: func(ctx context.Context) error {
			_, err := svc.Calendar.FireDue(ctx)
			return err
		},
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
	defer startWatcher(ctx, svc)()

	rates, err := ratesapp.New(ratesapp.Options{
		Source:   coingecko.New(coingecko.DefaultURL, &http.Client{Timeout: ratesapp.FetchTimeout}),
		Fallback: cfg.ZecKztFallbackRate,
		Logger:   logger,
	})
	if err != nil {
		return fmt.Errorf("build rates service (ZEC_KZT_FALLBACK_RATE): %w", err)
	}
	api := httpapi.New(httpapi.Options{Services: svc, Hub: hub, Rates: rates, Logger: logger, Origin: cfg.AppOrigin})
	mount := api.Mount
	if fake, ok := provider.(*walletfake.Provider); ok && cfg.AppEnv == "local" {
		mount = func(r chi.Router) { api.Mount(r); devMount(fake)(r) }
	}
	handler, err := platform.NewHTTPHandler(logger, pool.Ping, platform.Options{Registry: registry, Mount: mount})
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
