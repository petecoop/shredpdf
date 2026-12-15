package shredpdf

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/bojanz/currency"
)

// Formatters are immutable once built, so one per locale is shared across renders.
var currencyFormatters = map[string]*currency.Formatter{}
var formatterMu sync.RWMutex

func currencyFormatter(locale string) *currency.Formatter {
	formatterMu.RLock()
	f := currencyFormatters[locale]
	formatterMu.RUnlock()
	if f != nil {
		return f
	}
	formatterMu.Lock()
	defer formatterMu.Unlock()
	if f = currencyFormatters[locale]; f != nil {
		return f
	}
	f = currency.NewFormatter(currency.NewLocale(locale))
	if len(currencyFormatters) < 128 {
		currencyFormatters[strings.Clone(locale)] = f
	}
	return f
}

// formatCurrency renders an amount in any ISO 4217 currency using CLDR data:
// the locale decides symbol, symbol position, separators and grouping, and the
// currency decides the number of decimals (JPY 0, GBP 2, KWD 3).
func formatCurrency(a any, args []any) (any, error) {
	n, ok := a.(float64)
	if !ok {
		return nil, fmt.Errorf("currency expects number")
	}
	code, _ := args[0].(string)
	locale := "en"
	if len(args) > 1 {
		if locale, ok = args[1].(string); !ok || locale == "" || len(locale) > 64 {
			return nil, fmt.Errorf("currency locale must be a string")
		}
	}
	amount, err := currency.NewAmount(strconv.FormatFloat(n, 'f', -1, 64), strings.ToUpper(code))
	if err != nil {
		return nil, fmt.Errorf("unknown currency code %q", code)
	}
	return currencyFormatter(locale).Format(amount.Round()), nil
}
