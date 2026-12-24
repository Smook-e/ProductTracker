// Package tasks defines the background jobs that replace Celery and Celery Beat.
package tasks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"
)

const (
	TypeScrape   = "product:scrape"    // a user submitted a URL
	TypeCheckDue = "product:check_due" // periodic: find stale products
	TypeRefresh  = "product:refresh"   // re-scrape one product
)

type scrapePayload struct {
	URL    string `json:"url"`
	UserID int32  `json:"user_id"`
}

type refreshPayload struct {
	ProductID int32 `json:"product_id"`
}

// Client is the part of *asynq.Client this package uses.
type Client interface {
	EnqueueContext(ctx context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
}

func newTask(kind string, payload any) *asynq.Task {
	b, err := json.Marshal(payload)
	if err != nil {
		panic(err) // the payload types always marshal
	}
	return asynq.NewTask(kind, b)
}

// NewCheckDueTask is the task the scheduler enqueues.
func NewCheckDueTask() *asynq.Task { return asynq.NewTask(TypeCheckDue, nil) }

// Queue lets the API hand work to the worker.
type Queue struct {
	client Client
}

func NewQueue(client Client) *Queue { return &Queue{client} }

// EnqueueScrape asks the worker to scrape url and add it to the user's list.
func (q *Queue) EnqueueScrape(ctx context.Context, url string, userID int32) error {
	_, err := q.client.EnqueueContext(ctx, newTask(TypeScrape, scrapePayload{url, userID}),
		asynq.MaxRetry(3), asynq.Timeout(30*time.Second))
	return err
}
