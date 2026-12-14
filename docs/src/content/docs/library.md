---
title: Go library
description: Compile once, inspect inputs, render ODT files and export PDFs.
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
    t, err := shredpdf.Open("letter.odt")
    if err != nil {
        return nil, err
    }
    if err := t.Validate(data); err != nil {
        return nil, err
    }
    return t.RenderContext(ctx, data)
}
```

Use `shredpdf.Compile(upload)` for a byte slice. Reuse the returned template across requests and goroutines. Compilation takes a copy of the archive. A document is a byte slice with a `Save(path)` method. The MIME type is `shredpdf.MimeType`.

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

## PDF export

Create the pool when the application starts. Close it on shutdown. Pass it to the document's PDF method for each request.

```go
import "github.com/petecoop/shredpdf/pdf"

// Inside a function that returns ([]byte, error)
pool, err := pdf.NewPool(ctx, pdf.Config{Workers: 2})
if err != nil {
    return nil, err
}
defer pool.Close()
return doc.PDF(ctx, pool)
```

The pool uses a separate LibreOffice profile and Java UNO bridge per worker. Defaults are one worker, a 30 second timeout including queueing, and recycling after 100 jobs. Set Workers, Timeout and RestartAfter in pdf.Config. Use pool.Convert directly for an existing ODT. An application can also supply its own shredpdf.Converter with a `Convert(context.Context, []byte) ([]byte, error)` method.

Each worker has a private temporary directory, its own LibreOffice profile and a randomly named local UNO pipe. Startup loads Writer and the PDF filter, so keep one pool alive for low latency. A one-shot CLI export pays this cost every time. Workers process one job at a time. A failed or expired job retires its worker, and a replacement starts in the background. A saturated pool can still queue while workers recycle.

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
