package server

import (
	"bytes"
	"context"
	"github.com/petecoop/shredpdf/pdf"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type fake struct{ converted int }

func (f *fake) Convert(_ context.Context, b []byte) ([]byte, error) {
	f.converted++
	return []byte("%PDF-"), nil
}
func TestRoutes(t *testing.T) {
	f := &fake{}
	h := New(f)
	doc, err := os.ReadFile("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, data string
		code       int
		match      string
	}{
		{"/templates/inspect", "", 200, `"path":"test"`},
		{"/templates/validate", "{}", 422, "required"},
		{"/templates/validate", `{"test":"A"}`, 200, "valid"},
		{"/render/odt", `{"test":"A"}`, 200, "PK"},
		{"/render/pdf", `{"test":"A"}`, 200, "%PDF"},
		{"/convert/pdf", "", 200, "%PDF"},
		{"/render/odt", "{", 400, "error"},
	} {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		w, _ := m.CreateFormFile("template", "sample.odt")
		w.Write(doc)
		m.WriteField("data", tc.data)
		m.Close()
		req := httptest.NewRequest(http.MethodPost, tc.path, &b)
		req.Header.Set("Content-Type", m.FormDataContentType())
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != tc.code || !bytes.Contains(res.Body.Bytes(), []byte(tc.match)) {
			t.Error(tc.path, res.Code, res.Body.String())
		}
	}
	if f.converted != 2 {
		t.Fatal("converter calls", f.converted)
	}
}

func TestLiveHTTP(t *testing.T) {
	if os.Getenv("ODT_LIVE") != "1" {
		t.Skip("set ODT_LIVE=1")
	}
	pool, err := pdf.NewPool(context.Background(), pdf.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h := New(pool)
	doc, err := os.ReadFile("../examples/invoice.odt")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../examples/invoice.json")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		file, _ := m.CreateFormFile("template", "invoice.odt")
		file.Write(doc)
		m.WriteField("data", string(data))
		m.Close()
		req := httptest.NewRequest("POST", "/render/pdf", &body)
		req.Header.Set("Content-Type", m.FormDataContentType())
		res := httptest.NewRecorder()
		start := time.Now()
		h.ServeHTTP(res, req)
		if res.Code != 200 || !bytes.HasPrefix(res.Body.Bytes(), []byte("%PDF-")) {
			t.Fatal(res.Code, res.Body.String())
		}
		t.Logf("invoice PDF: %v", time.Since(start))
	}
}
