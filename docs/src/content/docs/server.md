---
title: Running the server
description: Run the ShredPDF HTTP server with Docker Compose, serve a folder of templates and tune the PDF worker pool.
---

`shredpdf serve` runs the [HTTP API](/http/). Applications send JSON data and get back a rendered ODT or PDF. The server keeps a pool of LibreOffice workers running, so PDF requests don't wait for LibreOffice to start. It renders templates by name from a folder you provide and also accepts templates uploaded with each request. You can also enable the browser [playground](/playground/) and serve a copy of this documentation.

## Start with Docker Compose

The `ghcr.io/petecoop/shredpdf` image includes LibreOffice, Java and fonts, so you only need Docker. Create a `templates` folder for your `.odt` files and save the following as `compose.yaml` next to it.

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

The server starts listening once its PDF workers are ready. Then `/health` returns `{"ok":true,"pdf":true}`. To upgrade, run `docker compose pull` and then `docker compose up -d`.

The image runs `serve --addr :8080 --templates /templates --docs` by default. A `command` replaces this default, so always include `--addr=:8080`.

| Option | Default | Description |
| --- | --- | --- |
| `--addr` | `127.0.0.1:8080` | Address to listen on. Use `:8080` inside a container. |
| `--templates` | none | Folder of named templates. Without it, the server accepts only uploads. |
| `--playground` | off | Serves the [playground](/playground/) at `/playground/` |
| `--docs` | off | Serves this documentation at `/docs/`. Available in the Docker image and prebuilt binaries. |
| `--no-pdf` | off | Disables PDF export and skips starting LibreOffice |
| `--includes` | none | Folder of `.txt` [shared fragments](/control-flow/#include-shared-wording) |
| `--log-format` | `text` | Request log format, `text` or `json`, written to stderr |

The [pool options](#pool-options) are described below.

### Without Docker

Install the [binary and PDF dependencies](/install/), then run the same options directly.

```sh
shredpdf serve --templates ./templates --workers 2
```

## Templates

Each `.odt` file in the templates folder is available by name. Request `?template=invoice` or `?template=invoice.odt` to render `invoice.odt`.

- Only files directly inside the folder are served. Names with a subdirectory, an absolute path or a leading dot are rejected, as are symlinks that point outside the folder.
- Changes take effect on the next request, so save in Writer without restarting the server.
- In Docker, mount the folder read-only. The container runs as UID 10001, which needs permission to read the files and traverse the folder.

Clients can also [upload a template](/http/#template-and-data) with each request. Uploads are never written to the templates folder.

## Fonts

LibreOffice can only use fonts installed where it runs. A missing font is replaced with a similar one, which can change the layout of the PDF.

The image includes the Liberation fonts, which are metric-compatible with Arial, Times New Roman and Courier New, and Carlito, which is metric-compatible with Calibri. To add others, put the font files in a `fonts` folder. Then uncomment the fonts line in `compose.yaml` to mount it at `/usr/local/share/fonts/custom`. Only add fonts that your license allows you to install on a server.

Without Docker, install fonts into your operating system as usual.

## Pool options

Each PDF worker is a LibreOffice process with its own profile, temporary folder and Java bridge. A worker handles one conversion at a time. Requests wait in a queue when all workers are busy.

| Option | Default | Description |
| --- | --- | --- |
| `--workers` | `1` | Number of workers. Each one uses a LibreOffice process's worth of memory. |
| `--timeout` | `30s` | Time limit for one conversion, including time waiting in the queue |
| `--restart-after` | `100` | Number of conversions after which a worker is replaced |

A worker that fails or times out is replaced in the background. Run `shredpdf serve --help` to see every option. If LibreOffice is not at its default location outside Docker, also see `--soffice`, `--java`, `--classpath` and `--library-path`.

## Security

The server has no authentication. Keep it on a private network or behind a proxy that controls access.

Templates can't run code, and the workers disable macros and document updates. ShredPDF passes through other content in the ODT archive unchanged. That content can include external references, scripts, embedded objects and stale previews. If you accept templates from untrusted users, run the server in a separate low-privilege container with these restrictions:

- No network egress
- No sensitive mounts
- Resource limits
