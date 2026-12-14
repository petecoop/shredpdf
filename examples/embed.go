// Package examples supplies the playground's offline invoice example.
package examples

import "embed"

//go:embed invoice.odt invoice.json
var Files embed.FS
