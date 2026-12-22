package main

import (
	"context"
	"fmt"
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
	if len(os.Args) > 1 {
		if os.Args[1] == "extract" && len(os.Args) > 2 {
			return extractFiles(os.Args[2:], os.Stdout, logger)
		}
		fmt.Fprintln(os.Stderr, "usage: importer [extract FILE.html ...]")
		if len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "-h") {
			return 0
		}
		return 1
	}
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
