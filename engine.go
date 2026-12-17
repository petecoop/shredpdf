package shredpdf

import (
	"encoding/xml"
	"fmt"
	"maps"
	"strings"
	"sync"
)

// Filter receives a pipeline value followed by its explicit arguments.
// Callbacks may run concurrently. Treat inputs as read-only.
type Filter func(value any, args ...any) (any, error)
type Function func(args ...any) (any, error)

// Engine holds application-specific extensions. Each compilation snapshots the registry.
type Engine struct {
	mu sync.RWMutex
	registry
}
type registry struct {
	filters   map[string]Filter
	functions map[string]Function
	includes  map[string]string
}

func New() *Engine {
	return &Engine{registry: registry{map[string]Filter{}, map[string]Function{}, map[string]string{}}}
}

// RegisterFilter adds a pipeline operation without overriding built-ins.
func (e *Engine) RegisterFilter(name string, f Filter) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, builtin := filters[name]
	if !identifier.MatchString(name) || f == nil || builtin || e.filters[name] != nil {
		return fmt.Errorf("invalid or duplicate filter %q", name)
	}
	if e.filters == nil {
		e.filters = make(map[string]Filter)
	}
	e.filters[name] = f
	return nil
}

// RegisterFunction allows direct calls by name in expressions.
func (e *Engine) RegisterFunction(name string, f Function) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !identifier.MatchString(name) || f == nil || e.functions[name] != nil || name == "not" || name == "true" || name == "false" || name == "null" {
		return fmt.Errorf("invalid or duplicate function %q", name)
	}
	if e.functions == nil {
		e.functions = make(map[string]Function)
	}
	e.functions[name] = f
	return nil
}

// RegisterInclude declares a trusted, plain-text template with one Writer paragraph per line.
func (e *Engine) RegisterInclude(name, source string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.includes[name]; exists || name == "" || len(source) > 1<<20 {
		return fmt.Errorf("invalid or duplicate include %q", name)
	}
	if e.includes == nil {
		e.includes = make(map[string]string)
	}
	e.includes[name] = source
	return nil
}

// Compile binds this engine’s current extensions to a reusable template.
func (e *Engine) Compile(data []byte) (*Template, error) {
	e.mu.RLock()
	r := registry{maps.Clone(e.filters), maps.Clone(e.functions), maps.Clone(e.includes)}
	e.mu.RUnlock()
	return load(data, true, r)
}

// Includes can only reference registered names. Escape all source text before
// parsing it, so fragments cannot insert arbitrary XML or archive references.
func (c *compiler) expand(n *node) error {
	if n.kind == "include" {
		source, ok := c.registry.includes[n.name]
		if !ok {
			return fmt.Errorf("%s: unknown include %q", n.loc, n.name)
		}
		if c.depth >= 12 || c.budget.left < len(source)+1 || c.budget.calls >= 256 {
			return fmt.Errorf("%s: recursive or oversized include %q", n.loc, n.name)
		}
		c.budget.calls++
		c.budget.left -= len(source) + 1
		var b strings.Builder
		if c.format == FormatDOCX {
			b.WriteString(`<root xmlns:w="` + wNS + `">`)
			for line := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(source, "\r\n", "\n"), "\n"), "\n") {
				b.WriteString(`<w:p xmlns:w="` + wNS + `"><w:r><w:t xml:space="preserve">`)
				xml.EscapeText(&b, []byte(line))
				b.WriteString(`</w:t></w:r></w:p>`)
			}
			b.WriteString("</root>")
		} else {
			b.WriteString(`<root xmlns:text="` + textNS + `">`)
			for line := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(source, "\r\n", "\n"), "\n"), "\n") {
				b.WriteString("<text:p xmlns:text=\"" + textNS + "\">")
				xml.EscapeText(&b, []byte(line))
				b.WriteString("</text:p>")
			}
			b.WriteString("</root>")
		}
		child := compiler{file: "include " + n.name, format: c.format, registry: c.registry, depth: c.depth + 1, budget: c.budget}
		sub, err := child.compile([]byte(b.String()))
		if err != nil {
			return err
		}
		// Drop both the compiler container and the synthetic XML root.
		n.children = sub.children[0].children
		return nil
	}
	for _, branch := range [][]*node{n.children, n.other} {
		for _, x := range branch {
			if err := c.expand(x); err != nil {
				return err
			}
		}
	}
	return nil
}

type includeBudget struct{ left, calls int }
