---
title: HTTP API
description: Inspect, validate and render uploads or documents from a mounted directory.
---

Start the service from the project root.

```sh
./shredpdf serve --templates examples --workers 2 --playground
```

The default address is 127.0.0.1:8080. Remove `--templates examples` for uploads only. Omit `--playground` to disable the web editor.

The server logs its address on startup and one line per request, with method, path, status, response size and duration, to stderr. Add `--log-format json` to write each record as a JSON object instead.

For container setup, see [Docker and template folders](/docker/). The Docker examples use host port 18081.

## Choose a template source

**Upload a file** with multipart form data. Use a file field called template and a JSON string field called data. The server reads the file for this request and does not write it to the template directory.

```sh
curl -fsS -F template=@examples/invoice.odt -F 'data=<examples/invoice.json' \
  http://127.0.0.1:8080/render/pdf -o invoice.pdf
```

**Use a named file** with the template query parameter. Send a JSON object as the body. Both invoice and invoice.odt select invoice.odt. Only filenames directly inside the configured root are accepted.

```sh
curl -fsS -H 'Content-Type: application/json' --data-binary @examples/invoice.json \
  'http://127.0.0.1:8080/render/odt?template=invoice' -o invoice-copy.odt
```

## Routes

| Method and path | Result |
| --- | --- |
| GET /health | JSON with ok and pdf flags |
| POST /templates/inspect | JSON with variables, schema and optional warnings |
| POST /templates/validate | JSON with valid set to true on success |
| POST /render/odt | Rendered Writer document |
| POST /render/pdf | Rendered PDF |
| POST /convert/pdf | Convert an existing ODT directly, leaving template syntax intact |
| GET or POST / | Inline PDF for a named template |

Add `?ast=1` to inspection for a parsed tree alongside the schema. Supply a multipart schema string to validation to compare the document with an application's available fields. Omit data for a compile-only check.

```sh
curl -fsS -F template=@examples/invoice.odt \
  'http://127.0.0.1:8080/templates/inspect?ast=1'
curl -fsS -F template=@examples/invoice.odt -F 'data=<examples/invoice.json' \
  http://127.0.0.1:8080/templates/validate
```

The root routes also accept a URL-encoded vars JSON parameter. It takes precedence over the raw POST body. Prefer a POST body for private data because URLs can appear in logs.

## Errors and limits

Errors from the document handlers use a JSON error string. A malformed request or unavailable template returns 400. Invalid templates, validation errors and render failures return 422 on the explicit routes and 400 on the root aliases. Conversion failures return 502. Disabled PDF conversion or a busy service returns 503. The maximum ODT upload is 32 MiB and the expanded archive limit is 64 MiB.

The service has no built-in authentication. Restrict access and isolate LibreOffice from private files and networks before processing untrusted documents. ODT rendering preserves archive assets and does not sanitise them.
