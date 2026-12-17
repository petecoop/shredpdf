<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/src/assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/src/assets/banner-light.svg">
  <img alt="ShredPDF" src="docs/src/assets/banner-light.svg">
</picture>

ShredPDF generates PDFs from `.odt` and `.docx` templates you design in LibreOffice Writer, Microsoft Word, or any compatible editor. Add placeholders, conditions and loops to an ordinary document, then fill it with JSON data to produce a finished PDF or an editable `.odt`/`.docx`. Run it from the command line, call the [HTTP API](docs/src/content/docs/http.md), or embed it in a [Go application](docs/src/content/docs/library.md).

![The ShredPDF playground with the invoice example: data fields on the left and the rendered PDF preview on the right](docs/src/assets/playground.png)

## Install ShredPDF

Install ShredPDF using one of the following methods:

- [Docker image](docs/src/content/docs/install.md#docker-image), which includes LibreOffice for PDF export
- [Prebuilt binary](docs/src/content/docs/install.md#prebuilt-binary) for Linux or macOS
- [go install](docs/src/content/docs/install.md#go-install) with Go 1.26 or newer
- [Go library](docs/src/content/docs/install.md#go-library) to render from your own application

## Write your first template

Create a document in LibreOffice Writer or Word. Add the following lines and format them however you like. Then save it as `letter.docx` (or `letter.odt`).

```text
Hello {{ customer.name }}!
Your order {{ order.reference }} is on its way.
```

Editors can split a tag across text formatting spans or runs. Keep each individual tag in one paragraph or cell. The inserted text inherits the style of the opening delimiter.

Save the data to fill it with as `data.json`.

```json
{ "customer": { "name": "Alex" }, "order": { "reference": "A-1042" } }
```

## Work with your template

These commands run on any `.odt` or `.docx` template. Only PDF output needs LibreOffice.

| Command | What it does |
| --- | --- |
| `shredpdf inspect letter.docx` | Lists variables and their JSON Schema. Add `--verbose` to see where each variable appears. |
| `shredpdf validate letter.docx --data data.json` | Checks your data against the template's inferred schema |
| `shredpdf render letter.docx --data data.json --output out.docx` | Fills the template and saves an editable document (`.odt` or `.docx`) |
| `shredpdf render letter.docx --data data.json --output out.pdf` | Fills the template and exports a PDF |
| `shredpdf convert out.docx --output out.pdf` | Exports an existing `.odt` or `.docx` to PDF without template processing |
| `shredpdf serve --playground` | Serves a browser [playground](docs/src/content/docs/server.md#playground) to edit data and preview the result |

For `serve --playground`, open [localhost:8080/playground/](http://127.0.0.1:8080/playground/).

Use `validate letter.docx --data data.json --strict` to check the data and try the selected expressions in memory. Add `--strict` to `render` to reject missing output values before saving. Ordinary rendering leaves missing paths blank.

Pass `--data -` to read JSON from standard input.

```sh
echo '{"customer":{"name":"Sam"},"order":{"reference":"B-7"}}' \
  | shredpdf render letter.docx --data - --output sam.docx
```

Use `validate --schema schema.json` to check the template against your application's schema. Run `shredpdf help` for every command and option.

## Export a PDF

PDF output needs LibreOffice Writer, its Java bindings and a JDK 17 or newer. See [PDF export outside Docker](docs/src/content/docs/install.md#pdf-export-outside-docker). To skip installing these, run the [playground](docs/src/content/docs/server.md#playground) or the [server](docs/src/content/docs/server.md) with Docker. For repeated requests, use a persistent [worker pool](docs/src/content/docs/library.md#pdf-export).

## Next steps

- [Values and fields](docs/src/content/docs/values.md) covers expressions and field declarations.
- [Expression reference](docs/src/content/docs/expressions.md) covers indexing, operators, scope and errors.
- [Conditions and loops](docs/src/content/docs/control-flow.md) shows how to add optional sections and repeated content.
- [Tables and pages](docs/src/content/docs/tables.md) covers repeated table rows and pages.
- [Running the server](docs/src/content/docs/server.md) covers Docker Compose, template folders, fonts and pool options.
- [HTTP API](docs/src/content/docs/http.md) documents every endpoint.

## Try the examples

The [examples](examples/) folder contains `.odt` and `.docx` starter templates: a simple invoice (`invoice.odt`), a multi-page invoice with logo, QR code, continuation header and bottom-fixed totals/footer (`invoice-detailed.docx`), an order letter (`letter.odt`), and a statement with one page per account (`statement.odt`). Each template has a matching JSON file.

```sh
shredpdf render examples/invoice-detailed.docx --data examples/invoice-detailed.json --strict --output invoice.pdf
shredpdf serve --playground --templates examples --samples examples
```

## Build and test

With Go 1.26 or newer, run `go build ./cmd/shredpdf` and `go test ./...`. Set `SHREDPDF_LIVE=1` to include LibreOffice integration tests. For an embedded documentation build, run `npm --prefix docs ci` and `npm --prefix docs run build` with Node.js 24, then `go build -tags docsembed ./cmd/shredpdf`.

See [Security](SECURITY.md) for private reporting and [Third-party notices](THIRD_PARTY_NOTICES.txt) for bundled components.

## License

[MIT](LICENSE)
