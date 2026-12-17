package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/petecoop/shredpdf"
)

func makeDocx(t *testing.T, body string) []byte {
	t.Helper()
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body + `</w:body></w:document>`,
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for k, v := range files {
		w, _ := z.Create(k)
		io.WriteString(w, v)
	}
	z.Close()
	return buf.Bytes()
}

func TestDocxRoutesAndFormatChecks(t *testing.T) {
	f := &fake{}
	h := New(f)
	docx := makeDocx(t, `<w:p><w:r><w:t>Hello {{ test }}</w:t></w:r></w:p>`)
	odt, err := os.ReadFile("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	upload := func(path, filename string, doc []byte, data string) *httptest.ResponseRecorder {
		t.Helper()
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		w, _ := m.CreateFormFile("template", filename)
		w.Write(doc)
		if data != "" {
			m.WriteField("data", data)
		}
		m.Close()
		req := httptest.NewRequest(http.MethodPost, path, &b)
		req.Header.Set("Content-Type", m.FormDataContentType())
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}

	if res := upload("/templates/inspect", "a.docx", docx, ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"path":"test"`) {
		t.Fatalf("inspect: %d %s", res.Code, res.Body.String())
	}
	if res := upload("/templates/validate", "a.docx", docx, `{"test":"A"}`); res.Code != 200 {
		t.Fatalf("validate: %d %s", res.Code, res.Body.String())
	}
	if res := upload("/render", "a.docx", docx, `{"test":"World"}`); res.Code != 200 || res.Header().Get("Content-Type") != shredpdf.MimeTypeDOCX || !strings.Contains(res.Header().Get("Server-Timing"), "docx;") {
		t.Fatalf("render docx: %d %v %s", res.Code, res.Header(), res.Body.String())
	} else if !bytes.HasPrefix(res.Body.Bytes(), []byte("PK")) {
		t.Fatalf("expected zip output")
	}
	if res := upload("/render", "a.odt", odt, `{"test":"World"}`); res.Code != 200 || res.Header().Get("Content-Type") != shredpdf.MimeTypeODT || !strings.Contains(res.Header().Get("Server-Timing"), "odt;") {
		t.Fatalf("render odt: %d %v %s", res.Code, res.Header(), res.Body.String())
	}
	if res := upload("/render/pdf", "a.docx", docx, `{"test":"World"}`); res.Code != 200 || !bytes.HasPrefix(res.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("render/pdf: %d %s", res.Code, res.Body.String())
	}
	if res := upload("/convert/pdf", "a.docx", docx, ""); res.Code != 200 || !bytes.HasPrefix(res.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("convert/pdf: %d %s", res.Code, res.Body.String())
	}
	if res := upload("/render/odt", "a.odt", odt, `{"test":"World"}`); res.Code != 404 {
		t.Fatalf("expected 404 for removed /render/odt, got %d", res.Code)
	}
}

func TestDocxNamedTemplatesAndPlayground(t *testing.T) {
	templates, samples := t.TempDir(), t.TempDir()
	docx := makeDocx(t, `<w:p><w:r><w:t>Quote {{ name }}</w:t></w:r></w:p>`)
	if err := os.WriteFile(filepath.Join(templates, "quote.docx"), docx, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(samples, "quote.json"), []byte(`{"name":"Acme"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tplRoot, err := os.OpenRoot(templates)
	if err != nil {
		t.Fatal(err)
	}
	defer tplRoot.Close()
	smpRoot, err := os.OpenRoot(samples)
	if err != nil {
		t.Fatal(err)
	}
	defer smpRoot.Close()

	h := NewHandler(Options{Converter: &fake{}, Templates: tplRoot.FS(), Samples: smpRoot.FS(), Playground: true})

	// Named template works with or without .docx suffix.
	for _, q := range []string{"quote", "quote.docx"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/render?template="+q, strings.NewReader(`{"name":"Bob"}`)))
		if w.Code != 200 || w.Header().Get("Content-Type") != shredpdf.MimeTypeDOCX {
			t.Fatalf("template=%s: %d %s", q, w.Code, w.Body.String())
		}
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, httptest.NewRequest("POST", "/?template="+q, strings.NewReader(`{"name":"Bob"}`)))
		if w2.Code != 200 || w2.Header().Get("Content-Disposition") != "inline; filename=quote.pdf" {
			t.Fatalf("legacy template=%s: %d %v", q, w2.Code, w2.Header())
		}
	}

	// Playground lists .docx and serves its MIME type and sample.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/playground/templates", nil))
	var list struct{ Templates []templateInfo }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Templates) != 1 || list.Templates[0].Name != "quote.docx" || !list.Templates[0].Sample {
		t.Fatalf("playground list: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/playground/templates/quote.docx", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != shredpdf.MimeTypeDOCX {
		t.Fatalf("playground template download: %d %v", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/playground/samples/quote.docx", nil))
	if w.Code != 200 || w.Body.String() != `{"name":"Acme"}` {
		t.Fatalf("playground sample: %d %s", w.Code, w.Body.String())
	}
}
