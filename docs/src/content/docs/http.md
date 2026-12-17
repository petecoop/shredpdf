---
title: HTTP API
description: Reference for every ShredPDF HTTP endpoint, with request formats, responses and errors.
---

The HTTP API inspects, validates and renders `.odt` and `.docx` templates. To start a server, see [Running the server](/server/). The examples use `http://127.0.0.1:18081` and a template called `invoice` (`.odt` or `.docx`) in the templates folder.

| Endpoint | Returns |
| --- | --- |
| [`GET /health`](#get-health) | Server status |
| [`GET /ready`](#get-ready) | Worker readiness |
| [`POST /templates/inspect`](#post-templatesinspect) | A template's variables and the JSON Schema of its input |
| [`POST /templates/validate`](#post-templatesvalidate) | Whether a template compiles and the data matches it |
| [`POST /render`](#post-render) | The filled template in its native format (`.odt` or `.docx`) |
| [`POST /render/pdf`](#post-renderpdf) | The filled template as a PDF |
| [`POST /convert/pdf`](#post-convertpdf) | A document converted to PDF without filling it |
| [`GET` or `POST /`](#get-or-post-) | The filled template as an inline PDF |

## Template and data

Every endpoint except `/health` and `/ready` needs a template. Send either a named template from the server's templates folder or an uploaded file.

### Named template

Pass the file name in the `template` query parameter, with or without `.odt` or `.docx`. Send the data as a JSON object in the request body.

```sh
curl -fsS 'http://127.0.0.1:18081/render/pdf?template=invoice' \
  -H 'Content-Type: application/json' \
  --data-binary @invoice.json -o invoice.pdf
```

Data can also come from these sources:

- **`vars` query parameter:** a URL-encoded JSON object. It takes precedence over the body and is the only way to send data with `GET /`. ShredPDF excludes query strings from its request logs, but proxies and browser history may retain URLs, so prefer the body for private data.
- **Multipart `data` field:** used when the request is `multipart/form-data` without a file.

### Uploaded template

Send `multipart/form-data` with the following fields and leave out the `template` query parameter.

| Field | Type | Description |
| --- | --- | --- |
| `template` | File | The `.odt` or `.docx` template |
| `data` | String | JSON object to fill the template with. Optional. |
| `schema` | String | JSON Schema of the data your application provides. Only used by `/templates/validate`. |

```sh
curl -fsS -F template=@invoice.docx -F 'data=<invoice.json' \
  http://127.0.0.1:18081/render/pdf -o invoice.pdf
```

With `--no-uploads` only named templates are accepted. Uploaded files are never stored in the templates folder. Multipart parsing can spill to temporary disk and PDF workers use temporary files. The server caches recently compiled templates, so uploading the same file again skips compilation.

## GET /health

Returns `200` with whether PDF export is available. `pdf` is `false` when the server runs with `--no-pdf`.

```json
{ "ok": true, "pdf": true }
```

## GET /ready

Returns `200` with `{"ready":true}` if PDF export is disabled or unavailable or the pool has at least one warmed worker. Busy workers count as ready. Returns `503` with `{"ready":false}` while all workers are restarting. This is a pool state check and does not run a conversion.

## POST /templates/inspect

Lists the variables a template reads and builds a JSON Schema for its input. Any data you send is ignored. Add `sample=1` to include an editable `sample` object generated from the schema.

```sh
curl -fsS -X POST 'http://127.0.0.1:18081/templates/inspect?template=invoice'
```

```json
{
  "variables": [
    {
      "label": "Customer name",
      "path": "customer.name",
      "type": "string",
      "required": true
    },
    {
      "path": "invoice.items[].price",
      "type": "number",
      "required": true
    }
  ],
  "schema": {
    "type": "object",
    "properties": {
      "customer": {
        "type": "object",
        "properties": { "name": { "title": "Customer name", "type": "string" } },
        "required": ["name"]
      }
    },
    "required": ["customer"]
  }
}
```

| Property | Description |
| --- | --- |
| `variables[].path` | Dotted path into the data. `[]` marks the items of an array. |
| `variables[].type` | `string`, `number`, `boolean`, `date`, `image`, `array`, `object` or `unknown`. It comes from a [field declaration](/values/#declare-a-field) or from how the template uses the value. |
| `variables[].required` | `false` when the value only appears in a condition branch or has a default |
| `variables[].label` | The label from the field declaration, if any |
| `variables[].locations` | Only with `verbose=1`. Lists the XML part, paragraph and table coordinates for each use. |
| `schema` | JSON Schema for the data. Unknown types have no type constraint. |
| `warnings` | Only present when there are issues, such as a value used as two different types or a computed collection whose fields can't be inferred |

Add `verbose=1` to include source locations. For example, the following request shows where each variable appears in the invoice.

```sh
curl -fsS -X POST 'http://127.0.0.1:18081/templates/inspect?template=invoice&verbose=1'
```

Add `ast=1` to also return the parsed template as `ast`. It's keyed by XML part, such as `content.xml` and `styles.xml` for ODT or `word/document.xml` and `word/header*.xml` for DOCX. Each node has a `kind` and, depending on the kind, a `name`, `value`, `expression`, `children` and `otherwise` (the else branch). Use `ast=1&verbose=1` to include each node’s `location` where available. Errors still include source locations when available, even without `verbose`.

## POST /templates/validate

Checks that a template compiles. It also checks data or a schema against the template if you send them. Returns `200` with `{"valid": true}` on success, or `422` on failure. Input schema failures include the first message in `error` and a list in `errors`. Strict render endpoints use the same format. Reports stop after 1,000 problems and append a notice at `$` if more were found.

```json
{
  "error": "$.customer is required",
  "errors": [
    {"path": "$.customer", "message": "is required"},
    {"path": "$.invoice.date", "message": "expected date"}
  ]
}
```

- **With no data or schema:** only checks that the template compiles.
- **With data:** checks the data against the template's inferred schema, for example `{"error": "$.customer is required"}`.
- **With a `schema` field:** checks that every value the template reads exists in your application's schema with a compatible type. Use it to catch a template that refers to a field your application doesn't provide. Send it as a multipart field.

```sh
curl -fsS -F template=@invoice.docx -F 'data=<invoice.json' \
  http://127.0.0.1:18081/templates/validate
```

### Strict mode

Add `strict=1` to validation with data or any template render, including `/`. A server started with `--strict` enforces this for every client. Strict mode checks the inferred schema, then evaluates the template and rejects missing output paths in selected branches. Use `??`, `default` or explicit optional fields for intentional omissions. Conditions can still test for a missing value.

```sh
curl -fsS 'http://127.0.0.1:18081/templates/validate?template=invoice&strict=1' \
  -H 'Content-Type: application/json' --data-binary @invoice.json
```

Strict validation renders in memory and discards the rendered document. Registered callbacks run. No PDF worker is used. Validation without data still checks compilation and any supplied schema.

## POST /render

Fills the template with the data and returns the document in its native format (`application/vnd.oasis.opendocument.text` for ODT, or `application/vnd.openxmlformats-officedocument.wordprocessingml.document` for DOCX). By default, missing paths render as empty text. Validate first if you need to reject incomplete data.

```sh
curl -fsS 'http://127.0.0.1:18081/render?template=invoice' \
  -H 'Content-Type: application/json' \
  --data-binary @invoice.json -o invoice.odt
```

## POST /render/pdf

Works like `/render` and returns `application/pdf`. Returns `503` if the server runs with `--no-pdf`.

## POST /convert/pdf

Disabled with `--no-convert` (returns `404`). Converts a document to PDF as it is, without reading template tags or data. Use it for `.odt` or `.docx` files your application has already filled or edited. The file still goes through the [archive limits](#limits).

```sh
curl -fsS -F template=@letter.docx http://127.0.0.1:18081/convert/pdf -o letter.pdf
```

## GET or POST /

A shorthand for `/render/pdf` that suits links and simple clients:

- `GET` with the `vars` query parameter carries the data in the URL.
- The response has `Content-Disposition: inline` with a file name taken from the template, such as `invoice.pdf`, so browsers display it.
- Errors that return `422` on the other endpoints return `400` here.

```sh
curl -fsSG 'http://127.0.0.1:18081/' --data-urlencode 'template=invoice' \
  --data-urlencode 'vars@invoice.json' -o invoice.pdf
```

## Responses and errors

Successful document responses include `Cache-Control: no-store` and a `Server-Timing` header. `odt` or `docx` is the render time in milliseconds and `pdf` is the conversion time.

Errors return JSON with an `error` message, such as `{"error": "template unavailable"}`.

| Status | Cause |
| --- | --- |
| `400` | Malformed request, missing or unknown template, both an upload and a template name, data that isn't a JSON object, or an upload over the size limit |
| `422` | The template doesn't compile, validation failed, or rendering failed |
| `504` | Template rendering or PDF conversion exceeded its deadline |
| `502` | Other PDF conversion failure |
| `503` | The [request queue](/server/#request-queue) timed out, PDF export is disabled or unavailable, or `/ready` has no warmed PDF worker |

## Limits

| Limit | Value |
| --- | --- |
| Template size | 32 MiB |
| Files in the document archive | 2,048 |
| Uncompressed archive size | 64 MiB |
| Loop iterations per render | 100,000 in total |
| Rendered document size | 64 MiB uncompressed |
| Active document requests | 8 by default (`--max-concurrent`). Additional requests wait for a slot. |
| Request queue timeout | 30 seconds by default (`--queue-timeout`). On expiry the server returns `503` with `{"error":"request queue timeout"}`. |
