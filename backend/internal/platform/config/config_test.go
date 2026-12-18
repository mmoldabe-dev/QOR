package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_ADDR", "DATABASE_URL", "LOG_FORMAT", "LOG_LEVEL", "APP_ENV", "APP_ORIGIN", "SECRET_KEY", "MIGRATE_ON_START", "ZCASH_SVC_ADDR", "ZCASH_SVC_TLS", "ZCASH_SVC_CA_FILE", "ZCASH_SVC_TIMEOUT", "ZCASH_SVC_SIGNING_TIMEOUT", "ZEC_KZT_FALLBACK_RATE"} {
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
	t.Setenv("APP_ENV", "local")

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
	if cfg.ZecKztFallbackRate != "200000" {
		t.Errorf("ZecKztFallbackRate = %q, want default", cfg.ZecKztFallbackRate)
	}
	t.Setenv("ZEC_KZT_FALLBACK_RATE", " 18250.5 ")
	cfg, err = Load()
	if err != nil || cfg.ZecKztFallbackRate != "18250.5" {
		t.Errorf("ZecKztFallbackRate = %q, %v; want trimmed override", cfg.ZecKztFallbackRate, err)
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
	t.Setenv("APP_ENV", "local")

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

func TestLoadLocalDefaultsForOriginAndSecret(t *testing.T) {
	clearEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("APP_ENV", "local")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppOrigin != "http://localhost:5173" || len(cfg.SecretKey) < 32 || cfg.MigrateOnStart {
		t.Errorf("local defaults: origin %q, secret length %d, migrate %t", cfg.AppOrigin, len(cfg.SecretKey), cfg.MigrateOnStart)
	}
}

func TestLoadOutsideLocalRequiresOriginAndSecret(t *testing.T) {
	clearEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("APP_ENV", "production")

	if _, err := Load(); err == nil {
		t.Error("Load() accepted a missing APP_ORIGIN")
	}
	t.Setenv("APP_ORIGIN", "https://app.example/")
	if _, err := Load(); err == nil {
		t.Error("Load() accepted a missing SECRET_KEY")
	}
	t.Setenv("SECRET_KEY", "too-short")
	if _, err := Load(); err == nil {
		t.Error("Load() accepted a short SECRET_KEY")
	}
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppOrigin != "https://app.example" {
		t.Errorf("AppOrigin = %q, want trailing slash trimmed", cfg.AppOrigin)
	}
}

func zcashSvcEnv(t *testing.T, appEnv string) {
	t.Helper()
	clearEnv(t)
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("APP_ENV", appEnv)
	t.Setenv("APP_ORIGIN", "https://app.example")
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("ZCASH_SVC_ADDR", "zcash-svc:50051")
}

func TestLoadZcashSvcPlaintextOnlyLocal(t *testing.T) {
	zcashSvcEnv(t, "production")
	if cfg, err := Load(); err != nil || !cfg.ZcashSvcTLS {
		t.Fatalf("production default: err %v, TLS %t, want TLS on", err, cfg.ZcashSvcTLS)
	}

	t.Setenv("ZCASH_SVC_TLS", "false")
	if _, err := Load(); err == nil {
		t.Error("Load() accepted plaintext zcash-svc outside APP_ENV=local")
	}

	zcashSvcEnv(t, "local")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ZcashSvcTLS || cfg.ZcashSvcTimeout != 15*time.Second || cfg.ZcashSvcSigningTimeout != 60*time.Second {
		t.Errorf("local defaults: TLS %t, timeout %s, signing timeout %s", cfg.ZcashSvcTLS, cfg.ZcashSvcTimeout, cfg.ZcashSvcSigningTimeout)
	}
}

func TestLoadZcashSvcValidation(t *testing.T) {
	cases := map[string][2]string{
		"bad TLS flag":           {"ZCASH_SVC_TLS", "maybe"},
		"CA file without TLS":    {"ZCASH_SVC_CA_FILE", "/etc/ca.pem"},
		"bad timeout":            {"ZCASH_SVC_TIMEOUT", "soon"},
		"non-positive timeout":   {"ZCASH_SVC_SIGNING_TIMEOUT", "0s"},
		"negative timeout value": {"ZCASH_SVC_TIMEOUT", "-5s"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			zcashSvcEnv(t, "local")
			t.Setenv(kv[0], kv[1])
			if _, err := Load(); err == nil {
				t.Errorf("Load() accepted %s=%q", kv[0], kv[1])
			}
		})
	}

	zcashSvcEnv(t, "local")
	t.Setenv("ZCASH_SVC_TLS", "true")
	t.Setenv("ZCASH_SVC_CA_FILE", "/etc/ca.pem")
	t.Setenv("ZCASH_SVC_TIMEOUT", "3s")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ZcashSvcTLS || cfg.ZcashSvcCAFile != "/etc/ca.pem" || cfg.ZcashSvcTimeout != 3*time.Second {
		t.Errorf("explicit settings: %+v", cfg)
	}
}

func TestLoadZcashSvcIgnoredWithoutAddr(t *testing.T) {
	zcashSvcEnv(t, "production")
	t.Setenv("ZCASH_SVC_ADDR", "")
	t.Setenv("ZCASH_SVC_TLS", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ZcashSvcAddr != "" {
		t.Errorf("ZcashSvcAddr = %q, want empty", cfg.ZcashSvcAddr)
	}
}
