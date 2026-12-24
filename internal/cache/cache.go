// Package cache stores rendered product responses in Redis. It is best effort:
// errors are logged and treated as misses, so the API keeps working.
package cache

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// Cache is what the API and worker need from a cache.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	Delete(ctx context.Context, keys ...string)
}

// ListKey holds the cached GET /products response. The version keeps these
// entries apart from those the Python service wrote.
const ListKey = "products:list:v3"

// URLKey holds the cached response for one product.
func URLKey(url string) string { return "product:url:v3:" + url }

// Invalidate drops the product list and the entries for the given URLs.
func Invalidate(ctx context.Context, c Cache, urls ...string) {
	keys := []string{ListKey}
	for _, url := range urls {
		keys = append(keys, URLKey(url))
	}
	c.Delete(ctx, keys...)
}

// Redis is a Cache backed by a Redis server.
type Redis struct {
	client *redis.Client
}

func NewRedis(client *redis.Client) *Redis { return &Redis{client} }

func (r *Redis) Get(ctx context.Context, key string) ([]byte, bool) {
	value, err := r.client.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			slog.WarnContext(ctx, "cache read failed", "key", key, "error", err)
		}
		return nil, false
	}
	return value, true
}

func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	if err := r.client.Set(ctx, key, value, ttl).Err(); err != nil {
		slog.WarnContext(ctx, "cache write failed", "key", key, "error", err)
	}
}

func (r *Redis) Delete(ctx context.Context, keys ...string) {
	if err := r.client.Del(ctx, keys...).Err(); err != nil {
		slog.WarnContext(ctx, "cache delete failed", "keys", keys, "error", err)
	}
}
