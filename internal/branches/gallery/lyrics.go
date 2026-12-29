package gallery

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ParsedLyrics holds normalized lyrics extracted from a local .lrc or .txt file.
type ParsedLyrics struct {
	PlainText string `json:"plain_text,omitempty"`
	SyncedLRC string `json:"synced_lrc,omitempty"`
}

// TrackFileRef identifies the disc number, track number, and optional title
// parsed from a local lyrics file path.
type TrackFileRef struct {
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	TrackTitle  string `json:"track_title,omitempty"`
}

var (
	lrcMetaLineRe   = regexp.MustCompile(`^\s*\[[a-zA-Z]{2,10}:[^\]]*\]\s*$`)
	lrcTimeTagRe    = regexp.MustCompile(`\[\d{1,3}:\d{2}(?:[.:]\d{1,3})?\]`)
	lrcWordTagRe    = regexp.MustCompile(`<\d{1,3}:\d{2}(?:[.:]\d{1,3})?>`)
	dirDiscHintRe   = regexp.MustCompile(`(?i)^(?:cd|disc|disk|d)\s*0*([1-9][0-9]?)(?:\b|[\s._-].*)?$`)
	explicitDiscTrk = regexp.MustCompile(`(?i)^(?:cd|disc|disk|d)\s*0*([1-9][0-9]?)\s*(?:[-._\s]+|t)\s*0*(\d{1,3})(?:$|[\s._-]+(.*))$`)
	compactDiscTrk  = regexp.MustCompile(`^0*([1-9][0-9]?)[-._]0*(\d{1,3})(?:$|[\s._-]+(.*))$`)
	trackYearPairRe = regexp.MustCompile(`^\d{1,3}[-._]\d{4,}(?:$|\D)`)
	trackOnlyRe     = regexp.MustCompile(`^(\d{1,3})(?:$|[\s._-]+(.*)$)`)
	leadingSepRe    = regexp.MustCompile(`^[\s._\-–—]+`)
)

// ParseLyricsContent normalizes a local .lrc or .txt lyrics file. Empty or
// whitespace-only inputs and unsupported extensions return ok=false.
// For .lrc files, synced_lrc preserves the normalized timestamped lyrics while
// plain_text strips timing and metadata-only lines.
func ParseLyricsContent(ext, raw string) (ParsedLyrics, bool) {
	cleanExt := strings.ToLower(strings.TrimSpace(ext))
	if cleanExt != ".lrc" && cleanExt != ".txt" {
		return ParsedLyrics{}, false
	}

	norm := strings.TrimPrefix(raw, "\uFEFF")
	norm = strings.ReplaceAll(norm, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")

	trimmed := strings.TrimSpace(norm)
	if trimmed == "" {
		return ParsedLyrics{}, false
	}

	if cleanExt == ".txt" {
		return ParsedLyrics{PlainText: trimmed}, true
	}

	lines := strings.Split(trimmed, "\n")
	plainLines := make([]string, 0, len(lines))
	for _, line := range lines {
		if lrcMetaLineRe.MatchString(line) {
			continue
		}
		cleaned := lrcTimeTagRe.ReplaceAllString(line, "")
		cleaned = lrcWordTagRe.ReplaceAllString(cleaned, "")
		cleaned = strings.TrimSpace(cleaned)
		plainLines = append(plainLines, cleaned)
	}
	// Trim leading and trailing blank lines from stripped output.
	start := 0
	for start < len(plainLines) && plainLines[start] == "" {
		start++
	}
	end := len(plainLines)
	for end > start && plainLines[end-1] == "" {
		end--
	}
	plain := strings.Join(plainLines[start:end], "\n")

	return ParsedLyrics{
		PlainText: plain,
		SyncedLRC: trimmed,
	}, true
}

// ParseLyricsFilename extracts disc_number, track_number, and optional title
// from common album-relative lyrics filenames such as:
//   - "01 - Title.lrc"
//   - "1-02 Title.lrc"
//   - "CD2/03.txt"
//   - "Disc 2/04 - Encore.lrc"
//   - "D2T03 Song.lrc"
//
// Files that cannot be mapped reliably (e.g. "README.txt", "1999.txt",
// "00 - Intro.lrc") return ok=false.
func ParseLyricsFilename(relPath string) (TrackFileRef, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	if norm == "" {
		return TrackFileRef{}, false
	}
	base := path.Base(norm)
	ext := strings.ToLower(path.Ext(base))
	if ext != ".lrc" && ext != ".txt" {
		return TrackFileRef{}, false
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base)))
	if stem == "" {
		return TrackFileRef{}, false
	}

	dirDisc := parseDirDiscHint(path.Dir(norm))

	// 1. Explicit disc+track with prefix: D2T03, CD2-03, Disc 2 - 03 Title
	if m := explicitDiscTrk.FindStringSubmatch(stem); m != nil {
		disc, errD := strconv.Atoi(m[1])
		track, errT := strconv.Atoi(m[2])
		if errD == nil && errT == nil && disc >= 1 && disc <= 99 && track >= 1 && track <= 200 {
			return TrackFileRef{
				DiscNumber:  disc,
				TrackNumber: track,
				TrackTitle:  cleanTrackTitle(m[3]),
			}, true
		}
		return TrackFileRef{}, false
	}

	// Reject ambiguous "<num>-<4+ digits>" names such as "01-2024.lrc".
	if trackYearPairRe.MatchString(stem) {
		return TrackFileRef{}, false
	}

	// 2. Compact <disc>-<track> or <disc>.<track>: e.g. 1-02 Title, 2.03 Title.
	if m := compactDiscTrk.FindStringSubmatch(stem); m != nil {
		disc, errD := strconv.Atoi(m[1])
		track, errT := strconv.Atoi(m[2])
		if errD == nil && errT == nil && disc >= 1 && disc <= 99 && track >= 1 && track <= 200 {
			return TrackFileRef{
				DiscNumber:  disc,
				TrackNumber: track,
				TrackTitle:  cleanTrackTitle(m[3]),
			}, true
		}
		return TrackFileRef{}, false
	}

	// Reject filenames starting with 4+ consecutive digits (e.g. years like "1999.txt", "2024 - Live.txt").
	if countLeadingDigits(stem) >= 4 {
		return TrackFileRef{}, false
	}

	// 3. Track-only: 01 - Title, 01. Title, 01_Title, 01 Title, 03
	if m := trackOnlyRe.FindStringSubmatch(stem); m != nil {
		track, errT := strconv.Atoi(m[1])
		if errT != nil || track < 1 || track > 200 {
			return TrackFileRef{}, false
		}
		disc := 1
		if dirDisc > 0 {
			disc = dirDisc
		}
		return TrackFileRef{
			DiscNumber:  disc,
			TrackNumber: track,
			TrackTitle:  cleanTrackTitle(m[2]),
		}, true
	}

	return TrackFileRef{}, false
}

func parseDirDiscHint(dir string) int {
	if dir == "" || dir == "." || dir == "/" {
		return 0
	}
	parts := strings.Split(dir, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(parts[i])
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if m := dirDiscHintRe.FindStringSubmatch(seg); m != nil {
			if disc, err := strconv.Atoi(m[1]); err == nil && disc >= 1 && disc <= 99 {
				return disc
			}
		}
	}
	return 0
}

func countLeadingDigits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

func cleanTrackTitle(raw string) string {
	t := strings.TrimSpace(raw)
	t = leadingSepRe.ReplaceAllString(t, "")
	return strings.TrimSpace(t)
}
