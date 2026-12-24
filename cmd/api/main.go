// Command api serves the HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"

	"github.com/Smook-e/ProductTracker/internal/app"
	"github.com/Smook-e/ProductTracker/internal/auth"
	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/config"
	"github.com/Smook-e/ProductTracker/internal/httpapi"
	"github.com/Smook-e/ProductTracker/internal/store"
	"github.com/Smook-e/ProductTracker/internal/tasks"
)

func main() { app.Main(run) }

func run(cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tokens, err := auth.NewTokens(cfg.SecretKey, cfg.Algorithm, cfg.TokenTTL)
	if err != nil {
		return err
	}
	if len(cfg.SecretKey) < 32 {
		slog.Warn("SECRET_KEY is shorter than 32 characters")
	}
	pool, err := app.Postgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	redisClient, queueOpts, err := app.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer redisClient.Close()
	queue := asynq.NewClient(queueOpts)
	defer queue.Close()

	server := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.New(httpapi.Deps{
			Store:       store.New(pool),
			Cache:       cache.NewRedis(redisClient),
			Queue:       tasks.NewQueue(queue),
			Tokens:      tokens,
			CacheTTL:    cfg.CacheTTL,
			CORSOrigins: cfg.CORSOrigins,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
	}

	failed := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.HTTPAddr)
		failed <- server.ListenAndServe()
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
