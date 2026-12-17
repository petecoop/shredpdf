---
title: Go library
description: Compile once, inspect inputs, render .odt and .docx files and export PDFs.
---

## Add the module

Add `github.com/petecoop/shredpdf` to your application with Go 1.26 or newer. PDF export also needs [LibreOffice and Java](/install/#pdf-export-outside-docker) on the machine that runs it.

```sh
go get github.com/petecoop/shredpdf@latest
```

## Compile and render

```go
package documents

import (
    "context"
    "github.com/petecoop/shredpdf"
)

func Letter(ctx context.Context, data any) (shredpdf.Document, error) {
    t, err := shredpdf.Open("letter.docx") // or letter.odt
    if err != nil {
        return nil, err
    }
    if err := t.Validate(data); err != nil {
        return nil, err
    }
    return t.RenderContext(ctx, data)
}
```

Use `shredpdf.Compile(upload)` for a byte slice (`.odt` or `.docx`). Reuse the returned template across requests and goroutines. Compilation takes a copy of the archive. A document is a byte slice with `Save(path)` and `Format()` methods. Use `t.Format().MimeType()` (or `shredpdf.MimeTypeODT` / `shredpdf.MimeTypeDOCX`) for the HTTP `Content-Type`.

Templates accept JSON-compatible maps and structs. Use JSON tags to match field names. Input numbers become float64. `Render(data)` uses a background context. Rendering does not implicitly validate missing fields.

## Inspect the template

| Method | Purpose |
| --- | --- |
| `t.Inspect()` | Return variables, locations, warnings and an inferred schema |
| `t.InspectWithOptions(shredpdf.InspectOptions{})` | Return the compact CLI and HTTP report. Set `Verbose: true` for locations and `AST: true` for parsed operations. |
| `t.AST()` | Return operations grouped by document part, without asset data or callbacks |
| `t.RenderStrict(data)` | Check the schema and render with missing output checks. Use `t.RenderStrictContext(ctx, data)` for cancellation. |
| `t.Validate(data)` | Check required fields and supported types after defaults |
| `t.ValidateSchema(schema)` | Check references against an available `*shredpdf.Schema` |

The schema supports object properties, arrays, required names and basic types. A variable such as `line.price` inside a loop over `invoice.items` appears as `invoice.items[].price`. Declare [fields](/values/#declare-a-field) explicitly when an expression gives too little information to infer a type.

### Inspection JSON and example data

The compact report has a `variables` array and a `schema` object. Each variable has `path`, `type` and `required`, with optional `label` and `locations`. The schema uses `properties`, `items`, `required`, `type`, `format`, `title` and `default` when applicable. A missing schema type means unconstrained. Empty `warnings` and unrequested `ast` are omitted.

Treat the compact fields as the public interface and ignore unknown keys. There is no independently versioned storage format. Inference, ordering, diagnostics and AST details can change. Store the original template and library version with cached reports and regenerate them on upgrade.

`t.Inspect().Sample()` builds a fresh input map with declared defaults, optional fields and one example item per inferred item schema. A date starts at `2000-01-01`. Replace placeholders before use. Indexes, calculations and custom filters may need more data. The playground requests this data from the HTTP inspection endpoint with `?sample=1` when it needs initial field values.

Use `inspect --sample` to write just the starter JSON to a file. Edit the values, then validate the result.

```sh
shredpdf inspect invoice-detailed.docx --sample > invoice-input.json
shredpdf validate invoice-detailed.docx --data invoice-input.json --strict
```

For complete examples, import `github.com/petecoop/shredpdf/examples`. Call `examples.Files.ReadFile("invoice-detailed.docx")` and `examples.Files.ReadFile("invoice-detailed.json")` (or `letter.odt` / `letter.json`) to read a matching pair. The embedded filesystem contains `invoice.odt`, `invoice-detailed.docx`, `letter.odt` and `statement.odt` pairs.

## Handle errors

Check compilation errors at the call to `Compile`. An uploaded template that fails compilation can be reported as 422. Handle file access errors from `Open` separately. For validation, rendering and PDF export, use `errors.Is` and `errors.As` so wrapped causes remain visible.

```go
func status(err error) int {
    var issues shredpdf.ValidationErrors
    var render *shredpdf.RenderError
    switch {
    case errors.Is(err, pdf.ErrTimeout):
        return 504
    case errors.Is(err, pdf.ErrUnavailable):
        return 503
    case errors.As(err, &issues):
        // Each issue has Path and Message, including array indexes in Path.
        return 422
    case errors.As(err, &render):
        return 422
    default:
        return 502 // other converter failure
    }
}
```

Call this for a failed operation after handling caller cancellation (`context.Canceled`). `pdf.ErrTimeout` is `context.DeadlineExceeded`, including queue and startup deadlines. Missing converter dependencies, worker startup failures and a closed pool match `pdf.ErrUnavailable`. Keep internal converter diagnostics out of public responses.

`Validate` and strict rendering apply defaults and report the same schema issues. A missing parent produces one issue at the parent. A present object can have multiple missing children. Reports include up to 1,000 issues followed by a notice at `$` if truncated. Strict rendering wraps failures in `*shredpdf.RenderError` and also evaluates selected expressions. Non-strict rendering skips schema validation but can still fail on [filter input](/values/#missing-values-in-filters). Normalisation errors and `ValidateSchema` failures are separate from the field list.

## PDF export

Create one pool at application startup and reuse it across requests. Pass it to `doc.PDF(requestCtx, pool)` or use `pool.Convert(requestCtx, docBytes)` directly for `.odt` or `.docx` bytes. A custom `shredpdf.Converter` implements `Convert(context.Context, []byte) ([]byte, error)`.

```go
// In the application startup function, before accepting requests.
pool, err := pdf.NewPool(startupCtx, pdf.Config{Workers: 2})
if err != nil {
    return err
}
defer pool.Close()
// Serve requests here and drain them before returning.
```

`NewPool` starts each LibreOffice process with a private profile and Java bridge, opens Writer and exports a blank PDF. No extra warm-up conversion is needed. `Ready()` only checks whether a warmed worker exists, including busy workers. Start with one worker and measure queue time and memory under load. Each worker handles one job at a time. The default timeout is 30 seconds including queueing. Workers recycle after 100 jobs by default, with staggered initial thresholds. Failed conversions also trigger background replacement.

For intermittent use, set `Lazy: true` to defer process startup and `IdleTimeout: 5 * time.Minute` to stop each unused worker. Both are optional. A cold conversion pays startup time within its deadline. A fully idle or lazy pool reports false from `Ready()`, so avoid gating all traffic on that probe if requests must wake workers.

The constructor context controls startup only. On SIGTERM stop accepting requests, drain the server and call `Close()` to cancel remaining work and wait for cleanup. For immediate shutdown on application cancellation, register `context.AfterFunc(appCtx, func() { pool.Close() })` and still call `Close()` before exiting to wait for cleanup. Repeated calls are safe.

Before converting documents from untrusted sources with `pool.Convert`, check them with `shredpdf.CheckArchive(bytes)`.

## Embed the HTTP service

```go
import (
    "time"

    "github.com/petecoop/shredpdf/server"
)

handler := server.NewHandler(server.Options{
    Engine: engine,
    Converter: pool,
    Templates: root.FS(),
    Playground: true,
    MaxConcurrent: 8,
    QueueTimeout: 30 * time.Second,
})
mux.Handle("/docs/", http.StripPrefix("/docs", handler))
```

Create the root with `os.OpenRoot` and keep it open for the handler lifetime. An `embed.FS` or another trusted `fs.FS` also works. `server.WithTemplates(pool, fsys)` is a shorthand for a handler with named templates, and `server.New(nil)` creates one with PDF disabled. All options are optional. Without a converter PDF routes return 503. The playground is opt-in. Set `Strict`, `NoUploads`, `NoConvert` and `RenderTimeout` in `server.Options` to control rendering and accepted inputs. `NoUploads` disables the playground. The default render timeout is 30 seconds. Cancellation is cooperative and cannot interrupt a running custom callback. Set `server.Options.MaxConcurrent` and `QueueTimeout` to tune the [request queue](/server/#request-queue). Non-positive values select the defaults of eight active document requests and a 30-second wait. Waiting requests leave on context cancellation or receive HTTP 503 on queue timeout. The PDF pool timeout starts separately when conversion is requested.

The handler caches up to eight templates of 2 MiB or less with an estimated compiled size of at most 8 MiB each, keyed by the archive's SHA-256. See [custom extensions](/extensions/) for constructing an engine and the [HTTP API](/http/) for request formats.
