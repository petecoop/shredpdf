//go:build docsembed

package docs

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Site is the built documentation site, served under /docs/.
var Site, _ = fs.Sub(dist, "dist")
