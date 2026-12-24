// Package scraper fetches product pages from the supported stores.
package scraper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

var (
	// ErrUnsupportedURL means the URL is not one the service will fetch.
	ErrUnsupportedURL = errors.New("unsupported URL")
	// ErrNoData means the page had no readable title or price.
	ErrNoData = errors.New("product data not found")
)

// StatusError is a non-200 response from a store.
type StatusError int

func (e StatusError) Error() string {
	return fmt.Sprintf("store returned HTTP %d", int(e))
}

// Permanent reports whether retrying soon is pointless.
func Permanent(err error) bool {
	var status StatusError
	if errors.As(err, &status) {
		return status >= 400 && status < 500 && status != http.StatusTooManyRequests
	}
	return errors.Is(err, ErrUnsupportedURL) || errors.Is(err, ErrNoData)
}

// Product is what a scrape reads from a page.
type Product struct {
	Title    string
	ImageURL string
	Source   string // host name of the store
	URL      string // canonical URL
	Price    int32  // in cents
}

const maxPageBytes = 10 << 20

// Scraper fetches and parses product pages.
type Scraper struct {
	client *http.Client
}

// New returns a Scraper. A nil transport means http.DefaultTransport; tests
// pass their own to serve pages without a network.
func New(transport http.RoundTripper) *Scraper {
	return &Scraper{client: &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return checkTarget(req.URL)
		},
	}}
}

// Scrape reads the product at rawURL.
func (s *Scraper) Scrape(ctx context.Context, rawURL string) (Product, error) {
	u, err := parseStoreURL(rawURL)
	if err != nil {
		return Product{}, err
	}
	shop, _ := lookupStore(u.Host)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Product{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 KHTML, like Gecko Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	res, err := s.client.Do(req)
	if err != nil {
		return Product{}, fmt.Errorf("fetching page: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Product{}, StatusError(res.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(io.LimitReader(res.Body, maxPageBytes))
	if err != nil {
		return Product{}, fmt.Errorf("reading page: %w", err)
	}

	title := strings.TrimSpace(doc.Find(shop.title).First().Text())
	if title == "" {
		return Product{}, fmt.Errorf("%w: no title on page", ErrNoData)
	}
	price, err := shop.price(doc)
	if err != nil {
		return Product{}, err
	}

	return Product{
		Title:    title,
		ImageURL: shop.image(doc),
		Source:   u.Host,
		URL:      u.String(),
		Price:    price,
	}, nil
}
