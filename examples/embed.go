// Package examples supplies starter templates and matching JSON data.
package examples

import "embed"

// Files contains invoice, letter and statement pairs.
//
//go:embed invoice.odt invoice.json letter.odt letter.json statement.odt statement.json
var Files embed.FS
