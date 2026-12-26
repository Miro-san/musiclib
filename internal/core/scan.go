// Package core contains MusicLib's pure domain types and rules. It must not
// import storage or adapters; adapters depend on these types, never the other
// way around.
package core

import (
	"context"
	"sort"
	"strings"
)

// TagField names the tag fields the scan phase reads and reports.
type TagField string

const (
	TagTitle       TagField = "title"
	TagArtist      TagField = "artist"
	TagAlbum       TagField = "album"
	TagAlbumArtist TagField = "album_artist"
	TagDate        TagField = "date"
	TagTrack       TagField = "track"
	TagDisc        TagField = "disc"
)

// TagFieldsFirstBatch is the ordered list of fields the first batch (Q-C)
// cares about. Other raw tags are preserved in TrackCandidate.RawTags.
var TagFieldsFirstBatch = []TagField{TagTitle, TagArtist, TagAlbum, TagTrack, TagDate}

// Tags holds normalized common tag values read from a local file. Empty
// string means the tag was absent in the source; scanning never invents or
// guesses values (Q-E).
type Tags struct {
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	Date        string
	Track       string
	TrackTotal  string
	Disc        string
	DiscTotal   string
}

// TagProbeResult is what a TagProber returns for one file.
type TagProbeResult struct {
	// RawTags are the untouched key/value tags reported by the prober.
	RawTags map[string]string
	// DurationSeconds is the media duration, 0 when unknown.
	DurationSeconds float64
}

// TagProber reads tags from one local file without modifying it. Implemented
// by external adapters (for example internal/adapters/ffprobe).
type TagProber interface {
	Probe(ctx context.Context, path string) (TagProbeResult, error)
}

// TrackCandidate is one audio file discovered by a read-only scan.
type TrackCandidate struct {
	// FileName is the base name inside the scanned directory.
	FileName string
	// Path is the full path as handed to the prober.
	Path string
	// Ext is the lowercase extension including the dot (for example ".m4a").
	Ext string
	// SizeBytes is the file size reported by the directory entry.
	SizeBytes int64
	// DurationSeconds is the probed duration, 0 when unknown.
	DurationSeconds float64
	// Tags are normalized common fields; absent fields stay empty.
	Tags Tags
	// RawTags preserves every tag the prober reported, unmodified.
	RawTags map[string]string
	// MissingFields lists the first-batch fields absent/empty for this file,
	// in TagFieldsFirstBatch order.
	MissingFields []TagField
	// ProbeError is a human-readable reason when probing this file failed.
	// The track is still listed so the failure is visible and diagnosable.
	ProbeError string
}

// SkippedFile records an entry in the scanned directory that was not treated
// as an audio track or cover.
type SkippedFile struct {
	FileName string `json:"file_name"`
	Reason   string `json:"reason"`
}

// AlbumCandidate is the read-only result of scanning one directory.
type AlbumCandidate struct {
	// Dir is the scanned directory as given (not modified).
	Dir string
	// Covers are cover-file base names found in the directory, deterministic
	// order.
	Covers []string
	// CoverSizes maps a cover base name to its size in bytes (read-only scan).
	CoverSizes map[string]int64 `json:"cover_sizes,omitempty"`
	// Tracks are audio candidates in deterministic order (by file name).
	Tracks []TrackCandidate
	// Skipped lists non-audio, non-cover entries (including subdirectories)
	// with a reason; scanning never deletes or moves anything.
	Skipped []SkippedFile
}

// NormalizeTags maps raw tag keys (case-insensitive, common aliases) to the
// normalized Tags struct. Unknown keys are ignored here but remain available
// in RawTags. "1/11" style values are split into value and total.
//
// The mapping is deterministic even when a file carries several aliases for
// the same field (for example "date" and "year"): keys are examined in sorted
// order and each field uses a fixed alias priority list, so repeated runs and
// different map iteration orders always yield the same Tags.
func NormalizeTags(raw map[string]string) Tags {
	folded := make(map[string]string, len(raw))
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	exact := make(map[string]bool, len(keys))
	for _, k := range keys {
		fk := strings.ToLower(strings.TrimSpace(k))
		if fk == "" {
			continue
		}
		if _, exists := folded[fk]; exists {
			// Duplicate case variant: prefer the exact lowercase spelling when
			// present, otherwise the first key in sorted order. Deterministic.
			if !(k == fk && !exact[fk]) {
				continue
			}
		}
		folded[fk] = strings.TrimSpace(raw[k])
		exact[fk] = k == fk
	}
	first := func(names ...string) string {
		for _, n := range names {
			if v := folded[n]; v != "" {
				return v
			}
		}
		return ""
	}
	var t Tags
	t.Title = first("title", "nam")
	t.Artist = first("artist", "art")
	t.Album = first("album", "alb")
	t.AlbumArtist = first("album_artist", "albumartist", "aart")
	t.Date = first("date", "year")
	// ffprobe reports the track number as "track" for MP4/M4A and FLAC, but
	// as "tracknumber" in some MP3/ID3 containers; cover common spellings so
	// an existing number is not misread as a missing tag (PR #5 review P1).
	t.Track, t.TrackTotal = splitNumberTotal(first("track", "tracknumber", "track_number", "tracknum"))
	t.Disc, t.DiscTotal = splitNumberTotal(first("disc", "disk", "discnumber", "disc_number"))
	return t
}

// MissingFirstBatch returns the first-batch fields that are empty in tags,
// in TagFieldsFirstBatch order.
func MissingFirstBatch(tags Tags) []TagField {
	var missing []TagField
	for _, f := range TagFieldsFirstBatch {
		var v string
		switch f {
		case TagTitle:
			v = tags.Title
		case TagArtist:
			v = tags.Artist
		case TagAlbum:
			v = tags.Album
		case TagTrack:
			v = tags.Track
		case TagDate:
			v = tags.Date
		}
		if strings.TrimSpace(v) == "" {
			missing = append(missing, f)
		}
	}
	return missing
}

// splitNumberTotal splits "N", "N/Total" or "N of Total" into parts. Anything
// non-numeric is returned unchanged as the value with an empty total, so the
// scan preserves what the file actually says.
func splitNumberTotal(v string) (value, total string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", ""
	}
	for _, sep := range []string{"/", " of "} {
		if i := strings.Index(v, sep); i >= 0 {
			return strings.TrimSpace(v[:i]), strings.TrimSpace(v[i+len(sep):])
		}
	}
	return v, ""
}
