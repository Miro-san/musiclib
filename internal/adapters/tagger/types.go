// Package tagger edits whitelisted metadata tags and embedded artwork on
// staged audio copies while preserving non-whitelisted tags, custom atoms and
// decoded PCM audio bit-for-bit. It never uses "ffmpeg -c copy" for tag edits
// (实测 ffmpeg -c copy loses custom M4A atoms; see docs/FILE-STANDARD.md §4).
package tagger

import (
	"fmt"
	"os/exec"
	"strings"
)

// TagPatch contains optional whitelisted metadata updates and approved
// Tier-2 junk / privacy atom deletions. A nil pointer leaves the existing
// value untouched (never blank or delete an existing tag unintentionally).
type TagPatch struct {
	Title              *string
	Artist             *string
	AlbumArtist        *string
	Album              *string
	Date               *string
	TrackNumber        *int
	TrackTotal         *int
	DiscNumber         *int
	DiscTotal          *int
	Compilation        *bool
	DeleteKeys         []string
	DeletePrivacyAtoms []string
}

// IsEmpty reports whether no whitelisted tag field or deletion is requested.
func (p TagPatch) IsEmpty() bool {
	return p.Title == nil &&
		p.Artist == nil &&
		p.AlbumArtist == nil &&
		p.Album == nil &&
		p.Date == nil &&
		p.TrackNumber == nil &&
		p.TrackTotal == nil &&
		p.DiscNumber == nil &&
		p.DiscTotal == nil &&
		p.Compilation == nil &&
		len(p.DeleteKeys) == 0 &&
		len(p.DeletePrivacyAtoms) == 0
}

// Options optionally overrides external CLI binary locations.
type Options struct {
	MetaflacBin      string
	FLACBin          string
	AtomicParsleyBin string
}

func resolveBinary(override, defaultName string) (string, error) {
	cand := strings.TrimSpace(override)
	if cand == "" {
		cand = defaultName
	}
	resolved, err := exec.LookPath(cand)
	if err != nil {
		return "", fmt.Errorf("tagger: %s unavailable (%w)", defaultName, err)
	}
	return resolved, nil
}
