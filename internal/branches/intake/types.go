// Package intake defines pure domain contracts, input parsing, cover candidate
// prioritization, and preflight reconciliation rules for physical record intake
// (CD / Vinyl / SACD / Cassette, etc.). It never imports database/sql,
// internal/storage, internal/app, net/http, or os.
package intake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

// SchemaIntakeItemV1 is the canonical input schema identifier aligned with CrateScout.
const SchemaIntakeItemV1 = "intake_item/v1"

// Resolution specifies how a physical intake request resolves a detected conflict.
type Resolution string

const (
	ResolutionLinkSameWork          Resolution = "link_same_work"
	ResolutionAttachExistingRelease Resolution = "attach_existing_release"
	ResolutionAddCopy               Resolution = "add_copy"
	ResolutionNewWork               Resolution = "new_work"
)

func ValidResolution(r Resolution) bool {
	switch r {
	case ResolutionLinkSameWork, ResolutionAttachExistingRelease, ResolutionAddCopy, ResolutionNewWork:
		return true
	default:
		return false
	}
}

// ConflictKind classifies a preflight match against the local ledger or gallery.
type ConflictKind string

const (
	ConflictNone              ConflictKind = ""
	ConflictDuplicateEdition  ConflictKind = "duplicate_edition"
	ConflictExistingWorkMatch ConflictKind = "existing_work_match"
)

// PreviewStatus indicates whether an intake request can proceed directly to Commit.
type PreviewStatus string

const (
	StatusReady         PreviewStatus = "ready"
	StatusNeedsDecision PreviewStatus = "needs_decision"
)

// ArtistAction indicates how the artist will be handled on Commit (K5).
type ArtistAction string

const (
	ArtistReuseExact ArtistAction = "reuse_exact"
	ArtistCreateNew  ArtistAction = "create_new"
)

// CoverSource identifies a cover candidate tier.
type CoverSource string

const (
	CoverSourceITunesUpgraded CoverSource = "itunes_1200"
	CoverSourceITunesOriginal CoverSource = "itunes_original"
	CoverSourceCAA            CoverSource = "cover_art_archive"
	CoverSourceDiscogs        CoverSource = "discogs"
	CoverSourceInlineBase64   CoverSource = "inline_base64"
)

// RawJSONString accepts either a JSON string (already serialized JSON text) or
// an inline JSON object/array when unmarshaling, always preserving valid JSON text.
type RawJSONString string

func (r *RawJSONString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*r = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*r = RawJSONString(strings.TrimSpace(s))
		return nil
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return fmt.Errorf("invalid raw_evidence_json: %w", err)
	}
	*r = RawJSONString(compact.String())
	return nil
}

func (r RawJSONString) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(r))
}

// IntakeItem is the intake_item/v1 contract aligned with CrateScout ndjson.ts.
type IntakeItem struct {
	Schema string `json:"schema,omitempty"`

	// Release identity & provenance.
	Artist              string        `json:"artist"`
	Title               string        `json:"title"`
	ReleaseYear         *int          `json:"release_year,omitempty"`
	Label               string        `json:"label,omitempty"`
	CatalogNo           string        `json:"catalog_no,omitempty"`
	Barcode             string        `json:"barcode,omitempty"`
	Country             string        `json:"country,omitempty"`
	Format              string        `json:"format,omitempty"`
	ReleaseType         string        `json:"release_type,omitempty"`
	IsClassical         bool          `json:"is_classical,omitempty"`
	DiscogsReleaseID    int64         `json:"discogs_release_id,omitempty"`
	DiscogsMasterID     int64         `json:"discogs_master_id,omitempty"`
	MBID                string        `json:"mbid,omitempty"`
	RawEvidenceProvider string        `json:"raw_evidence_provider,omitempty"`
	RawEvidenceJSON     RawJSONString `json:"raw_evidence_json,omitempty"`

	// Personal collection attributes (all optional -> collection_items).
	AcquiredOn         string `json:"acquired_on,omitempty"`
	AcquisitionChannel string `json:"acquisition_channel,omitempty"`
	PriceCents         *int64 `json:"price_cents,omitempty"`
	Currency           string `json:"currency,omitempty"`
	Condition          string `json:"condition,omitempty"`
	ShelfLocation      string `json:"shelf_location,omitempty"`
	Notes              string `json:"notes,omitempty"`

	// Cover candidates.
	ITunesArtworkURL string `json:"itunes_artwork_url,omitempty"`
	DiscogsCoverURL  string `json:"discogs_cover_url,omitempty"`
	CoverDataBase64  string `json:"cover_data_base64,omitempty"`

	// Conflict & reconciliation decision.
	IdempotencyKey  string     `json:"idempotency_key,omitempty"`
	Resolution      Resolution `json:"resolution,omitempty"`
	TargetReleaseID string     `json:"target_release_id,omitempty"`
	TargetWorkID    string     `json:"target_work_id,omitempty"`

	// Optional enrichment & audit metadata.
	Enrich    bool   `json:"enrich,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// CoverCandidate represents one ordered cover acquisition attempt.
type CoverCandidate struct {
	Source CoverSource `json:"source"`
	URL    string      `json:"url,omitempty"`
	Inline bool        `json:"inline,omitempty"`
}

// ExistingArtistCandidate summarizes an exact-matching existing Core Artist.
type ExistingArtistCandidate struct {
	ID             string `json:"id"`
	CanonicalName  string `json:"canonical_name"`
	DisplayName    string `json:"display_name,omitempty"`
	Disambiguation string `json:"disambiguation,omitempty"`
}

// ExistingItemSummary summarizes one active CollectionItem attached to a Release.
type ExistingItemSummary struct {
	ItemID        string `json:"item_id"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	Condition     string `json:"condition,omitempty"`
	ShelfLocation string `json:"shelf_location,omitempty"`
	AcquiredOn    string `json:"acquired_on,omitempty"`
}

// ExistingReleaseSummary summarizes a matching Core Release with its media kinds and items.
type ExistingReleaseSummary struct {
	ReleaseID     string                `json:"release_id"`
	Title         string                `json:"title"`
	Format        string                `json:"format,omitempty"`
	Label         string                `json:"label,omitempty"`
	CatalogNumber string                `json:"catalog_number,omitempty"`
	Barcode       string                `json:"barcode,omitempty"`
	Country       string                `json:"country,omitempty"`
	ReleaseYear   *int                  `json:"release_year,omitempty"`
	Status        string                `json:"status"`
	WorkID        string                `json:"work_id,omitempty"`
	MatchReasons  []string              `json:"match_reasons"`
	MediaKinds    []string              `json:"media_kinds"`
	Items         []ExistingItemSummary `json:"items"`
}

// ExistingWorkSummary summarizes a matching gallery_works entry and its releases.
type ExistingWorkSummary struct {
	WorkID           string                   `json:"work_id"`
	Title            string                   `json:"title"`
	Kind             string                   `json:"kind"`
	ReleaseType      string                   `json:"release_type,omitempty"`
	FirstReleaseYear *int                     `json:"first_release_year,omitempty"`
	Releases         []ExistingReleaseSummary `json:"releases"`
}

// PreviewContext holds read-only local matches gathered by the app layer
// for pure preflight evaluation.
type PreviewContext struct {
	ExactArtists      []ExistingArtistCandidate
	DuplicateReleases []ExistingReleaseSummary
	WorkMatches       []ExistingWorkSummary
	SameTitleReleases []ExistingReleaseSummary
}

// PreviewDecision is the pure preflight reconciliation decision for one item.
type PreviewDecision struct {
	Status                PreviewStatus             `json:"status"`
	ArtistAction          ArtistAction              `json:"artist_action"`
	MatchedArtistID       string                    `json:"matched_artist_id,omitempty"`
	MatchedArtistName     string                    `json:"matched_artist_name,omitempty"`
	ReleaseStatus         core.ReleaseStatus        `json:"release_status"`
	ConflictKind          ConflictKind              `json:"conflict_kind,omitempty"`
	RecommendedResolution Resolution                `json:"recommended_resolution,omitempty"`
	EffectiveResolution   Resolution                `json:"effective_resolution,omitempty"`
	TargetReleaseID       string                    `json:"target_release_id,omitempty"`
	ProposedWorkID        string                    `json:"proposed_work_id,omitempty"`
	MatchedArtists        []ExistingArtistCandidate `json:"matched_artists"`
	MatchedReleases       []ExistingReleaseSummary  `json:"matched_releases"`
	MatchedWorks          []ExistingWorkSummary     `json:"matched_works"`
	CoverCandidates       []CoverCandidate          `json:"cover_candidates"`
	Warnings              []string                  `json:"warnings"`
}
