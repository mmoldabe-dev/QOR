package config

import (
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
}

func Load() (Config, error) {
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, errors.New("cannot load .env: check syntax and file permissions")
	}

	cfg := Config{
		HTTPAddr:    os.Getenv("HTTP_ADDR"),
		DatabaseURL: strings.TrimSpace(os.Getenv("DATABASE_URL")),
		LogFormat:   os.Getenv("LOG_FORMAT"),
		LogLevel:    os.Getenv("LOG_LEVEL"),
		AppEnv:      os.Getenv("APP_ENV"),
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = "127.0.0.1:8080"
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	return cfg, nil
}
