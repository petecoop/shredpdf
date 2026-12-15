package shredpdf

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Compilation binds explicit application callbacks. No reflection or method lookup.
type expr struct {
	call     Function
	op, name string
	value    any
	path     []step
	args     []*expr
}

var lex = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z_0-9]*|[0-9]+(?:\.[0-9]+)?|"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\?\?|==|!=|<=|>=|&&|\|\||[-+*/!<>().,|\[\]])`)

type parser struct {
	registry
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
func parse(s string) (*expr, error) {
	return registry{}.parse(s)
}
func (r registry) parse(s string) (*expr, error) {
	p := parser{registry: r}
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
func (p *parser) read(min int) (*expr, error) {
	var e *expr
	t := p.take()
	switch t {
	case "":
		return nil, fmt.Errorf("expected expression")
	case "[":
		e = &expr{op: "array"}
		if !p.accept("]") {
			for {
				item, err := p.read(1)
				if err != nil {
					return nil, err
				}
				e.args = append(e.args, item)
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
		e = &expr{op: "unary", name: t, args: []*expr{a}}
	case "true", "false", "null":
		e = &expr{op: "literal"}
		if t != "null" {
			e.value = t == "true"
		}
	default:
		switch {
		case t[0] == '\'' || t[0] == '"':
			e = &expr{op: "literal", value: unquote(t)}
		case t[0] >= '0' && t[0] <= '9':
			n, err := strconv.ParseFloat(t, 64)
			if err != nil {
				return nil, err
			}
			e = &expr{op: "literal", value: n}
		default:
			if !identifier.MatchString(t) {
				return nil, fmt.Errorf("expected name near %q", t)
			}
			if p.accept("(") {
				fn := p.functions[t]
				if fn == nil {
					return nil, fmt.Errorf("unknown function %q", t)
				}
				args, err := p.arguments()
				if err != nil {
					return nil, err
				}
				e = &expr{op: "function", name: t, args: args, call: fn}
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
			custom := p.filters[name]
			if !builtin && custom == nil {
				return nil, fmt.Errorf("unknown filter %q", name)
			}
			f := &expr{op: "filter", name: name, args: []*expr{e}}
			if p.accept("(") {
				args, err := p.arguments()
				if err != nil {
					return nil, err
				}
				f.args = append(f.args, args...)
			}
			if given := len(f.args) - 1; builtin && (given < count || given > count+optionalArgs[name]) {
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
		e = &expr{op: op, args: []*expr{e, b}}
	}
	return e, nil
}

func (p *parser) arguments() ([]*expr, error) {
	var args []*expr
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

type scope struct {
	data   map[string]any
	parent *scope
	fields map[string]*field
}

func truth(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}
func scalar(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	}
	return "", fmt.Errorf("expected scalar, got %T", v)
}
func (e *expr) eval(s *scope) (any, error) { return e.evaluate(s, false) }
func (e *expr) evaluate(s *scope, required bool) (any, error) {
	switch e.op {
	case "literal":
		return e.value, nil
	case "path":
		v := s.get(e.path)
		if required && v == nil {
			if f := s.fields[e.name]; f != nil && f.required != nil && !*f.required {
				return nil, nil
			}
			return nil, fmt.Errorf("missing value %s", e.name)
		}
		return v, nil
	case "array", "filter", "function":
		if e.op == "filter" && e.name == "default" {
			v, err := e.args[0].eval(s)
			if err != nil || v != nil {
				return v, err
			}
			return e.args[1].evaluate(s, required)
		}
		args := make([]any, len(e.args))
		for j, arg := range e.args {
			v, err := arg.evaluate(s, required)
			if err != nil {
				return nil, err
			}
			args[j] = v
		}
		if e.op == "array" {
			return args, nil
		}
		if e.call != nil {
			result, err := e.call(args...)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", e.name, err)
			}
			return result, nil
		}
		return applyFilter(e.name, args)
	}
	a, err := e.args[0].eval(s)
	if err != nil {
		return nil, err
	}
	switch e.op {
	case "unary":
		if e.name != "-" {
			return !truth(a), nil
		}
		if n, ok := a.(float64); ok {
			return -n, nil
		}
		return nil, fmt.Errorf("expected number")
	case "??":
		if a != nil {
			return a, nil
		}
	case "and", "&&":
		if !truth(a) {
			return false, nil
		}
	case "or", "||":
		if truth(a) {
			return true, nil
		}
	}
	var b any
	if len(e.args) > 1 {
		b, err = e.args[1].evaluate(s, required && e.op == "??")
		if err != nil {
			return nil, err
		}
	}
	switch e.op {
	case "??":
		return b, nil
	case "and", "&&", "or", "||":
		return truth(b), nil
	case "in":
		items, ok := b.([]any)
		if !ok {
			return nil, fmt.Errorf("in expects an array")
		}
		if _, err := scalar(a); err != nil {
			return nil, err
		}
		for _, v := range items {
			if _, err := scalar(v); err != nil {
				return nil, err
			}
			if v == a {
				return true, nil
			}
		}
		return false, nil
	case "==", "!=":
		if _, err := scalar(a); err != nil {
			return nil, err
		}
		if _, err := scalar(b); err != nil {
			return nil, err
		}
		return (a == b) == (e.op == "=="), nil
	}
	x, xok := a.(float64)
	y, yok := b.(float64)
	if !xok || !yok {
		return nil, fmt.Errorf("%s expects numbers", e.op)
	}
	var n float64
	switch e.op {
	case "+":
		n = x + y
	case "-":
		n = x - y
	case "*":
		n = x * y
	case "/":
		if y == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		n = x / y
	case "<":
		return x < y, nil
	case ">":
		return x > y, nil
	case "<=":
		return x <= y, nil
	case ">=":
		return x >= y, nil
	}
	if math.IsInf(n, 0) || math.IsNaN(n) {
		return nil, fmt.Errorf("number out of range")
	}
	return n, nil
}
func normalize(data any) (map[string]any, error) {
	if data == nil {
		return nil, nil
	}
	if m, ok := data.(map[string]any); ok {
		if m == nil {
			return nil, nil
		}
		if cloned, ok := cloneJSONMap(m, 0); ok {
			return cloned, nil
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	err = json.Unmarshal(raw, &m)
	return m, err
}

func cloneJSONMap(m map[string]any, depth int) (map[string]any, bool) {
	if depth > 64 {
		return nil, false
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		cv, ok := cloneJSONValue(v, depth+1)
		if !ok {
			return nil, false
		}
		out[k] = cv
	}
	return out, true
}

func cloneJSONValue(v any, depth int) (any, bool) {
	switch x := v.(type) {
	case nil, bool, string:
		return x, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		return x, true
	case map[string]any:
		if x == nil {
			return nil, true
		}
		return cloneJSONMap(x, depth)
	case []any:
		if x == nil {
			return nil, true
		}
		if depth > 64 {
			return nil, false
		}
		out := make([]any, len(x))
		for i, item := range x {
			cv, ok := cloneJSONValue(item, depth+1)
			if !ok {
				return nil, false
			}
			out[i] = cv
		}
		return out, true
	default:
		return nil, false
	}
}
