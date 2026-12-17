package main

import (
	"archive/zip"
	"bytes"
	"context"
	"github.com/petecoop/shredpdf"
	"io"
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

func TestDocxCLI(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.docx")
	outDocx := filepath.Join(dir, "out.docx")
	outOdt := filepath.Join(dir, "out.odt")
	data := filepath.Join(dir, "in.json")

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for k, v := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Hello {{ test }}</w:t></w:r></w:p></w:body></w:document>`,
	} {
		w, _ := z.Create(k)
		io.WriteString(w, v)
	}
	z.Close()
	if err := os.WriteFile(inPath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte(`{"test":"World"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"render", inPath, "--data", data, "--output", outDocx}); err != nil {
		t.Fatal(err)
	}
	tpl, err := shredpdf.Open(outDocx)
	if err != nil || tpl.Format() != shredpdf.FormatDOCX || len(tpl.Inspect().Variables) != 0 {
		t.Fatalf("rendered docx: %v", err)
	}
	if err := run(context.Background(), []string{"render", inPath, "--data", data, "--output", outOdt}); err == nil {
		t.Fatal("accepted saving docx template as .odt")
	}
}
