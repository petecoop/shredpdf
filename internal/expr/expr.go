// Package expr parses and evaluates the template expression language: paths,
// literals, operators, built-in filters and registered extensions. It knows
// nothing about document formats; values are JSON-compatible Go values.
package expr

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Filter receives a pipeline value followed by its explicit arguments.
// Callbacks may run concurrently. Treat inputs as read-only.
type Filter func(value any, args ...any) (any, error)

// Function receives explicit call arguments in expressions.
// Callbacks may run concurrently. Treat inputs as read-only.
type Function func(args ...any) (any, error)

// Registry holds application extensions visible to Parse.
// Parsing binds callbacks directly, with no reflection or method lookup.
type Registry struct {
	Filters   map[string]Filter
	Functions map[string]Function
}

// Expr is a parsed expression. Op is one of literal, path, array, unary,
// filter, function or a binary operator such as "+" or "??".
type Expr struct {
	Op    string
	Name  string // filter, function or unary operator name; canonical path for paths
	Value any    // literal value
	Path  []Step
	Args  []*Expr
	call  Function
}

var lex = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z_0-9]*|[0-9]+(?:\.[0-9]+)?|"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\?\?|==|!=|<=|>=|&&|\|\||[-+*/!<>().,|\[\]])`)

type parser struct {
	Registry
	tokens []string
	pos    int
}

func (p *parser) peek() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.pos]
}
func (p *parser) take() string { s := p.peek(); p.pos++; return s }
func (p *parser) accept(s string) bool {
	if p.peek() == s {
		p.pos++
		return true
	}
	return false
}

var precedence = map[string]int{"??": 1, "or": 2, "||": 2, "and": 3, "&&": 3, "in": 4, "==": 4, "!=": 4, "<": 5, ">": 5, "<=": 5, ">=": 5, "+": 6, "-": 6, "*": 7, "/": 7, "|": 9}
var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

// Required argument counts of the built-in filters.
var filters = map[string]int{
	"trim": 0, "replace": 2, "upper": 0, "lower": 0, "length": 0, "default": 1,
	"round": 0, "percent": 0, "number": 1, "date": 1, "currency": 1,
	"first": 0, "last": 0, "sort": 0, "group_by": 1, "sum": 1, "join": 1, "where": 2,
}

// Trailing arguments a built-in filter may omit.
var optionalArgs = map[string]int{"currency": 1, "date": 1, "round": 1, "percent": 1, "sort": 1}

var unquoter = strings.NewReplacer("\\'", "'", "\\\"", "\"", "\\\\", "\\")

func unquote(t string) string {
	return unquoter.Replace(t[1 : len(t)-1])
}

// Parse reads an expression that may use only built-in filters.
func Parse(s string) (*Expr, error) {
	return Registry{}.Parse(s)
}

// Parse reads an expression, binding the registry's filters and functions.
func (r Registry) Parse(s string) (*Expr, error) {
	p := parser{Registry: r}
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		if s[0] == '$' {
			return nil, fmt.Errorf("use a variable name without the $ prefix")
		}
		t := lex.FindString(s)
		if t == "" || len(p.tokens) >= 256 {
			return nil, fmt.Errorf("invalid or too long expression near %.30q", s)
		}
		p.tokens = append(p.tokens, t)
		s = s[len(t):]
	}
	e, err := p.read(1)
	if err == nil && p.peek() != "" {
		err = fmt.Errorf("unexpected %q", p.peek())
	}
	return e, err
}
func (p *parser) read(min int) (*Expr, error) {
	var e *Expr
	t := p.take()
	switch t {
	case "":
		return nil, fmt.Errorf("expected expression")
	case "[":
		e = &Expr{Op: "array"}
		if !p.accept("]") {
			for {
				item, err := p.read(1)
				if err != nil {
					return nil, err
				}
				e.Args = append(e.Args, item)
				if p.accept("]") {
					break
				}
				if !p.accept(",") {
					return nil, fmt.Errorf("expected comma or ]")
				}
			}
		}
	case "(":
		var err error
		e, err = p.read(1)
		if err != nil {
			return nil, err
		}
		if !p.accept(")") {
			return nil, fmt.Errorf("expected )")
		}
	case "!", "not", "-":
		a, err := p.read(8)
		if err != nil {
			return nil, err
		}
		e = &Expr{Op: "unary", Name: t, Args: []*Expr{a}}
	case "true", "false", "null":
		e = &Expr{Op: "literal"}
		if t != "null" {
			e.Value = t == "true"
		}
	default:
		switch {
		case t[0] == '\'' || t[0] == '"':
			e = &Expr{Op: "literal", Value: unquote(t)}
		case t[0] >= '0' && t[0] <= '9':
			n, err := strconv.ParseFloat(t, 64)
			if err != nil {
				return nil, err
			}
			e = &Expr{Op: "literal", Value: n}
		default:
			if !identifier.MatchString(t) {
				return nil, fmt.Errorf("expected name near %q", t)
			}
			if p.accept("(") {
				fn := p.Functions[t]
				if fn == nil {
					return nil, fmt.Errorf("unknown function %q", t)
				}
				args, err := p.arguments()
				if err != nil {
					return nil, err
				}
				e = &Expr{Op: "function", Name: t, Args: args, call: fn}
				break
			}
			var err error
			e, err = p.path(t)
			if err != nil {
				return nil, err
			}
		}
	}
	for precedence[p.peek()] >= min {
		op := p.take()
		if op == "|" {
			name := p.take()
			count, builtin := filters[name]
			custom := p.Filters[name]
			if !builtin && custom == nil {
				return nil, fmt.Errorf("unknown filter %q", name)
			}
			f := &Expr{Op: "filter", Name: name, Args: []*Expr{e}}
			if p.accept("(") {
				args, err := p.arguments()
				if err != nil {
					return nil, err
				}
				f.Args = append(f.Args, args...)
			}
			if given := len(f.Args) - 1; builtin && (given < count || given > count+optionalArgs[name]) {
				if optionalArgs[name] > 0 {
					return nil, fmt.Errorf("%s expects %d to %d arguments", name, count, count+optionalArgs[name])
				}
				return nil, fmt.Errorf("%s expects %d arguments", name, count)
			}
			if custom != nil {
				f.call = func(args ...any) (any, error) { return custom(args[0], args[1:]...) }
			}
			e = f
			continue
		}
		b, err := p.read(precedence[op] + 1)
		if err != nil {
			return nil, err
		}
		e = &Expr{Op: op, Args: []*Expr{e, b}}
	}
	return e, nil
}

func (p *parser) arguments() ([]*Expr, error) {
	var args []*Expr
	if p.accept(")") {
		return args, nil
	}
	for {
		a, err := p.read(1)
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.accept(")") {
			return args, nil
		}
		if !p.accept(",") {
			return nil, fmt.Errorf("expected comma or )")
		}
	}
}

// IsIdentifier reports whether name is a valid extension or variable name.
func IsIdentifier(name string) bool { return identifier.MatchString(name) }

// IsBuiltinFilter reports whether name is reserved by a built-in filter.
func IsBuiltinFilter(name string) bool { _, ok := filters[name]; return ok }
