package storage

import "time"

// canonicalTimestampLayout formats UTC timestamps with fixed-width 9-digit
// fractional seconds so SQLite TEXT ordering always matches chronological
// ordering (including whole seconds vs fractional seconds), while remaining
// valid RFC 3339.
const canonicalTimestampLayout = "2006-01-02T15:04:05.000000000Z"

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(canonicalTimestampLayout)
}
