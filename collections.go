package shredpdf

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
)

func collectionFilter(name string, a any, args []any) (any, error) {
	items, ok := a.([]any)
	if !ok && a != nil {
		return nil, fmt.Errorf("%s expects an array", name)
	}
	if name == "first" || name == "last" {
		if len(items) == 0 {
			return nil, nil
		}
		if name == "first" {
			return items[0], nil
		}
		return items[len(items)-1], nil
	}
	if name == "join" {
		sep, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("join expects a string argument")
		}
		var b strings.Builder
		for j, item := range items {
			v, err := scalar(item)
			if err != nil {
				return nil, err
			}
			if j > 0 {
				if len(sep) > maxExpanded-b.Len() {
					return nil, fmt.Errorf("join result too large")
				}
				b.WriteString(sep)
			}
			if len(v) > maxExpanded-b.Len() {
				return nil, fmt.Errorf("join result too large")
			}
			b.WriteString(v)
		}
		return b.String(), nil
	}
	var keys []string
	var key string
	if len(args) > 0 {
		key, ok = args[0].(string)
		if !ok || (key == "" && (name == "sort" || name == "group_by")) {
			if name == "sort" || name == "group_by" {
				return nil, fmt.Errorf("%s expects a property name", name)
			}
			return nil, fmt.Errorf("%s expects a string argument", name)
		}
		keys = strings.Split(key, ".")
	}
	switch name {
	case "sum":
		var total float64
		for _, item := range items {
			n, ok := lookup(item, keys).(float64)
			if !ok {
				return nil, fmt.Errorf("sum expects numeric field %q", key)
			}
			total += n
		}
		if math.IsInf(total, 0) {
			return nil, fmt.Errorf("sum out of range")
		}
		return total, nil
	case "where":
		target := args[1]
		if _, err := scalar(target); err != nil {
			return nil, err
		}
		result := []any{}
		for _, item := range items {
			v := lookup(item, keys)
			if _, err := scalar(v); err != nil {
				return nil, err
			}
			if v == target {
				result = append(result, item)
			}
		}
		return result, nil
	case "group_by":
		groups := []any{}
		byKey := map[any]map[string]any{}
		for _, item := range items {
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
	case "sort":
		type entry struct {
			item any
			key  any
		}
		entries := make([]entry, len(items))
		numeric := false
		for i, v := range items {
			k := lookup(v, keys)
			_, number := k.(float64)
			_, text := k.(string)
			if (!number && !text) || (i > 0 && numeric != number) {
				return nil, fmt.Errorf("sort expects all numbers or all strings")
			}
			numeric = number
			entries[i] = entry{item: v, key: k}
		}
		if len(entries) <= 1 {
			return slices.Clone(items), nil
		}
		slices.SortStableFunc(entries, func(a, b entry) int {
			if numeric {
				return cmp.Compare(a.key.(float64), b.key.(float64))
			}
			return strings.Compare(a.key.(string), b.key.(string))
		})
		out := make([]any, len(entries))
		for i, e := range entries {
			out[i] = e.item
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown filter %s", name)
}

func lookup(item any, keys []string) any {
	for _, k := range keys {
		m, _ := item.(map[string]any)
		item = m[k]
	}
	return item
}
