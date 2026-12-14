# ShredPDF

Compile LibreOffice Writer templates once, inspect their inputs and render ODT documents from Go, the CLI or HTTP. A separate Go-managed pool can export PDFs locally. No Gotenberg service is required.

## Quick start

Go 1.25+ is sufficient for all ODT operations. QR and Code 128 generation use github.com/boombuler/barcode. Run these commands from the project directory.

```sh
go build -o shredpdf ./cmd/shredpdf
./shredpdf inspect examples/invoice.odt
./shredpdf validate examples/invoice.odt --data examples/invoice.json
./shredpdf render examples/invoice.odt --data examples/invoice.json --output result.odt
./shredpdf serve --no-pdf
```

Open the [sample template](examples/invoice.odt) in Writer to edit it. The [sample input](examples/invoice.json) exercises a repeated row, calculations, an optional reference and a customer name split across formatting spans.

## Playground and documentation

Run `./shredpdf serve --playground` and visit [the local playground](http://127.0.0.1:8080/playground/). Edit the sample invoice, drop in a Writer template, inspect the schema and AST or download the result. Add `--no-pdf` to use the editor without LibreOffice.

The [Starlight documentation](docs/src/content/docs/index.md) opens straight into the quick start. From the repository root, run the following with Node 24 and npm.

```sh
cd docs
npm ci
npm run dev
```

Use `npm run build` to generate a static site in docs/dist. The site is independent of the Go server.

## Run the PDF service with templates on disk

The server accepts named templates and multipart uploads at the same time. With Docker Compose, the included configuration mounts the examples directory read-only and publishes port 18081 on localhost. Set ODT_PORT=8081 to use the original PHP port when it is free.

```sh
docker compose up --build -d
curl -fsS http://127.0.0.1:18081/health
```

Once the pool starts, generate a PDF from the mounted invoice.odt. Only the data crosses the network.

```sh
curl -fsS 'http://127.0.0.1:18081/?template=invoice' \
  -H 'Content-Type: application/json' --data-binary @examples/invoice.json \
  -o invoice.pdf
```

Set TEMPLATE_DIR to serve your own directory of native ODT templates. The following example uses the bundled basic template from testdata. Files need to be readable by container UID 10001.

```sh
TEMPLATE_DIR="$PWD/testdata" docker compose up --build -d
curl -fsS 'http://127.0.0.1:18081/?template=basic-template' \
  -H 'Content-Type: application/json' -d '{"test":"Hello from disk"}' \
  -o basic.pdf
docker compose down
```

For a standalone Docker build and run, use the following commands from the repository root.

```sh
docker build -t shredpdf .
docker run --rm -p 127.0.0.1:18081:8080 \
  -v "$PWD/examples:/templates:ro" shredpdf
```

The image includes Writer, OpenJDK and Liberation and Carlito fonts. Mount additional licensed fonts read-only under /usr/local/share/fonts/custom for closer layout matching. The build excludes your templates, application data and local binary. To override pool options, append the full command, for example `serve --addr :8080 --templates /templates --workers 2`.

### Start directly on the host

With the PDF dependencies below installed, run this instead of Docker.

```sh
./shredpdf serve --addr 127.0.0.1:18081 --templates ./examples --workers 2
```

The CLI defaults to upload-only mode when --templates is omitted. Names select one file directly inside the configured directory. Both invoice and invoice.odt select invoice.odt. Subdirectories, absolute paths, hidden names and escaping symlinks are rejected. Changes on disk take effect on the next request through content-based caching.

### Request formats

The PHP generator's GET and POST routes work at / and /index.php. POST a JSON object directly, without a data wrapper. A URL-encoded vars parameter takes precedence over the POST body. Prefer POST for sensitive values since URLs can appear in logs.

```sh
curl -fsSG 'http://127.0.0.1:18081/' --data-urlencode 'template=invoice' \
  --data-urlencode 'vars@examples/invoice.json' -o from-query.pdf
curl -fsS -X POST 'http://127.0.0.1:18081/templates/inspect?template=invoice'
curl -fsS 'http://127.0.0.1:18081/render/odt?template=invoice' \
  -H 'Content-Type: application/json' --data-binary @examples/invoice.json -o result.odt
```

All POST routes below accept either a named template in the query string or a multipart file upload. For an upload, omit the template query parameter and send the file in the template field. Uploads are not saved in the template directory.

```sh
curl -fsS -F template=@examples/invoice.odt -F 'data=<examples/invoice.json' \
  http://127.0.0.1:18081/render/pdf -o uploaded.pdf
```

## PDF dependencies

Install LibreOffice Writer with its Java bindings, a full JDK 17+ and the fonts your templates use. Ensure `soffice` and `java` are on PATH. Java runs a small embedded UNO adapter in source mode. Go starts, supervises and recycles both processes per worker. No separate Java build is needed.

The default paths cover LibreOffice.app in /Applications and typical Debian installations with libreoffice-writer and libreoffice-java-common. The pool has been tested on macOS and in the Debian container. Override paths via `--soffice`, `--java`, `--classpath` and `--library-path` or the corresponding pdf.Config fields. The classpath must include libreoffice.jar and the library path must contain the native pipe library.

```sh
./shredpdf render examples/invoice.odt --data examples/invoice.json --output invoice.pdf
./shredpdf convert result.odt --output result.pdf
./shredpdf serve --workers 2 --restart-after 100 --timeout 30s
```

A one-shot CLI export pays process startup costs. Keep a pool alive for low latency. Each worker has a private temporary directory, a separate LibreOffice profile and a randomly named local UNO pipe. Startup loads Writer and the PDF filter. Workers process one job at a time. The timeout includes queueing. Failed or expired jobs retire their worker. Replacement runs asynchronously. A saturated pool can still queue during recycling. Always close the pool during shutdown.

## Embedding

The module path is github.com/petecoop/shredpdf. For local development, add a replace directive in the consuming module pointing to this checkout, or include both modules in a Go workspace.

```go
import (
    "context"
    "net/http"

    "github.com/petecoop/shredpdf"
    "github.com/petecoop/shredpdf/pdf"
    "github.com/petecoop/shredpdf/server"
)

func generate(ctx context.Context, t *shredpdf.Template, pool *pdf.Pool, data any) ([]byte, error) {
    if err := t.Validate(data); err != nil {
        return nil, err
    }
    doc, err := t.RenderContext(ctx, data)
    if err != nil {
        return nil, err
    }
    return doc.PDF(ctx, pool)
}

func mount(ctx context.Context, mux *http.ServeMux) (*pdf.Pool, error) {
    pool, err := pdf.NewPool(ctx, pdf.Config{Workers: 2})
    if err != nil {
        return nil, err
    }
    mux.Handle("/docs/", http.StripPrefix("/docs", server.New(pool)))
    return pool, nil // caller owns pool.Close()
}
```

- Use `shredpdf.Open(path)` or `shredpdf.Compile(bytes)` at upload time. Compilation errors include the XML part and paragraph for template diagnostics. Reuse a compiled *Template across goroutines.
- `t.Inspect()` returns independent JSON-serialisable variables, locations, warnings and a JSON Schema subset. Loop aliases resolve to paths such as `invoice.items[].price`. Unknown values have no schema type constraint. Branch-only references are optional.
- `t.ValidateSchema(available)` checks references against an application's object, property and array-item schema. `t.Validate(data)` checks actual JSON-compatible data against the inferred schema. Both checks are optional. The CLI accepts `validate file.odt --schema schema.json`.
- `t.Render(data)` accepts structs or maps using JSON field names. The returned shredpdf.Document is a byte slice with Save and PDF methods. Missing values render as empty text. Validate first when required values must be enforced.
- `pool.Convert(ctx, bytes)` exports an existing document directly. Use `shredpdf.CheckArchive(bytes)` for ODT archive checks before converting external input. Implement the shredpdf.Converter interface to substitute a different backend.
- `server.New(nil)` creates an HTTP handler with PDF disabled. The handler owns an eight-entry FIFO cache keyed by archive SHA-256 for templates up to 2 MiB.

To serve named templates in your own application, keep the directory open for the handler lifetime. You can also pass an embed.FS or another trusted fs.FS to server.WithTemplates.

```go
root, err := os.OpenRoot("./templates")
if err != nil {
    return err
}
defer root.Close()
handler := server.WithTemplates(pool, root.FS())
return http.ListenAndServe("127.0.0.1:18081", handler)
```

## Extensions

Use `engine := shredpdf.New()` to register filters, functions and named text fragments. Compile with `engine.Open(path)` or `engine.Compile(data)`. See [custom extensions](docs/src/content/docs/extensions.md) for callback signatures and examples. To use your engine in the HTTP service, pass it to `server.NewHandler(server.Options{Engine: engine, Converter: pool, Playground: true})`.

## Writing a template

Use ordinary Writer paragraphs, headings, tables, headers and footers. The compiler maps logical paragraph text back to XML fragments in content.xml and styles.xml. An expression may cross inline spans. Its result inherits the style where its opening delimiter starts. Surrounding formatting stays in place. Avoid splitting a single expression across paragraphs or cells.

```text
{% field customer.name type="text" label="Customer name" required=true %}
{% field invoice.reference type="text" default="Draft" %}
Dear {{ customer.name | upper }}
Reference {{ invoice.reference ?? "Draft" }}

{% if customer.company %}
{{ customer.company }}
{% else %}
Private customer
{% endif %}

{% for item in invoice.items %}
{{ loop.iteration }}. {{ item.name }} – {{ (item.quantity * item.price) | currency("GBP") }}
{% endfor %}
```

Put block markers on their own paragraphs under the same parent. Inline conditions can cross styled spans. An opening directive at the start of a paragraph and a closing directive at the end of another can wrap several sibling paragraphs. Each field declaration needs a separate paragraph. Fields describe global dotted paths. Types include text, string, number, boolean, date, image and array. Defaults are literals. Field declarations are removed from the output.

| Feature | Example |
| --- | --- |
| Repeat the enclosing row | `{% row item in invoice.items %}{{ item.name }}` |
| Conditionally include a row | `{% rowif invoice.showTax %}` |
| Conditionally include a paragraph | `{% paragraphif customer.note %}{{ customer.note }}` |
| Base64 PNG or JPEG | `{% image logo width="40mm" height="20mm" %}` |
| Insert a page break in its own paragraph | `{% pagebreak %}` |
| Loop metadata | `loop.index` (zero-based), `loop.iteration`, `loop.first`, `loop.last` |

One structural directive per row. All cells can access the binding. A missing or empty collection produces no rows. Page breaks require an existing expanded automatic styles section. Specify one image dimension to preserve the aspect ratio, or both to set a fixed size. The default width is 4 cm.

Expressions support paths, quoted keys, literals, parentheses, arithmetic, numeric comparisons, equality, and/or/not, and null coalescing. Filters include upper, lower, length, default, currency, date, number, join, sum and where. Filters bind more tightly than arithmetic. Currency uses two decimal places with GBP, EUR and USD symbols or a currency code. Numbers use float64. Perform precision-sensitive financial calculations in your application. Dates accept YYYY-MM-DD or RFC3339. Format tokens are Y, m, d, H, i and s.

### Additional operations

```text
{# Only active lines are included in this subtotal. #}
{% set active = items | where("active", true) %}
{{ active | sum("price") | number(2) }}
{% for line in active %}
{{ line.name }}
{% empty %}
No active lines
{% endfor %}
```

Use `{% elseif condition %}` for alternate branches. Put `{% rows line in lines %}` in the first row and `{% endrows %}` in the last row of a repeated group. Use `{% page customer in customers %}` and `{% endpage %}` for repeated pages. See [tables and pages](docs/src/content/docs/tables.md).

Use `{% qr invoice.url %}` or `{% barcode product.sku %}` to embed a code. For shared wording, put `{% include "terms" %}` on a separate paragraph and run with `--includes fragments` to load fragments/terms.txt. Only trusted named fragments are available to templates.

### Updating existing templates

The HTTP routes and JSON payloads can stay the same. Use native expressions throughout the document, including headers and footers. Blade directives starting with `@` are ordinary text. Dollar-prefixed variables and arrow access are invalid inside expressions.

| Intent | Writer text |
| --- | --- |
| Output a value | `{{ invoice_address }}` |
| Repeat a row for every line | `{% row line in lines %}{{ loop.iteration }}. {{ line.name }}` |
| Output a value in another cell of that row | `{{ line.quantity }}` |
| Show a discount column heading conditionally | `{% if has_discounts %}List{% endif %}` |
| Mark a checkbox | `{% if correction_type == "Scrap" %}X{% endif %}` |
| Display a signature when present | `{% if signature %}{% image signature width="2cm" %}{% endif %}` |

Run `./shredpdf inspect path/to/template.odt` to check the inferred fields. Render representative data and review the result for any remaining literal directives.

## HTTP

Default address is 127.0.0.1:8080. POST multipart form data with a file named template and an optional JSON string named data. JSON errors use an error property.

```sh
curl -fsS -F template=@examples/invoice.odt http://127.0.0.1:8080/templates/inspect
curl -fsS -F template=@examples/invoice.odt -F 'data=<examples/invoice.json' \
  http://127.0.0.1:8080/render/pdf -o invoice.pdf
```

| Route | Result |
| --- | --- |
| GET or POST / and /index.php | Inline PDF from a named template |
| GET /health | Handler availability and whether PDF is configured |
| POST /templates/inspect | Variable metadata and schema, plus the parsed tree with ?ast=1 |
| POST /templates/validate | Compile and optionally validate data and/or a schema form field |
| POST /render/odt | Rendered ODT bytes |
| POST /render/pdf | Rendered PDF bytes |
| POST /convert/pdf | Existing ODT to PDF without interpreting template syntax |

## Deployment boundaries

This is a local service without authentication. Put it behind access controls. Archive checks limit inputs to 32 MiB, 2,048 entries and 64 MiB expanded. Rendering limits loops to 100,000 total iterations and output entries to 64 MiB combined. The HTTP handler admits eight requests at once.

Templates cannot execute PHP. The UNO loader disables macros and document updates. The library preserves other archive entries, which may include external references, scripts, embedded objects and stale previews. It does not sanitise uploaded documents. Before accepting untrusted uploads, isolate conversion in a low-privilege container with no network egress, no sensitive mounts and resource limits. Run the PDF service separately if your main app has access to secrets.

## Tests

```sh
go test -race ./...
go vet ./...
go test -bench=. -benchmem .
ODT_LIVE=1 go test -race -count=1 -v ./pdf ./server
```

The last command starts real LibreOffice workers. The other tests need only Go.
