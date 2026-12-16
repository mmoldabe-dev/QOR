package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_ADDR", "DATABASE_URL", "LOG_FORMAT", "LOG_LEVEL", "APP_ENV"} {
		t.Setenv(key, "")
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	clearEnv(t)
	t.Chdir(t.TempDir())

	if _, err := Load(); err == nil {
		t.Fatal("Load() succeeded without DATABASE_URL")
	}

	t.Setenv("DATABASE_URL", "   ")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted blank DATABASE_URL")
	}
}

func TestLoadDefaultsAndTrim(t *testing.T) {
	clearEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "  postgres://localhost/test  ")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Errorf("HTTPAddr = %q, want default", cfg.HTTPAddr)
	}
	if cfg.DatabaseURL != "postgres://localhost/test" {
		t.Errorf("DatabaseURL = %q, want trimmed", cfg.DatabaseURL)
	}
}

func TestLoadEnvOverridesDotEnv(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)
	dotEnv := "DATABASE_URL=postgres://from-file/db\nHTTP_ADDR=127.0.0.1:9000\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	// godotenv не трогает уже заданные переменные, даже пустые, поэтому снимаем их совсем.
	// t.Setenv выше вернёт исходные значения после теста.
	for _, key := range []string{"DATABASE_URL", "HTTP_ADDR"} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HTTP_ADDR", "127.0.0.1:7000")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:7000" {
		t.Errorf("HTTPAddr = %q, want value from environment", cfg.HTTPAddr)
	}
	if cfg.DatabaseURL != "postgres://from-file/db" {
		t.Errorf("DatabaseURL = %q, want value from .env", cfg.DatabaseURL)
	}
}

func TestLoadBrokenDotEnvDoesNotLeakContent(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)
	secret := "super-secret-password"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DATABASE_URL='"+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load()
	if err == nil {
		t.Fatal("Load() accepted broken .env")
	}
	if got := err.Error(); strings.Contains(got, secret) {
		t.Errorf("error leaks .env content: %q", got)
	}
}
