package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/haikoschol/job-hunter/internal/config"
	"github.com/haikoschol/job-hunter/internal/database"
)

func Run(ctx context.Context, cfg config.WebConfig, logger *slog.Logger) error {
	logger.Debug("checking database connection")
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer pool.Close()
	logger.Info("database connection established")

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("cannot listen on HTTP_ADDR; check the address and whether the port is already in use")
	}
	var stopping atomic.Bool
	server := &http.Server{
		Handler:           healthHandler(pool, &stopping, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	logger.Info("HTTP server started", "address", listener.Addr().String())

	select {
	case err := <-served:
		_ = server.Close()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return errors.New("HTTP server stopped unexpectedly")
	case <-ctx.Done():
		stopping.Store(true)
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		shutdownErr := server.Shutdown(shutdownCtx)
		if shutdownErr != nil {
			_ = server.Close()
		}
		serveErr := <-served
		if shutdownErr != nil {
			return errors.New("HTTP shutdown did not finish within the allowed time")
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return errors.New("HTTP server stopped unexpectedly")
		}
		logger.Info("HTTP server stopped")
		return nil
	}
}
