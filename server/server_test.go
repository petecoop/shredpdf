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

type unavailable struct{ fake }

func (*unavailable) Ready() bool { return false }

func TestServerControls(t *testing.T) {
	h := NewHandler(Options{Converter: &unavailable{}, Templates: os.DirFS("../testdata"), NoUploads: true, NoConvert: true, Strict: true})
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/health", "", 200}, {"GET", "/ready", "", 503},
		{"POST", "/convert/pdf?template=basic-template", "", 404},
		{"POST", "/render/odt?template=basic-template&strict=false", "{}", 422},
		{"POST", "/render/odt?template=basic-template", `{"test":"OK"}`, 200},
		{"POST", "/render/odt?template=basic-template&strict=bad", "{}", 400},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body)))
		if rec.Code != tc.status {
			t.Error(tc.path, rec.Code, rec.Body.String())
		}
	}
	for _, allow := range []bool{true, false} {
		var b bytes.Buffer
		form := multipart.NewWriter(&b)
		file, _ := form.CreateFormFile("template", "test.odt")
		doc, err := os.ReadFile("../testdata/basic-template.odt")
		if err != nil {
			t.Fatal(err)
		}
		file.Write(doc)
		form.WriteField("data", "{}")
		form.Close()
		req := httptest.NewRequest("POST", "/templates/validate?strict=1&vars=%7B%22test%22%3A%22ok%22%7D", &b)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		want := 400
		if allow {
			want = 200
			New(nil).ServeHTTP(rec, req)
		} else {
			h.ServeHTTP(rec, req)
		}
		if rec.Code != want {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
}
func TestRenderTimeout(t *testing.T) {
	h := NewHandler(Options{Templates: os.DirFS("../testdata"), RenderTimeout: time.Nanosecond})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/render/odt?template=basic-template", nil))
	if rec.Code != 504 {
		t.Fatal(rec.Code)
	}
}

func TestPDFDisabledAndServerTiming(t *testing.T) {
	h := NewHandler(Options{Templates: os.DirFS("../testdata")})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/render/pdf?template=basic-template", bytes.NewBufferString(`{"test":"OK"}`)))
	if rec.Code != 503 || rec.Header().Get("Server-Timing") != "" {
		t.Fatalf("expected 503 without Server-Timing, got %d %q", rec.Code, rec.Header().Get("Server-Timing"))
	}

	h = NewHandler(Options{Converter: &fake{}, Templates: os.DirFS("../testdata")})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/convert/pdf?template=basic-template", nil))
	if rec.Code != 200 || bytes.Contains([]byte(rec.Header().Get("Server-Timing")), []byte("odt;")) || !bytes.Contains([]byte(rec.Header().Get("Server-Timing")), []byte("pdf;")) {
		t.Fatalf("unexpected /convert/pdf Server-Timing: %d %q", rec.Code, rec.Header().Values("Server-Timing"))
	}
}

func TestInspectionSampleAndValidation(t *testing.T) {
	h := NewHandler(Options{Templates: os.DirFS("../examples")})
	for _, tc := range []struct {
		path, body, match string
		status            int
	}{
		{"/templates/inspect?template=invoice&sample=1", "", `"sample":{`, 200},
		{"/templates/validate?template=invoice", "{}", `"errors":[{"path":"$.customer","message":"is required"},{"path":"$.invoice.date"`, 422},
		{"/render/odt?template=invoice&strict=true", "{}", `"errors":[{"path":"$.customer","message":"is required"},{"path":"$.invoice.date"`, 422},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", tc.path, bytes.NewBufferString(tc.body)))
		if w.Code != tc.status || !bytes.Contains(w.Body.Bytes(), []byte(tc.match)) {
			t.Errorf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}

type failedConverter struct{ err error }

func (f failedConverter) Convert(context.Context, []byte) ([]byte, error) { return nil, f.err }

func TestConverterStatus(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{
		{pdf.ErrUnavailable, 503}, {context.DeadlineExceeded, 504}, {context.Canceled, 502},
	} {
		h := NewHandler(Options{Templates: os.DirFS("../examples"), Converter: failedConverter{tc.err}})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/convert/pdf?template=invoice", nil))
		if w.Code != tc.status {
			t.Errorf("%v: got %d", tc.err, w.Code)
		}
	}
}
