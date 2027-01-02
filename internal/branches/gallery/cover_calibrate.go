package gallery

import (
	"math"
	"strings"
	"unicode"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"golang.org/x/text/unicode/norm"
)

const (
	// MinCalibratedCoverEdge is the minimum short-edge resolution (px) for a
	// calibrated album cover.
	MinCalibratedCoverEdge = 600
	// MaxCalibratedAspectRatioDelta is the maximum allowed deviation of
	// width/height from 1.0 before a cover is considered non-square.
	MaxCalibratedAspectRatioDelta = 0.05
)

// CoverCalibrationCheck summarizes the current cover state of a release.
type CoverCalibrationCheck struct {
	HasCover    bool
	CoverSource string
	Width       int
	Height      int
}

// NeedsCoverCalibration reports whether a release cover should be calibrated
// via iTunes 1200x1200 lookup and returns a concise machine-readable reason.
func NeedsCoverCalibration(chk CoverCalibrationCheck) (bool, string) {
	if !chk.HasCover {
		return true, "missing_cover"
	}
	src := strings.ToLower(strings.TrimSpace(chk.CoverSource))
	if src == "discogs" || src == "inline_base64" {
		return true, "low_priority_source:" + src
	}
	if chk.Width <= 0 || chk.Height <= 0 {
		return true, "unknown_dimensions"
	}
	if min(chk.Width, chk.Height) < MinCalibratedCoverEdge {
		return true, "short_edge_below_600"
	}
	ratio := float64(chk.Width) / float64(chk.Height)
	if math.Abs(ratio-1.0) > MaxCalibratedAspectRatioDelta {
		return true, "non_square_aspect_ratio"
	}
	return false, "already_calibrated"
}

// IsCalibratedCoverQuality reports whether decoded dimensions satisfy the
// calibrated cover quality bar (>= 600px on both edges and approximately 1:1).
func IsCalibratedCoverQuality(width, height int) bool {
	if width < MinCalibratedCoverEdge || height < MinCalibratedCoverEdge {
		return false
	}
	ratio := float64(width) / float64(height)
	return math.Abs(ratio-1.0) <= MaxCalibratedAspectRatioDelta
}

var disqualifiedCoverTokens = []string{
	"karaoke",
	"tribute",
	"instrumental",
	"soundalike",
	"made famous",
	"cover version",
	"lullaby",
	"piano tribute",
	"8-bit",
	"8bit",
	"live",
	"greatest hits",
	"best of",
	"anthology",
	"collection",
	"single",
	"ep",
}

func normalizeStrictMatchKey(raw string) string {
	s := norm.NFKD.String(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func normalizeTokenText(raw string) string {
	s := norm.NFKD.String(strings.ToLower(strings.TrimSpace(raw)))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}

func hasExtraDisqualifiedToken(candidateTitle, queryTitle string) bool {
	candNorm := normalizeTokenText(candidateTitle)
	queryNorm := normalizeTokenText(queryTitle)
	for _, tok := range disqualifiedCoverTokens {
		needle := " " + tok + " "
		if strings.Contains(candNorm, needle) && !strings.Contains(queryNorm, needle) {
			return true
		}
	}
	return false
}

// SelectCalibratedCoverCandidate enforces strict normalized artist + album
// equality before allowing an iTunes cover to overwrite an existing release
// cover. It rejects tribute/karaoke/live/compilation/single mismatches and
// breaks ties deterministically by highest track count, then lowest CollectionID.
func SelectCalibratedCoverCandidate(artistNames []string, albumTitle string, candidates []lookup.AlbumCandidate) (lookup.AlbumCandidate, bool) {
	wantTitle := normalizeStrictMatchKey(albumTitle)
	if wantTitle == "" || len(candidates) == 0 {
		return lookup.AlbumCandidate{}, false
	}
	wantArtists := make(map[string]struct{}, len(artistNames))
	for _, name := range artistNames {
		if n := normalizeStrictMatchKey(name); n != "" {
			wantArtists[n] = struct{}{}
		}
	}
	if len(wantArtists) == 0 {
		return lookup.AlbumCandidate{}, false
	}

	var (
		best  lookup.AlbumCandidate
		found bool
	)
	for _, c := range candidates {
		if strings.TrimSpace(c.ArtworkURL) == "" {
			continue
		}
		candArtist := normalizeStrictMatchKey(c.ArtistName)
		if _, ok := wantArtists[candArtist]; !ok {
			continue
		}
		if hasExtraDisqualifiedToken(c.CollectionName, albumTitle) {
			continue
		}
		if normalizeStrictMatchKey(c.CollectionName) != wantTitle {
			continue
		}
		if !found ||
			c.TrackCount > best.TrackCount ||
			(c.TrackCount == best.TrackCount && c.CollectionID < best.CollectionID) {
			best = c
			found = true
		}
	}
	return best, found
}
