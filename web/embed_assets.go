//go:build embedweb

// Package webassets exposes the built frontend static bundle from web/dist
// when compiled with -tags embedweb.
package webassets

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Dist returns the embedded web/dist filesystem.
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil
	}
	return sub
}
