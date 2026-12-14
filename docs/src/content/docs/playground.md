---
title: Playground
description: Upload a template, edit its fields and preview the PDF.
---

## Launch locally

```sh
shredpdf serve --playground
```

Open [localhost:8080/playground/](http://127.0.0.1:8080/playground/). The playground loads the bundled invoice and its example data. Choose **Source** to save the template for editing in Writer. Use **Open template** or drop an ODT onto the page to replace it.

This needs the `shredpdf` binary from [Installation](/install/). PDF previews also need [LibreOffice and Java](/install/#pdf-export-outside-docker). Without them, add `--no-pdf`. Inspection, validation and ODT downloads remain available.

## Launch with Docker

Use the published image and enable the playground explicitly. It includes LibreOffice, so PDF previews work without other software.

```sh
docker run --rm -p 127.0.0.1:18081:8080 \
  ghcr.io/petecoop/shredpdf:latest serve --addr :8080 --playground
```

Open [localhost:18081/playground/](http://127.0.0.1:18081/playground/).

To use named templates through the API alongside the playground, [mount a templates folder](/server/#templates).

## Check a document

1. Edit the generated **Fields** or paste an object into **JSON**. Use **Add item** to exercise repeating rows. Asterisks mark required inputs.
2. Choose **Validate data** to check the current values against the template's inferred schema. Use **Schema** to see expected types. **AST** shows the parsed template operations, their locations and nested branches.
3. Leave **Live** enabled to refresh the PDF after edits, or switch it off and choose **Render** when ready. The footer shows server-side rendering and conversion time.
4. Choose **Save ODT** or **Save PDF**. Both downloads use your current values.

A browser with inline PDF support is required for the preview. You can download the PDF separately. Templates and input values go to the server you opened. The server does not save uploads to the disk template directory. Loading a new document replaces the current edits.
