package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestLogging(t *testing.T) {
	var buf bytes.Buffer
	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		w.Write([]byte("hello"))
	}), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: dropTime})))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/render/odt?vars=customer-secret", nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "hello" {
		t.Fatalf("response changed: %d %q", rec.Code, rec.Body.String())
	}
	if !regexp.MustCompile(`^level=INFO msg=request method=POST path=/render/odt status=418 bytes=5 duration_ms=[0-9.]+(e-[0-9]+)?\n$`).MatchString(buf.String()) {
		t.Fatalf("unexpected log line %q", buf.String())
	}
}

func dropTime(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}
