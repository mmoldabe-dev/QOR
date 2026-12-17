// Package pgtest поднимает одноразовый контейнер Postgres для интеграционных тестов.
// Контейнер создаётся один раз на пакет тестов и удаляется после, а каждому тесту
// выдаётся свежая база, склонированная из шаблона с применёнными миграциями.
package pgtest

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/migrate"
)

const password = "qor-test"

var (
	adminURL    string
	setupErr    error
	dbCounter   atomic.Int64
	containerID string
)

// Run нужно вызвать из TestMain пакета: os.Exit(pgtest.Run(m)).
func Run(m *testing.M) int {
	if os.Getenv("QOR_SKIP_DB_TESTS") == "1" {
		setupErr = fmt.Errorf("DB tests are disabled by QOR_SKIP_DB_TESTS")
		return m.Run()
	}
	if err := start(); err != nil {
		setupErr = err
	}
	code := m.Run()
	if containerID != "" {
		_ = exec.Command("docker", "rm", "-f", containerID).Run()
	}
	return code
}

func start() error {
	image := os.Getenv("QOR_TEST_POSTGRES_IMAGE")
	if image == "" {
		image = "postgres:17-alpine"
	}
	out, err := exec.Command("docker", "run", "-d", "--rm",
		"-e", "POSTGRES_PASSWORD="+password,
		"-p", "127.0.0.1::5432", image,
		"-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "max_connections=200").CombinedOutput()
	if err != nil {
		return fmt.Errorf("start postgres container: %w: %s", err, strings.TrimSpace(string(out)))
	}
	containerID = strings.TrimSpace(string(out))

	portOut, err := exec.Command("docker", "port", containerID, "5432/tcp").Output()
	if err != nil {
		return fmt.Errorf("read container port: %w", err)
	}
	_, port, err := net.SplitHostPort(strings.Fields(string(portOut))[0])
	if err != nil {
		return fmt.Errorf("parse container port: %w", err)
	}
	adminURL = fmt.Sprintf("postgres://postgres:%s@127.0.0.1:%s/postgres?sslmode=disable", password, port)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := waitReady(ctx)
	if err != nil {
		return err
	}
	defer admin.Close()

	if _, err := admin.Exec(ctx, "CREATE DATABASE template_qor"); err != nil {
		return fmt.Errorf("create template database: %w", err)
	}
	tmpl, err := pgxpool.New(ctx, withDB("template_qor"))
	if err != nil {
		return fmt.Errorf("connect to template database: %w", err)
	}
	err = migrate.Up(ctx, tmpl)
	tmpl.Close() // шаблон нельзя клонировать, пока к нему есть соединения
	if err != nil {
		return fmt.Errorf("migrate template database: %w", err)
	}
	return nil
}

func waitReady(ctx context.Context) (*pgxpool.Pool, error) {
	for {
		pool, err := pgxpool.New(ctx, adminURL)
		if err == nil {
			if pingErr := pool.Ping(ctx); pingErr == nil {
				return pool, nil
			}
			pool.Close()
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("postgres container is not ready: %w", ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func withDB(name string) string {
	return strings.Replace(adminURL, "/postgres?", "/"+name+"?", 1)
}

// New создаёт пустую базу со схемой проекта и возвращает пул к ней.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if setupErr != nil {
		t.Fatalf("test database is not available: %v", setupErr)
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()

	name := fmt.Sprintf("test_%d_%d", os.Getpid(), dbCounter.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template_qor"); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(withDB(name))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 50
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		cleanup, err := pgxpool.New(ctx, adminURL)
		if err != nil {
			return
		}
		defer cleanup.Close()
		_, _ = cleanup.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return pool
}
