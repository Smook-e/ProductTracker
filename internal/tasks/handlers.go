package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/hibiken/asynq"

	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/scraper"
	"github.com/Smook-e/ProductTracker/internal/store"
)

const (
	refreshEvery = 2 * time.Hour
	retryBroken  = 15 * time.Hour
	// uniqueFor stops a product being queued again while a refresh is pending.
	uniqueFor = 30 * time.Minute
)

// Store is the data the worker needs.
type Store interface {
	Product(ctx context.Context, id int32) (store.Product, error)
	ProductByURL(ctx context.Context, url string) (store.Product, error)
	Track(ctx context.Context, userID, productID int32) error
	CreateTracked(ctx context.Context, userID int32, p store.NewProduct) error
	DueProducts(ctx context.Context) ([]store.DueProduct, error)
	RecordScrape(ctx context.Context, id int32, title, imageURL string, price int32, next time.Time) (string, error)
	Postpone(ctx context.Context, id int32, next time.Time) error
}

// Scraper reads a product page.
type Scraper interface {
	Scrape(ctx context.Context, url string) (scraper.Product, error)
}

// Handlers runs the background tasks.
type Handlers struct {
	store   Store
	scraper Scraper
	cache   cache.Cache
	client  Client
	now     func() time.Time
	// amazonGap is the pause between two Amazon refreshes.
	amazonGap func() time.Duration
}

func NewHandlers(st Store, sc Scraper, c cache.Cache, client Client) *Handlers {
	return &Handlers{
		store: st, scraper: sc, cache: c, client: client,
		now: time.Now,
		amazonGap: func() time.Duration {
			return 2*time.Second + rand.N(4*time.Second)
		},
	}
}

// Mux routes task types to their handlers.
func (h *Handlers) Mux() *asynq.ServeMux {
	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeScrape, h.scrape)
	mux.HandleFunc(TypeCheckDue, h.checkDue)
	mux.HandleFunc(TypeRefresh, h.refresh)
	return mux
}

// skip marks an error as not worth retrying.
func skip(err error) error { return fmt.Errorf("%w: %w", err, asynq.SkipRetry) }

func (h *Handlers) scrape(ctx context.Context, task *asynq.Task) error {
	var p scrapePayload
	if err := json.Unmarshal(task.Payload(), &p); err != nil {
		return skip(err)
	}

	existing, err := h.store.ProductByURL(ctx, p.URL)
	switch {
	case err == nil:
		err = h.store.Track(ctx, p.UserID, existing.ID)
	case errors.Is(err, store.ErrNotFound):
		page, scrapeErr := h.scraper.Scrape(ctx, p.URL)
		if scrapeErr != nil {
			if scraper.Permanent(scrapeErr) {
				return skip(scrapeErr)
			}
			return scrapeErr
		}
		err = h.store.CreateTracked(ctx, p.UserID, store.NewProduct{
			Title:      page.Title,
			URL:        page.URL,
			ImageURL:   page.ImageURL,
			Source:     page.Source,
			Price:      page.Price,
			NextScrape: h.now().Add(refreshEvery),
		})
	}
	if errors.Is(err, store.ErrUserGone) {
		return skip(err)
	}
	if err != nil {
		return err
	}
	cache.Invalidate(ctx, h.cache, p.URL)
	return nil
}

// checkDue queues one refresh per stale product, so a failure affects only that
// product. Amazon refreshes are spread out to avoid being blocked.
func (h *Handlers) checkDue(ctx context.Context, _ *asynq.Task) error {
	due, err := h.store.DueProducts(ctx)
	if err != nil {
		return err
	}
	var delay time.Duration
	var errs []error
	for _, product := range due {
		opts := []asynq.Option{asynq.Unique(uniqueFor), asynq.MaxRetry(0), asynq.Timeout(30 * time.Second)}
		if scraper.IsAmazon(product.Source) {
			if delay > 0 {
				opts = append(opts, asynq.ProcessIn(delay))
			}
			delay += h.amazonGap()
		}
		_, err := h.client.EnqueueContext(ctx, newTask(TypeRefresh, refreshPayload{product.ID}), opts...)
		if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
			errs = append(errs, fmt.Errorf("queueing product %d: %w", product.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (h *Handlers) refresh(ctx context.Context, task *asynq.Task) error {
	var p refreshPayload
	if err := json.Unmarshal(task.Payload(), &p); err != nil {
		return skip(err)
	}
	product, err := h.store.Product(ctx, p.ProductID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	page, err := h.scraper.Scrape(ctx, product.URL)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return err // the worker is shutting down; the product is not broken
		}
		slog.WarnContext(ctx, "refresh failed", "product_id", product.ID, "url", product.URL, "error", err)
		// ctx may have timed out, so do not let it cancel the back-off.
		return h.store.Postpone(context.WithoutCancel(ctx), product.ID, h.now().Add(retryBroken))
	}

	url, err := h.store.RecordScrape(ctx, product.ID, page.Title, page.ImageURL, page.Price, h.now().Add(refreshEvery))
	if err != nil {
		return err
	}
	cache.Invalidate(ctx, h.cache, url)
	return nil
}
