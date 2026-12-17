package apiserver

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

// wireWalletMetrics регистрирует метрики кошелька и подключает их к наблюдателю и сверке.
func wireWalletMetrics(svc *services.Services, registry *prometheus.Registry, logger *slog.Logger) error {
	events := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "wallet_events_total", Help: "Blockchain events applied by the wallet watcher, by kind.",
	}, []string{"kind"})
	parked := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "wallet_events_parked_total", Help: "Blockchain events that cannot be applied and were set aside for review, by kind and error code.",
	}, []string{"kind", "code"})
	streamErrors := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "wallet_watcher_errors_total", Help: "Transaction stream failures and disconnects.",
	})
	mismatch := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "ledger_chain_mismatch_zat", Help: "Distance between ledger and blockchain balances beyond the in-flight tolerance, per fund (0 when they agree).",
	}, []string{"fund_id"})
	for _, collector := range []prometheus.Collector{events, parked, streamErrors, mismatch} {
		if err := registry.Register(collector); err != nil {
			return fmt.Errorf("register wallet metrics: %w", err)
		}
	}
	svc.Watcher.Logger, svc.Wallet.Logger = logger, logger
	svc.Watcher.OnProcessed = func(kind walletdomain.EventKind) { events.WithLabelValues(string(kind)).Inc() }
	svc.Watcher.OnParked = func(kind walletdomain.EventKind, code string) { parked.WithLabelValues(string(kind), code).Inc() }
	svc.Watcher.OnError = streamErrors.Inc
	svc.Wallet.OnReconciled = func(fundID uuid.UUID, diffZat int64) { mismatch.WithLabelValues(fundID.String()).Set(float64(diffZat)) }
	return nil
}

// startWatcher запускает наблюдателя; возвращённая функция останавливает его и ждёт выхода.
func startWatcher(ctx context.Context, svc *services.Services) (stop func()) {
	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Watcher.Run(watchCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}
