package intake

import (
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const itunesTargetSize = 1200

var itunesSizeSegmentRe = regexp.MustCompile(`(?i)^(\d+)x(\d+)([a-z]{0,4}(?:-\d+)?)\.(jpg|jpeg|png|webp)$`)

// UpgradeITunesArtworkURL upgrades common Apple/iTunes artwork thumbnail suffixes
// (such as 100x100bb.jpg or 600x600bb.webp) to 1200x1200bb.jpg (or .png if the
// original extension is .png). URLs already at or above 1200x1200 or URLs that
// do not match the Apple size suffix pattern are returned unchanged.
func UpgradeITunesArtworkURL(rawURL string) (string, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Path == "" {
		return trimmed, false
	}
	base := path.Base(u.Path)
	m := itunesSizeSegmentRe.FindStringSubmatch(base)
	if m == nil {
		return trimmed, false
	}
	w, errW := strconv.Atoi(m[1])
	h, errH := strconv.Atoi(m[2])
	if errW != nil || errH != nil {
		return trimmed, false
	}
	if w >= itunesTargetSize && h >= itunesTargetSize {
		return trimmed, false
	}
	ext := ".jpg"
	if strings.EqualFold(m[4], "png") {
		ext = ".png"
	}
	newBase := "1200x1200bb" + ext
	dir := path.Dir(u.Path)
	if dir == "/" {
		u.Path = "/" + newBase
	} else {
		u.Path = dir + "/" + newBase
	}
	upgraded := u.String()
	return upgraded, upgraded != trimmed
}

// BuildCoverCandidates orders cover candidates strictly by quality priority:
//  1. itunes_artwork_url (1200x1200bb upgrade first, original URL second)
//  2. Cover Art Archive front-1200 (when mbid is present)
//  3. discogs_cover_url
//  4. cover_data_base64 (inline fallback)
func BuildCoverCandidates(item IntakeItem) []CoverCandidate {
	out := make([]CoverCandidate, 0, 5)
	if raw := strings.TrimSpace(item.ITunesArtworkURL); raw != "" {
		if upgraded, changed := UpgradeITunesArtworkURL(raw); changed {
			out = append(out, CoverCandidate{
				Source: CoverSourceITunesUpgraded,
				URL:    upgraded,
			})
		}
		out = append(out, CoverCandidate{
			Source: CoverSourceITunesOriginal,
			URL:    raw,
		})
	}
	if mbid := strings.ToLower(strings.TrimSpace(item.MBID)); mbid != "" {
		out = append(out, CoverCandidate{
			Source: CoverSourceCAA,
			URL:    "https://coverartarchive.org/release/" + mbid + "/front-1200",
		})
	}
	if raw := strings.TrimSpace(item.DiscogsCoverURL); raw != "" {
		out = append(out, CoverCandidate{
			Source: CoverSourceDiscogs,
			URL:    raw,
		})
	}
	if strings.TrimSpace(item.CoverDataBase64) != "" {
		out = append(out, CoverCandidate{
			Source: CoverSourceInlineBase64,
			Inline: true,
		})
	}
	return out
}
