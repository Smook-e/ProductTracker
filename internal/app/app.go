// Package app holds the start-up code shared by the three programs.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Smook-e/ProductTracker/internal/config"
)

// Main runs a program and exits non-zero if it fails.
func Main(run func(config.Config) error) {
	cfg, err := config.Load(os.Getenv)
	if err == nil {
		err = run(cfg)
	}
	if err != nil {
		slog.Error("exiting", "error", err)
		os.Exit(1)
	}
}

// Postgres opens a connection pool and checks that the server answers.
func Postgres(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connecting to PostgreSQL: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to PostgreSQL: %w", err)
	}
	return pool, nil
}

// Redis returns a client for the cache and the matching asynq options.
func Redis(url string) (*redis.Client, asynq.RedisConnOpt, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, nil, fmt.Errorf("parsing REDIS_URL: %w", err)
	}
	queue, err := asynq.ParseRedisURI(url)
	if err != nil {
		return nil, nil, fmt.Errorf("parsing REDIS_URL: %w", err)
	}
	return redis.NewClient(opts), queue, nil
}
