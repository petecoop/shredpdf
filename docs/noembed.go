//go:build !docsembed

// Package docs holds the documentation site when the binary is built with
// -tags docsembed after `npm run build` in this directory.
package docs

import "io/fs"

// Site is nil because this binary was built without the docs.
var Site fs.FS
