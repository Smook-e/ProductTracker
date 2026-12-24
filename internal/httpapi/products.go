package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Smook-e/ProductTracker/internal/cache"
	"github.com/Smook-e/ProductTracker/internal/scraper"
	"github.com/Smook-e/ProductTracker/internal/store"
)

// PriceBody is one observed price, in cents.
type PriceBody struct {
	Price      int32     `json:"price" doc:"Price in cents"`
	RecordedAt time.Time `json:"recorded_at"`
}

// ProductBody is a product as returned by the API and stored in the cache.
type ProductBody struct {
	ID             int32       `json:"id"`
	Title          string      `json:"title"`
	ImageURL       string      `json:"image_url"`
	Source         string      `json:"source"`
	URL            string      `json:"url"`
	CreatedAt      time.Time   `json:"created_at"`
	NextScrape     time.Time   `json:"next_scrape"`
	PriceHistories []PriceBody `json:"price_histories" nullable:"false"`
	UserCount      int64       `json:"user_count"`
}

type productOutput struct{ Body ProductBody }

type productsOutput struct {
	Body []ProductBody `nullable:"false"`
}

type productIDInput struct {
	ID int32 `path:"product_id" minimum:"1"`
}

type byURLInput struct {
	URL string `query:"url" required:"true" format:"uri"`
}

type trackInput struct {
	Body struct {
		URL string `json:"url" format:"uri" maxLength:"2048" example:"https://www.amazon.eg/dp/B0EXAMPLE"`
	}
}

func productBody(p store.Product) ProductBody {
	prices := make([]PriceBody, len(p.Prices))
	for i, price := range p.Prices {
		prices[i] = PriceBody{price.Price, price.RecordedAt}
	}
	return ProductBody{
		ID: p.ID, Title: p.Title, ImageURL: p.ImageURL, Source: p.Source, URL: p.URL,
		CreatedAt: p.CreatedAt, NextScrape: p.NextScrape, PriceHistories: prices, UserCount: p.UserCount,
	}
}

func productBodies(products []store.Product) []ProductBody {
	bodies := make([]ProductBody, len(products))
	for i, p := range products {
		bodies[i] = productBody(p)
	}
	return bodies
}

// cached returns the value at key, or loads it and caches the result.
func cached[T any](ctx context.Context, s *server, key string, load func() (T, error)) (T, error) {
	var value T
	if raw, ok := s.Cache.Get(ctx, key); ok && json.Unmarshal(raw, &value) == nil {
		return value, nil
	}
	value, err := load()
	if err != nil {
		return value, err
	}
	if raw, err := json.Marshal(value); err == nil {
		s.Cache.Set(ctx, key, raw, s.CacheTTL)
	}
	return value, nil
}

func productError(ctx context.Context, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return huma.Error404NotFound("Product not found")
	}
	return internal(ctx, err)
}

func (s *server) registerProducts(api huma.API) {
	products := []string{"products"}

	huma.Register(api, huma.Operation{
		OperationID: "list-products", Method: http.MethodGet, Path: "/products", Tags: products,
		Summary: "List all products, most watched first",
	}, s.listProducts)

	huma.Register(api, huma.Operation{
		OperationID: "track-product", Method: http.MethodPost, Path: "/products", Tags: products,
		Summary: "Track a product", Security: authenticated, DefaultStatus: http.StatusAccepted,
		Description: "The page is scraped in the background.",
		Errors:      []int{http.StatusUnauthorized, http.StatusUnprocessableEntity, http.StatusServiceUnavailable},
	}, s.trackProduct)

	huma.Register(api, huma.Operation{
		OperationID: "list-my-products", Method: http.MethodGet, Path: "/products/me", Tags: products,
		Summary: "List the products you track", Security: authenticated,
		Errors: []int{http.StatusUnauthorized},
	}, s.listMyProducts)

	huma.Register(api, huma.Operation{
		OperationID: "get-product-by-url", Method: http.MethodGet, Path: "/products/by-url", Tags: products,
		Summary: "Find a product by its URL", Errors: []int{http.StatusNotFound, http.StatusUnprocessableEntity},
	}, s.getProductByURL)

	huma.Register(api, huma.Operation{
		OperationID: "get-product", Method: http.MethodGet, Path: "/products/{product_id}", Tags: products,
		Summary: "Get a product", Errors: []int{http.StatusNotFound},
	}, s.getProduct)

	huma.Register(api, huma.Operation{
		OperationID: "untrack-product", Method: http.MethodDelete, Path: "/products/me/{product_id}", Tags: products,
		Summary: "Stop tracking a product", Security: authenticated, DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, s.untrackProduct)
}

func (s *server) listProducts(ctx context.Context, _ *struct{}) (*productsOutput, error) {
	bodies, err := cached(ctx, s, cache.ListKey, func() ([]ProductBody, error) {
		products, err := s.Store.ListProducts(ctx)
		return productBodies(products), err
	})
	if err != nil {
		return nil, internal(ctx, err)
	}
	return &productsOutput{bodies}, nil
}

func (s *server) listMyProducts(ctx context.Context, _ *struct{}) (*productsOutput, error) {
	products, err := s.Store.ListUserProducts(ctx, userID(ctx))
	if err != nil {
		return nil, internal(ctx, err)
	}
	return &productsOutput{productBodies(products)}, nil
}

func (s *server) getProductByURL(ctx context.Context, in *byURLInput) (*productOutput, error) {
	url, err := scraper.Normalize(in.URL)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	body, err := cached(ctx, s, cache.URLKey(url), func() (ProductBody, error) {
		product, err := s.Store.ProductByURL(ctx, url)
		return productBody(product), err
	})
	if err != nil {
		return nil, productError(ctx, err)
	}
	return &productOutput{body}, nil
}

func (s *server) getProduct(ctx context.Context, in *productIDInput) (*productOutput, error) {
	product, err := s.Store.Product(ctx, in.ID)
	if err != nil {
		return nil, productError(ctx, err)
	}
	return &productOutput{productBody(product)}, nil
}

func (s *server) trackProduct(ctx context.Context, in *trackInput) (*messageOutput, error) {
	url, err := scraper.Normalize(in.Body.URL)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if err := s.Queue.EnqueueScrape(ctx, url, userID(ctx)); err != nil {
		internal(ctx, err) // log it
		return nil, huma.Error503ServiceUnavailable("Could not queue the request, try again")
	}
	return message("Product scrape initiated for URL: " + url), nil
}

func (s *server) untrackProduct(ctx context.Context, in *productIDInput) (*struct{}, error) {
	url, err := s.Store.Untrack(ctx, userID(ctx), in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("Product not found in your list")
	}
	if err != nil {
		return nil, internal(ctx, err)
	}
	cache.Invalidate(ctx, s.Cache, url)
	return nil, nil
}
