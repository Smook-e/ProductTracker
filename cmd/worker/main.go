// Command worker runs the background scraping tasks.
package main

import (
	"context"
	"log/slog"

	"github.com/hibiken/asynq"

	"github.com/Smook-e/ProductTracker/internal/app"
	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/config"
	"github.com/Smook-e/ProductTracker/internal/scraper"
	"github.com/Smook-e/ProductTracker/internal/store"
	"github.com/Smook-e/ProductTracker/internal/tasks"
)

func main() { app.Main(run) }

func run(cfg config.Config) error {
	pool, err := app.Postgres(context.Background(), cfg.DatabaseURL)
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

	handlers := tasks.NewHandlers(store.New(pool), scraper.New(nil), cache.NewRedis(redisClient), queue)
	server := asynq.NewServer(queueOpts, asynq.Config{
		Concurrency: 4,
		ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
			slog.ErrorContext(ctx, "task failed", "type", task.Type(), "payload", string(task.Payload()), "error", err)
		}),
	})
	// Run blocks until SIGINT or SIGTERM and then drains active tasks.
	return server.Run(handlers.Mux())
}
