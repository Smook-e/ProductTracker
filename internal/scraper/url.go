package scraper

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Normalize validates a product URL and returns its canonical form. Only HTTP(S)
// URLs on a supported store are accepted, which keeps the worker from being
// pointed at internal services.
func Normalize(raw string) (string, error) {
	u, err := parseStoreURL(raw)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func parseStoreURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: not a valid URL", ErrUnsupportedURL)
	}
	if err := checkTarget(u); err != nil {
		return nil, err
	}

	u.Host = strings.ToLower(u.Hostname())
	u.Fragment, u.RawFragment = "", ""
	if u.Path == "" {
		u.Path = "/"
	}

	// Amazon links carry tracking segments; keep only /dp/<product-id>.
	if s, _ := lookupStore(u.Host); s == amazon {
		parts := strings.Split(u.Path, "/")
		if i := slices.Index(parts, "dp"); i >= 0 && i+1 < len(parts) && parts[i+1] != "" {
			u.Path, u.RawPath = "/dp/"+parts[i+1], ""
			u.RawQuery, u.ForceQuery = "", false
		}
	}
	return u, nil
}

// checkTarget is applied to submitted URLs and to every redirect.
func checkTarget(u *url.URL) error {
	defaultPorts := map[string]string{"http": "80", "https": "443"}
	port, ok := defaultPorts[u.Scheme]
	switch {
	case !ok:
		return fmt.Errorf("%w: scheme must be http or https", ErrUnsupportedURL)
	case u.User != nil:
		return fmt.Errorf("%w: credentials are not allowed", ErrUnsupportedURL)
	case u.Port() != "" && u.Port() != port:
		return fmt.Errorf("%w: custom ports are not allowed", ErrUnsupportedURL)
	}
	if _, ok := lookupStore(u.Hostname()); !ok {
		return fmt.Errorf("%w: unsupported store %q", ErrUnsupportedURL, u.Hostname())
	}
	return nil
}

// IsAmazon reports whether a product source host is an Amazon store.
func IsAmazon(host string) bool {
	s, _ := lookupStore(host)
	return s == amazon
}
