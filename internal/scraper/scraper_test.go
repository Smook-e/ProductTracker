package scraper

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int, header http.Header, body string) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func serve(status int, body string) *Scraper {
	return New(roundTrip(func(*http.Request) (*http.Response, error) {
		return respond(status, nil, body), nil
	}))
}

// The fixtures are hand-written to match the selectors. They test the parsing
// logic, not whether the live sites still use that markup.
func TestScrapeStores(t *testing.T) {
	tests := []struct {
		fixture, url string
		want         Product
	}{
		{"amazon.html", "https://www.amazon.eg/-/en/Keyboard/dp/B0TEST123/ref=sr_1_1?tag=x", Product{
			Title: "Mechanical Keyboard", ImageURL: "https://images.example/keyboard.jpg",
			Source: "www.amazon.eg", URL: "https://www.amazon.eg/dp/B0TEST123", Price: 369950,
		}},
		{"sigma.html", "https://www.sigma-computer.com/item?id=1", Product{
			Title: "Graphics Card", ImageURL: "https://images.example/gpu.jpg",
			Source: "www.sigma-computer.com", URL: "https://www.sigma-computer.com/item?id=1", Price: 2500000,
		}},
		{"hardwaremarket_sale.html", "https://hardwaremarket.net/product/ssd/", Product{
			Title: "SSD 1TB", ImageURL: "https://images.example/ssd.jpg",
			Source: "hardwaremarket.net", URL: "https://hardwaremarket.net/product/ssd/", Price: 399900,
		}},
		{"hardwaremarket_regular.html", "https://hardwaremarket.net/product/ssd/", Product{
			Title: "SSD 1TB", ImageURL: "https://images.example/ssd.jpg",
			Source: "hardwaremarket.net", URL: "https://hardwaremarket.net/product/ssd/", Price: 450000,
		}},
	}
	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			page, err := os.ReadFile("testdata/" + tc.fixture)
			if err != nil {
				t.Fatal(err)
			}
			got, err := serve(http.StatusOK, string(page)).Scrape(context.Background(), tc.url)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestScrapeFailures(t *testing.T) {
	const url = "https://hardwaremarket.net/product/x"
	tests := map[string]struct {
		status    int
		body      string
		permanent bool
	}{
		"not found":    {http.StatusNotFound, "", true},
		"rate limited": {http.StatusTooManyRequests, "", false},
		"server error": {http.StatusServiceUnavailable, "", false},
		"no title":     {http.StatusOK, "<p class=price></p>", true},
		"no price":     {http.StatusOK, `<h1 class="product_title">X</h1>`, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := serve(tc.status, tc.body).Scrape(context.Background(), url)
			if err == nil {
				t.Fatal("expected an error")
			}
			if Permanent(err) != tc.permanent {
				t.Errorf("Permanent(%v) = %v, want %v", err, !tc.permanent, tc.permanent)
			}
		})
	}
}

func TestScrapeBlocksRedirectToUnknownHost(t *testing.T) {
	var requested []string
	s := New(roundTrip(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.Host)
		return respond(http.StatusFound, http.Header{"Location": {"http://169.254.169.254/latest"}}, ""), nil
	}))
	_, err := s.Scrape(context.Background(), "https://www.amazon.eg/dp/B0TEST123")
	if !errors.Is(err, ErrUnsupportedURL) {
		t.Fatalf("got %v, want ErrUnsupportedURL", err)
	}
	if len(requested) != 1 {
		t.Errorf("redirect was followed: %v", requested)
	}
}
