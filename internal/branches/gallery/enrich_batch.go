package gallery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

var lrcLeadingTimeTagsRe = regexp.MustCompile(`^(\s*(?:\[\d{1,3}:\d{2}(?:[.:]\d{1,3})?\])+)(.*)$`)

// DetectLyricsLanguage classifies lyric script using pure Unicode heuristics:
//   - Hiragana/Katakana >= 5% -> "ja"
//   - Hangul >= 10% -> "ko"
//   - Han >= 50% with zero kana/hangul -> "zh"
//   - Otherwise -> "other"
func DetectLyricsLanguage(raw string) string {
	norm := strings.TrimPrefix(raw, "\uFEFF")
	norm = strings.ReplaceAll(norm, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")

	total := 0
	kana := 0
	hangul := 0
	han := 0
	for _, line := range strings.Split(norm, "\n") {
		if lrcMetaLineRe.MatchString(line) {
			continue
		}
		cleaned := lrcTimeTagRe.ReplaceAllString(line, "")
		cleaned = lrcWordTagRe.ReplaceAllString(cleaned, "")
		for _, r := range cleaned {
			if !unicode.IsLetter(r) {
				continue
			}
			total++
			switch {
			case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
				kana++
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.Is(unicode.Han, r):
				han++
			}
		}
	}
	if total == 0 {
		return "other"
	}
	if kana*100 >= total*5 {
		return "ja"
	}
	if hangul*100 >= total*10 {
		return "ko"
	}
	if han*100 >= total*50 && kana == 0 && hangul == 0 {
		return "zh"
	}
	return "other"
}

// ComputeLyricSourceHash computes the deterministic SHA-256 hex digest of the
// canonicalized original lyrics (plain_text + synced_lrc).
func ComputeLyricSourceHash(plainText, syncedLRC string) string {
	norm := func(s string) string {
		s = strings.TrimPrefix(s, "\uFEFF")
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		return strings.TrimSpace(s)
	}
	sum := sha256.Sum256([]byte("plain:" + norm(plainText) + "\x00synced:" + norm(syncedLRC)))
	return hex.EncodeToString(sum[:])
}

// LRCTemplateLine remembers how to rebuild one line of translated lyrics while
// preserving original LRC metadata lines and [mm:ss.xx] timestamp prefixes.
type LRCTemplateLine struct {
	IsMeta       bool
	Prefix       string
	Literal      string
	Translatable bool
	LineIndex    int
}

// LRCTemplate holds the ordered structural template for a lyric document.
type LRCTemplate struct {
	HasSynced         bool
	TranslatableCount int
	Lines             []LRCTemplateLine
}

// DecomposeLyricsForTranslation separates structural LRC prefixes/metadata from
// pure translatable lyric lines so models never see or corrupt timestamps.
func DecomposeLyricsForTranslation(plainText, syncedLRC string) (LRCTemplate, []string) {
	norm := func(s string) string {
		s = strings.TrimPrefix(s, "\uFEFF")
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		return strings.TrimSpace(s)
	}

	synced := norm(syncedLRC)
	plain := norm(plainText)
	var tpl LRCTemplate
	var lines []string

	if synced != "" {
		tpl.HasSynced = true
		for _, rawLine := range strings.Split(synced, "\n") {
			if lrcMetaLineRe.MatchString(rawLine) {
				tpl.Lines = append(tpl.Lines, LRCTemplateLine{IsMeta: true, Literal: rawLine})
				continue
			}
			prefix := ""
			body := rawLine
			if m := lrcLeadingTimeTagsRe.FindStringSubmatch(rawLine); m != nil {
				prefix = m[1]
				body = m[2]
			}
			cleanBody := strings.TrimSpace(lrcWordTagRe.ReplaceAllString(lrcTimeTagRe.ReplaceAllString(body, ""), ""))
			if cleanBody == "" {
				tpl.Lines = append(tpl.Lines, LRCTemplateLine{Prefix: prefix, Literal: rawLine})
				continue
			}
			tpl.Lines = append(tpl.Lines, LRCTemplateLine{
				Prefix:       prefix,
				Translatable: true,
				LineIndex:    len(lines),
			})
			lines = append(lines, cleanBody)
		}
		tpl.TranslatableCount = len(lines)
		return tpl, lines
	}

	if plain == "" {
		return tpl, nil
	}
	for _, rawLine := range strings.Split(plain, "\n") {
		clean := strings.TrimSpace(rawLine)
		if clean == "" {
			tpl.Lines = append(tpl.Lines, LRCTemplateLine{Literal: ""})
			continue
		}
		tpl.Lines = append(tpl.Lines, LRCTemplateLine{
			Translatable: true,
			LineIndex:    len(lines),
		})
		lines = append(lines, clean)
	}
	tpl.TranslatableCount = len(lines)
	return tpl, lines
}

// ReconstructTranslatedLyrics re-attaches original LRC timestamp prefixes to
// translated lines and derives the corresponding plain text.
func ReconstructTranslatedLyrics(tpl LRCTemplate, translatedLines []string) (plainText, syncedLRC string, err error) {
	if len(translatedLines) != tpl.TranslatableCount {
		return "", "", fmt.Errorf("%w: translation line count mismatch (got %d, want %d)",
			ErrInvalidGalleryInput, len(translatedLines), tpl.TranslatableCount)
	}
	var syncedOut []string
	var plainOut []string
	for _, item := range tpl.Lines {
		if item.IsMeta {
			if tpl.HasSynced {
				syncedOut = append(syncedOut, item.Literal)
			}
			continue
		}
		if !item.Translatable {
			if tpl.HasSynced {
				syncedOut = append(syncedOut, item.Literal)
			} else {
				plainOut = append(plainOut, item.Literal)
			}
			continue
		}
		tr := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(translatedLines[item.LineIndex], "\r", " "), "\n", " "))
		if tpl.HasSynced {
			syncedOut = append(syncedOut, item.Prefix+tr)
		}
		plainOut = append(plainOut, tr)
	}

	// Trim leading/trailing empty lines on plainOut.
	start := 0
	for start < len(plainOut) && strings.TrimSpace(plainOut[start]) == "" {
		start++
	}
	end := len(plainOut)
	for end > start && strings.TrimSpace(plainOut[end-1]) == "" {
		end--
	}
	plainText = strings.Join(plainOut[start:end], "\n")
	if tpl.HasSynced {
		syncedLRC = strings.Join(syncedOut, "\n")
	}
	if strings.TrimSpace(plainText) == "" && strings.TrimSpace(syncedLRC) == "" {
		return "", "", fmt.Errorf("%w: reconstructed translation is empty", ErrInvalidGalleryInput)
	}
	return plainText, syncedLRC, nil
}

// ParseTrackDurationSeconds parses "M:SS" or "H:MM:SS" strings into seconds.
// Invalid or non-positive strings return 0.
func ParseTrackDurationSeconds(dur string) float64 {
	s := strings.TrimSpace(dur)
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 2:
		m, errM := strconv.Atoi(parts[0])
		sec, errS := strconv.Atoi(parts[1])
		if errM != nil || errS != nil || m < 0 || sec < 0 || sec >= 60 {
			return 0
		}
		return float64(m*60 + sec)
	case 3:
		h, errH := strconv.Atoi(parts[0])
		m, errM := strconv.Atoi(parts[1])
		sec, errS := strconv.Atoi(parts[2])
		if errH != nil || errM != nil || errS != nil || h < 0 || m < 0 || m >= 60 || sec < 0 || sec >= 60 {
			return 0
		}
		return float64(h*3600 + m*60 + sec)
	default:
		return 0
	}
}

// MergeLocalTrackDurations carries forward Duration and per-track Artist strings
// from an existing tracklist_json when an enriched external archive (such as
// MusicBrainz or Discogs) lacks them. Matches strictly by (disc_number, track_number).
func MergeLocalTrackDurations(enriched EnrichedArchive, existingTracklistJSON string) EnrichedArchive {
	tl := strings.TrimSpace(existingTracklistJSON)
	if tl == "" || tl == "[]" || tl == "null" || len(enriched.Tracks) == 0 {
		return enriched
	}
	var existing []ArchiveTrack
	if err := json.Unmarshal([]byte(tl), &existing); err != nil || len(existing) == 0 {
		return enriched
	}
	type trackKey struct{ disc, track int }
	durations := make(map[trackKey]string, len(existing))
	artists := make(map[trackKey]string, len(existing))
	for _, t := range existing {
		d := t.DiscNumber
		if d <= 0 {
			d = 1
		}
		if t.TrackNumber <= 0 {
			continue
		}
		k := trackKey{d, t.TrackNumber}
		if dur := strings.TrimSpace(t.Duration); dur != "" {
			durations[k] = dur
		}
		if art := strings.TrimSpace(t.Artist); art != "" {
			artists[k] = art
		}
	}
	if len(durations) == 0 && len(artists) == 0 {
		return enriched
	}
	changed := false
	tracks := make([]ArchiveTrack, len(enriched.Tracks))
	copy(tracks, enriched.Tracks)
	for i := range tracks {
		d := tracks[i].DiscNumber
		if d <= 0 {
			d = 1
		}
		k := trackKey{d, tracks[i].TrackNumber}
		if strings.TrimSpace(tracks[i].Duration) == "" {
			if dur, ok := durations[k]; ok {
				tracks[i].Duration = dur
				changed = true
			}
		}
		if strings.TrimSpace(tracks[i].Artist) == "" {
			if art, ok := artists[k]; ok {
				tracks[i].Artist = art
				changed = true
			}
		}
	}
	if !changed {
		return enriched
	}
	enriched.Tracks = tracks
	if b, err := json.Marshal(tracks); err == nil {
		enriched.TracklistJSON = string(b)
	}
	return enriched
}

// ResolveLRCLIBArtistCandidates returns the ordered list of artist names to
// query against LRCLIB: prefer a non-compilation per-track artist, falling back
// to a distinct non-compilation album artist when present.
func ResolveLRCLIBArtistCandidates(trackArtist, albumArtist string) []string {
	tr := strings.TrimSpace(trackArtist)
	alb := strings.TrimSpace(albumArtist)
	if tr != "" && !IsCompilationArtist(tr) {
		out := []string{tr}
		if alb != "" && !IsCompilationArtist(alb) && normalizeMatchText(alb) != normalizeMatchText(tr) {
			out = append(out, alb)
		}
		return out
	}
	if alb != "" {
		return []string{alb}
	}
	return nil
}

// AutoMatchQuery describes local clues used for conservative external matching.
type AutoMatchQuery struct {
	Title           string
	Artist          string
	CanonicalArtist string
	LocalTrackCount int
}

// AutoMatchDecision is the pure result of evaluating candidate uniqueness.
type AutoMatchDecision struct {
	Status     string                  `json:"status"` // matched | needs_review | not_found
	Matched    *lookup.AlbumCandidate  `json:"matched,omitempty"`
	Candidates []lookup.AlbumCandidate `json:"candidates,omitempty"`
	Reason     string                  `json:"reason,omitempty"`
}

// SelectUniqueAutoMatch enforces conservative high-confidence matching:
// exact normalized album title + exact normalized primary artist + exact
// track count (when known locally) + non-empty MBID. Any ambiguity or mismatch
// falls back to needs_review and never guesses.
func SelectUniqueAutoMatch(local AutoMatchQuery, candidates []lookup.AlbumCandidate) AutoMatchDecision {
	if len(candidates) == 0 {
		return AutoMatchDecision{Status: "not_found", Reason: "no_candidates"}
	}
	wantTitle := normalizeMatchText(local.Title)
	wantArtists := map[string]bool{}
	if a := normalizeMatchText(local.Artist); a != "" {
		wantArtists[a] = true
	}
	if a := normalizeMatchText(local.CanonicalArtist); a != "" {
		wantArtists[a] = true
	}

	var qualified []lookup.AlbumCandidate
	for _, c := range candidates {
		if strings.TrimSpace(c.MBID) == "" {
			continue
		}
		if wantTitle == "" || normalizeMatchText(c.CollectionName) != wantTitle {
			continue
		}
		if len(wantArtists) == 0 || !wantArtists[normalizeMatchText(c.ArtistName)] {
			continue
		}
		if local.LocalTrackCount > 0 && c.TrackCount != local.LocalTrackCount {
			continue
		}
		qualified = append(qualified, c)
	}

	if len(qualified) == 1 {
		m := qualified[0]
		return AutoMatchDecision{
			Status:     "matched",
			Matched:    &m,
			Candidates: []lookup.AlbumCandidate{m},
		}
	}

	limit := len(qualified)
	sample := qualified
	reason := "multiple_high_confidence_candidates"
	if limit == 0 {
		sample = candidates
		limit = len(candidates)
		reason = "no_exact_high_confidence_match"
	}
	if limit > 5 {
		limit = 5
	}
	out := make([]lookup.AlbumCandidate, limit)
	copy(out, sample[:limit])
	return AutoMatchDecision{
		Status:     "needs_review",
		Candidates: out,
		Reason:     reason,
	}
}

func normalizeMatchText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	repl := strings.NewReplacer(
		" ", "", "\t", "", "-", "", "—", "", "–", "",
		"(", "", ")", "", "（", "", "）", "",
		"：", "", ":", "", "·", "", "'", "", "’", "", "\"", "",
	)
	return repl.Replace(s)
}
