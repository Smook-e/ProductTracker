package scraper

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// The first run of digits and separators. Starting at a digit skips the dots
// inside currency labels such as "ج.م".
var numberPattern = regexp.MustCompile(`\d[\d.,]*`)

// ParsePrice converts a displayed price such as "EGP 3,699.00" or "3.699,00"
// to integer cents. It uses no floating point, so "19.99" is exactly 1999.
//
// A single separator followed by exactly three digits is read as a thousands
// separator; followed by one or two digits it is the decimal point.
func ParsePrice(raw string) (int32, error) {
	fail := func() (int32, error) {
		return 0, fmt.Errorf("%w: cannot read price %q", ErrNoData, raw)
	}

	number := strings.TrimRight(numberPattern.FindString(raw), ".,")
	if number == "" {
		return fail()
	}

	whole, fraction := number, ""
	if i := strings.LastIndexAny(number, ".,"); i >= 0 {
		separator := number[i : i+1]
		after := number[i+1:]
		mixed := strings.Contains(number, ".") && strings.Contains(number, ",")
		repeated := strings.Count(number, separator) > 1

		if len(after) <= 2 && !repeated {
			whole, fraction = number[:i], after
		} else if len(after) != 3 || mixed {
			return fail()
		}
	}

	groups := strings.FieldsFunc(whole, func(r rune) bool { return r == '.' || r == ',' })
	for _, group := range groups[1:] {
		if len(group) != 3 {
			return fail()
		}
	}

	fraction += strings.Repeat("0", 2-len(fraction))
	cents, err := strconv.ParseInt(strings.Join(groups, "")+fraction, 10, 64)
	if err != nil || cents <= 0 || cents > math.MaxInt32 {
		return fail()
	}
	return int32(cents), nil
}
