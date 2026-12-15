package shredpdf

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/petecoop/shredpdf/examples"
)

func TestValidationReport(t *testing.T) {
	tpl := fixture(t, `<t:p>{{ customer.name }} {{ customer["postal-code"] }} {{ issued | date("long") }}</t:p><t:p>{% for item in items %}{{ item.price | number(2) }}{% endfor %}</t:p>`)
	data := map[string]any{"customer": map[string]any{}, "issued": "invalid", "items": []any{map[string]any{}, map[string]any{"price": false}}}
	want := ValidationErrors{{"$.customer.name", "is required"}, {`$.customer["postal-code"]`, "is required"}, {"$.issued", "expected date"}, {"$.items[0].price", "is required"}, {"$.items[1].price", "expected number"}}
	_, strict := tpl.RenderStrict(data)
	for _, err := range []error{tpl.Validate(data), strict} {
		var got ValidationErrors
		if !errors.As(err, &got) || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	_, strict = tpl.RenderStrict(nil)
	if strict.Error() != tpl.Validate(nil).Error() {
		t.Fatal(strict)
	}
	var render *RenderError
	if !errors.As(strict, &render) {
		t.Fatal(strict)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tpl.RenderContext(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestValidationLimit(t *testing.T) {
	tpl := fixture(t, `<t:p>{% for item in items %}{{ item.price }}{% endfor %}</t:p>`)
	var problems ValidationErrors
	err := tpl.Validate(map[string]any{"items": make([]any, maxIssues+2)})
	if !errors.As(err, &problems) || len(problems) != maxIssues+1 || problems[maxIssues].Path != "$" {
		t.Fatal("missing truncation notice")
	}
}

func TestExampleInputs(t *testing.T) {
	for _, name := range []string{"invoice", "letter", "statement"} {
		t.Run(name, func(t *testing.T) {
			doc, err := examples.Files.ReadFile(name + ".odt")
			if err != nil {
				t.Fatal(err)
			}
			tpl, err := Compile(doc)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := examples.Files.ReadFile(name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var data map[string]any
			if err = json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			report := tpl.Inspect()
			for _, input := range []map[string]any{data, report.Sample()} {
				if _, err := tpl.RenderStrict(input); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSampleBlankText(t *testing.T) {
	tpl := fixture(t, `<t:p>{{ name }} {{ note | upper }}</t:p>`)
	data := tpl.Inspect().Sample()
	if data["name"] != "" || data["note"] != "" {
		t.Fatalf("expected blank text fields, got %v", data)
	}
}
