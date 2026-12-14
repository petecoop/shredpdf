package shredpdf

import (
	"strings"
	"testing"
)

func TestCurrency(t *testing.T) {
	for _, c := range []struct {
		n    float64
		args []any
		want string
	}{
		{1234.5, []any{"GBP"}, "£1,234.50"},
		{-1234.505, []any{"usd"}, "-$1,234.51"},
		{1234.5, []any{"JPY"}, "¥1,235"},
		{12, []any{"KWD"}, "KWD 12.000"},
		{1234.5, []any{"EUR", "de"}, "1.234,50 €"},
		{1234.5, []any{"INR", "hi"}, "₹1,234.50"},
		{1234567, []any{"INR", "en-IN"}, "₹12,34,567.00"},
		{12, []any{"CHF", "de-CH"}, "CHF 12.00"},
	} {
		got, err := formatCurrency(c.n, c.args)
		if err != nil || got != c.want {
			t.Errorf("%v %v = %q, %v; want %q", c.n, c.args, got, err, c.want)
		}
	}
	if _, err := formatCurrency(1.0, []any{"XYZ"}); err == nil {
		t.Error("expected unknown currency error")
	}
	tpl := fixture(t, `<t:p>{{ a | currency("EUR", "fr") }} {{ a | currency("GBP") }}</t:p>`)
	if b := rendered(t, tpl, map[string]any{"a": 9.99}); !strings.Contains(b, "9,99 € £9.99") {
		t.Fatal(b)
	}
}
