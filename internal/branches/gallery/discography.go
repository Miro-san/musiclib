package gallery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

var (
	editionTrailingParenRe  = regexp.MustCompile(`(?i)\s*[\(\[（【][^()\[\]（）【】]*(?:remaster|deluxe|anniversary|expanded|special|bonus|limited|edition|mono|stereo|reissue|japan|shm|sacd|bsm|hqcd|uhqcd|lp|cd|vinyl|ver\.?|version|mix|live)[^()\[\]（）【】]*[\)\]）】]\s*$`)
	discogYearPrefixPattern = regexp.MustCompile(`^([0-9]{4})`)
	discogMBIDUUIDPattern   = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
)

// NormalizeStudioDiscography converts a B4 MusicBrainz StudioDiscography into a
// deduplicated, year-sorted slice of CachedStudioAlbum entries.
func NormalizeStudioDiscography(d lookup.StudioDiscography) []CachedStudioAlbum {
	out := make([]CachedStudioAlbum, 0, len(d.Albums))
	seen := make(map[string]bool, len(d.Albums))
	for _, a := range d.Albums {
		mbid := strings.TrimSpace(a.MBID)
		title := strings.TrimSpace(a.Title)
		if mbid == "" || title == "" {
			continue
		}
		key := strings.ToLower(mbid)
		if seen[key] {
			continue
		}
		seen[key] = true
		date := strings.TrimSpace(a.FirstReleaseDate)
		out = append(out, CachedStudioAlbum{
			MBID:             mbid,
			Title:            title,
			FirstReleaseYear: parseDiscographyYear(date),
			FirstReleaseDate: date,
		})
	}
	sortCachedStudioAlbums(out)
	return out
}

// ParseStudioDiscographyJSON decodes cached studio discography JSON. Empty or
// null input returns a non-nil empty slice.
func ParseStudioDiscographyJSON(raw string) ([]CachedStudioAlbum, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []CachedStudioAlbum{}, nil
	}
	var items []CachedStudioAlbum
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return nil, fmt.Errorf("%w: invalid studio_discography_json: %v", ErrInvalidGalleryInput, err)
	}
	if items == nil {
		return []CachedStudioAlbum{}, nil
	}
	sortCachedStudioAlbums(items)
	return items, nil
}

// ComputeMissingStudioAlbums returns studio albums from discog not already
// present in ownedTitles or wishlist (matched by MBID or normalized title,
// including stripping trailing edition annotations like "(Remastered)").
// Returned slice is always non-nil and sorted by first_release_year ascending.
func ComputeMissingStudioAlbums(discog []CachedStudioAlbum, ownedTitles []string, wishlist []WishlistMatchInput) []MissingStudioAlbum {
	if len(discog) == 0 {
		return []MissingStudioAlbum{}
	}
	ownedNorm := make(map[string]bool, len(ownedTitles)*2)
	for _, t := range ownedTitles {
		addNormalizedTitleKeys(ownedNorm, t)
	}
	wishNorm := make(map[string]bool, len(wishlist)*2)
	wishMBID := make(map[string]bool, len(wishlist))
	for _, w := range wishlist {
		addNormalizedTitleKeys(wishNorm, w.WorkTitle)
		if id := strings.ToLower(strings.TrimSpace(w.ExternalMBID)); id != "" {
			wishMBID[id] = true
		}
	}

	sorted := make([]CachedStudioAlbum, len(discog))
	copy(sorted, discog)
	sortCachedStudioAlbums(sorted)

	out := make([]MissingStudioAlbum, 0, len(sorted))
	seenMBID := make(map[string]bool, len(sorted))
	seenTitle := make(map[string]bool, len(sorted))
	for _, a := range sorted {
		mbid := strings.TrimSpace(a.MBID)
		title := strings.TrimSpace(a.Title)
		if title == "" {
			continue
		}
		mbidLower := strings.ToLower(mbid)
		if mbidLower != "" && (wishMBID[mbidLower] || seenMBID[mbidLower]) {
			continue
		}
		normFull := normalizeMatchText(title)
		normStripped := normalizeMatchText(stripTrailingEditionAnnotation(title))
		if isMatchedTitle(ownedNorm, normFull, normStripped) || isMatchedTitle(wishNorm, normFull, normStripped) {
			continue
		}
		if normFull != "" && seenTitle[normFull] {
			continue
		}
		if mbidLower != "" {
			seenMBID[mbidLower] = true
		}
		if normFull != "" {
			seenTitle[normFull] = true
		}
		var yr *int
		if a.FirstReleaseYear != nil {
			v := *a.FirstReleaseYear
			yr = &v
		} else if parsed := parseDiscographyYear(a.FirstReleaseDate); parsed != nil {
			yr = parsed
		}
		out = append(out, MissingStudioAlbum{
			Title:            title,
			FirstReleaseYear: yr,
			MBID:             mbid,
		})
	}
	return out
}

// SelectUniqueArtistMBIDFromReleaseCredits resolves a unique MusicBrainz artist
// MBID from a release's artist-credit list using local artist names/aliases.
func SelectUniqueArtistMBIDFromReleaseCredits(localNames []string, credits []lookup.ArtistCredit) string {
	if len(credits) == 0 {
		return ""
	}
	want := buildNormalizedNameSet(localNames)
	if len(credits) == 1 {
		c := credits[0]
		mbid := strings.TrimSpace(c.MBID)
		if !discogMBIDUUIDPattern.MatchString(mbid) {
			return ""
		}
		if len(want) == 0 {
			return mbid
		}
		if want[normalizeMatchText(c.Name)] {
			return mbid
		}
		return ""
	}
	matched := make(map[string]string)
	for _, c := range credits {
		mbid := strings.TrimSpace(c.MBID)
		if !discogMBIDUUIDPattern.MatchString(mbid) {
			continue
		}
		if want[normalizeMatchText(c.Name)] {
			matched[strings.ToLower(mbid)] = mbid
		}
	}
	if len(matched) == 1 {
		for _, v := range matched {
			return v
		}
	}
	return ""
}

// SelectUniqueArtistMatch conservatively selects a MusicBrainz artist MBID from
// search candidates only when an exact normalized name/alias match is unambiguous.
func SelectUniqueArtistMatch(localNames []string, candidates []lookup.ArtistCandidate) (string, bool) {
	want := buildNormalizedNameSet(localNames)
	if len(want) == 0 || len(candidates) == 0 {
		return "", false
	}
	type match struct {
		mbid  string
		score int
	}
	seen := make(map[string]bool)
	var matches []match
	for _, c := range candidates {
		mbid := strings.TrimSpace(c.MBID)
		if !discogMBIDUUIDPattern.MatchString(mbid) || c.Score < 90 {
			continue
		}
		key := strings.ToLower(mbid)
		if seen[key] {
			continue
		}
		hit := want[normalizeMatchText(c.Name)]
		if !hit {
			for _, al := range c.Aliases {
				if want[normalizeMatchText(al)] {
					hit = true
					break
				}
			}
		}
		if !hit {
			continue
		}
		seen[key] = true
		matches = append(matches, match{mbid: mbid, score: c.Score})
	}
	if len(matches) == 1 {
		return matches[0].mbid, true
	}
	if len(matches) > 1 {
		sort.Slice(matches, func(i, j int) bool {
			return matches[i].score > matches[j].score
		})
		if matches[0].score == 100 && matches[1].score < 95 {
			return matches[0].mbid, true
		}
	}
	return "", false
}

func buildNormalizedNameSet(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		if norm := normalizeMatchText(n); norm != "" {
			out[norm] = true
		}
	}
	return out
}

func parseDiscographyYear(date string) *int {
	m := discogYearPrefixPattern.FindStringSubmatch(strings.TrimSpace(date))
	if m == nil {
		return nil
	}
	y, err := strconv.Atoi(m[1])
	if err != nil || y < 1000 || y > 2100 {
		return nil
	}
	return &y
}

func stripTrailingEditionAnnotation(title string) string {
	cur := strings.TrimSpace(title)
	for i := 0; i < 3; i++ {
		next := strings.TrimSpace(editionTrailingParenRe.ReplaceAllString(cur, ""))
		if next == "" || next == cur {
			break
		}
		cur = next
	}
	return cur
}

func addNormalizedTitleKeys(dst map[string]bool, raw string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	if norm := normalizeMatchText(trimmed); norm != "" {
		dst[norm] = true
	}
	if stripped := stripTrailingEditionAnnotation(trimmed); stripped != trimmed {
		if norm := normalizeMatchText(stripped); norm != "" {
			dst[norm] = true
		}
	}
}

func isMatchedTitle(set map[string]bool, normFull, normStripped string) bool {
	if normFull != "" && set[normFull] {
		return true
	}
	if normStripped != "" && set[normStripped] {
		return true
	}
	return false
}

func sortCachedStudioAlbums(items []CachedStudioAlbum) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		yi := 1 << 30
		if a.FirstReleaseYear != nil && *a.FirstReleaseYear > 0 {
			yi = *a.FirstReleaseYear
		}
		yj := 1 << 30
		if b.FirstReleaseYear != nil && *b.FirstReleaseYear > 0 {
			yj = *b.FirstReleaseYear
		}
		if yi != yj {
			return yi < yj
		}
		da := strings.TrimSpace(a.FirstReleaseDate)
		db := strings.TrimSpace(b.FirstReleaseDate)
		if (da == "") != (db == "") {
			return da != ""
		}
		if da != db {
			return da < db
		}
		ta := strings.ToLower(strings.TrimSpace(a.Title))
		tb := strings.ToLower(strings.TrimSpace(b.Title))
		if ta != tb {
			return ta < tb
		}
		return strings.ToLower(a.MBID) < strings.ToLower(b.MBID)
	})
}
