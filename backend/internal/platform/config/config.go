package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPAddr    string
	DatabaseURL string
	LogFormat   string
	LogLevel    string
	AppEnv      string
	// AppOrigin это единственный разрешённый Origin браузерного клиента.
	AppOrigin string
	// SecretKey подписывает токены приглашений. Минимум 32 символа.
	SecretKey string
	// MigrateOnStart применяет миграции при старте. Только для локальной разработки.
	MigrateOnStart bool
	// ZcashSvcAddr это host:port gRPC-сервиса zcash-svc. Пусто: реальный провайдер выключен.
	ZcashSvcAddr string
	// ZcashSvcTLS включает TLS до zcash-svc; открытый канал допустим только при APP_ENV=local.
	ZcashSvcTLS bool
	// ZcashSvcCAFile это PEM с корневым сертификатом zcash-svc; пусто: системное хранилище.
	ZcashSvcCAFile string
	// ZcashSvcTimeout ограничивает одну попытку обычного вызова zcash-svc.
	ZcashSvcTimeout time.Duration
	// ZcashSvcSigningTimeout ограничивает одну попытку сборки пакета и отправки транзакции.
	ZcashSvcSigningTimeout time.Duration
	// ZecKztFallbackRate это курс тенге за 1 ZEC на случай, когда публичный провайдер курса недоступен.
	// Только для показа приблизительной суммы; формат проверяет сервис курса при старте.
	ZecKztFallbackRate string
}

const (
	defaultZcashSvcTimeout        = 15 * time.Second
	defaultZcashSvcSigningTimeout = 60 * time.Second
	defaultZecKztFallbackRate     = "200000"
)

func Load() (Config, error) {
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, errors.New("cannot load .env: check syntax and file permissions")
	}

	cfg := Config{
		HTTPAddr:       os.Getenv("HTTP_ADDR"),
		DatabaseURL:    strings.TrimSpace(os.Getenv("DATABASE_URL")),
		LogFormat:      os.Getenv("LOG_FORMAT"),
		LogLevel:       os.Getenv("LOG_LEVEL"),
		AppEnv:         os.Getenv("APP_ENV"),
		AppOrigin:      strings.TrimRight(strings.TrimSpace(os.Getenv("APP_ORIGIN")), "/"),
		SecretKey:      os.Getenv("SECRET_KEY"),
		MigrateOnStart: os.Getenv("MIGRATE_ON_START") == "true",

		ZecKztFallbackRate: strings.TrimSpace(os.Getenv("ZEC_KZT_FALLBACK_RATE")),
	}
	if cfg.ZecKztFallbackRate == "" {
		cfg.ZecKztFallbackRate = defaultZecKztFallbackRate
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = "127.0.0.1:8080"
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.AppOrigin == "" {
		if cfg.AppEnv != "local" {
			return Config{}, errors.New("APP_ORIGIN is required")
		}
		cfg.AppOrigin = "http://localhost:5173"
	}
	if cfg.SecretKey == "" && cfg.AppEnv == "local" {
		// Для локальной разработки ключ на время запуска; токены приглашений после перезапуска не повторятся.
		cfg.SecretKey = rand.Text() + rand.Text()
	}
	if len(cfg.SecretKey) < 32 {
		return Config{}, errors.New("SECRET_KEY must be at least 32 characters")
	}
	if err := loadZcashSvc(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func loadZcashSvc(cfg *Config) error {
	cfg.ZcashSvcAddr = strings.TrimSpace(os.Getenv("ZCASH_SVC_ADDR"))
	if cfg.ZcashSvcAddr == "" {
		return nil
	}
	// Вне local TLS включён по умолчанию: по каналу идут ключ просмотра и доли подписей.
	cfg.ZcashSvcTLS = cfg.AppEnv != "local"
	if raw := strings.TrimSpace(os.Getenv("ZCASH_SVC_TLS")); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return errors.New("ZCASH_SVC_TLS must be true or false")
		}
		cfg.ZcashSvcTLS = enabled
	}
	if !cfg.ZcashSvcTLS && cfg.AppEnv != "local" {
		return errors.New("ZCASH_SVC_TLS=true is required unless APP_ENV=local")
	}
	cfg.ZcashSvcCAFile = strings.TrimSpace(os.Getenv("ZCASH_SVC_CA_FILE"))
	if cfg.ZcashSvcCAFile != "" && !cfg.ZcashSvcTLS {
		return errors.New("ZCASH_SVC_CA_FILE requires ZCASH_SVC_TLS=true")
	}
	var err error
	if cfg.ZcashSvcTimeout, err = durationEnv("ZCASH_SVC_TIMEOUT", defaultZcashSvcTimeout); err != nil {
		return err
	}
	if cfg.ZcashSvcSigningTimeout, err = durationEnv("ZCASH_SVC_SIGNING_TIMEOUT", defaultZcashSvcSigningTimeout); err != nil {
		return err
	}
	return nil
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration like 15s", key)
	}
	return d, nil
}
