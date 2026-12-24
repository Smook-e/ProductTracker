// Package store is the PostgreSQL data layer. The SQL lives in db/queries and
// the code in the sqlc subpackage is generated from it.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Smook-e/ProductTracker/internal/store/sqlc"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrUsernameTaken = errors.New("username already taken")
	ErrEmailTaken    = errors.New("email already registered")
	ErrPhoneTaken    = errors.New("phone number already registered")
	// ErrUserGone means the user was deleted while work for them was queued.
	ErrUserGone = errors.New("user no longer exists")
)

type (
	User       = sqlc.User
	NewUser    = sqlc.CreateUserParams
	UserUpdate = sqlc.UpdateUserParams
	DueProduct = sqlc.ListDueProductsRow
)

// PricePoint is one observed price, in cents.
type PricePoint struct {
	Price      int32
	RecordedAt time.Time
}

// Product is a tracked product with its price history.
type Product struct {
	ID         int32
	Title      string
	URL        string
	ImageURL   string
	Source     string
	CreatedAt  time.Time
	NextScrape time.Time
	UserCount  int64
	Prices     []PricePoint
}

// NewProduct is a freshly scraped product.
type NewProduct struct {
	Title      string
	URL        string
	ImageURL   string
	Source     string
	Price      int32
	NextScrape time.Time
}

// Store runs queries on a connection pool.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
}

// New returns a Store backed by pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: sqlc.New(pool)}
}

// translate turns driver errors into the errors declared above.
func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "users_username_key":
			return ErrUsernameTaken
		case "users_email_key":
			return ErrEmailTaken
		case "users_phone_number_key":
			return ErrPhoneTaken
		case "user_products_user_id_fkey":
			return ErrUserGone
		}
	}
	return err
}

func (s *Store) inTx(ctx context.Context, fn func(*sqlc.Queries) error) error {
	return translate(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(s.q.WithTx(tx))
	}))
}

func (s *Store) CreateUser(ctx context.Context, user NewUser) (User, error) {
	created, err := s.q.CreateUser(ctx, user)
	return created, translate(err)
}

func (s *Store) User(ctx context.Context, id int32) (User, error) {
	user, err := s.q.GetUser(ctx, id)
	return user, translate(err)
}

// UserByLogin finds a user by email or username.
func (s *Store) UserByLogin(ctx context.Context, login string) (User, error) {
	user, err := s.q.GetUserByLogin(ctx, login)
	return user, translate(err)
}

func (s *Store) UpdateUser(ctx context.Context, update UserUpdate) (User, error) {
	user, err := s.q.UpdateUser(ctx, update)
	return user, translate(err)
}

// DeleteUser removes a user and returns the URLs they were tracking, so their
// cached watcher counts can be dropped.
func (s *Store) DeleteUser(ctx context.Context, id int32) ([]string, error) {
	var urls []string
	err := s.inTx(ctx, func(q *sqlc.Queries) (err error) {
		if urls, err = q.ListTrackedURLs(ctx, id); err != nil {
			return err
		}
		deleted, err := q.DeleteUser(ctx, id)
		if err == nil && deleted == 0 {
			return ErrNotFound
		}
		return err
	})
	return urls, err
}

func product(row sqlc.Product, userCount int64) Product {
	p := Product{
		ID:         row.ID,
		Title:      row.Title,
		URL:        row.Url,
		Source:     row.Source,
		CreatedAt:  row.CreatedAt,
		NextScrape: row.NextScrape,
		UserCount:  userCount,
		Prices:     []PricePoint{},
	}
	if row.ImageUrl != nil {
		p.ImageURL = *row.ImageUrl
	}
	return p
}

// withPrices loads the price history of all products in one query.
func (s *Store) withPrices(ctx context.Context, products []Product) ([]Product, error) {
	if len(products) == 0 {
		return products, nil
	}
	ids := make([]int32, len(products))
	index := make(map[int32]int, len(products))
	for i, p := range products {
		ids[i], index[p.ID] = p.ID, i
	}
	prices, err := s.q.ListPrices(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("listing prices: %w", err)
	}
	for _, price := range prices {
		i := index[price.ProductID]
		products[i].Prices = append(products[i].Prices, PricePoint{price.Price, price.RecordedAt})
	}
	return products, nil
}

// ListProducts returns all products, most watched first.
func (s *Store) ListProducts(ctx context.Context) ([]Product, error) {
	rows, err := s.q.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	products := make([]Product, len(rows))
	for i, row := range rows {
		products[i] = product(row.Product, row.UserCount)
	}
	return s.withPrices(ctx, products)
}

// ListUserProducts returns the products a user tracks, in the order added.
func (s *Store) ListUserProducts(ctx context.Context, userID int32) ([]Product, error) {
	rows, err := s.q.ListUserProducts(ctx, userID)
	if err != nil {
		return nil, err
	}
	products := make([]Product, len(rows))
	for i, row := range rows {
		products[i] = product(row.Product, row.UserCount)
	}
	return s.withPrices(ctx, products)
}

func (s *Store) one(ctx context.Context, p Product) (Product, error) {
	products, err := s.withPrices(ctx, []Product{p})
	if err != nil {
		return Product{}, err
	}
	return products[0], nil
}

func (s *Store) Product(ctx context.Context, id int32) (Product, error) {
	row, err := s.q.GetProduct(ctx, id)
	if err != nil {
		return Product{}, translate(err)
	}
	return s.one(ctx, product(row.Product, row.UserCount))
}

func (s *Store) ProductByURL(ctx context.Context, url string) (Product, error) {
	row, err := s.q.GetProductByURL(ctx, url)
	if err != nil {
		return Product{}, translate(err)
	}
	return s.one(ctx, product(row.Product, row.UserCount))
}

// Track adds a product to a user's list. Adding it twice is not an error.
func (s *Store) Track(ctx context.Context, userID, productID int32) error {
	return translate(s.q.TrackProduct(ctx, sqlc.TrackProductParams{UserID: userID, ProductID: productID}))
}

// Untrack removes a product from a user's list and returns its URL.
func (s *Store) Untrack(ctx context.Context, userID, productID int32) (string, error) {
	url, err := s.q.UntrackProduct(ctx, sqlc.UntrackProductParams{UserID: userID, ProductID: productID})
	return url, translate(err)
}

// CreateTracked saves a new product with its first price and adds it to the
// user's list, all or nothing. If another task saved the same URL first, the
// user is added to that product and no second price is recorded.
func (s *Store) CreateTracked(ctx context.Context, userID int32, p NewProduct) error {
	return s.inTx(ctx, func(q *sqlc.Queries) error {
		id, err := q.InsertProduct(ctx, sqlc.InsertProductParams{
			Title:      p.Title,
			Url:        p.URL,
			ImageUrl:   &p.ImageURL,
			Source:     p.Source,
			NextScrape: p.NextScrape,
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows): // the URL already exists
			if id, err = q.GetProductIDByURL(ctx, p.URL); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := q.InsertPrice(ctx, sqlc.InsertPriceParams{ProductID: id, Price: p.Price}); err != nil {
				return err
			}
		}
		return q.TrackProduct(ctx, sqlc.TrackProductParams{UserID: userID, ProductID: id})
	})
}

// DueProducts returns the products whose refresh time has passed.
func (s *Store) DueProducts(ctx context.Context) ([]DueProduct, error) {
	return s.q.ListDueProducts(ctx)
}

// RecordScrape updates a product, appends a price and returns the product URL.
// An empty imageURL keeps the stored image.
func (s *Store) RecordScrape(ctx context.Context, id int32, title, imageURL string, price int32, next time.Time) (string, error) {
	var url string
	err := s.inTx(ctx, func(q *sqlc.Queries) (err error) {
		url, err = q.UpdateScrapedProduct(ctx, sqlc.UpdateScrapedProductParams{
			ID: id, Title: title, ImageUrl: imageURL, NextScrape: next,
		})
		if err != nil {
			return err
		}
		return q.InsertPrice(ctx, sqlc.InsertPriceParams{ProductID: id, Price: price})
	})
	return url, err
}

// Postpone moves a product's next refresh.
func (s *Store) Postpone(ctx context.Context, id int32, next time.Time) error {
	return s.q.PostponeProduct(ctx, sqlc.PostponeProductParams{ID: id, NextScrape: next})
}
