---
title: Getting started
description: Render your first LibreOffice Writer template with ShredPDF.
---

ShredPDF turns a LibreOffice Writer document and JSON data into an editable ODT or a PDF. You can run it from the command line, embed it in a [Go application](/library/), or call the [HTTP API](/http/).

To run the API without installing Go or LibreOffice, follow [Docker and template folders](/docker/).

## Render the example invoice

From the project root, build the CLI with Go 1.25 or newer. These commands work without LibreOffice.

```sh
go build -o shredpdf ./cmd/shredpdf
./shredpdf inspect examples/invoice.odt
./shredpdf validate examples/invoice.odt --data examples/invoice.json
./shredpdf render examples/invoice.odt --data examples/invoice.json --output result.odt
```

Open the result in Writer. You should see two lines for Design and Printing. Edit the quantities in the JSON file and run the last command again to recalculate the totals.

## Write your first template

Create a Writer document, type the following line and save it as `letter.odt`.

```text
Hello {{ customer.name }}!
```

Supply the data on standard input.

```sh
echo '{"customer":{"name":"Alex"}}' | ./shredpdf render letter.odt --data - --output hello.odt
```

Writer can split a tag across text formatting spans. Keep each individual tag in one paragraph or cell. The inserted text inherits the style of the opening delimiter.

## Export a PDF

Install LibreOffice Writer, its Java bindings and a JDK 17 or newer. Make sure `soffice` and `java` are on PATH. On Debian, install libreoffice-writer, libreoffice-java-common and openjdk-17-jdk-headless. Install the fonts used by the original document too.

```sh
./shredpdf convert hello.odt --output hello.pdf
```

For a bundled environment, run the [playground](/playground/) with Docker. For repeated requests, use a persistent [worker pool](/library/#pdf-export).
