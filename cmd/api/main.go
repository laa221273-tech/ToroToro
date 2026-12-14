package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"torotoro/internal/app"
	"torotoro/internal/config"
	"torotoro/internal/database"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	workerCtx, cancelWorker := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() {
		app.RunOrderNotifications(workerCtx, pool, cfg)
	})
	workers.Go(func() {
		app.RunOrderContactRetention(workerCtx, pool)
	})
	defer func() {
		cancelWorker()
		workers.Wait()
	}()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           app.NewHandler(cfg, pool),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		slog.Info("API listening", "address", cfg.HTTPAddr)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
