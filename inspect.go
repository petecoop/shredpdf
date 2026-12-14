package shredpdf

import (
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
)

// Schema is a JSON Schema subset. No type constraint means the type is unknown.
type Schema struct {
	Title      string             `json:"title,omitempty"`
	Default    any                `json:"default,omitempty"`
	Type       string             `json:"type,omitempty"`
	Format     string             `json:"format,omitempty"`
	Properties map[string]*Schema `json:"properties,omitempty"`
	Items      *Schema            `json:"items,omitempty"`
	Required   []string           `json:"required,omitempty"`
}
type Variable struct {
	Label     string   `json:"label,omitempty"`
	Path      string   `json:"path"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Locations []string `json:"locations"`
}
type Inspection struct {
	Variables []*Variable `json:"variables"`
	Schema    *Schema     `json:"schema"`
	Warnings  []string    `json:"warnings,omitempty"`
}
type inspector struct {
	fields map[string]*field
	Inspection
	vars    map[string]*Variable
	aliases map[string]string
}

func (t *Template) Inspect() Inspection {
	i := inspector{fields: t.fields, vars: map[string]*Variable{}, aliases: map[string]string{}, Inspection: Inspection{Schema: &Schema{Type: "object"}, Variables: []*Variable{}}}
	for _, file := range []string{"content.xml", "styles.xml"} {
		if n := t.parts[file]; n != nil {
			i.aliases = map[string]string{}
			i.visit(n, true)
		}
	}
	return i.Inspection
}
func (i *inspector) path(s string) string {
	head, tail, ok := strings.Cut(s, ".")
	if head == "loop" {
		return ""
	}
	if a, found := i.aliases[head]; found {
		if a == "" {
			return ""
		}
		if ok {
			return a + "." + tail
		}
		return a
	}
	return s
}
func (i *inspector) add(path, kind, loc string, required bool) {
	if path == "" {
		return
	}
	v := i.vars[path]
	if v == nil {
		v = &Variable{Path: path, Type: "unknown"}
		i.vars[path] = v
		i.Variables = append(i.Variables, v)
	}
	if len(v.Locations) == 0 || v.Locations[len(v.Locations)-1] != loc {
		v.Locations = append(v.Locations, loc)
	}
	f := i.fields[path]
	if f != nil {
		v.Label = f.label
		if f.kind != "" {
			kind = f.kind
		}
		if f.required != nil {
			required = *f.required
		} else if f.fallback != nil {
			required = false
		}
	}
	if kind != "" {
		if v.Type != "unknown" && v.Type != kind {
			i.Warnings = append(i.Warnings, "conflicting types for "+path)
		} else {
			v.Type = kind
		}
	}
	v.Required = v.Required || required
	s := i.Schema
	for _, k := range strings.Split(path, ".") {
		array := strings.HasSuffix(k, "[]")
		k = strings.TrimSuffix(k, "[]")
		s.Type = "object"
		if s.Properties == nil {
			s.Properties = map[string]*Schema{}
		}
		if s.Properties[k] == nil {
			s.Properties[k] = &Schema{}
		}
		if required {
			j := sort.SearchStrings(s.Required, k)
			if j == len(s.Required) || s.Required[j] != k {
				s.Required = append(s.Required, k)
				sort.Strings(s.Required)
			}
		}
		s = s.Properties[k]
		if array {
			s.Type = "array"
			if s.Items == nil {
				s.Items = &Schema{}
			}
			s = s.Items
		}
	}
	if f != nil {
		s.Title = f.label
		s.Default = f.fallback
	}
	switch v.Type {
	case "date", "image":
		s.Type = "string"
		if v.Type == "date" {
			s.Format = "date"
		}
	case "unknown":
	default:
		s.Type = v.Type
	}
}
func (i *inspector) expression(e *expr, kind, loc string, required bool) {
	if e.op == "path" {
		i.add(i.path(e.name), kind, loc, required)
		return
	}
	if e.op == "filter" && (e.name == "sum" || e.name == "where") {
		if key, ok := e.args[1].value.(string); ok {
			path := i.source(e.args[0])
			if path != "" {
				kind := "number"
				if e.name == "where" {
					kind = ""
					switch e.args[2].value.(type) {
					case bool:
						kind = "boolean"
					case string:
						kind = "string"
					case float64:
						kind = "number"
					}
				}
				i.add(path+"[]."+key, kind, loc, required)
			}
		}
	}
	for j, a := range e.args {
		hint := ""
		req := required
		switch e.op {
		case "filter":
			if j == 0 {
				hint = map[string]string{"upper": "string", "lower": "string", "currency": "number", "date": "date", "number": "number", "sum": "array", "where": "array", "join": "array"}[e.name]
				if e.name == "default" {
					req = false
				}
			}
		case "+", "-", "*", "/", "<", ">", "<=", ">=":
			hint = "number"
		case "??":
			req = false
		case "unary":
			if e.name == "-" {
				hint = "number"
			}
		}
		i.expression(a, hint, loc, req)
	}
}
func (i *inspector) source(e *expr) string {
	for e.op == "filter" && e.name == "where" {
		e = e.args[0]
	}
	if e.op == "path" {
		return i.path(e.name)
	}
	return ""
}
func (i *inspector) visit(n *node, required bool) {
	if f := n.field; f != nil {
		i.add(f.path, f.kind, n.loc, false)
	}
	if n.value != nil {
		kind := ""
		switch n.kind {
		case "image":
			kind = "image"
		case "if":
			required = false
		case "for", "rows", "page":
			kind = "array"
		}
		i.expression(n.value, kind, n.loc, required)
		if n.kind == "set" {
			i.aliases[n.name] = i.source(n.value)
			return
		}
	}
	outer := i.aliases
	switch n.kind {
	case "for", "page", "rows":
		i.aliases = maps.Clone(outer)
		path := i.source(n.value)
		if path != "" {
			path += "[]"
		} else {
			i.Warnings = append(i.Warnings, n.loc+": cannot infer computed collection fields")
		}
		i.aliases[n.name] = path
	case "if":
		i.aliases = maps.Clone(outer)
	}
	for _, child := range n.children {
		i.visit(child, required)
	}
	if len(n.other) > 0 {
		i.aliases = maps.Clone(outer)
		for _, child := range n.other {
			i.visit(child, false)
		}
	}
	i.aliases = outer
}

// Validate checks a JSON-compatible value against the inferred input schema.
func (t *Template) Validate(data any) error {
	m, err := normalize(data)
	if err != nil {
		return err
	}
	return t.Inspect().Schema.validate(t.defaults(m), "$")
}
func (s *Schema) validate(data any, path string) error {
	ok := true
	switch s.Type {
	case "object":
		var obj map[string]any
		obj, ok = data.(map[string]any)
		if ok {
			for _, key := range s.Required {
				if _, present := obj[key]; !present {
					return fmt.Errorf("%s.%s is required", path, key)
				}
			}
			for key, value := range obj {
				if child := s.Properties[key]; child != nil {
					if err := child.validate(value, path+"."+key); err != nil {
						return err
					}
				}
			}
		}
	case "array":
		var list []any
		list, ok = data.([]any)
		if ok && s.Items != nil {
			for j, v := range list {
				if err := s.Items.validate(v, fmt.Sprintf("%s[%d]", path, j)); err != nil {
					return err
				}
			}
		}
	case "boolean":
		_, ok = data.(bool)
	case "number":
		_, ok = data.(float64)
	case "string":
		var value string
		value, ok = data.(string)
		if ok && s.Format == "date" {
			if _, err := time.Parse("2006-01-02", value); err != nil {
				if _, err = time.Parse(time.RFC3339, value); err != nil {
					return fmt.Errorf("%s: expected date", path)
				}
			}
		}
	}
	if !ok {
		return fmt.Errorf("%s: expected %s", path, s.Type)
	}
	return nil
}

// ValidateSchema checks the template's referenced paths against an application's
// available fields. It accepts the same object/array subset emitted by Inspect.
func (t *Template) ValidateSchema(available *Schema) error {
	for _, v := range t.Inspect().Variables {
		s := available
		for _, k := range strings.Split(v.Path, ".") {
			if s == nil {
				return fmt.Errorf("unknown field %s", v.Path)
			}
			s = s.Properties[strings.TrimSuffix(k, "[]")]
			if s == nil {
				return fmt.Errorf("unknown field %s", v.Path)
			}
			if strings.HasSuffix(k, "[]") {
				if s.Type != "array" {
					return fmt.Errorf("%s needs an array", v.Path)
				}
				s = s.Items
			}
		}
		kind := v.Type
		if kind == "date" || kind == "image" {
			kind = "string"
		}
		if s != nil && s.Type != "" && kind != "unknown" && s.Type != kind && !(kind == "number" && s.Type == "integer") {
			return fmt.Errorf("%s expects %s, schema provides %s", v.Path, kind, s.Type)
		}
	}
	return nil
}
