---
title: Installation
description: Install ShredPDF as a Docker image, a prebuilt binary, with go install or as a Go library.
---

ShredPDF ships as a single `shredpdf` binary. It inspects, validates and renders `.odt` and `.docx` templates without other software. PDF export also needs LibreOffice and Java. The Docker image bundles them.

| You want to | Install |
| --- | --- |
| Run the HTTP API or playground with PDF export | [Docker image](#docker-image) |
| Use the CLI on your machine | [Prebuilt binary](#prebuilt-binary) or [go install](#go-install) |
| Render documents from your Go application | [Go library](#go-library) |

## Docker image

The image is published to the GitHub Container Registry for linux/amd64 and linux/arm64. It includes LibreOffice Writer, OpenJDK 17 and the Liberation and Carlito fonts.

```sh
docker pull ghcr.io/petecoop/shredpdf:latest
docker run --rm ghcr.io/petecoop/shredpdf:latest version
```

Replace `latest` with a version such as `1.2.3` to pin a release. See [Running the server](/server/) to run the API.

## Prebuilt binary

Each [GitHub release](https://github.com/petecoop/shredpdf/releases) has archives for Linux and macOS on amd64 and arm64. Download the latest release into `/usr/local/bin`.

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
curl -fsSL "https://github.com/petecoop/shredpdf/releases/latest/download/shredpdf_${os}_${arch}.tar.gz" \
  | tar -xz shredpdf
sudo mv shredpdf /usr/local/bin/
shredpdf version
```

Each release includes `checksums.txt`. To verify an archive you downloaded, run `sha256sum --ignore-missing -c checksums.txt` in the same folder. On macOS, use `shasum -a 256 --ignore-missing -c checksums.txt`. If you download an archive in a browser on macOS, run `xattr -d com.apple.quarantine shredpdf` before the first run.

## go install

With Go 1.26 or newer, install the CLI into `$(go env GOPATH)/bin`.

```sh
go install github.com/petecoop/shredpdf/cmd/shredpdf@latest
```

Replace `latest` with a tag such as `v1.2.3` to pin a version.

## Go library

Add the module to your application. See [Go library](/library/) for usage.

```sh
go get github.com/petecoop/shredpdf@latest
```

## PDF export outside Docker

The binary and library export PDFs through LibreOffice. Install the following on the same machine:

- LibreOffice Writer with its Java bindings
- A full JDK 17 or newer
- The fonts your templates use

Make sure `soffice` and `java` are on PATH. No separate Java build is needed.

- **Debian or Ubuntu:** `sudo apt-get install libreoffice-writer libreoffice-java-common openjdk-17-jdk-headless`
- **macOS:** Install LibreOffice into `/Applications`, for example with `brew install --cask libreoffice`. Then install a JDK such as `brew install --cask temurin`.

The default paths cover LibreOffice.app on macOS and typical Debian installations. Elsewhere, pass `--soffice`, `--java`, `--classpath` and `--library-path`, or set the matching `pdf.Config` fields. The classpath must include `libreoffice.jar`. The library path must contain the native pipe library.

Commands that don't produce a PDF work without these dependencies. Add `--no-pdf` to `shredpdf serve` to run the API and playground without them.
