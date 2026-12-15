package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"torotoro/internal/developerads"
)

func main() {
	if err := run(); err != nil {
		slog.Error("T&S service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return errors.New("usage: ts-ad serve | migrate | account LOGIN")
	}
	dbURL := os.Getenv("TS_AD_DATABASE_URL")
	if dbURL == "" {
		return errors.New("TS_AD_DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	connect, cancel := context.WithTimeout(ctx, 10*time.Second)
	db, err := pgxpool.New(connect, dbURL)
	if err != nil {
		cancel()
		return errors.New("invalid TS_AD_DATABASE_URL")
	}
	defer db.Close()
	err = db.Ping(connect)
	cancel()
	if err != nil {
		return errors.New("cannot reach the advertising database")
	}

	switch {
	case len(os.Args) == 2 && os.Args[1] == "migrate":
		return developerads.Migrate(ctx, db)
	case len(os.Args) == 3 && os.Args[1] == "account":
		return developerads.CreateAccount(ctx, db, os.Args[2], os.Stdin)
	case len(os.Args) == 2 && os.Args[1] == "serve":
		return serve(ctx, developerads.Handler(db))
	default:
		return errors.New("usage: ts-ad serve | migrate | account LOGIN")
	}
}

func serve(ctx context.Context, handler http.Handler) error {
	addr := os.Getenv("TS_AD_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
