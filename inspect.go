package shredpdf

import (
	"fmt"
	"maps"
	"slices"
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
	Locations []string `json:"locations,omitempty"`
}

// InspectOptions selects additional details for an inspection report.
type InspectOptions struct {
	Verbose bool // Include variable and AST source locations.
	AST     bool // Include template operations grouped by XML part.
}

type Inspection struct {
	AST       map[string][]Node `json:"ast,omitempty"`
	Variables []*Variable       `json:"variables"`
	Schema    *Schema           `json:"schema"`
	Warnings  []string          `json:"warnings,omitempty"`
}
type alias struct {
	path     string
	filtered bool
	// A group is synthetic. Only its items property refers to the input array.
	group bool
}
type inspector struct {
	verbose bool
	fields  map[string]*field
	Inspection
	vars    map[string]*Variable
	aliases map[string]alias
}

// compactInspect caches a read-only compact inspection for internal validation.
func (t *Template) compactInspect() Inspection {
	t.inspectOnce.Do(func() {
		t.compact = t.InspectWithOptions(InspectOptions{})
	})
	return t.compact
}

// Inspect returns the full variable report, including source locations.
func (t *Template) Inspect() Inspection {
	return t.InspectWithOptions(InspectOptions{Verbose: true})
}

// InspectWithOptions returns a compact report unless additional details are requested.
func (t *Template) InspectWithOptions(opts InspectOptions) Inspection {
	i := inspector{verbose: opts.Verbose, fields: t.fields, vars: map[string]*Variable{}, aliases: map[string]alias{}, Inspection: Inspection{Schema: &Schema{Type: "object"}, Variables: []*Variable{}}}
	for _, file := range []string{"content.xml", "styles.xml"} {
		if n := t.parts[file]; n != nil {
			i.aliases = map[string]alias{}
			i.visit(n, true)
		}
	}
	if opts.AST {
		i.AST = t.ast(opts.Verbose)
	}
	return i.Inspection
}
func (i *inspector) resolve(e *expr) alias {
	head := e.path[0].key
	if head == "loop" {
		return alias{}
	}
	a, found := i.aliases[head]
	if !found {
		a.path = head
	}
	if a.path == "" {
		return a
	}
	tail := e.path[1:]
	if a.group {
		if len(tail) == 0 || tail[0].key != "items" {
			return alias{}
		}
		tail = tail[1:]
		a.group = false
	}
	for _, part := range tail {
		if part.index >= 0 {
			a.path += "[]"
			a.filtered = true
		} else {
			a.path += property(part.key)
		}
	}
	return a
}
func (i *inspector) source(e *expr) alias {
	filtered := false
	for e.op == "filter" && (e.name == "where" || e.name == "sort") {
		filtered = filtered || e.name == "where"
		e = e.args[0]
	}
	if e.op == "filter" && (e.name == "first" || e.name == "last") {
		a := i.source(e.args[0])
		if a.path != "" {
			a.path += "[]"
			a.filtered = true
		}
		return a
	}
	if e.op != "path" {
		return alias{}
	}
	a := i.resolve(e)
	a.filtered = a.filtered || filtered
	return a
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
	if i.verbose && (len(v.Locations) == 0 || v.Locations[len(v.Locations)-1] != loc) {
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
	parts := schemaSteps(path)
	// Each array's presence is inferred at its use site. Requiring an
	// item property must never make the collection itself mandatory.
	start := 0
	for j, part := range parts {
		if part.index == -2 {
			start = j + 1
		}
	}
	prefix := ""
	for j, part := range parts {
		if part.index == -2 {
			prefix += "[]"
			s.Type = "array"
			if s.Items == nil {
				s.Items = &Schema{}
			}
			s = s.Items
			continue
		}
		k := part.key
		if j == 0 {
			prefix = k
		} else {
			prefix += property(k)
		}
		s.Type = "object"
		if s.Properties == nil {
			s.Properties = map[string]*Schema{}
		}
		if s.Properties[k] == nil {
			s.Properties[k] = &Schema{}
		}
		declaration := i.fields[prefix]
		optional := declaration != nil && declaration.required != nil && !*declaration.required
		if required && j >= start && !optional {
			if pos, found := slices.BinarySearch(s.Required, k); !found {
				s.Required = slices.Insert(s.Required, pos, k)
			}
		}
		s = s.Properties[k]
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
		a := i.resolve(e)
		if a.path != "" {
			// Infer the array even when a template only indexes into it.
			for j, part := range e.path {
				if part.index >= 0 {
					prefix := *e
					prefix.path = e.path[:j]
					parent := i.resolve(&prefix)
					i.add(parent.path, "array", loc, required && !parent.filtered)
				}
			}
			i.add(a.path, kind, loc, required && !a.filtered)
		}
		return
	}
	if e.op == "filter" && (e.name == "sum" || e.name == "where" || e.name == "group_by" || e.name == "sort") && len(e.args) > 1 {
		if key, ok := e.args[1].value.(string); ok {
			source := i.source(e.args[0])
			if source.path != "" {
				hint := ""
				if e.name == "sum" {
					hint = "number"
				}
				if e.name == "where" {
					switch e.args[2].value.(type) {
					case bool:
						hint = "boolean"
					case string:
						hint = "string"
					case float64:
						hint = "number"
					}
				}
				path := source.path + "[]"
				for _, k := range strings.Split(key, ".") {
					path += property(k)
				}
				i.add(path, hint, loc, required && !source.filtered && (e.name == "sum" || e.name == "sort"))
			}
		}
	}
	for j, a := range e.args {
		hint := ""
		req := required
		switch e.op {
		case "filter":
			if e.name == "default" {
				hint = kind
				req = false
			} else if j == 0 {
				hint = filterTypes[e.name]
			} else if e.name == "number" || e.name == "round" || e.name == "percent" {
				hint = "number"
			}
		case "in":
			if j == 1 {
				hint = "array"
			}
		case "and", "or", "&&", "||":
			if j > 0 {
				req = false
			}
		case "+", "-", "*", "/", "<", ">", "<=", ">=":
			hint = "number"
		case "??":
			hint = kind
			req = false
		case "unary":
			if e.name == "-" {
				hint = "number"
			}
		}
		i.expression(a, hint, loc, req)
	}
}

var filterTypes = map[string]string{
	"upper": "string", "lower": "string", "trim": "string", "replace": "string",
	"currency": "number", "date": "date", "number": "number", "round": "number", "percent": "number",
	"sum": "array", "where": "array", "join": "array", "sort": "array", "group_by": "array", "first": "array", "last": "array",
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
		i.expression(n.value, kind, n.loc, required && !(kind == "array" && len(n.other) > 0))
		if n.kind == "set" {
			i.aliases[n.name] = i.source(n.value)
			return
		}
	}
	outer := i.aliases
	switch n.kind {
	case "for", "page", "rows":
		i.aliases = maps.Clone(outer)
		var item alias
		if n.value.op == "filter" && n.value.name == "group_by" {
			item = i.source(n.value.args[0])
			item.group = true
		} else {
			item = i.source(n.value)
			if item.path != "" {
				item.path += "[]"
			}
		}
		if item.path == "" {
			i.Warnings = append(i.Warnings, n.loc+": cannot infer computed collection fields")
		}
		i.aliases[n.name] = item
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
	return t.compactInspect().Schema.validate(t.defaults(m), "$")
}
func (s *Schema) validate(data any, path string) error {
	ok := true
	switch s.Type {
	case "object":
		var obj map[string]any
		obj, ok = data.(map[string]any)
		if ok {
			for _, key := range s.Required {
				if v, present := obj[key]; !present || v == nil {
					return fmt.Errorf("%s.%s is required", path, key)
				}
			}
			for key, value := range obj {
				if child := s.Properties[key]; child != nil {
					if value == nil && !slices.Contains(s.Required, key) {
						continue
					}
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
	for _, v := range t.compactInspect().Variables {
		s := available
		for _, part := range schemaSteps(v.Path) {
			if s == nil {
				return fmt.Errorf("unknown field %s", v.Path)
			}
			if part.index == -2 {
				if s.Type != "array" {
					return fmt.Errorf("%s needs an array", v.Path)
				}
				s = s.Items
			} else {
				s = s.Properties[part.key]
				if s == nil {
					return fmt.Errorf("unknown field %s", v.Path)
				}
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
