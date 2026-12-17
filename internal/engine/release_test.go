package engine

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"
)

func TestExpressions(t *testing.T) {
	data := map[string]any{"customer": map[string]any{"postal-code": "AB", "Company Name": "Shred", "a.b[]": "literal"}, "items": []any{map[string]any{"name": "A", "price": 3}, map[string]any{"name": "B", "price": 1}}, "matrix": [][]int{{3, 4}}}
	for input, want := range map[string]string{
		`customer["postal-code"]`: "AB", `customer['Company Name']`: "Shred", `customer["a.b[]"]`: "literal",
		`items[1].name`: "B", `matrix[0][1]`: "4", `items[3].name ?? "none"`: "none",
		`"We’re ready" | default(1 / 0)`: "We’re ready", `“ John’s ” | trim`: "John’s",
		`" a-b-c " | trim | replace("-", "/")`: "a/b/c", `-2.5 | round`: "-3", `1.234 | round(2) + 1`: "2.23", `0.125 | percent(2)`: "12.50%",
		`["z","a"] | sort | first`: "a", `[2,5] | last`: "5", `[] | first ?? "empty"`: "empty", `"paid" in ["paid","settled"]`: "true", `1 in ["1"]`: "false",
	} {
		t.Run(input, func(t *testing.T) {
			tpl := fixture(t, "<t:p>{{ "+input+" }}</t:p>")
			if err := tpl.ValidateSchema(tpl.Inspect().Schema); err != nil {
				t.Fatal(err)
			}
			doc, err := tpl.RenderStrict(data)
			if err != nil {
				t.Fatal(err)
			}
			if xml := extract(t, doc, "content.xml"); !strings.Contains(xml, ">"+want+"<") {
				t.Fatal(xml)
			}
		})
	}
}
func TestGroupAndSort(t *testing.T) {
	tpl := fixture(t, `<t:p>{% for group in items | group_by("team") %}{{ group.key }}:{% for person in group.items | sort("rank") %}{{ person.name }}{% endfor %};{% endfor %}{{ items[0].name }}</t:p>`)
	data := map[string]any{"items": []any{map[string]any{"name": "A", "team": 1, "rank": 2}, map[string]any{"name": "B", "team": 2, "rank": 1}, map[string]any{"name": "C", "team": 1, "rank": 1}}}
	ins := tpl.Inspect()
	if len(ins.Warnings) != 0 || ins.Schema.Properties["items"].Items.Properties["rank"] == nil {
		t.Fatal(ins)
	}
	if got := rendered(t, tpl, data); !strings.Contains(got, "1:CA;2:B;A") {
		t.Fatal(got)
	}
}
func TestStrict(t *testing.T) {
	tpl := fixture(t, `<t:p>{% field adjustment type="number" default=-1 %}</t:p><t:p>{% field items type="array" required=false %}</t:p><t:p>{% for item in items %}{{ item.name }}{% endfor %}{{ adjustment }}</t:p>`)
	if _, err := tpl.RenderStrict(nil); err != nil {
		t.Fatal(err)
	}
	if err := tpl.Validate(map[string]any{"items": []any{map[string]any{}}}); err == nil {
		t.Fatal("present item still requires name")
	}
	tpl = fixture(t, `<t:p>{% for item in items | where("active", true) %}{{ item.name }}{% empty %}None{% endfor %}</t:p>`)
	for _, data := range []any{nil, map[string]any{"items": []any{map[string]any{"active": false}}}} {
		if _, err := tpl.RenderStrict(data); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tpl.RenderStrict(map[string]any{"items": []any{map[string]any{"active": true}}}); err == nil {
		t.Fatal("active missing field")
	}
	tpl = fixture(t, `<t:p>{% if show %}{{ name | upper }}{% endif %}</t:p>`)
	if _, err := tpl.RenderStrict(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.RenderStrict(map[string]bool{"show": true}); err == nil {
		t.Fatal("missing conditional value")
	}
	tpl = fixture(t, `<t:p>{{ price | default(0) | currency("GBP") }}</t:p>`)
	if err := tpl.Validate(map[string]string{"price": "12"}); err == nil {
		t.Fatal("type lost across default")
	}
	if _, err := tpl.RenderStrict(map[string]any{"price": nil}); err != nil {
		t.Fatal(err)
	}
}
func TestInvalidSyntax(t *testing.T) {
	for _, s := range []string{`{% for loop in items %}x{% endfor %}`, `{% set true = 3 %}`, `{% page x in items %}x{% endpage %}`, `{{ items[-1] }}`, `{{ items[1.1] }}`, `{{ x | replace("a") }}`} {
		if _, err := (&compiler{}).compile([]byte(`<r xmlns:t="` + textNS + `"><t:p>` + s + "</t:p></r>")); err == nil {
			t.Error(s)
		}
	}
}
func TestPreviewRemoval(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range map[string]string{"mimetype": MimeTypeODT, "content.xml": "<r/>", "Thumbnails/thumbnail.png": "old", "META-INF/manifest.xml": `<m:manifest xmlns:m="urn:example"><m:file-entry m:full-path="Thumbnails/thumbnail.png"/><m:file-entry m:full-path="content.xml"/></m:manifest>`} {
		w, _ := z.Create(name)
		io.WriteString(w, body)
	}
	z.Close()
	tpl, err := Compile(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := tpl.Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := extract(t, doc, "META-INF/manifest.xml")
	if strings.Contains(m, "Thumbnails") || !strings.Contains(m, "content.xml") || bytes.Contains(doc, []byte("Thumbnails/")) {
		t.Fatal(m)
	}
}
func TestExamples(t *testing.T) {
	for _, tc := range []struct {
		name, ext, xmlPart string
	}{
		{"invoice", ".odt", "content.xml"},
		{"invoice-detailed", ".docx", "word/document.xml"},
		{"letter", ".odt", "content.xml"},
		{"statement", ".odt", "content.xml"},
	} {
		tpl, err := openFile("../../examples/" + tc.name + tc.ext)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile("../../examples/" + tc.name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var data map[string]any
		if err = json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		doc, err := tpl.RenderStrict(data)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		var body string
		if tc.ext == ".docx" {
			body = extractDocx(t, doc, tc.xmlPart)
		} else {
			body = extract(t, doc, tc.xmlPart)
		}
		if strings.Contains(body, "{{") || strings.Contains(body, "{%") {
			t.Fatal(tc.name)
		}
	}
}
func FuzzParagraph(f *testing.F) {
	for _, seed := range []string{`{{ customer["a.b"] }}`, `{% if show %}A{% endif %}`, `{{ items[0] }}`, `{{ [1,2] | first }}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		var b bytes.Buffer
		b.WriteString(`<r xmlns:t="` + textNS + `"><t:p>`)
		xml.EscapeText(&b, []byte(s))
		b.WriteString("</t:p></r>")
		root, err := (&compiler{}).compile(b.Bytes())
		if err == nil {
			(&Template{parts: map[string]*node{"content.xml": root}}).Inspect()
		}
	})
}
