// Package examples supplies starter templates and matching JSON data.
package examples

import "embed"

// Files contains starter ODT and DOCX templates with matching JSON data.
//
//go:embed invoice.odt invoice.json invoice-detailed.docx invoice-detailed.json letter.odt letter.json statement.odt statement.json
var Files embed.FS
