package engine

import (
	"fmt"
	"maps"
	"sync"

	"github.com/petecoop/shredpdf/internal/expr"
)

// Filter and Function are the extension callbacks bound at parse time.
type (
	Filter   = expr.Filter
	Function = expr.Function
)

// Engine holds application-specific extensions. Each compilation snapshots the registry.
type Engine struct {
	mu sync.RWMutex
	registry
}
type registry struct {
	expr.Registry
	includes map[string]string
}

func New() *Engine {
	return &Engine{registry: registry{expr.Registry{Filters: map[string]Filter{}, Functions: map[string]Function{}}, map[string]string{}}}
}

// RegisterFilter adds a pipeline operation without overriding built-ins.
func (e *Engine) RegisterFilter(name string, f Filter) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !expr.IsIdentifier(name) || f == nil || expr.IsBuiltinFilter(name) || e.Filters[name] != nil {
		return fmt.Errorf("invalid or duplicate filter %q", name)
	}
	if e.Filters == nil {
		e.Filters = make(map[string]Filter)
	}
	e.Filters[name] = f
	return nil
}

// RegisterFunction allows direct calls by name in expressions.
func (e *Engine) RegisterFunction(name string, f Function) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !expr.IsIdentifier(name) || f == nil || e.Functions[name] != nil || name == "not" || name == "true" || name == "false" || name == "null" {
		return fmt.Errorf("invalid or duplicate function %q", name)
	}
	if e.Functions == nil {
		e.Functions = make(map[string]Function)
	}
	e.Functions[name] = f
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
	r := registry{expr.Registry{Filters: maps.Clone(e.Filters), Functions: maps.Clone(e.Functions)}, maps.Clone(e.includes)}
	e.mu.RUnlock()
	return load(data, true, r)
}
