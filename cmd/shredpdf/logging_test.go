package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestNewLogger(t *testing.T) {
	var buf bytes.Buffer
	logger, err := newLogger("json", &buf)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("request", "status", 200)
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil || rec["msg"] != "request" || rec["status"] != float64(200) {
		t.Fatalf("unexpected JSON record %q: %v", buf.String(), err)
	}
	if _, err := newLogger("text", &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := newLogger("xml", &buf); err == nil {
		t.Fatal("expected error for unknown format")
	}
	if err := run(context.Background(), []string{"serve", "--no-pdf", "--log-format", "xml"}); err == nil {
		t.Fatal("serve accepted unknown log format")
	}
}
