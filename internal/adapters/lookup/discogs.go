package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Use the same conservative budget with or without authentication.
var discogsLimit = &rateLimiter{minInterval: 3 * time.Second}

type DiscogsClient struct{ *sourceClient }

// NewDiscogsClient accepts an optional personal token. Search may require auth.
func NewDiscogsClient(o Options, token string) (*DiscogsClient, error) {
	// Keep the freshness window short for any downstream display.
	if o.CacheTTL <= 0 || o.CacheTTL > 6*time.Hour {
		o.CacheTTL = 6 * time.Hour
	}
	c, err := newSource(o, ProviderDiscogs, "https://api.discogs.com", discogsLimit)
	if err != nil {
		return nil, err
	}
	c.token = strings.TrimSpace(token)
	if c.token != "" && !strings.HasPrefix(c.baseURL, "https://") {
		return nil, fmt.Errorf("lookup: Discogs token requires HTTPS")
	}
	return &DiscogsClient{c}, nil
}

type DiscogsQuery struct {
	Barcode       string
	CatNo, Label  string
	Artist, Title string
	Page          int // one-based, zero selects the first page
}

func (q DiscogsQuery) params() (url.Values, error) {
	barcode := strings.TrimSpace(q.Barcode)
	catno, label := strings.TrimSpace(q.CatNo), strings.TrimSpace(q.Label)
	artist, title := strings.TrimSpace(q.Artist), strings.TrimSpace(q.Title)
	if q.Page < 0 {
		return nil, fmt.Errorf("lookup: invalid page")
	}
	v := url.Values{"type": {"release"}, "page": {strconv.Itoa(max(1, q.Page))}, "per_page": {"100"}}
	switch {
	case barcode != "" && catno == "" && label == "" && artist == "" && title == "":
		v.Set("barcode", barcode)
	case catno != "" && label != "" && barcode == "" && artist == "" && title == "":
		v.Set("catno", catno)
		v.Set("label", label)
	case artist != "" && title != "" && barcode == "" && catno == "" && label == "":
		v.Set("artist", artist)
		v.Set("release_title", title)
	default:
		return nil, fmt.Errorf("lookup: supply exactly one of barcode, catno + label, artist + title")
	}
	return v, nil
}

type DiscogsCandidate struct {
	ID       int64    `json:"id"`
	MasterID int64    `json:"master_id,omitempty"`
	Type     string   `json:"type"`
	Title    string   `json:"title"`
	Country  string   `json:"country"`
	Year     string   `json:"year"`
	Labels   []string `json:"label"`
	CatNo    string   `json:"catno"`
	Barcodes []string `json:"barcode"`
	Formats  []string `json:"format"`
	CoverURL string   `json:"cover_image"`
}
type DiscogsPage struct {
	Candidates []DiscogsCandidate `json:"candidates"`
	Page       int                `json:"page"`
	Pages      int                `json:"pages"`
	Evidence   Evidence           `json:"evidence"`
}

// SearchReleases returns one page in provider order. Keep distinct release IDs,
// even for the same barcode or master. A caller can request the next page.
func (c *DiscogsClient) SearchReleases(ctx context.Context, q DiscogsQuery) (DiscogsPage, error) {
	v, err := q.params()
	if err != nil {
		return DiscogsPage{}, err
	}
	var out DiscogsPage
	ev, err := c.fetch(ctx, c.baseURL+"/database/search?"+v.Encode(), func(raw []byte) error {
		var p struct {
			Pagination struct {
				Page  int
				Pages *int
			}
			Results []DiscogsCandidate
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if p.Pagination.Page != max(1, q.Page) || p.Pagination.Pages == nil || *p.Pagination.Pages < 0 || p.Results == nil {
			return fmt.Errorf("invalid search page")
		}
		out.Page, out.Pages = p.Pagination.Page, *p.Pagination.Pages
		for _, r := range p.Results {
			if r.Type != "release" || !physicalFormat(r.Formats) {
				continue
			}
			if r.ID <= 0 || r.Title == "" {
				return fmt.Errorf("invalid release candidate")
			}
			out.Candidates = append(out.Candidates, r)
		}
		return nil
	})
	if err != nil {
		return DiscogsPage{}, err
	}
	out.Evidence = ev
	return out, nil
}

// The format array also contains descriptions such as "Album". Only accept
// explicit physical media. A vinyl + download bundle still qualifies.
func physicalFormat(formats []string) bool {
	for _, f := range formats {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case "vinyl", "cd", "cdr", "cdv", "sacd", "hybrid sacd", "hdcd", "dvda", "dvd", "bluray", "blu-ray", "cassette", "shellac", "acetate", "flexi-disc", "reel-to-reel", "minidisc", "dat", "8-track cartridge", "lathe cut":
			return true
		}
	}
	return false
}

type DiscogsLabel struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	CatNo string `json:"catno"`
}
type DiscogsFormat struct {
	Name         string   `json:"name"`
	Quantity     string   `json:"qty"`
	Descriptions []string `json:"descriptions"`
	Text         string   `json:"text"`
}
type DiscogsCredit struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Tracks string `json:"tracks"`
}
type DiscogsTrack struct {
	Position  string          `json:"position"`
	Type      string          `json:"type_"`
	Title     string          `json:"title"`
	Duration  string          `json:"duration"`
	Credits   []DiscogsCredit `json:"extraartists"`
	SubTracks []DiscogsTrack  `json:"sub_tracks"`
}
type DiscogsCompany struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"entity_type_name"`
}
type DiscogsIdentifier struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Value       string `json:"value"`
}
type DiscogsRelease struct {
	ID              int64               `json:"id"`
	MasterID        int64               `json:"master_id,omitempty"`
	Title           string              `json:"title"`
	Artists         []DiscogsCredit     `json:"artists"`
	Labels          []DiscogsLabel      `json:"labels"`
	Country         string              `json:"country"` // Market, not necessarily the pressing country.
	Year            int                 `json:"year"`
	Formats         []DiscogsFormat     `json:"formats"`
	Tracks          []DiscogsTrack      `json:"tracklist"`
	Credits         []DiscogsCredit     `json:"extraartists"`
	Notes           string              `json:"notes"`
	Identifiers     []DiscogsIdentifier `json:"identifiers"`
	Companies       []DiscogsCompany    `json:"companies"`
	PressingCountry string              `json:"pressing_country,omitempty"`
	CoverURL        string              `json:"cover_url,omitempty"`
	Evidence        Evidence            `json:"evidence"`
}

// GetRelease fetches the edition, never a master, image or audio resource.
func (c *DiscogsClient) GetRelease(ctx context.Context, id int64) (DiscogsRelease, error) {
	if id <= 0 {
		return DiscogsRelease{}, fmt.Errorf("lookup: invalid Discogs release ID")
	}
	var wire struct {
		DiscogsRelease
		Images []struct{ Type, URI string }
	}
	ev, err := c.fetch(ctx, c.baseURL+"/releases/"+strconv.FormatInt(id, 10), func(raw []byte) error {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		if wire.ID != id || wire.Title == "" || wire.Tracks == nil {
			return fmt.Errorf("incomplete or mismatched release")
		}
		return nil
	})
	if err != nil {
		return DiscogsRelease{}, err
	}
	out := wire.DiscogsRelease
	out.Evidence = ev
	out.CoverURL = ""
	for _, img := range wire.Images {
		if img.URI == "" {
			continue
		}
		if out.CoverURL == "" || img.Type == "primary" {
			out.CoverURL = img.URI
		}
		if img.Type == "primary" {
			break
		}
	}
	// Do not guess from the label, market, free-text notes or plant name.
	out.PressingCountry = ""
	for _, ident := range out.Identifiers {
		if !strings.EqualFold(ident.Type, "Other") || !strings.EqualFold(strings.TrimSpace(ident.Description), "Pressing Country") {
			continue
		}
		country := strings.TrimSpace(ident.Value)
		if out.PressingCountry != "" && !strings.EqualFold(out.PressingCountry, country) {
			out.PressingCountry = ""
			break
		}
		out.PressingCountry = country
	}
	return out, nil
}
