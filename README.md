# ShredPDF

ShredPDF generates PDFs from templates you design in LibreOffice Writer. Add placeholders, conditions and loops to an ordinary document, then fill it with JSON data to produce a finished PDF or an editable ODT. Run it from the command line, call the [HTTP API](docs/src/content/docs/http.md), or embed it in a [Go application](docs/src/content/docs/library.md).

![The ShredPDF playground with the invoice example: data fields on the left and the rendered PDF preview on the right](docs/src/assets/playground.png)

## Install ShredPDF

Install ShredPDF using one of the following methods:

- [Docker image](docs/src/content/docs/install.md#docker-image), which includes LibreOffice for PDF export
- [Prebuilt binary](docs/src/content/docs/install.md#prebuilt-binary) for Linux or macOS
- [go install](docs/src/content/docs/install.md#go-install) with Go 1.25 or newer
- [Go library](docs/src/content/docs/install.md#go-library) to render from your own application

## Write your first template

Create a document in LibreOffice Writer. Add the following lines and format them however you like. Then save it as `letter.odt`.

```text
Hello {{ customer.name }}!
Your order {{ order.reference }} is on its way.
```

Writer can split a tag across text formatting spans. Keep each individual tag in one paragraph or cell. The inserted text inherits the style of the opening delimiter.

Save the data to fill it with as `data.json`.

```json
{ "customer": { "name": "Alex" }, "order": { "reference": "A-1042" } }
```

## Work with your template

These commands run on any `.odt` template. Only PDF output needs LibreOffice.

| Command | What it does |
| --- | --- |
| `shredpdf inspect letter.odt` | Lists the variables the template uses, with a JSON Schema for its input |
| `shredpdf validate letter.odt --data data.json` | Checks your data against the template's inferred schema |
| `shredpdf render letter.odt --data data.json --output out.odt` | Fills the template and saves an editable ODT |
| `shredpdf render letter.odt --data data.json --output out.pdf` | Fills the template and exports a PDF |
| `shredpdf convert out.odt --output out.pdf` | Exports an existing ODT to PDF without template processing |
| `shredpdf serve --playground` | Opens a browser [playground](docs/src/content/docs/server.md#playground) to edit data and preview the result |

Pass `--data -` to read JSON from standard input.

```sh
echo '{"customer":{"name":"Sam"},"order":{"reference":"B-7"}}' \
  | shredpdf render letter.odt --data - --output sam.odt
```

Use `validate --schema schema.json` to check the template against your application's schema. Run `shredpdf help` for every command and option.

## Export a PDF

PDF output needs LibreOffice Writer, its Java bindings and a JDK 17 or newer. See [PDF export outside Docker](docs/src/content/docs/install.md#pdf-export-outside-docker). To skip installing these, run the [playground](docs/src/content/docs/server.md#playground) or the [server](docs/src/content/docs/server.md) with Docker. For repeated requests, use a persistent [worker pool](docs/src/content/docs/library.md#pdf-export).

## Next steps

- [Values and fields](docs/src/content/docs/values.md) covers expressions and field declarations.
- [Conditions and loops](docs/src/content/docs/control-flow.md) shows how to add optional sections and repeated content.
- [Tables and pages](docs/src/content/docs/tables.md) covers repeated table rows and pages.
- [Running the server](docs/src/content/docs/server.md) covers Docker Compose, template folders, fonts and pool options.
- [HTTP API](docs/src/content/docs/http.md) documents every endpoint.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) to build from source, run the tests or work on the documentation site.

## License

[MIT](LICENSE)
