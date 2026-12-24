package scraper

import (
	"errors"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := map[string]string{
		"  https://WWW.Amazon.EG/-/en/Thing/dp/B01?th=1#x ": "https://www.amazon.eg/dp/B01",
		"https://www.amazon.com/gp/product/B01":             "https://www.amazon.com/gp/product/B01",
		"https://hardwaremarket.net:443/product/a?v=1":      "https://hardwaremarket.net/product/a?v=1",
		"https://sigma-computer.com":                        "https://sigma-computer.com/",
		"https://hardwaremarket.net/product/شاشة":           "https://hardwaremarket.net/product/%D8%B4%D8%A7%D8%B4%D8%A9",
	}
	for in, want := range tests {
		got, err := Normalize(in)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestNormalizeRejects(t *testing.T) {
	for _, in := range []string{
		"",
		"not a url",
		"ftp://amazon.eg/dp/B01",
		"http://localhost:6379/",
		"http://redis:6379/",
		"http://169.254.169.254/latest/meta-data",
		"https://amazon.attacker.example/dp/B01",
		"https://amazon.eg.attacker.example/dp/B01",
		"https://user:pass@amazon.eg/dp/B01",
		"https://amazon.eg:8443/dp/B01",
		"https://amazon.eg@attacker.example/",
	} {
		if got, err := Normalize(in); !errors.Is(err, ErrUnsupportedURL) {
			t.Errorf("Normalize(%q) = %q, %v; want ErrUnsupportedURL", in, got, err)
		}
	}
}
