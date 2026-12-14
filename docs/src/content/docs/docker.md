---
title: Docker and template folders
description: Run ShredPDF with Docker or Compose, mount a read-only folder and render a PDF by template name.
---

The ShredPDF image includes LibreOffice, Java and the PDF worker pool. You only need Docker on the host. Run the commands below from the project root, alongside `Dockerfile` and `compose.yaml`.

## Start with Docker Compose

The included Compose file mounts `./examples` read-only at `/templates` and exposes the API on localhost port 18081.

```sh
docker compose up --build -d
curl -fsS --retry 15 --retry-all-errors --retry-delay 1 http://127.0.0.1:18081/health
```

The health check retries while LibreOffice starts. Once the worker is ready, the response includes `"ok":true` and `"pdf":true`.

## Render a named template

The server reads `/templates/invoice.odt` inside the container. The client sends only the JSON data. The resulting PDF is saved on the host.

```sh
curl -fsS 'http://127.0.0.1:18081/render/pdf?template=invoice' \
  -H 'Content-Type: application/json' \
  --data-binary @examples/invoice.json \
  -o invoice.pdf
```

Open `invoice.pdf` to check the Design and Printing lines. To see which fields the template accepts, inspect it without sending any data.

```sh
curl -fsS -X POST 'http://127.0.0.1:18081/templates/inspect?template=invoice'
```

You can also [upload a template](/http/#choose-a-template-source) on individual requests. Uploads are never written to the mounted folder.

## Use your own folder

Set `TEMPLATE_DIR` to an existing host directory. This example copies the sample template under a new name so you can try the full workflow before adding your own documents.

```sh
mkdir -p templates
cp -n examples/invoice.odt templates/billing.odt
TEMPLATE_DIR="$PWD/templates" docker compose up -d

curl -fsS --retry 15 --retry-all-errors --retry-delay 1 http://127.0.0.1:18081/health
curl -fsS 'http://127.0.0.1:18081/render/pdf?template=billing' \
  -H 'Content-Type: application/json' \
  --data-binary @examples/invoice.json \
  -o billing.pdf
```

- Both `?template=billing` and `?template=billing.odt` select `billing.odt`. Use a filename directly inside the folder. Subdirectories and absolute paths are rejected.
- Save changes in Writer on the host. The next request picks them up without an image rebuild or restart.
- The container runs as UID 10001. It needs permission to traverse the mounted directory and read the ODT files.
- To keep the same folder across Compose runs, put `TEMPLATE_DIR=./templates` in a project-root `.env` file. If the default port is busy, set `ODT_PORT=18082` there and adjust the URLs above.

Stop the Compose service before trying the standalone command on the same port.

```sh
docker compose down
```

## Run with Docker directly

Build the image locally and mount the example directory. To serve a different folder, replace `$PWD/examples` with its absolute host path. Keep the container path set to `/templates`.

```sh
docker build -t shredpdf:local .
docker run --rm -p 127.0.0.1:18081:8080 \
  --mount "type=bind,source=$PWD/examples,target=/templates,readonly" \
  shredpdf:local
```

This runs in the foreground. Try the [invoice request](#render-a-named-template) in another terminal. Press Ctrl+C to stop the container.

To enable the [playground](/playground/) alongside named templates, replace the final line of the command with the following. Explicit arguments replace the image's default command, so include the template directory again.

```sh
  shredpdf:local serve --addr :8080 --templates /templates --playground
```

The playground opens at [localhost:18081/playground/](http://127.0.0.1:18081/playground/). It uses its bundled example or a file you open. Select mounted templates by name through the API.
