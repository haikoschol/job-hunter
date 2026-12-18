package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/haikoschol/job-hunter/internal/config"
	"github.com/haikoschol/job-hunter/internal/database"
)

func main() {
	os.Exit(run())
}

func run() int {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err.Error())
		return 1
	}
	logger = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Debug("checking database connection")
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("importer failed", "error", err.Error())
		return 1
	}
	defer pool.Close()
	logger.Info("ok")
	return 0
}
