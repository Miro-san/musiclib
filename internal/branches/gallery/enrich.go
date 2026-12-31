package gallery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

// ArchiveTrack mirrors the JSON shape expected by PopTrackDTO /
// parseTracklistWithLyrics on gallery_release_profiles.tracklist_json.
type ArchiveTrack struct {
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	Title       string `json:"title"`
	Artist      string `json:"artist,omitempty"`
	Duration    string `json:"duration,omitempty"`
}

// EnrichedArchive holds normalized tracklist, credits, and source tag derived
// from a B4 external candidate (MusicBrainz or Discogs).
type EnrichedArchive struct {
	ArchiveSource string         `json:"archive_source"`
	Tracks        []ArchiveTrack `json:"tracks"`
	Credits       []CreditEntry  `json:"credits"`
	TracklistJSON string         `json:"tracklist_json"`
	CreditsJSON   string         `json:"credits_json"`
}

type creditAccumulator struct {
	roles []string
	seen  map[string]map[string]bool
	names map[string][]string
}

func newCreditAccumulator() *creditAccumulator {
	return &creditAccumulator{
		seen:  make(map[string]map[string]bool),
		names: make(map[string][]string),
	}
}

func (a *creditAccumulator) add(role, name string) {
	role = strings.TrimSpace(role)
	name = strings.TrimSpace(name)
	if role == "" || name == "" {
		return
	}
	if _, ok := a.seen[role]; !ok {
		a.roles = append(a.roles, role)
		a.seen[role] = make(map[string]bool)
	}
	if a.seen[role][name] {
		return
	}
	a.seen[role][name] = true
	a.names[role] = append(a.names[role], name)
}

func (a *creditAccumulator) build() []CreditEntry {
	out := make([]CreditEntry, 0, len(a.roles))
	for _, role := range a.roles {
		out = append(out, CreditEntry{
			Role:  role,
			Value: strings.Join(a.names[role], ", "),
		})
	}
	return out
}

func formatMBRole(rel lookup.ArtistRelation) string {
	role := strings.TrimSpace(rel.Role)
	if role == "" {
		return ""
	}
	attrs := make([]string, 0, len(rel.Attributes))
	for _, attr := range rel.Attributes {
		if a := strings.TrimSpace(attr); a != "" {
			attrs = append(attrs, a)
		}
	}
	if len(attrs) > 0 {
		return role + " (" + strings.Join(attrs, ", ") + ")"
	}
	return role
}

// EnrichFromMusicBrainzGraph converts a B4 MusicBrainz ReleaseGraph into
// gallery tracklist_json, credits_json, and archive_source.
func EnrichFromMusicBrainzGraph(g lookup.ReleaseGraph) (EnrichedArchive, error) {
	mbid := strings.TrimSpace(g.MBID)
	if mbid == "" {
		return EnrichedArchive{}, fmt.Errorf("%w: musicbrainz release MBID is empty", ErrInvalidGalleryInput)
	}

	tracks := make([]ArchiveTrack, 0, len(g.Tracks))
	creditsAcc := newCreditAccumulator()
	nextTrackByDisc := make(map[int]int)

	for _, t := range g.Tracks {
		disc := t.Disc
		if disc <= 0 {
			disc = 1
		}
		trackNum := t.Position
		if trackNum <= 0 {
			nextTrackByDisc[disc]++
			trackNum = nextTrackByDisc[disc]
		} else if trackNum > nextTrackByDisc[disc] {
			nextTrackByDisc[disc] = trackNum
		}

		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = strings.TrimSpace(t.Recording.Title)
		}
		tracks = append(tracks, ArchiveTrack{
			DiscNumber:  disc,
			TrackNumber: trackNum,
			Title:       title,
		})

		for _, rel := range t.Recording.Credits {
			creditsAcc.add(formatMBRole(rel), rel.Name)
		}
		for _, w := range t.Recording.Works {
			for _, rel := range w.Credits {
				creditsAcc.add(formatMBRole(rel), rel.Name)
			}
		}
	}

	return finalizeEnrichedArchive("musicbrainz:"+mbid, tracks, creditsAcc.build())
}

var (
	discogsHeadingDiscRe = regexp.MustCompile(`(?i)\b(?:cd|disc|disk)\s*0*([1-9][0-9]?)\b`)
	discogsExplicitRe    = regexp.MustCompile(`(?i)^(?:(?:cd|disc|disk|d)\s*0*([1-9][0-9]?)\s*[-._\s]\s*0*(\d{1,3})|0*([1-9][0-9]?)[-._]0*(\d{1,3}))$`)
	discogsVinylSideRe   = regexp.MustCompile(`^([A-Za-z])(\d+[A-Za-z]?)$`)
	discogsNumericRe     = regexp.MustCompile(`^0*(\d{1,3})$`)
)

// EnrichFromDiscogsRelease converts a B4 DiscogsRelease into gallery
// tracklist_json, credits_json, and archive_source.
func EnrichFromDiscogsRelease(r lookup.DiscogsRelease) (EnrichedArchive, error) {
	if r.ID <= 0 {
		return EnrichedArchive{}, fmt.Errorf("%w: discogs release ID must be positive", ErrInvalidGalleryInput)
	}

	tracks := make([]ArchiveTrack, 0, len(r.Tracks))
	creditsAcc := newCreditAccumulator()
	for _, c := range r.Credits {
		creditsAcc.add(c.Role, c.Name)
	}

	currentDisc := 1
	nextTrackByDisc := make(map[int]int)

	var visit func(items []lookup.DiscogsTrack)
	visit = func(items []lookup.DiscogsTrack) {
		for _, t := range items {
			if strings.EqualFold(strings.TrimSpace(t.Type), "heading") {
				if m := discogsHeadingDiscRe.FindStringSubmatch(t.Title); m != nil {
					if d, err := strconv.Atoi(m[1]); err == nil && d >= 1 && d <= 99 {
						currentDisc = d
					}
				}
				continue
			}
			for _, c := range t.Credits {
				creditsAcc.add(c.Role, c.Name)
			}
			if len(t.SubTracks) > 0 {
				visit(t.SubTracks)
				continue
			}

			disc, trackNum := resolveDiscogsPosition(t.Position, &currentDisc, nextTrackByDisc)
			tracks = append(tracks, ArchiveTrack{
				DiscNumber:  disc,
				TrackNumber: trackNum,
				Title:       strings.TrimSpace(t.Title),
				Duration:    strings.TrimSpace(t.Duration),
			})
		}
	}
	visit(r.Tracks)

	for _, comp := range r.Companies {
		creditsAcc.add(comp.Role, comp.Name)
	}

	return finalizeEnrichedArchive(fmt.Sprintf("discogs:%d", r.ID), tracks, creditsAcc.build())
}

func resolveDiscogsPosition(pos string, currentDisc *int, nextTrackByDisc map[int]int) (disc, track int) {
	p := strings.TrimSpace(pos)

	if m := discogsExplicitRe.FindStringSubmatch(p); m != nil {
		var dStr, tStr string
		if m[1] != "" {
			dStr, tStr = m[1], m[2]
		} else {
			dStr, tStr = m[3], m[4]
		}
		d, errD := strconv.Atoi(dStr)
		tr, errT := strconv.Atoi(tStr)
		if errD == nil && errT == nil && d >= 1 && tr >= 1 {
			*currentDisc = d
			if tr > nextTrackByDisc[d] {
				nextTrackByDisc[d] = tr
			}
			return d, tr
		}
	}

	if m := discogsVinylSideRe.FindStringSubmatch(p); m != nil {
		ch := strings.ToUpper(m[1])[0]
		sideIdx := int(ch - 'A')
		d := sideIdx/2 + 1
		*currentDisc = d
		nextTrackByDisc[d]++
		return d, nextTrackByDisc[d]
	}

	if m := discogsNumericRe.FindStringSubmatch(p); m != nil {
		if tr, err := strconv.Atoi(m[1]); err == nil && tr >= 1 {
			d := *currentDisc
			if tr > nextTrackByDisc[d] {
				nextTrackByDisc[d] = tr
			}
			return d, tr
		}
	}

	d := *currentDisc
	nextTrackByDisc[d]++
	return d, nextTrackByDisc[d]
}

func finalizeEnrichedArchive(source string, tracks []ArchiveTrack, credits []CreditEntry) (EnrichedArchive, error) {
	if tracks == nil {
		tracks = []ArchiveTrack{}
	}
	if credits == nil {
		credits = []CreditEntry{}
	}
	var tracklistJSON, creditsJSON string
	if len(tracks) > 0 {
		b, err := json.Marshal(tracks)
		if err != nil {
			return EnrichedArchive{}, fmt.Errorf("marshal tracklist json: %w", err)
		}
		tracklistJSON = string(b)
	}
	if len(credits) > 0 {
		b, err := json.Marshal(credits)
		if err != nil {
			return EnrichedArchive{}, fmt.Errorf("marshal credits json: %w", err)
		}
		creditsJSON = string(b)
	}
	return EnrichedArchive{
		ArchiveSource: source,
		Tracks:        tracks,
		Credits:       credits,
		TracklistJSON: tracklistJSON,
		CreditsJSON:   creditsJSON,
	}, nil
}
