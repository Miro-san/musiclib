package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type StudioAlbum struct {
	MBID             string `json:"id"`
	Title            string `json:"title"`
	FirstReleaseDate string `json:"first-release-date"` // May have year or month precision.
}

type StudioDiscography struct {
	Albums   []StudioAlbum `json:"albums"`
	Evidence []Evidence    `json:"evidence"`
}

var mbidPattern = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type groupPage struct {
	Count  *int `json:"release-group-count"`
	Offset *int `json:"release-group-offset"`
	Groups []struct {
		StudioAlbum
		Primary   string   `json:"primary-type"`
		Secondary []string `json:"secondary-types"`
	} `json:"release-groups"`
}

// GetArtistStudioDiscography browses release groups, never individual editions.
// Be conservative: a secondary type (including a remix or DJ mix) is not a plain album.
func (c *MusicBrainzClient) GetArtistStudioDiscography(ctx context.Context, artistMBID string) (StudioDiscography, error) {
	if !mbidPattern.MatchString(artistMBID) {
		return StudioDiscography{}, fmt.Errorf("lookup: invalid artist MBID")
	}
	var out StudioDiscography
	seen := make(map[string]bool)
	for offset, total := 0, -1; ; {
		q := url.Values{"artist": {artistMBID}, "type": {"album"}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}, "fmt": {"json"}}
		var page groupPage
		ev, err := c.fetch(ctx, c.baseURL+"/ws/2/release-group?"+q.Encode(), func(raw []byte) error {
			if err := json.Unmarshal(raw, &page); err != nil {
				return err
			}
			if page.Count == nil || page.Offset == nil || *page.Offset != offset || page.Groups == nil ||
				*page.Count < offset+len(page.Groups) || (offset < *page.Count && len(page.Groups) == 0) ||
				(total >= 0 && *page.Count != total) {
				return fmt.Errorf("inconsistent release group page at %d", offset)
			}
			for _, g := range page.Groups {
				if g.MBID == "" || g.Title == "" {
					return fmt.Errorf("incomplete release group")
				}
			}
			return nil
		})
		if err != nil {
			return StudioDiscography{}, err
		}
		out.Evidence = append(out.Evidence, ev)
		for _, g := range page.Groups {
			if g.Primary == "Album" && g.Secondary != nil && len(g.Secondary) == 0 && !seen[g.MBID] {
				seen[g.MBID] = true
				out.Albums = append(out.Albums, g.StudioAlbum)
			}
		}
		total = *page.Count
		offset += len(page.Groups)
		if offset == total {
			return out, nil
		}
	}
}

type ArtistCredit struct {
	MBID string `json:"mbid"`
	Name string `json:"name"`
}

type ArtistCandidate struct {
	MBID           string   `json:"mbid"`
	Name           string   `json:"name"`
	SortName       string   `json:"sort_name,omitempty"`
	Disambiguation string   `json:"disambiguation,omitempty"`
	Score          int      `json:"score"`
	Aliases        []string `json:"aliases,omitempty"`
}

type ReleaseGraph struct {
	MBID     string         `json:"mbid"`
	Title    string         `json:"title"`
	Date     string         `json:"date,omitempty"`
	Artists  []ArtistCredit `json:"artists,omitempty"`
	Tracks   []GraphTrack   `json:"tracks"`
	Evidence Evidence       `json:"evidence"`
}
type GraphTrack struct {
	Disc      int       `json:"disc"`
	Position  int       `json:"position"`
	Number    string    `json:"number"`
	MBID      string    `json:"mbid"`
	Title     string    `json:"title"`
	Recording Recording `json:"recording"`
}
type Recording struct {
	MBID          string           `json:"mbid"`
	Title         string           `json:"title"`
	RecordingYear int              `json:"recording_year,omitempty"`
	Credits       []ArtistRelation `json:"credits,omitempty"`
	Works         []Work           `json:"works,omitempty"`
}
type ArtistRelation struct {
	MBID       string   `json:"mbid"`
	Name       string   `json:"name"`
	Role       string   `json:"role"`
	Attributes []string `json:"attributes,omitempty"`
}
type Work struct {
	MBID       string           `json:"mbid"`
	Title      string           `json:"title"`
	Credits    []ArtistRelation `json:"credits,omitempty"`
	Catalogues []Catalogue      `json:"catalogues,omitempty"`
}
type Catalogue struct {
	System string `json:"catalogue_system"`
	Number string `json:"catalogue_number"`
	Source string `json:"source"`
}

type mbRelation struct {
	Target           string `json:"target-type"`
	Type, Begin, End string
	Attributes       []string
	Values           map[string]string `json:"attribute-values"`
	Artist           struct{ ID, Name string }
	Series           struct{ Type, Name string }
	Work             *struct {
		ID, Title string
		Relations []mbRelation
	}
}
type mbRelease struct {
	ID, Title, Date string
	ArtistCredit    []struct {
		Name   string `json:"name"`
		Artist struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"artist"`
	} `json:"artist-credit"`
	Media []struct {
		Position   int
		TrackCount *int `json:"track-count"`
		Tracks     []struct {
			Position          int
			Number, ID, Title string
			Recording         struct {
				ID, Title string
				Relations []mbRelation
			}
		}
	}
}

// GetReleaseGraph requests both levels together. No per-track HTTP fan-out.
func (c *MusicBrainzClient) GetReleaseGraph(ctx context.Context, releaseMBID string) (ReleaseGraph, error) {
	if !mbidPattern.MatchString(releaseMBID) {
		return ReleaseGraph{}, fmt.Errorf("lookup: invalid release MBID")
	}
	const inc = "recordings+artist-credits+recording-level-rels+work-rels+work-level-rels+artist-rels+series-rels"
	var g ReleaseGraph
	ev, err := c.fetch(ctx, c.baseURL+"/ws/2/release/"+releaseMBID+"?fmt=json&inc="+inc, func(raw []byte) error {
		var r mbRelease
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		if !strings.EqualFold(r.ID, releaseMBID) || r.Title == "" || len(r.Media) == 0 {
			return fmt.Errorf("missing or mismatched release")
		}
		g.MBID, g.Title, g.Date = r.ID, r.Title, r.Date
		for _, ac := range r.ArtistCredit {
			name := strings.TrimSpace(ac.Name)
			if name == "" {
				name = strings.TrimSpace(ac.Artist.Name)
			}
			if ac.Artist.ID != "" || name != "" {
				g.Artists = append(g.Artists, ArtistCredit{
					MBID: strings.TrimSpace(ac.Artist.ID),
					Name: name,
				})
			}
		}
		for _, m := range r.Media {
			if m.Tracks == nil || (m.TrackCount != nil && *m.TrackCount != len(m.Tracks)) {
				return fmt.Errorf("incomplete track list on medium %d", m.Position)
			}
			for _, t := range m.Tracks {
				if t.Recording.ID == "" {
					return fmt.Errorf("missing recording on track %s", t.Number)
				}
				rec := Recording{MBID: t.Recording.ID, Title: t.Recording.Title, Credits: mbCredits(t.Recording.Relations)}
				years := map[int]bool{}
				for _, rel := range t.Recording.Relations {
					if rel.Target != "work" || rel.Type != "performance" || rel.Work == nil {
						continue
					}
					w := rel.Work
					rec.Works = append(rec.Works, Work{MBID: w.ID, Title: w.Title, Credits: mbCredits(w.Relations), Catalogues: catalogues(w.Title, w.Relations)})
					// Only performance dates count. A reissue may be decades later.
					for _, date := range []string{rel.Begin, rel.End} {
						if len(date) >= 4 {
							if y, err := strconv.Atoi(date[:4]); err == nil && y > 0 {
								years[y] = true
							}
						}
					}
				}
				if len(years) == 1 {
					for y := range years {
						rec.RecordingYear = y
					}
				}
				g.Tracks = append(g.Tracks, GraphTrack{Disc: m.Position, Position: t.Position, Number: t.Number, MBID: t.ID, Title: t.Title, Recording: rec})
			}
		}
		return nil
	})
	if err != nil {
		return ReleaseGraph{}, err
	}
	g.Evidence = ev
	return g, nil
}

func mbCredits(rels []mbRelation) []ArtistRelation {
	var credits []ArtistRelation
	for _, r := range rels {
		if r.Target == "artist" {
			credits = append(credits, ArtistRelation{MBID: r.Artist.ID, Name: r.Artist.Name, Role: r.Type, Attributes: r.Attributes})
		}
	}
	return credits
}

var cataloguePattern = regexp.MustCompile(`(?i)\b(BWV|Op\.?|K\.|KV)\s*([0-9]+[a-z]?(?:[./-][0-9]+[a-z]?)*)\b`)

func catalogues(title string, rels []mbRelation) []Catalogue {
	var out []Catalogue
	for _, r := range rels {
		number := strings.TrimSpace(r.Values["number"])
		if r.Target != "series" || r.Series.Type != "Catalogue" || number == "" {
			continue
		}
		item := Catalogue{System: r.Series.Name, Number: number, Source: "series"}
		if m := cataloguePattern.FindStringSubmatch(number); m != nil && m[0] == number {
			item.System, item.Number = canonicalSystem(m[1]), m[2]
		}
		out = append(out, item)
	}
	// A title is a weaker clue. Never let it overwrite an explicit catalogue.
	if len(out) == 0 {
		for _, m := range cataloguePattern.FindAllStringSubmatch(title, -1) {
			out = append(out, Catalogue{System: canonicalSystem(m[1]), Number: m[2], Source: "title"})
		}
	}
	return out
}
func canonicalSystem(s string) string {
	switch strings.ToLower(s) {
	case "op", "op.":
		return "Op."
	case "k.", "kv":
		return "K."
	default:
		return "BWV"
	}
}

type mbArtistSearchResponse struct {
	Artists []struct {
		ID             string `json:"id"`
		Name           string `json:"name"`
		SortName       string `json:"sort-name"`
		Disambiguation string `json:"disambiguation"`
		Score          int    `json:"score"`
		Aliases        []struct {
			Name string `json:"name"`
		} `json:"aliases"`
	} `json:"artists"`
}

// SearchArtists queries MusicBrainz artists read-only through the shared rate
// limiter and 7-day file cache. Callers must apply conservative matching rules
// and never auto-merge ambiguous same-name artists.
func (c *MusicBrainzClient) SearchArtists(ctx context.Context, name string) ([]ArtistCandidate, Evidence, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, Evidence{Provider: ProviderMusicBrainz, FetchedAt: c.now().UTC()}, nil
	}
	lucene := `artist:"` + escapeLucenePhrase(trimmed) + `"`
	endpoint := c.baseURL + "/ws/2/artist/?query=" + url.QueryEscape(lucene) + "&fmt=json&limit=10"
	var out []ArtistCandidate
	ev, err := c.fetch(ctx, endpoint, func(raw []byte) error {
		var parsed mbArtistSearchResponse
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return err
		}
		if parsed.Artists == nil {
			return fmt.Errorf("missing artists")
		}
		out = make([]ArtistCandidate, 0, len(parsed.Artists))
		for _, a := range parsed.Artists {
			if strings.TrimSpace(a.ID) == "" || strings.TrimSpace(a.Name) == "" {
				continue
			}
			var aliases []string
			for _, al := range a.Aliases {
				if an := strings.TrimSpace(al.Name); an != "" {
					aliases = append(aliases, an)
				}
			}
			out = append(out, ArtistCandidate{
				MBID:           strings.TrimSpace(a.ID),
				Name:           strings.TrimSpace(a.Name),
				SortName:       strings.TrimSpace(a.SortName),
				Disambiguation: strings.TrimSpace(a.Disambiguation),
				Score:          a.Score,
				Aliases:        aliases,
			})
		}
		return nil
	})
	if err != nil {
		return nil, Evidence{}, err
	}
	return out, ev, nil
}
