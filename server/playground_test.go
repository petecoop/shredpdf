package server

import (
	"bytes"
	"encoding/json"
	"github.com/petecoop/shredpdf"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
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
	for _, ast := range []bool{false, true} {
		path := "/templates/inspect?template=invoice"
		if ast {
			path += "&ast=1"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte(`"ast":`)) != ast || bytes.Contains(w.Body.Bytes(), []byte("office:body")) {
			t.Fatal(w.Body.String())
		}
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
