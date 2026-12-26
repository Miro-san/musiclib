// Package app implements MusicLib's CLI workflows (R-003a: read-only plan and
// approval validation). It never writes to the business database, never
// copies music files and never modifies tags.
package app

import "io"

// Process exit codes shared by plan/apply (documented in R-003a report).
const (
	ExitOK          = 0
	ExitUsage       = 2
	ExitNeedsReview = 3 // apply refused: not applicable / needs explicit re-confirmation
	ExitValidation  = 4 // proposal integrity, source hash or filesystem conflict failure
	ExitRuntime     = 5
)

func nonNil(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}
