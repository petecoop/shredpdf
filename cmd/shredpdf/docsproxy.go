package main

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// devAssetPrefixes are the root paths the Astro dev server loads scripts and
// styles from. They sit outside /docs/ because Vite serves its assets at "/".
var devAssetPrefixes = []string{"/docs/", "/@vite/", "/@id/", "/@fs/", "/node_modules/", "/src/", "/.astro/"}

// docsDevProxy sends /docs/, the dev server's assets and its live-reload
// websocket to a running `astro dev`. Everything else goes to next.
func docsDevProxy(target *url.URL, next http.Handler) http.Handler {
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) }}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isDevDocsRequest(r) {
			proxy.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isDevDocsRequest(r *http.Request) bool {
	if strings.HasPrefix(r.Header.Get("Sec-WebSocket-Protocol"), "vite-") {
		return true
	}
	for _, prefix := range devAssetPrefixes {
		if strings.HasPrefix(r.URL.Path, prefix) {
			return true
		}
	}
	return false
}

// redirectDocsRoot sends /docs to /docs/, keeping any query string.
func redirectDocsRoot(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs" {
			u := *r.URL
			u.Path = "/docs/"
			http.Redirect(w, r, u.RequestURI(), http.StatusMovedPermanently)
			return
		}
		next.ServeHTTP(w, r)
	})
}
