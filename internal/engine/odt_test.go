package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
)

// openFile compiles a template from disk; the public package owns file loading.
func openFile(path string) (*Template, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Compile(b)
}

func fixture(t testing.TB, body string) *Template { return engineFixture(t, New(), body) }
func engineFixture(t testing.TB, engine *Engine, body string) *Template {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for k, v := range map[string]string{"mimetype": MimeTypeODT, "content.xml": `<root xmlns:t="` + textNS + `" xmlns:b="` + tableNS + `">` + body + "</root>", "styles.xml": `<root xmlns:t="` + textNS + `"><t:p>{{ header ?? "Default" }}</t:p></root>`, "Pictures/keep": "unchanged"} {
		w, _ := z.Create(k)
		io.WriteString(w, v)
	}
	z.Close()
	tmpl, err := engine.Compile(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}
func extract(t testing.TB, d Document, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(d), int64(len(d)))
	if err != nil {
		t.Fatal(err)
	}
	if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store || z.File[0].Flags&8 != 0 {
		t.Fatal("invalid mimetype header")
	}
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(name, ".xml") {
		if err = xml.Unmarshal(b, new(any)); err != nil {
			t.Fatal(err)
		}
	}
	return string(b)
}
func TestFragments(t *testing.T) {
	tmpl := fixture(t, `<t:p>Before {<t:span>{<t:s/><t:span>client.na</t:span>me }</t:span>} after {{ client[‘id’] }} next<t:span>{{ x }}!</t:span></t:p>`)
	d, err := tmpl.Render(map[string]any{"client": map[string]any{"name": "A & B", "id": 23}, "x": "<ok>\nBye"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Before A &amp; B", " after 23 next", "&lt;ok&gt;", "line-break", "Bye!"} {
		if b := extract(t, d, "content.xml"); !strings.Contains(b, s) {
			t.Fatalf("missing %s in %s", s, b)
		}
	}
	if !strings.Contains(extract(t, d, "styles.xml"), "Default") || extract(t, d, "Pictures/keep") != "unchanged" {
		t.Fatal("other entries changed")
	}
}
func TestRowsAndSchema(t *testing.T) {
	tmpl := fixture(t, `<b:table><b:table-row><b:table-cell><t:p>{% ro<t:span>w item in invoice.items %}</t:span>{{ loop.iteration }} {{ item.name | upper }}</t:p></b:table-cell><b:table-cell><t:p>{{ (item.qty * item.price) | currency("GBP") }}</t:p></b:table-cell></b:table-row></b:table>`)
	data := map[string]any{"invoice": map[string]any{"items": []any{map[string]any{"name": "soap", "qty": 2, "price": 2.5}, map[string]any{"name": "bar", "qty": 1, "price": 3}}}}
	if err := tmpl.Validate(data); err != nil {
		t.Fatal(err)
	}
	if err := tmpl.Validate(map[string]any{}); err == nil {
		t.Fatal("missing fields accepted")
	}
	ins := tmpl.Inspect()
	if ins.Schema.Properties["invoice"].Properties["items"].Items.Properties["price"].Type != "number" {
		t.Fatal(ins)
	}
	for _, v := range ins.Variables {
		if strings.HasPrefix(v.Path, "item.") || strings.HasPrefix(v.Path, "loop") {
			t.Fatal(v)
		}
	}
	d, err := tmpl.Render(data)
	if err != nil {
		t.Fatal(err)
	}
	b := extract(t, d, "content.xml")
	if strings.Count(b, "<b:table-row>") != 2 || !strings.Contains(b, "1 SOAP") || !strings.Contains(b, "2 BAR") || !strings.Contains(b, "£5.00") {
		t.Fatal(b)
	}
	d, err = tmpl.Render(nil)
	if err != nil || strings.Contains(extract(t, d, "content.xml"), "<b:table-row>") {
		t.Fatal("empty rows", err)
	}
}
func TestBlocks(t *testing.T) {
	tmpl := fixture(t, `<t:p>{% for group in groups %}</t:p><t:p>{% if group.show %}</t:p><t:p>{% for entry in group.items %}</t:p><t:p>{{ entry.date | date("dd/MM/yyyy") }}</t:p><t:p>{% endfor %}</t:p><t:p>{% else %}</t:p><t:p>hidden</t:p><t:p>{% endif %}</t:p><t:p>{% endfor %}</t:p>`)
	data := map[string]any{"groups": []any{map[string]any{"show": true, "items": []any{map[string]any{"date": "2026-02-01"}}}, map[string]any{}}}
	d, err := tmpl.Render(data)
	if err != nil {
		t.Fatal(err)
	}
	if b := extract(t, d, "content.xml"); !strings.Contains(b, "<t:p>01/02/2026</t:p><t:p>hidden</t:p>") {
		t.Fatal(b)
	}
	if tmpl.Inspect().Variables[3].Path != "groups[].items[].date" {
		t.Fatal("scope")
	}
}
func TestNativeFixtures(t *testing.T) {
	for _, name := range []string{"basic-template", "tablerow"} {
		tmpl, err := openFile("../../testdata/" + name + ".odt")
		if err != nil {
			t.Fatal(err)
		}
		d, err := tmpl.Render(map[string]any{"test": "John", "items": []string{"John", "Mary"}})
		if err != nil {
			t.Fatal(err)
		}
		if b := extract(t, d, "content.xml"); !strings.Contains(b, "John") || strings.Contains(b, "{{") || strings.Contains(b, "{%") {
			t.Fatal(b)
		}
	}
}
func TestErrors(t *testing.T) {
	for _, s := range []string{"{{ $client }}", "{{ client->name }}", "{{ empty(name) }}", "{% foreach items as item %}", "{% @if enabled %}", "{{ system('x') }}", "{{ x | missing }}", "{% if x %}", "{% row x in xs %}", "{{ x", "{% else %}", "{{ x + }}"} {
		if _, err := (&compiler{file: "content.xml"}).compile([]byte(`<t:p xmlns:t="` + textNS + `">` + s + "</t:p>")); err == nil || !strings.Contains(err.Error(), "paragraph 1") {
			t.Errorf("%s: %v", s, err)
		}
	}
	tmpl := fixture(t, "<t:p>{{ x / 0 }}</t:p>")
	if _, err := tmpl.Render(map[string]int{"x": 1}); err == nil {
		t.Fatal("division by zero")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tmpl.RenderContext(ctx, nil); err == nil {
		t.Fatal("cancel")
	}
}
func TestConcurrency(t *testing.T) {
	tmpl := fixture(t, "<t:p>{{ name }}</t:p>")
	var wg sync.WaitGroup
	for j := 0; j < 20; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := fmt.Sprintf("name-%d!", j)
			d, err := tmpl.Render(map[string]string{"name": s})
			if err != nil || !strings.Contains(extract(t, d, "content.xml"), s) {
				t.Error(j, err)
			}
		}()
	}
	wg.Wait()
}
func BenchmarkRender(b *testing.B) {
	t, err := openFile("../../testdata/basic-template.odt")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err = t.Render(map[string]string{"test": "Hello"}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestMetadata(t *testing.T) {
	tmpl, err := openFile("../../examples/invoice.odt")
	if err != nil {
		t.Fatal(err)
	}
	schema := tmpl.Inspect().Schema
	if schema.Properties["customer"].Properties["name"].Title != "Customer name" || schema.Properties["invoice"].Properties["reference"].Default != "Draft" {
		t.Fatal("field metadata")
	}
	d, err := tmpl.Render(map[string]any{"invoice": map[string]string{"date": "2026-12-13"}})
	if err != nil {
		t.Fatal(err)
	}
	if b := extract(t, d, "content.xml"); !strings.Contains(b, "Invoice Draft") || strings.Contains(b, "{%") {
		t.Fatal(b)
	}
}
func TestImageAndConditional(t *testing.T) {
	tmpl := fixture(t, `<t:p>{% if logo %}</t:p><t:p>{% image logo width="40mm" height="20mm" %}</t:p><t:p>{% endif %}</t:p>`)
	d, err := tmpl.Render(map[string]string{"logo": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="})
	if err != nil {
		t.Fatal(err)
	}
	if b := extract(t, d, "content.xml"); !strings.Contains(b, `svg:width="40mm"`) {
		t.Fatal(b)
	}
}

func TestAvailableSchema(t *testing.T) {
	t1, err := openFile("../../examples/invoice.odt")
	if err != nil {
		t.Fatal(err)
	}
	s := t1.Inspect().Schema
	if err = t1.ValidateSchema(s); err != nil {
		t.Fatal(err)
	}
	delete(s.Properties["invoice"].Properties["items"].Items.Properties, "quantity")
	if err = t1.ValidateSchema(s); err == nil || !strings.Contains(err.Error(), "invoice.items[].quantity") {
		t.Fatal(err)
	}
}

func TestStyledBlockEdges(t *testing.T) {
	tmpl := fixture(t, `<t:p><t:span>{% if discount %}</t:span><t:span>{{ currency }}</t:span></t:p><t:p>List<t:span>{% endif %}</t:span></t:p><t:p><t:span>{% if discount %}</t:span><t:span>Included</t:span><t:span>{% endif %}</t:span></t:p><t:p>{% if euro %}<t:span>Euro</t:span></t:p><t:p>{% else %}</t:p><t:p>Other</t:p><t:p>{% endif %}</t:p>`)
	for _, show := range []bool{false, true} {
		d, err := tmpl.Render(map[string]any{"discount": show, "currency": "GBP", "euro": show})
		if err != nil {
			t.Fatal(err)
		}
		xml := extract(t, d, "content.xml")
		for _, s := range []string{"GBP", "List", "Included", "Euro"} {
			if strings.Contains(xml, s) != show {
				t.Fatal(xml)
			}
		}
		if strings.Contains(xml, "Other") == show {
			t.Fatal(xml)
		}
	}
}

func TestAtSignsAreLiteral(t *testing.T) {
	tmpl := fixture(t, `<t:p>@if(visible) @image(logo) @endif {{ email }}</t:p>`)
	d, err := tmpl.Render(map[string]string{"email": "user@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if b := extract(t, d, "content.xml"); !strings.Contains(b, "@if(visible) @image(logo) @endif user@example.org") {
		t.Fatal(b)
	}
}

func TestOptionalSignature(t *testing.T) {
	tmpl := fixture(t, `<t:p>{% if signature %}{% image signature width="2cm" %}{% endif %}</t:p>`)
	for _, s := range []string{"", "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="} {
		d, err := tmpl.Render(map[string]string{"signature": s})
		if err != nil {
			t.Fatal(err)
		}
		if b := extract(t, d, "content.xml"); strings.Contains(b, `svg:width="2cm" svg:height="2.0000cm"`) != (s != "") {
			t.Fatal(b)
		}
	}
}

func TestTextWhitespaceAndEscaping(t *testing.T) {
	tmpl := fixture(t, `<t:p>{{ text }}</t:p>`)
	input := "Hello world  double   triple\t<a & 'b'>\r\nline2\rline3"
	d, err := tmpl.Render(map[string]any{"text": input})
	if err != nil {
		t.Fatal(err)
	}
	b := extract(t, d, "content.xml")
	for _, want := range []string{
		"Hello world",
		`text:c="2"`,
		`text:c="3"`,
		`<text:tab `,
		`&lt;a &amp; &#39;b&#39;&gt;`,
		`<text:line-break `,
		"line2",
		"line3",
	} {
		if !strings.Contains(b, want) {
			t.Fatalf("missing %q in %s", want, b)
		}
	}
}

func TestNormalizeDoesNotMutateCallerMap(t *testing.T) {
	tmpl := fixture(t, `<t:p>{% field customer.tier default="standard" %}</t:p><t:p>{{ customer.name }} {{ customer.tier }}</t:p>`)
	customer := map[string]any{"name": "Ada"}
	input := map[string]any{"customer": customer}
	d, err := tmpl.RenderStrict(input)
	if err != nil {
		t.Fatal(err)
	}
	if b := extract(t, d, "content.xml"); !strings.Contains(b, "Ada standard") {
		t.Fatal(b)
	}
	if _, mutated := customer["tier"]; mutated {
		t.Fatal("Render mutated caller input map")
	}
}

func TestFieldLabelInnerQuotes(t *testing.T) {
	tmpl := fixture(t, `<t:p>{% field title label="'Quoted'" %}</t:p><t:p>{{ title }}</t:p>`)
	if got := tmpl.Inspect().Schema.Properties["title"].Title; got != "'Quoted'" {
		t.Fatalf("got label %q, want %q", got, "'Quoted'")
	}
}
