package config

import (
	"crypto/rand"
	"errors"
	"os"
	"strings"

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
}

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
	return cfg, nil
}
