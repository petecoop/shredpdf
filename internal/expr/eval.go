package expr

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// Scope is one level of variable bindings. Lookups fall back to Parent.
type Scope struct {
	Data   map[string]any
	Parent *Scope
	// Optional names paths declared optional, which strict evaluation may leave missing.
	Optional map[string]bool
}

// Child returns a nested scope that shares the optional declarations.
func (s *Scope) Child(data map[string]any) *Scope {
	return &Scope{Data: data, Parent: s, Optional: s.Optional}
}

// Truth reports whether v counts as true in a condition.
func Truth(v any) bool {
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

// Scalar formats a string, number, boolean or null for output.
func Scalar(v any) (string, error) {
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

// Eval evaluates e, treating missing values as null.
func (e *Expr) Eval(s *Scope) (any, error) { return e.Evaluate(s, false) }

// Evaluate evaluates e. When required is set, a missing output value is an error
// unless its path is declared optional.
func (e *Expr) Evaluate(s *Scope, required bool) (any, error) {
	switch e.Op {
	case "literal":
		return e.Value, nil
	case "path":
		v := s.get(e.Path)
		if required && v == nil {
			if s.Optional[e.Name] {
				return nil, nil
			}
			return nil, fmt.Errorf("missing value %s", e.Name)
		}
		return v, nil
	case "array", "filter", "function":
		if e.Op == "filter" && e.Name == "default" {
			v, err := e.Args[0].Eval(s)
			if err != nil || v != nil {
				return v, err
			}
			return e.Args[1].Evaluate(s, required)
		}
		args := make([]any, len(e.Args))
		for j, arg := range e.Args {
			v, err := arg.Evaluate(s, required)
			if err != nil {
				return nil, err
			}
			args[j] = v
		}
		if e.Op == "array" {
			return args, nil
		}
		if e.call != nil {
			result, err := e.call(args...)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", e.Name, err)
			}
			return result, nil
		}
		return applyFilter(e.Name, args)
	}
	a, err := e.Args[0].Eval(s)
	if err != nil {
		return nil, err
	}
	switch e.Op {
	case "unary":
		if e.Name != "-" {
			return !Truth(a), nil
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
		if !Truth(a) {
			return false, nil
		}
	case "or", "||":
		if Truth(a) {
			return true, nil
		}
	}
	var b any
	if len(e.Args) > 1 {
		b, err = e.Args[1].Evaluate(s, required && e.Op == "??")
		if err != nil {
			return nil, err
		}
	}
	switch e.Op {
	case "??":
		return b, nil
	case "and", "&&", "or", "||":
		return Truth(b), nil
	case "in":
		items, ok := b.([]any)
		if !ok {
			return nil, fmt.Errorf("in expects an array")
		}
		if _, err := Scalar(a); err != nil {
			return nil, err
		}
		for _, v := range items {
			if _, err := Scalar(v); err != nil {
				return nil, err
			}
			if v == a {
				return true, nil
			}
		}
		return false, nil
	case "==", "!=":
		if _, err := Scalar(a); err != nil {
			return nil, err
		}
		if _, err := Scalar(b); err != nil {
			return nil, err
		}
		return (a == b) == (e.Op == "=="), nil
	}
	x, xok := a.(float64)
	y, yok := b.(float64)
	if !xok || !yok {
		return nil, fmt.Errorf("%s expects numbers", e.Op)
	}
	var n float64
	switch e.Op {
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

// Normalize converts input data to a fresh JSON-compatible map, so evaluation
// never mutates or aliases the caller's values.
func Normalize(data any) (map[string]any, error) {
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
