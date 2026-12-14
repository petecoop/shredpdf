package server

import (
	"bytes"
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
