package main

import (
	"context"
	"github.com/petecoop/shredpdf"
	"os"
	"path/filepath"
	"testing"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "out.odt")
	data := filepath.Join(dir, "in.json")
	if err := os.WriteFile(data, []byte(`{"test":"Rendered"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"render", "../../testdata/basic-template.odt", "--data", data, "--output", output}); err != nil {
		t.Fatal(err)
	}
	doc, err := shredpdf.Open(output)
	if err != nil || len(doc.Inspect().Variables) != 0 {
		t.Fatal("rendered template", err)
	}
}

func TestStrictOptions(t *testing.T) {
	for _, args := range [][]string{
		{"serve", "--no-pdf", "--no-uploads"},
		{"serve", "--no-pdf", "--no-uploads", "--templates", "../../examples", "--playground"},
		{"render", "../../testdata/basic-template.odt", "--strict", "--output", filepath.Join(t.TempDir(), "out.odt")},
	} {
		if err := run(context.Background(), args); err == nil {
			t.Fatal(args)
		}
	}
}
