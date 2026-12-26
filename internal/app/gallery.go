package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"example.com/musiclib/internal/storage"
)

// Gallery read-only presentation service (readmodel → task-shaped DTOs).
// It never writes: all queries go through storage.ReadModel, which is opened
// read-only (mode=ro&immutable=1). Counts are computed here/in storage and are
// the single source for the UI; the frontend never recomputes business rules.

var (
	// ErrGalleryInvalidArgument marks malformed gallery input (bad kind,
	// pagination out of range or an id outside the allowed charset).
	ErrGalleryInvalidArgument = errors.New("gallery: invalid argument")
	// ErrGalleryNotFound marks a collection item id that does not exist.
	ErrGalleryNotFound = errors.New("gallery: not found")
)

const (
	// GalleryDefaultPageSize / GalleryMaxPageSize bound list pagination.
	GalleryDefaultPageSize = 20
	GalleryMaxPageSize     = 100

	// pendingReleaseStatus is displayed read-only as the “待确认” badge; the
	// gallery has no route or button that changes it.
	pendingReleaseStatus = "pending_confirmation"
)

var galleryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// GalleryService exposes the read-only collection queries used by the Gallery
// HTTP API and future clients (PWA/mobile). It wraps a storage.ReadModel.
type GalleryService struct {
	rm *storage.ReadModel
}

// NewGalleryService builds the read-only gallery service.
func NewGalleryService(rm *storage.ReadModel) *GalleryService {
	return &GalleryService{rm: rm}
}

// GalleryCover is the deterministic placeholder cover descriptor (no image
// files, no network requests; clients derive the gradient from stable ids).
type GalleryCover struct {
	Placeholder bool `json:"placeholder"`
}

// GalleryReleaseSummary is the list-level release projection.
type GalleryReleaseSummary struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	ReleaseYear         *int     `json:"release_year"`
	YearPrecision       string   `json:"year_precision"`
	Status              string   `json:"status"`
	ArtistCreditedNames []string `json:"artist_credited_names"`
}

// GalleryReleaseDetail adds release fact fields shown on the detail page.
type GalleryReleaseDetail struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	ReleaseYear         *int     `json:"release_year"`
	YearPrecision       string   `json:"year_precision"`
	Status              string   `json:"status"`
	Label               *string  `json:"label"`
	CatalogNumber       *string  `json:"catalog_number"`
	Barcode             *string  `json:"barcode"`
	Country             *string  `json:"country"`
	Format              *string  `json:"format"`
	ArtistCreditedNames []string `json:"artist_credited_names"`
}

// GalleryItemSummary is one card in the collection list.
type GalleryItemSummary struct {
	CollectionItemID   string                `json:"collection_item_id"`
	Kind               string                `json:"kind"`
	AcquisitionChannel *string               `json:"acquisition_channel"`
	AcquiredOn         *string               `json:"acquired_on"`
	CreatedAt          string                `json:"created_at"`
	Release            GalleryReleaseSummary `json:"release"`
	Cover              GalleryCover          `json:"cover"`
}

// GalleryPageInfo describes list pagination.
type GalleryPageInfo struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

// GalleryCounts holds collection counters by kind.
type GalleryCounts struct {
	Physical int `json:"physical"`
	Digital  int `json:"digital"`
	Total    int `json:"total"`
}

// GalleryListResult is the GET /api/v1/collection response body.
type GalleryListResult struct {
	Items  []GalleryItemSummary `json:"items"`
	Page   GalleryPageInfo      `json:"page"`
	Counts GalleryCounts        `json:"counts"`
}

// GalleryAuditSummary is the newest claim-decision summary (never the raw
// evidence JSON or paths).
type GalleryAuditSummary struct {
	ReleaseResolution      string `json:"release_resolution"`
	EditionEvidenceLevel   string `json:"edition_evidence_level"`
	DecidedAt              string `json:"decided_at"`
	YearMismatchOverridden bool   `json:"year_mismatch_overridden"`
}

// GalleryReleaseCounts counts owned items of one release by kind.
type GalleryReleaseCounts struct {
	Physical int `json:"physical"`
	Digital  int `json:"digital"`
}

// GalleryItemDetail is the GET /api/v1/collection/{id} response body.
type GalleryItemDetail struct {
	CollectionItemID   string               `json:"collection_item_id"`
	Kind               string               `json:"kind"`
	AcquisitionChannel *string              `json:"acquisition_channel"`
	AcquiredOn         *string              `json:"acquired_on"`
	PriceCents         *int64               `json:"price_cents"`
	Currency           *string              `json:"currency"`
	Condition          *string              `json:"condition"`
	ShelfLocation      *string              `json:"shelf_location"`
	Notes              *string              `json:"notes"`
	CreatedAt          string               `json:"created_at"`
	UpdatedAt          string               `json:"updated_at"`
	Release            GalleryReleaseDetail `json:"release"`
	ReleaseCounts      GalleryReleaseCounts `json:"release_counts"`
	AuditSummary       *GalleryAuditSummary `json:"audit_summary,omitempty"`
	Cover              GalleryCover         `json:"cover"`
}

// GalleryStatsItems counts owned items by kind.
type GalleryStatsItems struct {
	Physical int `json:"physical"`
	Digital  int `json:"digital"`
	Total    int `json:"total"`
}

// GalleryStatsReleases counts releases and pending-confirmation releases.
type GalleryStatsReleases struct {
	Total               int `json:"total"`
	PendingConfirmation int `json:"pending_confirmation"`
}

// GalleryStatsArtists counts artists.
type GalleryStatsArtists struct {
	Total int `json:"total"`
}

// GalleryStats is the GET /api/v1/stats response body.
type GalleryStats struct {
	Items    GalleryStatsItems    `json:"items"`
	Releases GalleryStatsReleases `json:"releases"`
	Artists  GalleryStatsArtists  `json:"artists"`
}

// GalleryHealth is the GET /api/v1/health response body.
type GalleryHealth struct {
	Status        string `json:"status"`
	SchemaVersion int    `json:"schema_version"`
	ReadOnly      bool   `json:"read_only"`
}

// ListCollectionParams are the validated list inputs.
type ListCollectionParams struct {
	Kind     string
	Page     int
	PageSize int
}

func validateListParams(p ListCollectionParams) error {
	switch p.Kind {
	case "", "physical", "digital":
	default:
		return fmt.Errorf("%w: kind 只支持 physical / digital（或省略）", ErrGalleryInvalidArgument)
	}
	if p.Page < 1 {
		return fmt.Errorf("%w: page 必须 >= 1", ErrGalleryInvalidArgument)
	}
	if p.PageSize < 1 || p.PageSize > GalleryMaxPageSize {
		return fmt.Errorf("%w: page_size 必须在 1..%d 之间", ErrGalleryInvalidArgument, GalleryMaxPageSize)
	}
	return nil
}

// ValidateGalleryID reports whether id is a well-formed collection item id.
func ValidateGalleryID(id string) error {
	if !galleryIDPattern.MatchString(id) {
		return fmt.Errorf("%w: collection_item_id 格式非法", ErrGalleryInvalidArgument)
	}
	return nil
}

func pendingBadge(status string) string { return status }

// ListCollection returns one page of collection cards, page info and counts.
func (s *GalleryService) ListCollection(ctx context.Context, p ListCollectionParams) (GalleryListResult, error) {
	if err := validateListParams(p); err != nil {
		return GalleryListResult{}, err
	}
	offset := (p.Page - 1) * p.PageSize
	rows, total, err := s.rm.ListCollectionItems(ctx, p.Kind, p.PageSize, offset)
	if err != nil {
		return GalleryListResult{}, err
	}
	releaseIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		releaseIDs = append(releaseIDs, r.ReleaseID)
	}
	names, err := s.rm.ArtistNamesForReleases(ctx, releaseIDs)
	if err != nil {
		return GalleryListResult{}, err
	}
	stats, err := s.rm.Stats(ctx)
	if err != nil {
		return GalleryListResult{}, err
	}
	items := make([]GalleryItemSummary, 0, len(rows))
	for _, r := range rows {
		artists := names[r.ReleaseID]
		if artists == nil {
			artists = []string{}
		}
		items = append(items, GalleryItemSummary{
			CollectionItemID:   r.CollectionItemID,
			Kind:               r.Kind,
			AcquisitionChannel: r.AcquisitionChannel,
			AcquiredOn:         r.AcquiredOn,
			CreatedAt:          r.CreatedAt,
			Release: GalleryReleaseSummary{
				ID:                  r.ReleaseID,
				Title:               r.ReleaseTitle,
				ReleaseYear:         r.ReleaseYear,
				YearPrecision:       r.YearPrecision,
				Status:              pendingBadge(r.ReleaseStatus),
				ArtistCreditedNames: artists,
			},
			Cover: GalleryCover{Placeholder: true},
		})
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + p.PageSize - 1) / p.PageSize
	}
	return GalleryListResult{
		Items: items,
		Page: GalleryPageInfo{
			Number:     p.Page,
			Size:       p.PageSize,
			TotalItems: total,
			TotalPages: totalPages,
		},
		Counts: GalleryCounts{
			Physical: stats.ItemsPhysical,
			Digital:  stats.ItemsDigital,
			Total:    stats.ItemsPhysical + stats.ItemsDigital,
		},
	}, nil
}

// GetItem returns the read-only detail view for one collection item.
func (s *GalleryService) GetItem(ctx context.Context, id string) (GalleryItemDetail, error) {
	if err := ValidateGalleryID(id); err != nil {
		return GalleryItemDetail{}, err
	}
	row, artists, found, err := s.rm.GetCollectionItem(ctx, id)
	if err != nil {
		return GalleryItemDetail{}, err
	}
	if !found {
		return GalleryItemDetail{}, fmt.Errorf("%w: 找不到收藏项 %s", ErrGalleryNotFound, id)
	}
	if artists == nil {
		artists = []string{}
	}
	kindCounts, err := s.rm.ReleaseKindCounts(ctx, row.ReleaseID)
	if err != nil {
		return GalleryItemDetail{}, err
	}
	detail := GalleryItemDetail{
		CollectionItemID:   row.CollectionItemID,
		Kind:               row.Kind,
		AcquisitionChannel: row.AcquisitionChannel,
		AcquiredOn:         row.AcquiredOn,
		PriceCents:         row.PriceCents,
		Currency:           row.Currency,
		Condition:          row.Condition,
		ShelfLocation:      row.ShelfLocation,
		Notes:              row.Notes,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
		Release: GalleryReleaseDetail{
			ID:                  row.ReleaseID,
			Title:               row.ReleaseTitle,
			ReleaseYear:         row.ReleaseYear,
			YearPrecision:       row.YearPrecision,
			Status:              pendingBadge(row.ReleaseStatus),
			Label:               row.ReleaseLabel,
			CatalogNumber:       row.CatalogNumber,
			Barcode:             row.Barcode,
			Country:             row.Country,
			Format:              row.Format,
			ArtistCreditedNames: artists,
		},
		ReleaseCounts: GalleryReleaseCounts{
			Physical: kindCounts["physical"],
			Digital:  kindCounts["digital"],
		},
		Cover: GalleryCover{Placeholder: true},
	}
	audit, ok, err := s.rm.LatestClaimAudit(ctx, id)
	if err != nil {
		return GalleryItemDetail{}, err
	}
	if ok {
		detail.AuditSummary = &GalleryAuditSummary{
			ReleaseResolution:      audit.ReleaseResolution,
			EditionEvidenceLevel:   audit.EditionEvidenceLevel,
			DecidedAt:              audit.DecidedAt,
			YearMismatchOverridden: audit.YearMismatchOverridden,
		}
	}
	return detail, nil
}

// Stats returns the aggregate counters.
func (s *GalleryService) Stats(ctx context.Context) (GalleryStats, error) {
	st, err := s.rm.Stats(ctx)
	if err != nil {
		return GalleryStats{}, err
	}
	return GalleryStats{
		Items: GalleryStatsItems{
			Physical: st.ItemsPhysical,
			Digital:  st.ItemsDigital,
			Total:    st.ItemsPhysical + st.ItemsDigital,
		},
		Releases: GalleryStatsReleases{
			Total:               st.ReleasesTotal,
			PendingConfirmation: st.ReleasesPending,
		},
		Artists: GalleryStatsArtists{Total: st.ArtistsTotal},
	}, nil
}

// Health returns service status, the actual schema version and read_only=true.
func (s *GalleryService) Health(ctx context.Context) (GalleryHealth, error) {
	v, err := s.rm.SchemaVersion(ctx)
	if err != nil {
		return GalleryHealth{}, err
	}
	return GalleryHealth{Status: "ok", SchemaVersion: v, ReadOnly: true}, nil
}
