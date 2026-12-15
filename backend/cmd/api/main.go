package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mmoldabe-dev/QOR/backend/internal/apiserver"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/config"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/logging"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	logger, err := logging.New(os.Stdout, cfg.LogFormat, cfg.LogLevel, cfg.AppEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := apiserver.Run(ctx, cfg, logger); err != nil {
		logger.Error("api stopped with an error", "error", err)
		stop()
		os.Exit(1)
	}
}
