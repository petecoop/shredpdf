package shredpdf

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

func extraFilter(name string, args []any) (any, error) {
	a := args[0]
	switch name {
	case "trim", "replace":
		s, err := scalar(a)
		if err != nil {
			return nil, err
		}
		if name == "trim" {
			return strings.TrimSpace(s), nil
		}
		old, ok := args[1].(string)
		replacement, valid := args[2].(string)
		if !ok || !valid || old == "" {
			return nil, fmt.Errorf("replace expects a non-empty search string and a replacement string")
		}
		if growth := len(replacement) - len(old); growth > 0 && strings.Count(s, old) > (maxExpanded-len(s))/growth {
			return nil, fmt.Errorf("replace result too large")
		}
		return strings.ReplaceAll(s, old, replacement), nil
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
	list, ok := a.([]any)
	if !ok && a != nil {
		return nil, fmt.Errorf("%s expects an array", name)
	}
	if name == "first" || name == "last" {
		if len(list) == 0 {
			return nil, nil
		}
		if name == "first" {
			return list[0], nil
		}
		return list[len(list)-1], nil
	}
	var keys []string
	if len(args) > 1 {
		key, ok := args[1].(string)
		if !ok || key == "" {
			return nil, fmt.Errorf("%s expects a property name", name)
		}
		keys = strings.Split(key, ".")
	}
	if name == "group_by" {
		groups := []any{}
		byKey := map[any]map[string]any{}
		for _, item := range list {
			k := lookup(item, keys)
			if _, err := scalar(k); err != nil {
				return nil, err
			}
			g := byKey[k]
			if g == nil {
				g = map[string]any{"key": k, "items": []any{}}
				byKey[k] = g
				groups = append(groups, g)
			}
			g["items"] = append(g["items"].([]any), item)
		}
		return groups, nil
	}
	// Sort a copy so later expressions see the original order.
	out := slices.Clone(list)
	numeric := false
	for i, v := range out {
		key := lookup(v, keys)
		_, number := key.(float64)
		_, text := key.(string)
		if (!number && !text) || (i > 0 && numeric != number) {
			return nil, fmt.Errorf("sort expects all numbers or all strings")
		}
		numeric = number
	}
	slices.SortStableFunc(out, func(a, b any) int {
		x, y := lookup(a, keys), lookup(b, keys)
		if numeric {
			return cmp.Compare(x.(float64), y.(float64))
		}
		return strings.Compare(x.(string), y.(string))
	})
	return out, nil
}

func lookup(item any, keys []string) any {
	for _, k := range keys {
		m, _ := item.(map[string]any)
		item = m[k]
	}
	return item
}
