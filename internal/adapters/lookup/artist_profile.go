package lookup

import "context"

// ArtistProfileCandidate represents optional read-only editorial bio and hero
// image evidence fetched from an external provider. It is an extension seam
// only; no unstable scraper is wired by default.
type ArtistProfileCandidate struct {
	Provider     string   `json:"provider"`
	BioShort     string   `json:"bio_short,omitempty"`
	HeroImageURL string   `json:"hero_image_url,omitempty"`
	Evidence     Evidence `json:"evidence"`
}

// ArtistProfileSource defines the read-only B4 adapter seam for fetching
// artist biographies and hero image candidates in the future.
type ArtistProfileSource interface {
	FetchArtistProfile(ctx context.Context, artistMBID string, name string) (ArtistProfileCandidate, error)
}
