package shredpdf

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Compilation binds explicit application callbacks. No reflection or method lookup.
type expr struct {
	call     Function
	op, name string
	value    any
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

var precedence = map[string]int{"??": 1, "or": 2, "||": 2, "and": 3, "&&": 3, "==": 4, "!=": 4, "<": 5, ">": 5, "<=": 5, ">=": 5, "+": 6, "-": 6, "*": 7, "/": 7, "|": 9}
var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)
var filters = map[string]int{"number": 1, "sum": 1, "join": 1, "where": 2, "upper": 0, "lower": 0, "length": 0, "date": 1, "currency": 1, "default": 1}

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
			e = &expr{op: "literal", value: strings.NewReplacer("\\'", "'", "\\\"", "\"", "\\\\", "\\").Replace(t[1 : len(t)-1])}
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
			for p.accept(".") || p.accept("[") {
				bracket := p.tokens[p.pos-1] == "["
				k := p.take()
				if bracket {
					if !p.accept("]") {
						return nil, fmt.Errorf("expected ]")
					}
					k = strings.Trim(k, "'\"")
				}
				if !identifier.MatchString(k) {
					return nil, fmt.Errorf("invalid property %q", k)
				}
				t += "." + k
			}
			e = &expr{op: "path", name: t}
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
			if builtin && len(f.args) != count+1 {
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
}

func (s *scope) get(path string) any {
	keys := strings.Split(path, ".")
	for ; s != nil; s = s.parent {
		v, ok := s.data[keys[0]]
		if !ok {
			continue
		}
		for _, k := range keys[1:] {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		return v
	}
	return nil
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
func (e *expr) eval(s *scope) (any, error) {
	switch e.op {
	case "literal":
		return e.value, nil
	case "path":
		return s.get(e.name), nil
	case "filter", "function":
		args := make([]any, len(e.args))
		for j, arg := range e.args {
			v, err := arg.eval(s)
			if err != nil {
				return nil, err
			}
			args[j] = v
		}
		if e.call != nil {
			result, err := e.call(args...)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", e.name, err)
			}
			return result, nil
		}
		switch e.name {
		case "number", "join", "sum", "where":
			return collection(e.name, args[0], args[1:])
		}
		var param any
		if len(args) > 1 {
			param = args[1]
		}
		return filter(e.name, args[0], param)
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
		b, err = e.args[1].eval(s)
		if err != nil {
			return nil, err
		}
	}
	switch e.op {
	case "??":
		return b, nil
	case "and", "&&", "or", "||":
		return truth(b), nil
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
func filter(name string, a, b any) (any, error) {
	if name == "default" {
		if a == nil {
			return b, nil
		}
		return a, nil
	}
	if name == "length" {
		if items, ok := a.([]any); ok {
			return float64(len(items)), nil
		}
	}
	v, err := scalar(a)
	if err != nil {
		return nil, err
	}
	arg, _ := b.(string)
	switch name {
	case "length":
		return float64(len([]rune(v))), nil
	case "upper":
		return strings.ToUpper(v), nil
	case "lower":
		return strings.ToLower(v), nil
	case "currency":
		n, ok := a.(float64)
		if !ok {
			return nil, fmt.Errorf("currency expects number")
		}
		symbol := map[string]string{"GBP": "£", "USD": "$", "EUR": "€"}[arg]
		if symbol == "" {
			symbol = arg + " "
		}
		return fmt.Sprintf("%s%.2f", symbol, n), nil
	case "date":
		d, err := time.Parse(time.RFC3339, v)
		if err != nil {
			d, err = time.Parse("2006-01-02", v)
		}
		if err != nil {
			return nil, err
		}
		return d.Format(strings.NewReplacer("Y", "2006", "m", "01", "d", "02", "H", "15", "i", "04", "s", "05").Replace(arg)), nil
	}
	return nil, fmt.Errorf("unknown filter %s", name)
}
func normalize(data any) (map[string]any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	err = json.Unmarshal(raw, &m)
	return m, err
}
