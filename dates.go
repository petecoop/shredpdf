package shredpdf

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bep/golocales"
)

// formatDate renders an ISO date or RFC3339 timestamp with a named locale style
// (short, medium, long, full) or a CLDR pattern such as "dd/MM/yyyy".
func formatDate(a any, args []any) (any, error) {
	v, err := scalar(a)
	if err != nil {
		return nil, err
	}
	d, err := time.Parse(time.RFC3339, v)
	if err != nil {
		d, err = time.Parse("2006-01-02", v)
	}
	if err != nil {
		return nil, fmt.Errorf("date expects an ISO date or RFC3339 timestamp, got %q", v)
	}
	pattern, ok := args[0].(string)
	if !ok || pattern == "" {
		return nil, fmt.Errorf("date format must be a style or pattern")
	}
	locale := "en"
	if len(args) > 1 {
		if locale, ok = args[1].(string); !ok || locale == "" {
			return nil, fmt.Errorf("date locale must be a string")
		}
	}
	t := translator(locale)
	switch pattern {
	case "short":
		return t.FormatDateShort(d), nil
	case "medium":
		return t.FormatDateMedium(d), nil
	case "long":
		return t.FormatDateLong(d), nil
	case "full":
		return t.FormatDateFull(d), nil
	}
	return datePattern(d, pattern, t)
}

// translator falls back from a regional locale to its language, then to English.
func translator(locale string) golocales.Translator {
	if t := golocales.New(locale); t != nil {
		return t
	}
	if base, _, ok := strings.Cut(strings.ReplaceAll(locale, "_", "-"), "-"); ok {
		if t := golocales.New(base); t != nil {
			return t
		}
	}
	return golocales.New("en")
}

// datePattern implements the commonly used subset of CLDR date field symbols.
// Text in single quotes is literal and ” is an apostrophe. Other ASCII letters
// are reserved, so an unsupported field is an error rather than literal text.
func datePattern(d time.Time, pattern string, t golocales.Translator) (string, error) {
	var b strings.Builder
	pad := func(n, width int) {
		s := strconv.Itoa(n)
		for i := len(s); i < width; i++ {
			b.WriteByte('0')
		}
		b.WriteString(s)
	}
	for i := 0; i < len(pattern); {
		c := pattern[i]
		if c == '\'' {
			if i+1 < len(pattern) && pattern[i+1] == '\'' {
				b.WriteByte('\'')
				i += 2
				continue
			}
			for i++; ; i++ {
				if i >= len(pattern) {
					return "", fmt.Errorf("unterminated quote in date pattern %q", pattern)
				}
				if pattern[i] != '\'' {
					b.WriteByte(pattern[i])
				} else if i+1 < len(pattern) && pattern[i+1] == '\'' {
					b.WriteByte('\'')
					i++
				} else {
					i++
					break
				}
			}
			continue
		}
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			_, size := utf8.DecodeRuneInString(pattern[i:])
			b.WriteString(pattern[i : i+size])
			i += size
			continue
		}
		n := 1
		for i+n < len(pattern) && pattern[i+n] == c {
			n++
		}
		field := pattern[i : i+n]
		i += n
		switch {
		case c == 'y' && n == 2:
			pad(d.Year()%100, 2)
		case c == 'y':
			pad(d.Year(), n)
		case c == 'Q' && n <= 2:
			pad((int(d.Month())+2)/3, n)
		case c == 'Q' && n == 3:
			b.WriteByte('Q')
			b.WriteByte(byte('0' + (int(d.Month())+2)/3))
		case (c == 'M' || c == 'L') && n <= 2:
			pad(int(d.Month()), n)
		case (c == 'M' || c == 'L') && n == 3:
			b.WriteString(t.MonthsAbbreviated()[d.Month()-1])
		case (c == 'M' || c == 'L') && n == 4:
			b.WriteString(t.MonthsWide()[d.Month()-1])
		case c == 'd' && n <= 2:
			pad(d.Day(), n)
		case c == 'D' && n <= 3:
			pad(d.YearDay(), n)
		case c == 'E' && n <= 3:
			b.WriteString(t.WeekdaysAbbreviated()[d.Weekday()])
		case c == 'E' && n == 4:
			b.WriteString(t.WeekdaysWide()[d.Weekday()])
		case c == 'a' && n <= 3:
			if d.Hour() < 12 {
				b.WriteString("AM")
			} else {
				b.WriteString("PM")
			}
		case c == 'h' && n <= 2:
			pad((d.Hour()+11)%12+1, n)
		case c == 'H' && n <= 2:
			pad(d.Hour(), n)
		case c == 'K' && n <= 2:
			pad(d.Hour()%12, n)
		case c == 'k' && n <= 2:
			pad((d.Hour()+23)%24+1, n)
		case c == 'm' && n <= 2:
			pad(d.Minute(), n)
		case c == 's' && n <= 2:
			pad(d.Second(), n)
		case c == 'S' && n <= 9:
			var frac [9]byte
			ns := d.Nanosecond()
			for j := 8; j >= 0; j-- {
				frac[j] = byte('0' + ns%10)
				ns /= 10
			}
			b.Write(frac[:n])
		case c == 'z' && n <= 3:
			b.WriteString(d.Format("MST"))
		case c == 'Z' && n <= 3:
			b.WriteString(d.Format("-0700"))
		case c == 'Z' && n == 5, c == 'X' && n == 3:
			b.WriteString(d.Format("Z07:00"))
		case c == 'X' && n == 1:
			b.WriteString(d.Format("Z07"))
		case c == 'X' && n == 2:
			b.WriteString(d.Format("Z0700"))
		default:
			return "", fmt.Errorf("unsupported date field %q in %q; quote literal text, as in 'at'", field, pattern)
		}
	}
	return b.String(), nil
}
