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

func TestInvalidQueueOptions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, flag := range []string{"--max-concurrent=0", "--max-concurrent=-1", "--queue-timeout=0s", "--queue-timeout=-1s"} {
		if err := run(ctx, []string{"serve", "--no-pdf", "--addr=127.0.0.1:0", flag}); err == nil {
			t.Errorf("accepted %s", flag)
		}
	}
}

func TestOutputOverwriteRejected(t *testing.T) {
	if err := run(context.Background(), []string{"render", "../../testdata/basic-template.odt", "--output", "../../testdata/basic-template.odt"}); err == nil {
		t.Fatal("accepted overwriting input")
	}
	if err := run(context.Background(), []string{"convert", "../../testdata/basic-template.odt", "--output", filepath.Join(t.TempDir(), "out.odt")}); err == nil {
		t.Fatal("convert accepted .odt output")
	}
}
