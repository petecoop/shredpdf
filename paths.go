package shredpdf

import (
	"fmt"
	"strconv"
	"strings"
)

func binding(name string) bool {
	switch name {
	case "true", "false", "null", "and", "or", "not", "in", "loop":
		return false
	}
	return identifier.MatchString(name)
}

type step struct {
	key   string
	index int // -1 for an object key, -2 for all items during inspection
}

func property(key string) string {
	if identifier.MatchString(key) {
		return "." + key
	}
	return "[" + strconv.Quote(key) + "]"
}
func (p *parser) path(head string) (*expr, error) {
	e := &expr{op: "path", name: head, path: []step{{head, -1}}}
	for p.peek() == "." || p.peek() == "[" {
		bracket := p.take() == "["
		k := p.take()
		if bracket && !p.accept("]") {
			return nil, fmt.Errorf("expected ]")
		}
		if bracket && len(k) > 0 && (k[0] == '"' || k[0] == '\'') {
			k = unquote(k)
		} else if bracket && len(k) > 0 && k[0] >= '0' && k[0] <= '9' {
			i, err := strconv.Atoi(k)
			if err != nil {
				return nil, fmt.Errorf("expected non-negative integer index")
			}
			e.path = append(e.path, step{"", i})
			e.name += "[" + strconv.Itoa(i) + "]"
			continue
		} else if !identifier.MatchString(k) {
			return nil, fmt.Errorf("invalid property %q", k)
		}
		e.path = append(e.path, step{k, -1})
		e.name += property(k)
	}
	return e, nil
}

// schemaSteps reads the canonical paths emitted by property and inspector.
func schemaSteps(path string) []step {
	var parts []step
	for len(path) > 0 {
		if strings.HasPrefix(path, "[]") {
			parts = append(parts, step{"", -2})
			path = path[2:]
			continue
		}
		if path[0] == '[' {
			q, err := strconv.QuotedPrefix(path[1:])
			if err != nil || len(path) < len(q)+2 {
				return nil
			}
			k, _ := strconv.Unquote(q)
			parts = append(parts, step{k, -1})
			path = path[len(q)+2:]
			continue
		}
		path = strings.TrimPrefix(path, ".")
		j := strings.IndexAny(path, ".[")
		if j < 0 {
			j = len(path)
		}
		if j == 0 {
			return nil
		}
		parts = append(parts, step{path[:j], -1})
		path = path[j:]
	}
	return parts
}

func (s *scope) get(path []step) any {
	for ; s != nil; s = s.parent {
		v, found := s.data[path[0].key]
		if !found {
			continue
		}
		for _, part := range path[1:] {
			if part.index >= 0 {
				list, _ := v.([]any)
				if part.index >= len(list) {
					return nil
				}
				v = list[part.index]
			} else {
				obj, _ := v.(map[string]any)
				v = obj[part.key]
			}
		}
		return v
	}
	return nil
}
