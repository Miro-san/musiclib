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

// TagPatch contains optional whitelisted metadata updates. A nil pointer means
// "leave existing value untouched" (never blank or delete an existing tag).
type TagPatch struct {
	Title       *string
	Artist      *string
	AlbumArtist *string
	Album       *string
	Date        *string
	TrackNumber *int
	TrackTotal  *int
	DiscNumber  *int
	DiscTotal   *int
	Compilation *bool
}

// IsEmpty reports whether no whitelisted tag field is requested for update.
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
		p.Compilation == nil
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
