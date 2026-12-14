package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/petecoop/shredpdf"
)

func TestPlaygroundOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h := NewHandler(Options{Playground: enabled})
		for _, path := range []string{"/playground/", "/playground/app.js", "/playground/style.css", "/playground/example/invoice.odt", "/playground/example/invoice.json"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if enabled && (w.Code != 200 || w.Body.Len() == 0) || !enabled && w.Code != 404 {
				t.Fatalf("%s: %d", path, w.Code)
			}
		}
	}
}
func TestPlaygroundInspection(t *testing.T) {
	root, err := os.OpenRoot("../examples")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	h := NewHandler(Options{Engine: shredpdf.New(), Templates: root.FS()})
	for _, tc := range []struct {
		query        string
		ast, verbose bool
	}{
		{"", false, false}, {"&verbose=1", false, true}, {"&ast=1", true, false},
		{"&ast=1&verbose=true", true, true}, {"&verbose=false", false, false},
	} {
		path := "/templates/inspect?template=invoice" + tc.query
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		body := w.Body.Bytes()
		if w.Code != 200 || bytes.Contains(body, []byte(`"ast":`)) != tc.ast ||
			bytes.Contains(body, []byte(`"locations":`)) != tc.verbose ||
			bytes.Contains(body, []byte(`"location":`)) != (tc.ast && tc.verbose) ||
			bytes.Contains(body, []byte("office:body")) {
			t.Fatalf("%s: %s", path, body)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/templates/inspect?template=invoice&verbose=bad", nil))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestPlaygroundTemplates(t *testing.T) {
	dir := t.TempDir()
	odt, err := os.ReadFile("../examples/invoice.odt")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"Beta.odt": odt, "alpha.odt": odt, ".hidden.odt": odt, "notes.txt": []byte("x")} {
		if err := os.WriteFile(dir+"/"+name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(dir+"/sub.odt", 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	h := NewHandler(Options{Templates: root.FS(), Playground: true})
	w := get(h, "/playground/templates")
	var list struct{ Templates []templateInfo }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(list.Templates) != 2 || list.Templates[0].Name != "alpha.odt" || list.Templates[1].Name != "Beta.odt" || list.Templates[0].Size != int64(len(odt)) {
		t.Fatalf("list: %+v", list.Templates)
	}
	if w := get(h, "/playground/templates/alpha.odt"); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), odt) {
		t.Fatalf("download: %d", w.Code)
	}
	for _, name := range []string{".hidden.odt", "missing.odt", "notes.txt", "sub.odt"} {
		if w := get(h, "/playground/templates/"+name); w.Code != 404 {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	// Without the playground, or without a folder, the routes don't exist.
	for _, h := range []http.Handler{NewHandler(Options{Templates: root.FS()}), NewHandler(Options{Playground: true})} {
		if w := get(h, "/playground/templates"); w.Code != 404 {
			t.Fatalf("expected 404, got %d", w.Code)
		}
	}
}

func TestPlaygroundSamples(t *testing.T) {
	odt, err := os.ReadFile("../examples/invoice.odt")
	if err != nil {
		t.Fatal(err)
	}
	templates, samples := t.TempDir(), t.TempDir()
	for _, name := range []string{"invoice.odt", "plain.odt", "broken.odt"} {
		if err := os.WriteFile(templates+"/"+name, odt, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{"invoice.json": `{"number":"INV-1"}`, "broken.json": `[1,2]`, ".hidden.json": `{}`} {
		if err := os.WriteFile(samples+"/"+name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open := func(dir string) fs.FS {
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Close() })
		return root.FS()
	}
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	h := NewHandler(Options{Templates: open(templates), Samples: open(samples), Playground: true})
	var list struct{ Templates []templateInfo }
	if err := json.Unmarshal(get(h, "/playground/templates").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tpl := range list.Templates {
		got[tpl.Name] = tpl.Sample
	}
	if !got["invoice.odt"] || got["plain.odt"] || !got["broken.odt"] {
		t.Fatalf("sample flags: %v", got)
	}
	for _, name := range []string{"invoice.odt", "invoice"} {
		if w := get(h, "/playground/samples/"+name); w.Code != 200 || w.Body.String() != `{"number":"INV-1"}` || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	for _, name := range []string{"plain.odt", "broken.odt", ".hidden", "..%2Finvoice"} {
		if w := get(h, "/playground/samples/"+name); w.Code != 404 {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	// Without a samples folder the route doesn't exist and nothing is flagged.
	h = NewHandler(Options{Templates: open(templates), Playground: true})
	if w := get(h, "/playground/samples/invoice.odt"); w.Code != 404 || bytes.Contains(get(h, "/playground/templates").Body.Bytes(), []byte(`"sample"`)) {
		t.Fatalf("expected no samples, got %d", w.Code)
	}
}
