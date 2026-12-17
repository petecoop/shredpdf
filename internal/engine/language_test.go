package engine

import (
	"fmt"
	"strings"
	"testing"
)

func rendered(t *testing.T, tmpl *Template, data any) string {
	t.Helper()
	d, err := tmpl.Render(data)
	if err != nil {
		t.Fatal(err)
	}
	return extract(t, d, "content.xml")
}
func TestCollectionExpressions(t *testing.T) {
	tpl := fixture(t, `<t:p>{# don't <t:span>print</t:span> #}{% set active = items | where("active", true) %}{{ active | sum("price") | number(2) }}</t:p><t:p>{% for a in active %}{{ a.name }}{% empty %}None{% endfor %}</t:p><t:p>{{ tags | join(", ") }}</t:p>`)
	data := map[string]any{"tags": []string{"one", "two"}, "items": []any{map[string]any{"active": true, "name": "Good", "price": 3}, map[string]any{"active": false, "name": "Bad", "price": 4}}}
	if err := tpl.Validate(data); err != nil {
		t.Fatal(err)
	}
	b := rendered(t, tpl, data)
	if !strings.Contains(b, "Good") || !strings.Contains(b, "3.00") || strings.Contains(b, "Bad") || !strings.Contains(b, "one, two") {
		t.Fatal(b)
	}
	if b = rendered(t, tpl, nil); !strings.Contains(b, "None") {
		t.Fatal(b)
	}
	s := tpl.Inspect().Schema.Properties
	if s["active"] != nil || s["a"] != nil || s["items"].Items.Properties["price"].Type != "number" {
		t.Fatal(s)
	}
}
func TestBranchScopes(t *testing.T) {
	tpl := fixture(t, `<t:p>{% set title = "Outside" %}</t:p><t:p>{% if x == 1 %}One{% elseif x == 2 %}{% set title = "Two" %}{{ title }}{% elseif x == 3 %}Three{% else %}Other{% endif %} {{ title }}</t:p>`)
	for j, want := range []string{"Other", "One", "Two", "Three"} {
		if b := rendered(t, tpl, map[string]int{"x": j}); !strings.Contains(b, want+" Outside") {
			t.Fatal(b)
		}
	}
}
func TestRowGroup(t *testing.T) {
	tpl := fixture(t, `<b:table><b:table-row><b:table-cell><t:p>{% rows line in lines %}{{ line.name }}</t:p></b:table-cell></b:table-row><b:table-row><b:table-cell><t:p>{% rowif line.note %}{{ line.note }}{% endrows %}</t:p></b:table-cell></b:table-row></b:table>`)
	b := rendered(t, tpl, map[string]any{"lines": []any{map[string]string{"name": "A", "note": "note1"}, map[string]string{"name": "B"}}})
	if strings.Count(b, "<b:table-row>") != 3 || !strings.Contains(b, "note1") || strings.Index(b, "note1") > strings.Index(b, ">B<") {
		t.Fatal(b)
	}
}
func TestPageAndCodes(t *testing.T) {
	tpl := fixture(t, `<o:automatic-styles xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0"></o:automatic-styles><t:p>{% page item in list %}</t:p><t:p>{% qr item %}{% barcode item width="6cm" %}</t:p><t:p>{% endpage %}</t:p>`)
	b := rendered(t, tpl, map[string]any{"list": []string{"A123", "B234"}})
	if strings.Count(b, "ShredPDFPageBreak") != 2 || strings.Count(b, "<office:binary-data>iVBOR") != 4 {
		t.Fatal("missing codes or break")
	}
}
func TestEngine(t *testing.T) {
	e := New()
	if err := e.RegisterFilter("wrap", func(value any, args ...any) (any, error) { return fmt.Sprint(args[0], value, args[1]), nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterFunction("echo", func(args ...any) (any, error) { return args[0], nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterInclude("terms", `Terms & {{ echo(name) | wrap("(", ")") }}`); err != nil {
		t.Fatal(err)
	}
	tpl := engineFixture(t, e, `<t:p>{% include "terms" %}</t:p>`)
	if b := rendered(t, tpl, map[string]string{"name": "Test"}); !strings.Contains(b, "Terms &amp; (Test)") || strings.Count(b, "<root ") != 1 {
		t.Fatal(b)
	}
	if tpl.Inspect().Schema.Properties["name"] == nil || tpl.AST()["content.xml"][0].Kind != "include" {
		t.Fatal("missing include")
	}
	if err := e.RegisterInclude("loop", `{% include "loop" %}`); err != nil {
		t.Fatal(err)
	}
	if _, err := (&compiler{registry: e.registry}).compile([]byte(`<r xmlns:t="` + textNS + `"><t:p>{% include "loop" %}</t:p></r>`)); err == nil {
		t.Fatal("recursive include")
	}
}

// Locale-aware filters render through a real template, not just the evaluator.
func TestLocaleFilters(t *testing.T) {
	tpl := fixture(t, `<t:p>{{ a | currency("EUR", "fr") }} {{ a | currency("GBP") }}</t:p>`)
	if b := rendered(t, tpl, map[string]any{"a": 9.99}); !strings.Contains(b, "9,99 € £9.99") {
		t.Fatal(b)
	}
	tpl = fixture(t, `<t:p>{{ issued | date("d MMMM y", "fr") }} / {{ issued | date("short", "en-GB") }}</t:p>`)
	if b := rendered(t, tpl, map[string]any{"issued": "2026-12-14"}); !strings.Contains(b, "14 décembre 2026 / 14/12/26") {
		t.Fatal(b)
	}
}
