package tasks

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/scraper"
	"github.com/Smook-e/ProductTracker/internal/store"
)

var now = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

type fakeStore struct {
	products  map[int32]store.Product
	due       []store.DueProduct
	created   []store.NewProduct
	tracked   [][2]int32
	recorded  map[int32]int32
	postponed map[int32]time.Time
	createErr error
}

func (f *fakeStore) Product(_ context.Context, id int32) (store.Product, error) {
	if p, ok := f.products[id]; ok {
		return p, nil
	}
	return store.Product{}, store.ErrNotFound
}

func (f *fakeStore) ProductByURL(_ context.Context, url string) (store.Product, error) {
	for _, p := range f.products {
		if p.URL == url {
			return p, nil
		}
	}
	return store.Product{}, store.ErrNotFound
}

func (f *fakeStore) Track(_ context.Context, userID, productID int32) error {
	f.tracked = append(f.tracked, [2]int32{userID, productID})
	return nil
}

func (f *fakeStore) CreateTracked(_ context.Context, _ int32, p store.NewProduct) error {
	f.created = append(f.created, p)
	return f.createErr
}

func (f *fakeStore) DueProducts(context.Context) ([]store.DueProduct, error) { return f.due, nil }

func (f *fakeStore) RecordScrape(_ context.Context, id int32, _, _ string, price int32, _ time.Time) (string, error) {
	f.recorded[id] = price
	return f.products[id].URL, nil
}

func (f *fakeStore) Postpone(_ context.Context, id int32, next time.Time) error {
	f.postponed[id] = next
	return nil
}

type fakeScraper struct {
	product scraper.Product
	err     error
	calls   int
}

func (f *fakeScraper) Scrape(context.Context, string) (scraper.Product, error) {
	f.calls++
	return f.product, f.err
}

type fakeCache struct {
	cache.Cache
	deleted []string
}

func (f *fakeCache) Delete(_ context.Context, keys ...string) { f.deleted = append(f.deleted, keys...) }

type enqueued struct {
	task  *asynq.Task
	delay time.Duration
}

type fakeClient struct {
	tasks []enqueued
	err   error
}

func (f *fakeClient) EnqueueContext(_ context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	e := enqueued{task: task}
	for _, o := range opts {
		if o.Type() == asynq.ProcessInOpt {
			e.delay = o.Value().(time.Duration)
		}
	}
	f.tasks = append(f.tasks, e)
	return &asynq.TaskInfo{}, f.err
}

type fixture struct {
	store   *fakeStore
	scraper *fakeScraper
	cache   *fakeCache
	client  *fakeClient
	h       *Handlers
}

func newFixture() *fixture {
	f := &fixture{
		store: &fakeStore{
			products:  map[int32]store.Product{1: {ID: 1, URL: "https://amazon.eg/dp/A"}},
			recorded:  map[int32]int32{},
			postponed: map[int32]time.Time{},
		},
		scraper: &fakeScraper{product: scraper.Product{Title: "T", URL: "https://amazon.eg/dp/B", Price: 500}},
		cache:   &fakeCache{},
		client:  &fakeClient{},
	}
	f.h = NewHandlers(f.store, f.scraper, f.cache, f.client)
	f.h.now = func() time.Time { return now }
	f.h.amazonGap = func() time.Duration { return 3 * time.Second }
	return f
}

func (f *fixture) run(task *asynq.Task) error {
	return f.h.Mux().ProcessTask(context.Background(), task)
}

func scrapeTask(url string) *asynq.Task { return newTask(TypeScrape, scrapePayload{url, 9}) }

func TestEnqueueScrape(t *testing.T) {
	client := &fakeClient{}
	if err := NewQueue(client).EnqueueScrape(context.Background(), "u", 9); err != nil {
		t.Fatal(err)
	}
	task := client.tasks[0].task
	if task.Type() != TypeScrape || string(task.Payload()) != `{"url":"u","user_id":9}` {
		t.Errorf("unexpected task %s %s", task.Type(), task.Payload())
	}
}

func TestScrapeExistingProductOnlyTracks(t *testing.T) {
	f := newFixture()
	if err := f.run(scrapeTask("https://amazon.eg/dp/A")); err != nil {
		t.Fatal(err)
	}
	if f.scraper.calls != 0 || !slices.Equal(f.store.tracked, [][2]int32{{9, 1}}) {
		t.Errorf("calls %d, tracked %v", f.scraper.calls, f.store.tracked)
	}
}

func TestScrapeNewProduct(t *testing.T) {
	f := newFixture()
	if err := f.run(scrapeTask("https://amazon.eg/dp/B")); err != nil {
		t.Fatal(err)
	}
	if len(f.store.created) != 1 {
		t.Fatalf("created %v", f.store.created)
	}
	got := f.store.created[0]
	if got.Price != 500 || !got.NextScrape.Equal(now.Add(2*time.Hour)) {
		t.Errorf("unexpected product %+v", got)
	}
	if !slices.Contains(f.cache.deleted, cache.ListKey) {
		t.Error("list cache not invalidated")
	}
}

func TestScrapeRetries(t *testing.T) {
	tests := map[string]struct {
		scrapeErr, createErr error
		skipRetry            bool
	}{
		"temporary":    {scrapeErr: scraper.StatusError(503)},
		"permanent":    {scrapeErr: scraper.ErrNoData, skipRetry: true},
		"user deleted": {createErr: store.ErrUserGone, skipRetry: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.scraper.err, f.store.createErr = tc.scrapeErr, tc.createErr
			err := f.run(scrapeTask("https://amazon.eg/dp/B"))
			if err == nil || errors.Is(err, asynq.SkipRetry) != tc.skipRetry {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestCheckDueSpreadsAmazon(t *testing.T) {
	f := newFixture()
	f.store.due = []store.DueProduct{
		{ID: 1, Source: "www.amazon.eg"},
		{ID: 2, Source: "hardwaremarket.net"},
		{ID: 3, Source: "www.amazon.eg"},
		{ID: 4, Source: "amazon.com"},
	}
	if err := f.run(NewCheckDueTask()); err != nil {
		t.Fatal(err)
	}
	var delays []time.Duration
	for _, e := range f.client.tasks {
		delays = append(delays, e.delay)
	}
	want := []time.Duration{0, 0, 3 * time.Second, 6 * time.Second}
	if !slices.Equal(delays, want) {
		t.Errorf("delays %v, want %v", delays, want)
	}
}

func TestCheckDueErrors(t *testing.T) {
	f := newFixture()
	f.store.due = []store.DueProduct{{ID: 1}, {ID: 2}}

	f.client.err = asynq.ErrDuplicateTask
	if err := f.run(NewCheckDueTask()); err != nil {
		t.Errorf("duplicates are expected, got %v", err)
	}

	f.client.err, f.client.tasks = errors.New("redis down"), nil
	if err := f.run(NewCheckDueTask()); err == nil {
		t.Error("expected an error")
	}
	if len(f.client.tasks) != 2 {
		t.Errorf("one failure stopped the batch: %d attempts", len(f.client.tasks))
	}
}

func TestRefresh(t *testing.T) {
	f := newFixture()
	if err := f.run(newTask(TypeRefresh, refreshPayload{1})); err != nil {
		t.Fatal(err)
	}
	if f.store.recorded[1] != 500 {
		t.Errorf("price not recorded: %v", f.store.recorded)
	}
	if !slices.Contains(f.cache.deleted, cache.URLKey("https://amazon.eg/dp/A")) {
		t.Errorf("product cache not invalidated: %v", f.cache.deleted)
	}
}

func TestRefreshBacksOffOnFailure(t *testing.T) {
	f := newFixture()
	f.scraper.err = scraper.ErrNoData
	if err := f.run(newTask(TypeRefresh, refreshPayload{1})); err != nil {
		t.Fatal(err)
	}
	if !f.store.postponed[1].Equal(now.Add(15 * time.Hour)) {
		t.Errorf("postponed to %v", f.store.postponed[1])
	}
}

func TestRefreshDeletedProduct(t *testing.T) {
	f := newFixture()
	if err := f.run(newTask(TypeRefresh, refreshPayload{99})); err != nil || f.scraper.calls != 0 {
		t.Errorf("err %v, calls %d", err, f.scraper.calls)
	}
}
