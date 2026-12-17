package grpc

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"time"

	grpclib "google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
)

// TLS описывает защиту канала до zcash-svc. Без Enabled канал открытый:
// это допустимо только при локальной разработке, проверка лежит в конфиге.
type TLS struct {
	Enabled bool
	// CAFile это PEM с корневым сертификатом сервиса; пусто: системное хранилище.
	CAFile string
}

// Dial создаёт ленивое соединение: ошибка недоступности сервиса проявится на первом вызове.
func Dial(addr string, security TLS) (*grpclib.ClientConn, error) {
	creds, err := transportCredentials(security)
	if err != nil {
		return nil, err
	}
	conn, err := grpclib.NewClient(addr,
		grpclib.WithTransportCredentials(creds),
		// Без keepalive оборванный TCP оставил бы WatchTransactions висеть молча.
		grpclib.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                5 * time.Minute,
			Timeout:             20 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("create zcash-svc client: %w", err)
	}
	return conn, nil
}

func transportCredentials(security TLS) (credentials.TransportCredentials, error) {
	if !security.Enabled {
		if security.CAFile != "" {
			return nil, errors.New("zcash-svc CA file is set but TLS is disabled")
		}
		return insecure.NewCredentials(), nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if security.CAFile != "" {
		pem, err := os.ReadFile(security.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read zcash-svc CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("zcash-svc CA file contains no valid PEM certificates")
		}
		cfg.RootCAs = pool
	}
	return credentials.NewTLS(cfg), nil
}
