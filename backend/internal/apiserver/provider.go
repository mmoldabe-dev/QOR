package apiserver

import (
	"errors"
	"fmt"
	"log/slog"

	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	walletgrpc "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/grpc"
	wallet "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/config"
)

// newPaymentProvider выбирает провайдера: zcash-svc при заданном адресе, иначе заглушка
// только для APP_ENV=local. Возвращённая функция закрывает соединение с сервисом.
func newPaymentProvider(cfg config.Config, logger *slog.Logger) (wallet.PaymentProvider, func() error, error) {
	if cfg.ZcashSvcAddr != "" {
		conn, err := walletgrpc.Dial(cfg.ZcashSvcAddr, walletgrpc.TLS{Enabled: cfg.ZcashSvcTLS, CAFile: cfg.ZcashSvcCAFile})
		if err != nil {
			return nil, nil, fmt.Errorf("connect zcash-svc: %w", err)
		}
		if !cfg.ZcashSvcTLS {
			logger.Warn("zcash-svc connection is not encrypted: allowed only with APP_ENV=local")
		}
		provider := walletgrpc.New(conn, walletgrpc.Options{
			Timeout:        cfg.ZcashSvcTimeout,
			SigningTimeout: cfg.ZcashSvcSigningTimeout,
			Logger:         logger,
		})
		return provider, conn.Close, nil
	}
	if cfg.AppEnv != "local" {
		return nil, nil, errors.New("payment provider is not configured: set ZCASH_SVC_ADDR or use APP_ENV=local")
	}
	logger.Warn("using FakePaymentProvider: no real Zcash network")
	return walletfake.New(), func() error { return nil }, nil
}
