package shredpdf

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func collection(name string, a any, args []any) (any, error) {
	if name == "number" {
		n, ok := a.(float64)
		d, dok := args[0].(float64)
		if !ok || !dok || d < 0 || d > 15 || d != math.Trunc(d) {
			return nil, fmt.Errorf("number expects a numeric value and 0–15 decimal places")
		}
		return strconv.FormatFloat(n, 'f', int(d), 64), nil
	}
	items, ok := a.([]any)
	if !ok && a != nil {
		return nil, fmt.Errorf("%s expects an array", name)
	}
	key, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("%s expects a string argument", name)
	}
	if name == "join" {
		var b strings.Builder
		for j, item := range items {
			v, err := scalar(item)
			if err != nil {
				return nil, err
			}
			if j > 0 {
				if len(key) > maxExpanded-b.Len() {
					return nil, fmt.Errorf("join result too large")
				}
				b.WriteString(key)
			}
			if len(v) > maxExpanded-b.Len() {
				return nil, fmt.Errorf("join result too large")
			}
			b.WriteString(v)
		}
		return b.String(), nil
	}
	var total float64
	result := []any{}
	keys := strings.Split(key, ".")
	for _, item := range items {
		v := item
		for _, k := range keys {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		if name == "sum" {
			n, ok := v.(float64)
			if !ok {
				return nil, fmt.Errorf("sum expects numeric field %q", key)
			}
			total += n
		} else {
			if _, err := scalar(v); err != nil {
				return nil, err
			}
			if _, err := scalar(args[1]); err != nil {
				return nil, err
			}
			if v == args[1] {
				result = append(result, item)
			}
		}
	}
	if name == "sum" {
		if math.IsInf(total, 0) {
			return nil, fmt.Errorf("sum out of range")
		}
		return total, nil
	}
	return result, nil
}
