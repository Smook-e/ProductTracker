// Command scheduler periodically queues the check for stale products. Run
// exactly one of these.
package main

import (
	"time"

	"github.com/hibiken/asynq"

	"github.com/Smook-e/ProductTracker/internal/app"
	"github.com/Smook-e/ProductTracker/internal/config"
	"github.com/Smook-e/ProductTracker/internal/tasks"
)

func main() { app.Main(run) }

func run(cfg config.Config) error {
	_, queueOpts, err := app.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	scheduler := asynq.NewScheduler(queueOpts, nil)
	_, err = scheduler.Register("@every 5m", tasks.NewCheckDueTask(),
		asynq.Unique(4*time.Minute), asynq.MaxRetry(0))
	if err != nil {
		return err
	}
	return scheduler.Run()
}
