package gallery

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

// LRCLIB validation warning codes.
const (
	LRCLIBWarnDurationOverflow     = "lrc_duration_overflow"
	LRCLIBWarnShortTrackLongLyrics = "short_track_long_lyrics"
	LRCLIBWarnDuplicateAlbumLyrics = "duplicate_album_lyrics"
)

const (
	lrclibDurationToleranceSec = 15.0
	lrclibShortTrackMaxSec     = 45.0
	lrclibShortTrackMinLines   = 6
)

// LRCLIBValidationWarning describes one suspicious lyric finding produced by
// pure cross-validation rules.
type LRCLIBValidationWarning struct {
	Code        string `json:"code"`
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	TrackTitle  string `json:"track_title,omitempty"`
	Message     string `json:"message"`
	Detail      string `json:"detail,omitempty"`
}

// AlbumTrackLyricSample carries one track's lyrics for album-wide duplicate detection.
type AlbumTrackLyricSample struct {
	DiscNumber  int
	TrackNumber int
	TrackTitle  string
	PlainText   string
	SyncedLRC   string
	Source      string
}

var (
	lrcTimestampCaptureRe = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
	repriseBracketRe      = regexp.MustCompile(`(?i)\s*[\(\[]\s*reprise(?:\s+\d+)?\s*[\)\]]\s*$`)
	repriseDashRe         = regexp.MustCompile(`(?i)\s+[-–—]\s+reprise(?:\s+\d+)?\s*$`)
)

// MaxLRCTimestampSeconds parses all [mm:ss], [mm:ss.xx], [mm:ss.xxx], or [mm:ss:xx]
// tags on non-metadata lines and returns the largest timestamp in seconds.
func MaxLRCTimestampSeconds(syncedLRC string) (float64, bool) {
	norm := strings.TrimPrefix(syncedLRC, "\uFEFF")
	norm = strings.ReplaceAll(norm, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if strings.TrimSpace(norm) == "" {
		return 0, false
	}

	found := false
	maxSec := 0.0
	for _, line := range strings.Split(norm, "\n") {
		if lrcMetaLineRe.MatchString(line) {
			continue
		}
		for _, m := range lrcTimestampCaptureRe.FindAllStringSubmatch(line, -1) {
			mins, errM := strconv.Atoi(m[1])
			secs, errS := strconv.Atoi(m[2])
			if errM != nil || errS != nil || mins < 0 || secs < 0 || secs >= 60 {
				continue
			}
			frac := 0.0
			if fStr := m[3]; fStr != "" {
				fVal, errF := strconv.Atoi(fStr)
				if errF == nil && fVal >= 0 {
					switch len(fStr) {
					case 1:
						frac = float64(fVal) * 0.1
					case 2:
						frac = float64(fVal) * 0.01
					case 3:
						frac = float64(fVal) * 0.001
					}
				}
			}
			ts := float64(mins*60+secs) + frac
			if !found || ts > maxSec {
				maxSec = ts
				found = true
			}
		}
	}
	return maxSec, found
}

// CountEffectiveLyricLines counts non-empty lyric lines after removing LRC
// metadata headers, time tags, word tags, and surrounding whitespace.
func CountEffectiveLyricLines(plainText, syncedLRC string) int {
	src := strings.TrimSpace(plainText)
	if src == "" {
		src = strings.TrimSpace(syncedLRC)
	}
	if src == "" {
		return 0
	}
	src = strings.TrimPrefix(src, "\uFEFF")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")

	count := 0
	for _, line := range strings.Split(src, "\n") {
		if lrcMetaLineRe.MatchString(line) {
			continue
		}
		cleaned := lrcTimeTagRe.ReplaceAllString(line, "")
		cleaned = lrcWordTagRe.ReplaceAllString(cleaned, "")
		if strings.TrimSpace(cleaned) != "" {
			count++
		}
	}
	return count
}

// ValidateLRCLIBLyrics runs per-track sanity checks on fetched LRCLIB lyrics:
//   - lrc_duration_overflow: max synced_lrc timestamp > localDurationSec + 15s
//   - short_track_long_lyrics: 0 < localDurationSec < 45s and effective lines >= 6
func ValidateLRCLIBLyrics(disc, track int, trackTitle string, localDurationSec float64, plainText, syncedLRC string) []LRCLIBValidationWarning {
	if localDurationSec <= 0 {
		return nil
	}
	var warns []LRCLIBValidationWarning
	if maxSec, ok := MaxLRCTimestampSeconds(syncedLRC); ok && maxSec > localDurationSec+lrclibDurationToleranceSec {
		warns = append(warns, LRCLIBValidationWarning{
			Code:        LRCLIBWarnDurationOverflow,
			DiscNumber:  disc,
			TrackNumber: track,
			TrackTitle:  strings.TrimSpace(trackTitle),
			Message:     fmt.Sprintf("synced_lrc max timestamp %.1fs exceeds local duration %.1fs by more than %.0fs", maxSec, localDurationSec, lrclibDurationToleranceSec),
			Detail:      fmt.Sprintf("max_ts=%.1fs,local_dur=%.1fs", maxSec, localDurationSec),
		})
	}
	if localDurationSec < lrclibShortTrackMaxSec {
		lines := CountEffectiveLyricLines(plainText, syncedLRC)
		if lines >= lrclibShortTrackMinLines {
			warns = append(warns, LRCLIBValidationWarning{
				Code:        LRCLIBWarnShortTrackLongLyrics,
				DiscNumber:  disc,
				TrackNumber: track,
				TrackTitle:  strings.TrimSpace(trackTitle),
				Message:     fmt.Sprintf("short track (%.1fs < %.0fs) matched %d lyric lines", localDurationSec, lrclibShortTrackMaxSec, lines),
				Detail:      fmt.Sprintf("local_dur=%.1fs,lines=%d", localDurationSec, lines),
			})
		}
	}
	return warns
}

// NormalizeLyricBodyForDup strips LRC metadata headers, timestamps, word tags,
// lowercases, and removes all Unicode whitespace for duplicate comparison.
func NormalizeLyricBodyForDup(plainText, syncedLRC string) string {
	src := strings.TrimSpace(plainText)
	if src == "" {
		src = strings.TrimSpace(syncedLRC)
	}
	if src == "" {
		return ""
	}
	src = strings.TrimPrefix(src, "\uFEFF")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")

	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if lrcMetaLineRe.MatchString(line) {
			continue
		}
		cleaned := lrcTimeTagRe.ReplaceAllString(line, "")
		cleaned = lrcWordTagRe.ReplaceAllString(cleaned, "")
		for _, r := range strings.ToLower(cleaned) {
			if unicode.IsSpace(r) {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeTrackTitleForDup(title string) string {
	s := lookup.StripTrackEditionSuffixes(strings.TrimSpace(title))
	for {
		next := repriseBracketRe.ReplaceAllString(s, "")
		next = repriseDashRe.ReplaceAllString(next, "")
		next = strings.TrimSpace(next)
		if next == s || next == "" {
			break
		}
		s = next
	}
	return normalizeMatchText(s)
}

// DetectAlbumLyricDuplicates reports tracks within the same release whose
// normalized lyric bodies are identical despite having different (disc, track)
// positions and different normalized titles (ignoring edition/reprise tags).
func DetectAlbumLyricDuplicates(samples []AlbumTrackLyricSample) []LRCLIBValidationWarning {
	if len(samples) < 2 {
		return nil
	}
	ordered := make([]AlbumTrackLyricSample, len(samples))
	copy(ordered, samples)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].DiscNumber != ordered[j].DiscNumber {
			return ordered[i].DiscNumber < ordered[j].DiscNumber
		}
		return ordered[i].TrackNumber < ordered[j].TrackNumber
	})

	groups := make(map[string][]AlbumTrackLyricSample)
	var bodyOrder []string
	for _, s := range ordered {
		body := NormalizeLyricBodyForDup(s.PlainText, s.SyncedLRC)
		if body == "" {
			continue
		}
		if _, exists := groups[body]; !exists {
			bodyOrder = append(bodyOrder, body)
		}
		groups[body] = append(groups[body], s)
	}

	var warns []LRCLIBValidationWarning
	for _, body := range bodyOrder {
		group := groups[body]
		if len(group) < 2 {
			continue
		}
		titleSet := make(map[string]bool)
		for _, s := range group {
			titleSet[normalizeTrackTitleForDup(s.TrackTitle)] = true
		}
		// Skip legitimate same-title / reprise pairs.
		if len(titleSet) < 2 {
			continue
		}
		refs := make([]string, 0, len(group))
		for _, s := range group {
			refs = append(refs, fmt.Sprintf("d%dt%d", s.DiscNumber, s.TrackNumber))
		}
		detail := "matches=" + strings.Join(refs, ",")
		for _, s := range group {
			others := make([]string, 0, len(group)-1)
			for _, o := range group {
				if o.DiscNumber != s.DiscNumber || o.TrackNumber != s.TrackNumber {
					others = append(others, fmt.Sprintf("d%dt%d", o.DiscNumber, o.TrackNumber))
				}
			}
			warns = append(warns, LRCLIBValidationWarning{
				Code:        LRCLIBWarnDuplicateAlbumLyrics,
				DiscNumber:  s.DiscNumber,
				TrackNumber: s.TrackNumber,
				TrackTitle:  strings.TrimSpace(s.TrackTitle),
				Message:     fmt.Sprintf("normalized lyric body duplicates %s", strings.Join(others, ", ")),
				Detail:      detail,
			})
		}
	}
	return warns
}
