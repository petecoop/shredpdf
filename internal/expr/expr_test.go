package expr

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func eval(t *testing.T, src string, data map[string]any) any {
	t.Helper()
	e, err := Parse(src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	v, err := e.Eval(&Scope{Data: data})
	if err != nil {
		t.Fatalf("eval %q: %v", src, err)
	}
	return v
}

func TestEval(t *testing.T) {
	data := map[string]any{
		"n":     3.0,
		"name":  " Ada ",
		"items": []any{map[string]any{"qty": 2.0, "kind": "a"}, map[string]any{"qty": 5.0, "kind": "b"}},
		"odd":   map[string]any{"a key": "x"},
	}
	for src, want := range map[string]any{
		`1 + 2 * n`:                           7.0,
		`(1 + 2) * n`:                         9.0,
		`missing ?? "fallback"`:               "fallback",
		`not missing and n > 2`:               true,
		`"b" in ["a", "b"]`:                   true,
		`name | trim | upper`:                 "ADA",
		`items | sum("qty")`:                  7.0,
		`items | where("kind", "b") | length`: 1.0,
		`items[1].kind`:                       "b",
		`odd["a key"]`:                        "x",
		`-n`:                                  -3.0,
	} {
		if got := eval(t, src, data); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", src, got, want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{``, `$x`, `a |`, `a | nope`, `nope()`, `a | replace("x")`, `[1, 2`, `a.1`} {
		if _, err := Parse(src); err == nil {
			t.Errorf("%q: expected error", src)
		}
	}
}

func TestRegistry(t *testing.T) {
	r := Registry{
		Filters:   map[string]Filter{"twice": func(v any, _ ...any) (any, error) { return v.(float64) * 2, nil }},
		Functions: map[string]Function{"fail": func(...any) (any, error) { return nil, errors.New("boom") }},
	}
	e, err := r.Parse(`n | twice`)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := e.Eval(&Scope{Data: map[string]any{"n": 4.0}}); err != nil || v != 8.0 {
		t.Fatal(v, err)
	}
	e, err = r.Parse(`fail()`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Eval(&Scope{}); err == nil || !strings.Contains(err.Error(), "fail: boom") {
		t.Fatal(err)
	}
}

func TestScopeAndRequired(t *testing.T) {
	root := &Scope{Data: map[string]any{"a": "outer"}, Optional: map[string]bool{"opt": true}}
	child := root.Child(map[string]any{"b": "inner"})
	for src, want := range map[string]any{`a`: "outer", `b`: "inner"} {
		e, _ := Parse(src)
		if v, err := e.Eval(child); err != nil || v != want {
			t.Errorf("%s = %v, %v", src, v, err)
		}
	}
	missing, _ := Parse(`missing`)
	if _, err := missing.Evaluate(child, true); err == nil {
		t.Error("required missing value accepted")
	}
	opt, _ := Parse(`opt`)
	if _, err := opt.Evaluate(child, true); err != nil {
		t.Errorf("optional value rejected: %v", err)
	}
}

func TestSchemaSteps(t *testing.T) {
	got := SchemaSteps(`items[].price["a key"]`)
	want := []Step{{"items", KeyStep}, {"", AllItems}, {"price", KeyStep}, {"a key", KeyStep}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%#v", got)
	}
	if p := "x" + Property("a key") + Property("b"); p != `x["a key"].b` {
		t.Fatal(p)
	}
}
