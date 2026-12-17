---
title: Running the server
description: Run the ShredPDF HTTP server with Docker Compose, serve a folder of templates and tune the PDF worker pool.
---

`shredpdf serve` runs the [HTTP API](/http/). Applications send JSON data and get back a rendered document (`.odt` or `.docx`) or PDF. The server keeps a pool of LibreOffice workers running, so PDF requests don't wait for LibreOffice to start. It renders templates by name from a folder you provide and also accepts templates uploaded with each request. You can also enable the browser [playground](#playground) and serve a copy of this documentation.

## Start with Docker Compose

The `ghcr.io/petecoop/shredpdf` image includes LibreOffice, Java and fonts, so you only need Docker. Create a `templates` folder for your `.odt` and `.docx` files and save the following as `compose.yaml` next to it.

```yaml
services:
  shredpdf:
    image: ghcr.io/petecoop/shredpdf:latest
    command:
      - serve
      - --addr=:8080
      - --templates=/templates
      - --workers=2
      - --timeout=30s
      - --restart-after=100
      - --log-format=json
      - --docs
    ports:
      - "127.0.0.1:18081:8080"
    volumes:
      - ./templates:/templates:ro
      # - ./fonts:/usr/local/share/fonts/custom:ro
    restart: unless-stopped
```

```sh
docker compose up -d
curl -fsS --retry 15 --retry-all-errors --retry-delay 1 http://127.0.0.1:18081/health
```

The server starts listening once its PDF workers are ready. Then `/health` returns `{"ok":true,"pdf":true}`. Check `/ready` to see whether at least one PDF worker has warmed up, including workers handling a request. To upgrade, run `docker compose pull` and then `docker compose up -d`.

The image runs `serve --addr :8080 --templates /templates --docs` by default. A `command` replaces this default, so always include `--addr=:8080`.

| Option | Default | Description |
| --- | --- | --- |
| `--addr` | `127.0.0.1:8080` | Address to listen on. Use `:8080` inside a container. |
| `--templates` | none | Folder of named templates. Without it, the server accepts only uploads. |
| `--playground` | off | Serves the [playground](#playground) at `/playground/` |
| `--samples` | none | Folder of JSON sample data that the [playground](#sample-data) loads with each template. Needs `--playground` and `--templates`. |
| `--docs` | off | Serves this documentation at `/docs/`. Available in the Docker image and prebuilt binaries. |
| `--no-pdf` | off | Disables PDF export and skips starting LibreOffice |
| `--strict` | off | Require strict rendering and strict validation when data is supplied. Clients cannot turn it off. |
| `--no-uploads` | off | Only accept named templates. Requires `--templates` and excludes `--playground`. |
| `--no-convert` | off | Disable `POST /convert/pdf` while keeping template rendering available. |
| `--max-concurrent` | `8` | Maximum number of document requests processed at once. Must be positive. |
| `--queue-timeout` | `30s` | Maximum wait for a request slot. Must be positive. |
| `--render-timeout` | `30s` | Time allowed for template rendering, separate from PDF conversion. |
| `--includes` | none | Folder of `.txt` [shared fragments](/extensions/#include-shared-wording) |
| `--log-format` | `text` | Request log format, `text` or `json`, written to stderr |

See [request queue](#request-queue) and [PDF pool options](#pool-options) for how these limits interact.

### Without Docker

Install the [binary and PDF dependencies](/install/), then run the same options directly.

```sh
shredpdf serve --templates ./templates --workers 2
```

## Templates

Each `.odt` and `.docx` file in the templates folder is available by name. Request `?template=invoice`, `?template=invoice.odt` or `?template=invoice.docx`. When an extension is omitted, ShredPDF checks `.odt` then `.docx`.

- Only files directly inside the folder are served. Names with a subdirectory, an absolute path or a leading dot are rejected, as are symlinks that point outside the folder.
- Changes take effect on the next request, so save your template without restarting the server.
- In Docker, mount the folder read-only. The container runs as UID 10001, which needs permission to read the files and traverse the folder.

Clients can also [upload a template](/http/#template-and-data) with each request. Uploads are never written to the templates folder.

## Playground

The playground is a browser page for trying out templates. It builds a form from a template's fields, uses strict validation to check your data and active expressions and previews the PDF as you type.

![The ShredPDF playground with the invoice example: data fields on the left and the rendered PDF preview on the right](../../assets/playground.png)

Add `--playground` to the command and open `/playground/`, for example [localhost:18081/playground/](http://127.0.0.1:18081/playground/) with the Compose file above. To try it without a templates folder, run it locally and open [localhost:8080/playground/](http://127.0.0.1:8080/playground/):

```sh
shredpdf serve --playground
```

Without a templates folder, the playground loads a sample invoice. Choose **Source** to save that template and edit it locally. Use **Open template**, or drop an `.odt` or `.docx` file onto the page, to load your own.

With `--templates`, a search box in the header lists the folder. Press <kbd>/</kbd> to focus it, type part of a name, then choose a template with the mouse or with the arrow keys and <kbd>Enter</kbd>. The list refreshes each time you open the search box. After saving a template, choose it again to load the new version.

### Sample data

Add `--samples` with a folder of JSON files to open each template with example data instead of generated data. A file is used when its name matches the template, so `invoice.json` goes with `invoice.odt` or `invoice.docx`. Each file must hold a JSON object, like the data you send to `/render/pdf`.

```sh
shredpdf serve --playground --templates ./templates --samples ./samples
```

Templates with a sample show **sample** in the search list. Choose a template again to reload its sample and discard your edits. Like the templates, sample files are read on each request, so you can edit them without restarting the server. For uploads and templates without a sample, the playground generates editable data from the inferred schema.

Once a template is open:

1. Edit the **Fields** form or paste an object into **JSON**. Use **Add item** to try repeating rows. Asterisks mark required fields.
2. Choose **Validate data** to check the values against the template's schema. **Schema** shows the expected types. **AST** shows the parsed template operations, where they are in the document and how they nest.
3. Leave **Live** on to refresh the preview after each edit, or turn it off and choose **Render**. The footer shows how long rendering and conversion took on the server.
4. Choose **Save ODT** / **Save DOCX** or **Save PDF** to download the result with your current values.

The preview uses the bundled PDF.js viewer. With `--no-pdf`, inspection, validation and document downloads still work. Uploaded templates and data go only to the server you opened, and the server does not add uploads to the templates folder. Large uploads may use temporary files. PDF workers write input and output files in private working directories and remove them after conversion.

Anyone who can reach the playground can list and download every template in the folder. Enable it for local template work rather than in production.

## Fonts

LibreOffice can only use fonts installed where it runs. A missing font is replaced with a similar one, which can change the layout of the PDF.

The image includes the Liberation fonts, which are metric-compatible with Arial, Times New Roman and Courier New, and Carlito, which is metric-compatible with Calibri. To add others, put the font files in a `fonts` folder. Then uncomment the fonts line in `compose.yaml` to mount it at `/usr/local/share/fonts/custom`. Only add fonts that your license allows you to install on a server.

Without Docker, install fonts into your operating system as usual.

## Request queue

Inspection, validation, rendering and conversion share the same request limit. By default, ShredPDF processes eight requests at once. If 50 arrive together, the other 42 wait for slots to open. The handler waits before reading each request body. Health and readiness checks bypass the queue.

A request that waits longer than `--queue-timeout` gets `503` with `{"error":"request queue timeout"}`. A cancelled request leaves the queue. To allow longer bursts without increasing the number of documents held in memory, increase the queue timeout.

```sh
shredpdf serve --templates ./templates --max-concurrent 8 --queue-timeout 60s --workers 2
```

In this example, up to eight requests can be active, and two can convert to PDF at once. An active request keeps its slot while it waits for a PDF worker. The request queue, template render and PDF conversion each have a separate time budget. Allow for all three when setting client and proxy timeouts.

## Pool options

Each PDF worker is a LibreOffice process with its own profile, temporary folder and Java bridge. A worker handles one conversion at a time. Requests wait in a queue when all workers are busy.

| Option | Default | Description |
| --- | --- | --- |
| `--workers` | `1` | Number of workers. Each one uses a LibreOffice process's worth of memory. |
| `--timeout` | `30s` | Time limit for PDF conversion, including the wait for a PDF worker |
| `--restart-after` | `100` | Number of conversions after which a worker is replaced |

A worker that fails or times out is replaced in the background. Run `shredpdf serve --help` to see every option. If LibreOffice is not at its default location outside Docker, also see `--soffice`, `--java`, `--classpath` and `--library-path`.

## Security

The server has no authentication. Keep it on a private network or behind a proxy that controls access.

Templates can't run code, and the workers disable macros and document updates. ShredPDF passes through other content in the `.odt` or `.docx` archive unchanged. That content can include external references, scripts, embedded objects and metadata. Rendering removes embedded thumbnail previews (`Thumbnails/` in ODT and `docProps/thumbnail.*` in DOCX). Direct conversion leaves the input unchanged. If you accept templates from untrusted users, run the server in a separate low-privilege container with these restrictions:

- No network egress
- No sensitive mounts
- Resource limits

### Running a multi-tenant service

Authenticate requests before they reach the handler. Authorise access to each named template and its data. Keep the playground off because it can list and download templates and samples. Disable raw conversion with `--no-convert`. Use `--no-uploads` if tenants only need approved templates.

Leave `--includes` unset and use an engine without custom filters or functions for tenant uploads. Every registered fragment and callback is available to templates compiled by that engine. Separate tenants with different trust levels into isolated services with their own workers and temporary storage. Archive checks do not sanitise a document.

Limit request bytes, concurrent jobs and request rates per tenant before parsing uploads. The handler caps bodies at 42 MiB. The [archive and render limits](/http/#limits) include 32 MiB per template and 100,000 total loop iterations. Expressions allow 256 tokens each and a render has a budget of two million steps. Set queue, render and conversion timeouts alongside container CPU, memory and disk limits. A render deadline does not cover compilation or interrupt a running callback.
