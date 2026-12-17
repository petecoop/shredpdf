package engine

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"strings"
	"sync"
	"testing"
)

func docxArchive(t testing.TB, body string, extra map[string]string) []byte {
	t.Helper()
	files := map[string]string{
		"[Content_Types].xml":          `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":                  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"word/styles.xml":              `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles xmlns:w="` + wNS + `"/>`,
		"word/document.xml":            `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="` + wNS + `"><w:body>` + body + `</w:body></w:document>`,
	}
	for k, v := range extra {
		files[k] = v
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for k, v := range files {
		w, err := z.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func docxFixture(t testing.TB, body string, extra map[string]string) *Template {
	return docxEngineFixture(t, New(), body, extra)
}

func docxEngineFixture(t testing.TB, engine *Engine, body string, extra map[string]string) *Template {
	t.Helper()
	tmpl, err := engine.Compile(docxArchive(t, body, extra))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Format() != FormatDOCX {
		t.Fatalf("expected FormatDOCX, got %s", tmpl.Format())
	}
	return tmpl
}

func extractDocx(t testing.TB, d Document, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(d), int64(len(d)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open(name)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
		if err = xml.Unmarshal(b, new(any)); err != nil {
			t.Fatalf("invalid XML in %s: %v\n%s", name, err, string(b))
		}
	}
	return string(b)
}

func hasZipEntry(t testing.TB, d Document, name string) bool {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(d), int64(len(d)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name == name {
			return true
		}
	}
	return false
}

func TestDocxFragmentsAndFormatting(t *testing.T) {
	body := `<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr>` +
		`<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">Before {</w:t></w:r>` +
		`<w:proofErr w:type="spellStart"/>` +
		`<w:r><w:rPr><w:b/></w:rPr><w:t>{ client.na</w:t></w:r>` +
		`<w:r><w:rPr><w:b/></w:rPr><w:t>me }</w:t></w:r>` +
		`<w:proofErr w:type="spellEnd"/>` +
		`<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">} after {{ client[‘id’] }} next</w:t></w:r>` +
		`<w:r><w:t>{{ x }}!</w:t></w:r>` +
		`</w:p>`
	tmpl := docxFixture(t, body, map[string]string{"word/keep.bin": "unchanged"})
	d, err := tmpl.Render(map[string]any{"client": map[string]any{"name": "A & B", "id": 23}, "x": "<ok>\nLine2\tEnd"})
	if err != nil {
		t.Fatal(err)
	}
	if DetectFormat(d) != FormatDOCX {
		t.Fatalf("expected FormatDOCX, got %s", DetectFormat(d))
	}
	docXML := extractDocx(t, d, "word/document.xml")
	for _, want := range []string{
		"Before ",
		"A &amp; B",
		" after ",
		"23",
		" next",
		"&lt;ok&gt;",
		"<w:br ",
		"Line2",
		"<w:tab ",
		"End",
		"!",
		"<w:b/>",
	} {
		if !strings.Contains(docXML, want) {
			t.Fatalf("missing %q in %s", want, docXML)
		}
	}
	if strings.Contains(docXML, "proofErr") {
		t.Fatalf("expected proofErr stripped in patched paragraph: %s", docXML)
	}
	if extractDocx(t, d, "word/keep.bin") != "unchanged" {
		t.Fatal("untouched entry changed")
	}
}

func TestDocxRowsAndSchema(t *testing.T) {
	body := `<w:tbl><w:tr>` +
		`<w:tc><w:p><w:r><w:t>{% ro</w:t></w:r><w:r><w:t>w item in invoice.items %}{{ loop.iteration }} {{ item.name | upper }}</w:t></w:r></w:p></w:tc>` +
		`<w:tc><w:p><w:r><w:t>{{ (item.qty * item.price) | currency("GBP") }}</w:t></w:r></w:p></w:tc>` +
		`</w:tr></w:tbl>`
	tmpl := docxFixture(t, body, nil)
	data := map[string]any{"invoice": map[string]any{"items": []any{
		map[string]any{"name": "soap", "qty": 2, "price": 2.5},
		map[string]any{"name": "bar", "qty": 1, "price": 3},
	}}}
	if err := tmpl.Validate(data); err != nil {
		t.Fatal(err)
	}
	if err := tmpl.Validate(map[string]any{}); err == nil {
		t.Fatal("missing fields accepted")
	}
	d, err := tmpl.Render(data)
	if err != nil {
		t.Fatal(err)
	}
	docXML := extractDocx(t, d, "word/document.xml")
	if strings.Count(docXML, "<w:tr>") != 2 || !strings.Contains(docXML, "1") || !strings.Contains(docXML, "SOAP") || !strings.Contains(docXML, "BAR") || !strings.Contains(docXML, "£5.00") {
		t.Fatal(docXML)
	}
	d, err = tmpl.Render(nil)
	if err != nil || strings.Contains(extractDocx(t, d, "word/document.xml"), "<w:tr>") {
		t.Fatal("empty rows", err)
	}
}

func TestDocxStyledBlockEdgesAndInlineIf(t *testing.T) {
	body := `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>{% if discount %}</w:t></w:r><w:r><w:t>{{ currency }}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>List</w:t></w:r><w:r><w:t>{% endif %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:rPr><w:i/></w:rPr><w:t>Keep {% if discount %}SALE {% endif %}end</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% if euro %}Euro</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% else %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>Other</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% endif %}</w:t></w:r></w:p>`
	tmpl := docxFixture(t, body, nil)
	for _, show := range []bool{false, true} {
		d, err := tmpl.Render(map[string]any{"discount": show, "currency": "GBP", "euro": show})
		if err != nil {
			t.Fatal(err)
		}
		docXML := extractDocx(t, d, "word/document.xml")
		for _, s := range []string{"GBP", "List", "SALE ", "Euro"} {
			if strings.Contains(docXML, s) != show {
				t.Fatalf("show=%v: unexpected %q in %s", show, s, docXML)
			}
		}
		if strings.Contains(docXML, "Other") == show {
			t.Fatalf("show=%v: unexpected Other in %s", show, docXML)
		}
		if !strings.Contains(docXML, "Keep ") || !strings.Contains(docXML, "end") {
			t.Fatalf("lost surrounding inline text: %s", docXML)
		}
		// Ensure <w:rPr> is preserved on every split piece.
		wantRuns := 2
		if show {
			wantRuns = 3
		}
		if strings.Count(docXML, "<w:rPr><w:i/></w:rPr>") != wantRuns {
			t.Fatalf("show=%v: expected %d styled runs, got %s", show, wantRuns, docXML)
		}
	}
}

func TestDocxHeadersFootersAndImages(t *testing.T) {
	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
	var jpgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	jpgB64 := base64.StdEncoding.EncodeToString(jpgBuf.Bytes())

	extra := map[string]string{
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/>` +
			`<Relationship Id="rId6" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>` +
			`</Relationships>`,
		"word/header1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:hdr xmlns:w="` + wNS + `"><w:p><w:r><w:t>{{ company }} {% image logo width="2cm" %}</w:t></w:r></w:p></w:hdr>`,
		"word/footer1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="` + wNS + `"><w:p><w:r><w:t>Footer {{ year }}</w:t></w:r></w:p></w:ftr>`,
		// Pre-existing media file to ensure collision avoidance.
		"word/media/shredpdf_1.png": "existing",
	}
	body := `<w:p><w:r><w:drawing><wp:docPr xmlns:wp="` + wpNS + `" id="42" name="Existing"/></w:drawing></w:r></w:p>` +
		`<w:p><w:r><w:t>{% image photo width="40mm" %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% qr link width="3cm" %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% barcode code width="5cm" %}</w:t></w:r></w:p>`
	tmpl := docxFixture(t, body, extra)

	ins := tmpl.Inspect()
	paths := map[string]bool{}
	for _, v := range ins.Variables {
		paths[v.Path] = true
	}
	for _, want := range []string{"company", "logo", "year", "photo", "link", "code"} {
		if !paths[want] {
			t.Fatalf("missing variable %q in %+v", want, ins.Variables)
		}
	}

	d, err := tmpl.Render(map[string]any{
		"company": "Acme",
		"year":    2026,
		"logo":    pngB64,
		"photo":   jpgB64,
		"link":    "https://example.com",
		"code":    "INV-123",
	})
	if err != nil {
		t.Fatal(err)
	}

	docXML := extractDocx(t, d, "word/document.xml")
	hdrXML := extractDocx(t, d, "word/header1.xml")
	ftrXML := extractDocx(t, d, "word/footer1.xml")
	docRels := extractDocx(t, d, "word/_rels/document.xml.rels")
	hdrRels := extractDocx(t, d, "word/_rels/header1.xml.rels")
	ctXML := extractDocx(t, d, "[Content_Types].xml")

	if !strings.Contains(hdrXML, "Acme") || !strings.Contains(hdrXML, "<w:drawing") {
		t.Fatalf("header missing content/drawing: %s", hdrXML)
	}
	if !strings.Contains(ftrXML, "Footer ") || !strings.Contains(ftrXML, "2026") {
		t.Fatalf("footer missing text: %s", ftrXML)
	}
	// Existing rId6 -> new document rels start at rId7.
	if !strings.Contains(docRels, `Id="rId7"`) || !strings.Contains(docRels, `Id="rId8"`) || !strings.Contains(docRels, `Id="rId9"`) {
		t.Fatalf("expected rId7..rId9 in document.xml.rels: %s", docRels)
	}
	// Header had no .rels originally -> newly created with rId1.
	if !strings.Contains(hdrRels, `Id="rId1"`) || !strings.Contains(hdrRels, `Target="media/shredpdf_`) {
		t.Fatalf("expected header1.xml.rels: %s", hdrRels)
	}
	// Existing docPr id=42 -> new docPr IDs must be > 42.
	if !strings.Contains(docXML, `wp:docPr id="43"`) {
		t.Fatalf("expected docPr id > 42 in %s", docXML)
	}
	// 2x1 JPEG at width="40mm" (1440000 EMU) -> height="20mm" (720000 EMU).
	if !strings.Contains(docXML, `cx="1440000" cy="720000"`) {
		t.Fatalf("unexpected JPEG EMU dimensions in %s", docXML)
	}
	// Collision avoidance kept pre-existing word/media/shredpdf_1.png intact.
	if extractDocx(t, d, "word/media/shredpdf_1.png") != "existing" {
		t.Fatal("overwrote existing media file")
	}
	if !strings.Contains(ctXML, `Extension="png"`) || !strings.Contains(ctXML, `Extension="jpg"`) {
		t.Fatalf("missing image defaults in [Content_Types].xml: %s", ctXML)
	}
}

func TestDocxPageBreakAndIncludes(t *testing.T) {
	eng := New()
	if err := eng.RegisterInclude("terms", "Line one\nHello {{ name }}"); err != nil {
		t.Fatal(err)
	}
	body := `<w:p><w:r><w:t>{% page item in items %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{{ item }}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% endpage %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% pagebreak %}</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>{% include "terms" %}</w:t></w:r></w:p>`
	tmpl := docxEngineFixture(t, eng, body, nil)
	d, err := tmpl.Render(map[string]any{"items": []string{"First", "Second"}, "name": "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	docXML := extractDocx(t, d, "word/document.xml")
	if strings.Count(docXML, `w:type="page"`) != 2 {
		t.Fatalf("expected 2 page breaks, got %s", docXML)
	}
	if !strings.Contains(docXML, "First") || !strings.Contains(docXML, "Second") || !strings.Contains(docXML, "Line one") || !strings.Contains(docXML, "Ada") {
		t.Fatalf("missing rendered content: %s", docXML)
	}
}

func TestDocxThumbnailRemovalAndSelfClosingRels(t *testing.T) {
	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
	extra := map[string]string{
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/thumbnail" Target="docProps/thumbnail.jpeg"/>` +
			`</Relationships>`,
		"docProps/thumbnail.jpeg":      "stale-thumb",
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"/>`,
	}
	tmpl := docxFixture(t, `<w:p><w:r><w:t>{% image logo width="1cm" %}</w:t></w:r></w:p>`, extra)
	d, err := tmpl.Render(map[string]any{"logo": pngB64})
	if err != nil {
		t.Fatal(err)
	}
	if hasZipEntry(t, d, "docProps/thumbnail.jpeg") {
		t.Fatal("stale thumbnail was not removed")
	}
	rootRels := extractDocx(t, d, "_rels/.rels")
	if strings.Contains(rootRels, "thumbnail") {
		t.Fatalf("thumbnail relationship still present: %s", rootRels)
	}
	docRels := extractDocx(t, d, "word/_rels/document.xml.rels")
	if !strings.Contains(docRels, `Id="rId1"`) {
		t.Fatalf("failed to expand self-closing Relationships: %s", docRels)
	}
}

func TestDocxConcurrencyAndArchiveCheck(t *testing.T) {
	raw := docxArchive(t, `<w:p><w:r><w:t>{{ name }}</w:t></w:r></w:p>`, nil)
	if err := CheckArchive(raw); err != nil {
		t.Fatal(err)
	}
	tmpl, err := Compile(raw)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for j := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := fmt.Sprintf("user-%d", j)
			d, err := tmpl.Render(map[string]string{"name": want})
			if err != nil || !strings.Contains(extractDocx(t, d, "word/document.xml"), want) {
				t.Errorf("worker %d: %v", j, err)
			}
		}()
	}
	wg.Wait()

	// CheckArchive must reject malformed or directive-bearing [Content_Types].xml.
	for _, badCT := range []string{
		`<!DOCTYPE Types><Types/>`,
		`<Types><unclosed>`,
		`<WrongRoot/>`,
	} {
		bad := docxArchive(t, `<w:p/>`, map[string]string{"[Content_Types].xml": badCT})
		if err := CheckArchive(bad); err == nil {
			t.Fatalf("CheckArchive accepted invalid [Content_Types].xml: %s", badCT)
		}
	}
}
