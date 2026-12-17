package expr

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxResult bounds strings that filters build, matching the renderer's output limit.
const maxResult = 64 << 20

func applyFilter(name string, args []any) (any, error) {
	a := args[0]
	switch name {
	case "currency":
		return formatCurrency(a, args[1:])
	case "date":
		return formatDate(a, args[1:])
	case "first", "last", "join", "sum", "where", "group_by", "sort":
		return collectionFilter(name, a, args[1:])
	case "length":
		if items, ok := a.([]any); ok {
			return float64(len(items)), nil
		}
		v, err := Scalar(a)
		if err != nil {
			return nil, err
		}
		return float64(utf8.RuneCountInString(v)), nil
	case "upper", "lower", "trim", "replace":
		s, err := Scalar(a)
		if err != nil {
			return nil, err
		}
		switch name {
		case "upper":
			return strings.ToUpper(s), nil
		case "lower":
			return strings.ToLower(s), nil
		case "trim":
			return strings.TrimSpace(s), nil
		}
		old, ok := args[1].(string)
		replacement, valid := args[2].(string)
		if !ok || !valid || old == "" {
			return nil, fmt.Errorf("replace expects a non-empty search string and a replacement string")
		}
		if growth := len(replacement) - len(old); growth > 0 && strings.Count(s, old) > (maxResult-len(s))/growth {
			return nil, fmt.Errorf("replace result too large")
		}
		return strings.ReplaceAll(s, old, replacement), nil
	case "number":
		n, ok := a.(float64)
		d, dok := args[1].(float64)
		if !ok || !dok || d < 0 || d > 15 || d != math.Trunc(d) {
			return nil, fmt.Errorf("number expects a numeric value and 0–15 decimal places")
		}
		return strconv.FormatFloat(n, 'f', int(d), 64), nil
	case "round", "percent":
		n, ok := a.(float64)
		places := 0.0
		if len(args) > 1 && ok {
			places, ok = args[1].(float64)
		}
		if !ok || places < 0 || places > 15 || math.Trunc(places) != places {
			return nil, fmt.Errorf("%s expects a number and 0–15 decimal places", name)
		}
		if name == "percent" {
			n *= 100
			if math.IsInf(n, 0) {
				return nil, fmt.Errorf("percentage out of range")
			}
			return strconv.FormatFloat(n, 'f', int(places), 64) + "%", nil
		}
		scale := math.Pow10(int(places))
		if math.IsInf(n*scale, 0) {
			return n, nil
		}
		return math.Round(n*scale) / scale, nil
	}
	return nil, fmt.Errorf("unknown filter %s", name)
}
