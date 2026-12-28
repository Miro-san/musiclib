//go:build !embedweb

// Package webassets exposes the built frontend static bundle when compiled
// with -tags embedweb. Without that tag (e.g. default CI go-check before
// running npm run build), Dist returns nil.
package webassets

import "io/fs"

// Dist returns nil when the binary is built without -tags embedweb.
func Dist() fs.FS {
	return nil
}
