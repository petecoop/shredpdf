# Reporting security issues

Please report suspected security problems privately. Use [GitHub private vulnerability reporting](https://github.com/petecoop/shredpdf/security/advisories/new) if enabled. Otherwise use a private contact listed on the [maintainer’s profile](https://github.com/petecoop). If neither is available, open an issue asking for a private contact without including details of the problem.

Include the ShredPDF version, operating system, LibreOffice version if relevant, expected behaviour and a minimal example using synthetic data. Remove customer documents, credentials and personal information.

## Scope

Include the CLI, Go library, server, playground and distributed images in reports. Mention whether the issue affects the current release or only an older build. There is no published long-term support schedule.

The HTTP service has no built-in authentication. See the [server security notes](docs/src/content/docs/server.md#security) before accepting templates from other users. Rendered ODT files retain embedded content and document metadata. Review a template before distributing its output.
