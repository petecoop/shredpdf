package pdf

import (
	"archive/zip"
	"bytes"
	"context"
	"github.com/petecoop/shredpdf"
	"io"
	"os"
	"sync"
	"testing"
	"time"
)

func TestLivePool(t *testing.T) {
	if os.Getenv("SHREDPDF_LIVE") != "1" {
		t.Skip("set SHREDPDF_LIVE=1 for real conversions")
	}
	ctx := context.Background()
	tmpl, err := shredpdf.Open("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := tmpl.Render(map[string]string{"test": "Live test"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPool(ctx, Config{Workers: 2, RestartAfter: 6, Timeout: 8 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !p.Ready() {
		t.Fatal("warmed pool not ready")
	}
	convert := func() {
		start := time.Now()
		b, err := doc.PDF(ctx, p)
		if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Errorf("conversion: %v", err)
		}
		t.Log(time.Since(start))
	}
	for j := 0; j < 10; j++ {
		convert()
	}
	var wg sync.WaitGroup
	for j := 0; j < 4; j++ {
		wg.Add(1)
		go func() { defer wg.Done(); convert() }()
	}
	wg.Wait()
	p.Close()
	if p.Ready() {
		t.Fatal("closed pool ready")
	}
	if _, err = p.Convert(ctx, doc); err == nil {
		t.Fatal("closed pool accepted job")
	}
}

func TestLiveDocxPool(t *testing.T) {
	if os.Getenv("SHREDPDF_LIVE") != "1" {
		t.Skip("set SHREDPDF_LIVE=1 for real conversions")
	}
	wNS := "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	files := map[string]string{
		"[Content_Types].xml":          `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":                  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"/>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="` + wNS + `"><w:body>` +
			`<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Hello {{ name }}</w:t></w:r></w:p>` +
			`<w:tbl><w:tr><w:tc><w:p><w:r><w:t>{% row item in items %}{{ item }}</w:t></w:r></w:p></w:tc></w:tr></w:tbl>` +
			`<w:p><w:r><w:t>{% qr link width="3cm" %}</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>{% pagebreak %}</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Page 2</w:t></w:r></w:p>` +
			`</w:body></w:document>`,
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for k, v := range files {
		w, _ := z.Create(k)
		io.WriteString(w, v)
	}
	z.Close()

	tmpl, err := shredpdf.Compile(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := tmpl.Render(map[string]any{
		"name":  "DOCX Live Test",
		"items": []string{"Alpha", "Beta"},
		"link":  "https://example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := NewPool(ctx, Config{Workers: 1, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	pdfBytes, err := doc.PDF(ctx, p)
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("docx PDF conversion failed: %v (len=%d)", err, len(pdfBytes))
	}
	t.Logf("rendered DOCX -> PDF (%d bytes)", len(pdfBytes))
}
