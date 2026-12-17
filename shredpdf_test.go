package shredpdf_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/petecoop/shredpdf"
	"github.com/petecoop/shredpdf/examples"
)

func TestPublicFacadeExamples(t *testing.T) {
	for _, tc := range []struct {
		file, data string
		format     shredpdf.Format
		mime       string
	}{
		{"invoice.odt", "invoice.json", shredpdf.FormatODT, shredpdf.MimeTypeODT},
		{"invoice-detailed.docx", "invoice-detailed.json", shredpdf.FormatDOCX, shredpdf.MimeTypeDOCX},
	} {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := examples.Files.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			if err := shredpdf.CheckArchive(raw); err != nil {
				t.Fatal(err)
			}
			if got := shredpdf.DetectFormat(raw); got != tc.format {
				t.Fatalf("DetectFormat: got %s, want %s", got, tc.format)
			}
			tpl, err := shredpdf.Compile(raw)
			if err != nil {
				t.Fatal(err)
			}
			if tpl.Format() != tc.format || tpl.Format().MimeType() != tc.mime {
				t.Fatalf("format/mime mismatch: %s %s", tpl.Format(), tpl.Format().MimeType())
			}
			ins := tpl.InspectWithOptions(shredpdf.InspectOptions{Verbose: true, AST: true})
			if len(ins.Variables) == 0 || len(ins.AST) == 0 || len(ins.Sample()) == 0 {
				t.Fatalf("unexpected inspection: %+v", ins)
			}
			if err := tpl.ValidateSchema(ins.Schema); err != nil {
				t.Fatal(err)
			}
			// Verify public ValidationErrors and *RenderError unwrapping.
			var issues shredpdf.ValidationErrors
			if err := tpl.Validate(map[string]any{}); !errors.As(err, &issues) || len(issues) == 0 {
				t.Fatalf("expected ValidationErrors, got %v", err)
			}
			var renderErr *shredpdf.RenderError
			if _, err := tpl.RenderStrict(map[string]any{}); !errors.As(err, &renderErr) || !errors.As(err, &issues) {
				t.Fatalf("expected RenderError wrapping ValidationErrors, got %v", err)
			}

			jsonBytes, err := examples.Files.ReadFile(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			var input map[string]any
			if err := json.Unmarshal(jsonBytes, &input); err != nil {
				t.Fatal(err)
			}
			doc, err := tpl.RenderStrict(input)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Format() != tc.format {
				t.Fatalf("rendered format: got %s, want %s", doc.Format(), tc.format)
			}
		})
	}
}
