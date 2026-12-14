package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestDocsDevProxy(t *testing.T) {
	docsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("docs " + r.URL.Path))
	}))
	defer docsServer.Close()
	target, _ := url.Parse(docsServer.URL)
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("api " + r.URL.Path)) })
	h := redirectDocsRoot(docsDevProxy(target, api))

	for path, want := range map[string]string{
		"/docs/install/":  "docs /docs/install/",
		"/@vite/client":   "docs /@vite/client",
		"/src/styles.css": "docs /src/styles.css",
		"/health":         "api /health",
		"/":               "api /",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/docs?q=1", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/docs/?q=1" {
		t.Errorf("/docs: got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
