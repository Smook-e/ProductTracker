package cache

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

type recorder struct {
	Cache
	deleted []string
}

func (r *recorder) Delete(_ context.Context, keys ...string) { r.deleted = keys }

func TestInvalidate(t *testing.T) {
	r := &recorder{}
	Invalidate(context.Background(), r, "u1", "u2")
	want := []string{ListKey, "product:url:v3:u1", "product:url:v3:u2"}
	if !slices.Equal(r.deleted, want) {
		t.Errorf("got %v, want %v", r.deleted, want)
	}
}

func TestRedis(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("set TEST_REDIS_URL to run Redis tests")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	defer client.Close()
	c, ctx := NewRedis(client), context.Background()

	c.Delete(ctx, "test:key")
	if _, ok := c.Get(ctx, "test:key"); ok {
		t.Fatal("unexpected hit")
	}
	c.Set(ctx, "test:key", []byte("v"), time.Minute)
	if got, ok := c.Get(ctx, "test:key"); !ok || string(got) != "v" {
		t.Fatalf("Get = %q, %v", got, ok)
	}
	c.Delete(ctx, "test:key")
	if _, ok := c.Get(ctx, "test:key"); ok {
		t.Fatal("key not deleted")
	}
}
