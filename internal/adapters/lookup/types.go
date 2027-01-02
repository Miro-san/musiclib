// Package lookup performs strictly read-only external metadata queries
// (Apple, MusicBrainz and Discogs) with built-in rate
// limiting, backoff retries, and a standalone local file cache separate from
// the SQLite ledger. It never modifies audio files, never confirms releases,
// and never writes to the collection ledger (K1/K3/K5).
package lookup

import (
	"errors"
	"time"
)

// Provider constants identify read-only external metadata sources.
const (
	ProviderApple        = "apple"
	ProviderMusicBrainz  = "musicbrainz"
	ProviderDiscogs      = "discogs"
	ProviderLRCLIB       = "lrclib"
	ProviderOpenAICompat = "openai_compat"
)

// EnvCacheDir optionally overrides the standalone lookup cache directory.
const EnvCacheDir = "MUSICLIB_LOOKUP_CACHE_DIR"

// Match statuses returned on Result.Status.
const (
	StatusUnique    = "unique"
	StatusAmbiguous = "ambiguous"
	StatusNotFound  = "not_found"
)

// ErrOfflineOrUnavailable is returned whenever an enabled lookup cannot reach
// the remote provider (network down, DNS failure, timeout, HTTP 429/5xx after
// retries, or expired cache without network). Callers fail closed rather than
// silently degrading to offline manual entry (DECISIONS #20).
var ErrOfflineOrUnavailable = errors.New("lookup: external provider offline or unavailable")

// Query describes the local read-only clues sent to the external provider.
type Query struct {
	Album         string
	Artist        string
	TrackCount    int
	ITunesAlbumID string
	Country       string   // optional single storefront override when Countries is empty
	Countries     []string // default: ["cn", "tw", "us"]
}

// AlbumCandidate is one normalized album match from an external provider.
type AlbumCandidate struct {
	Provider       string `json:"provider"`
	CollectionID   int64  `json:"collection_id,omitempty"`
	MBID           string `json:"mbid,omitempty"`
	CollectionName string `json:"collection_name"`
	ArtistName     string `json:"artist_name"`
	ReleaseDate    string `json:"release_date,omitempty"`
	ReleaseYear    int    `json:"release_year,omitempty"`
	TrackCount     int    `json:"track_count"`
	Country        string `json:"country,omitempty"`
	CollectionURL  string `json:"collection_url,omitempty"`
	ArtworkURL     string `json:"artwork_url,omitempty"`
}

// Result summarizes an external album lookup.
type Result struct {
	Provider      string           `json:"provider"`
	Status        string           `json:"status"` // unique | ambiguous | not_found
	Best          *AlbumCandidate  `json:"best,omitempty"`
	Candidates    []AlbumCandidate `json:"candidates,omitempty"`
	FetchedAt     time.Time        `json:"fetched_at"`
	FromCache     bool             `json:"from_cache"`
	PayloadSHA256 string           `json:"payload_sha256,omitempty"`
	EvidenceJSON  string           `json:"evidence_json,omitempty"`
}
