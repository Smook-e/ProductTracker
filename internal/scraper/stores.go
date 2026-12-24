package scraper

import (
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// store describes how to read a product page of one shop.
type store struct {
	title string
	price func(*goquery.Document) (int32, error)
	image func(*goquery.Document) string
}

var amazon = &store{
	title: "span#productTitle",
	price: amazonPrice,
	image: func(doc *goquery.Document) string {
		return doc.Find("#landingImage").AttrOr("src", "")
	},
}

var sigma = &store{
	title: "h1.text-2xl.font-semibold.text-sigma-blue-600",
	price: textPrice("span.text-3xl"),
	image: openGraphImage,
}

var hardwareMarket = &store{
	title: "h1.product_title",
	price: wooCommercePrice,
	image: openGraphImage,
}

// stores is the allowlist of hosts the service will fetch, without "www.".
var stores = map[string]*store{
	"amazon.ae":          amazon,
	"amazon.ca":          amazon,
	"amazon.co.uk":       amazon,
	"amazon.com":         amazon,
	"amazon.de":          amazon,
	"amazon.eg":          amazon,
	"amazon.es":          amazon,
	"amazon.fr":          amazon,
	"amazon.it":          amazon,
	"amazon.sa":          amazon,
	"sigma-computer.com": sigma,
	"hardwaremarket.net": hardwareMarket,
}

func lookupStore(hostname string) (*store, bool) {
	s, ok := stores[strings.TrimPrefix(strings.ToLower(hostname), "www.")]
	return s, ok
}

func textPrice(selector string) func(*goquery.Document) (int32, error) {
	return func(doc *goquery.Document) (int32, error) {
		return ParsePrice(strings.TrimSpace(doc.Find(selector).First().Text()))
	}
}

// Amazon splits a price into "a-price-whole" and "a-price-fraction". The whole
// part holds only an integer and punctuation, whatever the locale.
func amazonPrice(doc *goquery.Document) (int32, error) {
	whole := doc.Find("span.a-price-whole").First()
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, whole.Text())

	fraction := strings.TrimSpace(whole.Parent().Find("span.a-price-fraction").First().Text())
	if len(fraction) != 2 {
		fraction = "00"
	}
	if digits == "" {
		return 0, fmt.Errorf("%w: no price on page", ErrNoData)
	}
	return ParsePrice(digits + "." + fraction)
}

// wooCommercePrice reads the first price block, which belongs to the main
// product. A discounted price sits inside <ins>; a regular one does not.
func wooCommercePrice(doc *goquery.Document) (int32, error) {
	block := doc.Find("p.price").First()
	amount := block.Find("ins span.woocommerce-Price-amount bdi").First()
	if amount.Length() == 0 {
		amount = block.ChildrenFiltered("span.woocommerce-Price-amount").Find("bdi").First()
	}
	return ParsePrice(strings.TrimSpace(amount.Text()))
}

func openGraphImage(doc *goquery.Document) string {
	return doc.Find(`meta[property="og:image"]`).AttrOr("content", "")
}
