package scraper

import (
	"errors"
	"testing"
)

func TestParsePrice(t *testing.T) {
	tests := []struct {
		raw  string
		want int32
	}{
		{"19.99", 1999}, // the float version returned 1998
		{"8.20", 820},   // and 819 here
		{"EGP 3,699.00", 369900},
		{"3,699.00 ج.م", 369900}, // returned 369
		{"ج.م 3,699.00", 369900},
		{"3.699,00", 369900},
		{"3,699.", 369900},
		{"3,699", 369900},
		{"3.699", 369900},
		{"1234,56", 123456},
		{"12,5", 1250},
		{"1,234,567", 123456700},
		{"3,699.00\u00a0EGP", 369900},
		{"45", 4500},
	}
	for _, tc := range tests {
		got, err := ParsePrice(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("ParsePrice(%q) = %d, %v; want %d", tc.raw, got, err, tc.want)
		}
	}
}

func TestParsePriceRejects(t *testing.T) {
	for _, raw := range []string{"", "Call for price", "ج.م", "0", "0.00", "1,23,456", "12,3456", "1.234,567", "99999999.00"} {
		if got, err := ParsePrice(raw); !errors.Is(err, ErrNoData) {
			t.Errorf("ParsePrice(%q) = %d, %v; want ErrNoData", raw, got, err)
		}
	}
}
