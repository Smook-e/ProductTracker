package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTranslate(t *testing.T) {
	other := errors.New("boom")
	if got := translate(other); got != other {
		t.Errorf("unknown error changed: %v", got)
	}
	if translate(nil) != nil {
		t.Error("nil must stay nil")
	}
}

// migrationSQL returns the "Up" SQL of a goose migration file. goose markers
// are SQL comments, so PostgreSQL can run the file as it is.
func migrationSQL(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../db/migrations/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// testPool connects to TEST_DATABASE_URL and gives the test its own empty schema.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run database tests")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + strings.ToLower(t.Name())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		pool.Close()
	})
	exec(t, pool, "DROP SCHEMA IF EXISTS "+schema+" CASCADE; CREATE SCHEMA "+schema)
	return pool
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

func migratedStore(t *testing.T) *Store {
	t.Helper()
	pool := testPool(t)
	// The enum type is looked up through search_path, so each schema gets its own.
	exec(t, pool, "CREATE TYPE notificationchannel AS ENUM ('email', 'sms')")
	exec(t, pool, migrationSQL(t, "00001_init.sql"))
	exec(t, pool, migrationSQL(t, "00002_unique_product_url.sql"))
	return New(pool)
}

func ptr(s string) *string { return &s }

func TestUsers(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()

	g, err := s.CreateUser(ctx, NewUser{Username: "g", Email: ptr("g@example.com"), PhoneNumber: ptr("1"),
		PasswordHash: "h", NotificationChannel: ptr("sms")})
	if err != nil {
		t.Fatal(err)
	}
	if *g.NotificationChannel != "sms" || g.CreatedAt.IsZero() {
		t.Errorf("unexpected user: %+v", g)
	}

	for want, user := range map[error]NewUser{
		ErrUsernameTaken: {Username: "g", PasswordHash: "h"},
		ErrEmailTaken:    {Username: "a", Email: ptr("g@example.com"), PasswordHash: "h"},
		ErrPhoneTaken:    {Username: "b", PhoneNumber: ptr("1"), PasswordHash: "h"},
	} {
		if _, err := s.CreateUser(ctx, user); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}

	// A username that copies another account's email must not capture its login.
	if _, err := s.CreateUser(ctx, NewUser{Username: "g@example.com", PasswordHash: "h"}); err != nil {
		t.Fatal(err)
	}
	if u, err := s.UserByLogin(ctx, "g@example.com"); err != nil || u.ID != g.ID {
		t.Errorf("UserByLogin = %d, %v; want %d", u.ID, err, g.ID)
	}

	// Unset fields stay; a field set to nil is cleared.
	u, err := s.UpdateUser(ctx, UserUpdate{ID: g.ID, SetEmail: true, Email: nil})
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "g" || u.Email != nil || u.PhoneNumber == nil || u.NotificationChannel == nil {
		t.Errorf("unexpected update result: %+v", u)
	}
	u, err = s.UpdateUser(ctx, UserUpdate{ID: g.ID, SetChannel: true, NotificationChannel: ptr("email")})
	if err != nil || *u.NotificationChannel != "email" {
		t.Errorf("channel update: %+v, %v", u, err)
	}

	if _, err := s.User(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestProducts(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	newUser := func(name string) int32 {
		u, err := s.CreateUser(ctx, NewUser{Username: name, PasswordHash: "h"})
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	first, second := newUser("first"), newUser("second")

	item := NewProduct{Title: "SSD", URL: "https://hardwaremarket.net/p", Source: "hardwaremarket.net",
		Price: 1000, NextScrape: time.Now().Add(-time.Minute)}
	for _, user := range []int32{first, second, second} {
		if err := s.CreateTracked(ctx, user, item); err != nil {
			t.Fatal(err)
		}
	}

	p, err := s.ProductByURL(ctx, item.URL)
	if err != nil {
		t.Fatal(err)
	}
	if p.UserCount != 2 || len(p.Prices) != 1 {
		t.Fatalf("want 2 watchers and 1 price, got %+v", p)
	}

	due, err := s.DueProducts(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("DueProducts = %v, %v", due, err)
	}
	if _, err := s.RecordScrape(ctx, p.ID, "SSD 2", "img", 900, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordScrape(ctx, p.ID, "SSD 2", "", 800, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	p, err = s.Product(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "SSD 2" || p.ImageURL != "img" || len(p.Prices) != 3 || p.Prices[2].Price != 800 {
		t.Errorf("unexpected product: %+v", p)
	}
	if due, _ := s.DueProducts(ctx); len(due) != 0 {
		t.Errorf("product still due: %v", due)
	}

	if url, err := s.Untrack(ctx, first, p.ID); err != nil || url != item.URL {
		t.Errorf("Untrack = %q, %v", url, err)
	}
	if _, err := s.Untrack(ctx, first, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Untrack: %v", err)
	}
	if mine, err := s.ListUserProducts(ctx, second); err != nil || len(mine) != 1 || mine[0].UserCount != 1 {
		t.Errorf("ListUserProducts = %+v, %v", mine, err)
	}

	if urls, err := s.DeleteUser(ctx, second); err != nil || len(urls) != 1 {
		t.Errorf("DeleteUser = %v, %v", urls, err)
	}
	if all, err := s.ListProducts(ctx); err != nil || len(all) != 1 || all[0].UserCount != 0 {
		t.Errorf("ListProducts = %+v, %v", all, err)
	}

	// Work queued for a deleted user leaves nothing behind.
	item.URL += "/other"
	if err := s.CreateTracked(ctx, second, item); !errors.Is(err, ErrUserGone) {
		t.Errorf("got %v, want ErrUserGone", err)
	}
	if _, err := s.ProductByURL(ctx, item.URL); !errors.Is(err, ErrNotFound) {
		t.Errorf("product was not rolled back: %v", err)
	}
}

// Starts from a database as the Python service left it, with duplicate URLs and
// no cascading deletes, then migrates it.
func TestMigrationsAdoptExistingData(t *testing.T) {
	pool := testPool(t)
	exec(t, pool, `
		CREATE TYPE notificationchannel AS ENUM ('email', 'sms');
		CREATE TABLE users (id SERIAL PRIMARY KEY, username VARCHAR NOT NULL UNIQUE, email VARCHAR UNIQUE,
			phone_number VARCHAR UNIQUE, password_hash VARCHAR NOT NULL,
			notification_channel notificationchannel, created_at TIMESTAMPTZ NOT NULL DEFAULT now());
		CREATE TABLE products (id SERIAL PRIMARY KEY, title VARCHAR NOT NULL, url VARCHAR NOT NULL,
			image_url VARCHAR, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			next_scrape TIMESTAMPTZ NOT NULL DEFAULT now(), source VARCHAR NOT NULL);
		CREATE TABLE price_history (id SERIAL PRIMARY KEY, price INTEGER NOT NULL,
			recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(), product_id INTEGER NOT NULL REFERENCES products (id));
		CREATE TABLE user_products (user_id INTEGER NOT NULL REFERENCES users (id),
			product_id INTEGER NOT NULL REFERENCES products (id),
			added_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY (user_id, product_id));
		INSERT INTO users (username, password_hash) VALUES ('a', 'h'), ('b', 'h');
		INSERT INTO products (title, url, source) VALUES ('p', 'u', 's'), ('p', 'u', 's'), ('q', 'v', 's');
		INSERT INTO price_history (price, product_id) VALUES (1, 1), (2, 2), (3, 3);
		INSERT INTO user_products (user_id, product_id) VALUES (1, 1), (1, 2), (2, 2), (2, 3);
	`)
	exec(t, pool, migrationSQL(t, "00001_init.sql"))
	exec(t, pool, migrationSQL(t, "00002_unique_product_url.sql"))

	s, ctx := New(pool), context.Background()
	products, err := s.ListProducts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(products) != 2 || products[0].ID != 1 || products[0].UserCount != 2 || len(products[0].Prices) != 2 {
		t.Fatalf("duplicates not merged: %+v", products)
	}
	if _, err := s.DeleteUser(ctx, 1); err != nil {
		t.Errorf("cascade missing: %v", err)
	}
}
