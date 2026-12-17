package engine

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/petecoop/shredpdf/internal/expr"
)

type field struct {
	path, kind, label string
	required          *bool
	fallback          any
}

var attr = regexp.MustCompile(`^([a-z]+)=("[^"]*"|'[^']*'|[^\s]+)(?:\s+|$)`)

func parseField(arg string) (*field, error) {
	words := strings.Fields(arg)
	if len(words) == 0 {
		return nil, fmt.Errorf("field requires a path")
	}
	e, err := expr.Parse(words[0])
	if err != nil || e.Op != "path" || strings.Contains(e.Name, "[") {
		return nil, fmt.Errorf("invalid field path")
	}
	f := &field{path: e.Name}
	rest := strings.TrimSpace(arg[len(words[0]):])
	for rest != "" {
		a := attr.FindStringSubmatch(rest)
		if a == nil {
			return nil, fmt.Errorf("invalid field options near %.40q", rest)
		}
		rest = rest[len(a[0]):]
		v := a[2]
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		switch a[1] {
		case "label":
			f.label = v
		case "type":
			switch v {
			case "text":
				v = "string"
			case "string", "image", "date", "number", "boolean", "array":
			default:
				return nil, fmt.Errorf("unknown field type %q", v)
			}
			f.kind = v
		case "required":
			if v != "true" && v != "false" {
				return nil, fmt.Errorf("expected required=true or false")
			}
			b := v == "true"
			f.required = &b
		case "default":
			e, err := expr.Parse(a[2])
			if err == nil && e.Op == "unary" && e.Name == "-" && e.Args[0].Op == "literal" {
				if n, ok := e.Args[0].Value.(float64); ok {
					e = &expr.Expr{Op: "literal", Value: -n}
				}
			}
			if err != nil || e.Op != "literal" {
				return nil, fmt.Errorf("expected literal default")
			}
			f.fallback = e.Value
		default:
			return nil, fmt.Errorf("unknown field option %q", a[1])
		}
	}
	return f, nil
}
func (t *Template) defaults(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	for _, f := range t.fields {
		if f.fallback == nil {
			continue
		}
		keys := strings.Split(f.path, ".")
		obj := m
		for _, k := range keys[:len(keys)-1] {
			if obj[k] == nil {
				obj[k] = map[string]any{}
			}
			obj, _ = obj[k].(map[string]any)
			if obj == nil {
				break
			}
		}
		last := keys[len(keys)-1]
		if obj != nil && obj[last] == nil {
			obj[last] = f.fallback
		}
	}
	return m
}
