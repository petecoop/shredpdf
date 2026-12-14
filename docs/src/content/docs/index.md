---
title: Quickstart
description: Render your first LibreOffice Writer template with ShredPDF.
---

ShredPDF generates PDFs from templates you design in LibreOffice Writer. Add placeholders, conditions and loops to an ordinary document, then fill it with JSON data to produce a finished PDF or an editable ODT. Run it from the command line, call the [HTTP API](/http/), or embed it in a [Go application](/library/).

## Install ShredPDF

Install ShredPDF using one of the following methods:

- [Docker image](/install/#docker-image), which includes LibreOffice for PDF export
- [Prebuilt binary](/install/#prebuilt-binary) for Linux or macOS
- [go install](/install/#go-install) with Go 1.26 or newer
- [Go library](/install/#go-library) to render from your own application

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
| `shredpdf inspect letter.odt` | Lists variables and their JSON Schema. Add `--verbose` to see where each variable appears. |
| `shredpdf validate letter.odt --data data.json` | Checks your data against the template's inferred schema |
| `shredpdf render letter.odt --data data.json --output out.odt` | Fills the template and saves an editable ODT |
| `shredpdf render letter.odt --data data.json --output out.pdf` | Fills the template and exports a PDF |
| `shredpdf convert out.odt --output out.pdf` | Exports an existing ODT to PDF without template processing |
| `shredpdf serve --playground` | Serves a browser [playground](/server/#playground) to edit data and preview the result |

For `serve --playground`, open [localhost:8080/playground/](http://127.0.0.1:8080/playground/).

Use `validate letter.odt --data data.json --strict` to check the data and try the selected expressions in memory. Add `--strict` to `render` to reject missing output values before saving. Ordinary rendering leaves missing paths blank.

Pass `--data -` to read JSON from standard input.

```sh
echo '{"customer":{"name":"Sam"},"order":{"reference":"B-7"}}' \
  | shredpdf render letter.odt --data - --output sam.odt
```

Use `validate --schema schema.json` to check the template against your application's schema. Run `shredpdf help` for every command and option.

## Export a PDF

PDF output needs LibreOffice Writer, its Java bindings and a JDK 17 or newer. See [PDF export outside Docker](/install/#pdf-export-outside-docker). To skip installing these, run the [playground](/server/#playground) or the [server](/server/) with Docker. For repeated requests, use a persistent [worker pool](/library/#pdf-export).

## Next steps

- [Values and fields](/values/) covers expressions and field declarations.
- [Conditions and loops](/control-flow/) shows how to add optional sections and repeated content.
- [Tables and pages](/tables/) covers repeated table rows and pages.
