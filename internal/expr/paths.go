package expr

import (
	"fmt"
	"strconv"
	"strings"
)

// IsBinding reports whether name may be assigned by set or loop directives.
func IsBinding(name string) bool {
	switch name {
	case "true", "false", "null", "and", "or", "not", "in", "loop":
		return false
	}
	return identifier.MatchString(name)
}

// Step is one segment of a path: an object key or an array index.
type Step struct {
	Key   string
	Index int // an array index, or KeyStep or AllItems
}

const (
	KeyStep  = -1 // Step selects the object property Key
	AllItems = -2 // Step stands for every array item, in schema paths only
)

// Property renders key as a canonical path suffix: .name or ["odd key"].
func Property(key string) string {
	if identifier.MatchString(key) {
		return "." + key
	}
	return "[" + strconv.Quote(key) + "]"
}
func (p *parser) path(head string) (*Expr, error) {
	e := &Expr{Op: "path", Name: head, Path: []Step{{head, KeyStep}}}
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
			e.Path = append(e.Path, Step{"", i})
			e.Name += "[" + strconv.Itoa(i) + "]"
			continue
		} else if !identifier.MatchString(k) {
			return nil, fmt.Errorf("invalid property %q", k)
		}
		e.Path = append(e.Path, Step{k, KeyStep})
		e.Name += Property(k)
	}
	return e, nil
}

// SchemaSteps reads canonical paths emitted by Property, where [] means AllItems.
func SchemaSteps(path string) []Step {
	var parts []Step
	for len(path) > 0 {
		if strings.HasPrefix(path, "[]") {
			parts = append(parts, Step{"", AllItems})
			path = path[2:]
			continue
		}
		if path[0] == '[' {
			q, err := strconv.QuotedPrefix(path[1:])
			if err != nil || len(path) < len(q)+2 {
				return nil
			}
			k, _ := strconv.Unquote(q)
			parts = append(parts, Step{k, KeyStep})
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
		parts = append(parts, Step{path[:j], KeyStep})
		path = path[j:]
	}
	return parts
}

func (s *Scope) get(path []Step) any {
	for ; s != nil; s = s.Parent {
		v, found := s.Data[path[0].Key]
		if !found {
			continue
		}
		for _, part := range path[1:] {
			if part.Index >= 0 {
				list, _ := v.([]any)
				if part.Index >= len(list) {
					return nil
				}
				v = list[part.Index]
			} else {
				obj, _ := v.(map[string]any)
				v = obj[part.Key]
			}
		}
		return v
	}
	return nil
}
