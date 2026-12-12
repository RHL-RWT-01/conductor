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

	"github.com/rahul-rawat/engineering-factory/internal/api"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	addr := envOrDefault("FACTORY_ADDR", ":8080")
	dbURL := envOrDefault("DATABASE_URL", "postgres://factory:factory_dev_password@localhost:5432/factory?sslmode=disable")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pgStore, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		logger.Error("connecting to postgres", "err", err)
		os.Exit(1)
	}
	defer pgStore.Close()

	if err := pgStore.RunMigrations(ctx); err != nil {
		logger.Error("running database migrations", "err", err)
		os.Exit(1)
	}
	if _, err := pgStore.EnsureDefaultProject(ctx); err != nil {
		logger.Error("ensuring default project", "err", err)
		os.Exit(1)
	}

	eng := engine.New(pgStore, engine.WithLogger(logger))
	handler := api.NewServer(pgStore, eng, logger)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("factory-api listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down factory-api")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
