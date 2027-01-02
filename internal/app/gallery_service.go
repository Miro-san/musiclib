package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// GalleryService orchestrates MusicLib's Pop Gallery read models and
// opt-in lightweight gallery state writes across LedgerService, AssetService,
// and storage.GalleryStore. Reads always use readStore (query-only pool in
// serve); writes go exclusively through writeStore (dedicated single-conn pool
// when --gallery-state is enabled). It never writes to Core ledger tables.
type GalleryService struct {
	ledger     *LedgerService
	assets     *AssetService
	readStore  *storage.GalleryStore
	writeStore *storage.GalleryStore
	now        func() time.Time
}

// NewGalleryService builds a GalleryService backed by an open schema >= v5 DB
// for both reads and writes (convenience constructor for tests and CLI).
func NewGalleryService(db *sql.DB, ledger *LedgerService, assets *AssetService) *GalleryService {
	return NewGalleryServiceWithWriter(db, db, ledger, assets)
}

// NewGalleryServiceWithWriter builds a GalleryService with separated read and
// write pools. When writeDB is nil, gallery write operations fail closed.
func NewGalleryServiceWithWriter(readDB, writeDB *sql.DB, ledger *LedgerService, assets *AssetService) *GalleryService {
	if ledger == nil {
		ledger = NewLedgerService(readDB)
	}
	if assets == nil {
		assets = NewAssetService(readDB)
	}
	var writeStore *storage.GalleryStore
	if writeDB != nil {
		writeStore = storage.NewGalleryStore(writeDB)
	}
	return &GalleryService{
		ledger:     ledger,
		assets:     assets,
		readStore:  storage.NewGalleryStore(readDB),
		writeStore: writeStore,
		now:        time.Now,
	}
}

// SetClock overrides the clock used by GalleryService and its underlying stores.
func (s *GalleryService) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	s.now = fn
	s.readStore.SetClock(fn)
	if s.writeStore != nil {
		s.writeStore.SetClock(fn)
	}
}

func (s *GalleryService) requireWriteStore() (*storage.GalleryStore, error) {
	if s.writeStore == nil {
		return nil, errors.New("gallery state writes are disabled (read-only mode)")
	}
	return s.writeStore, nil
}

// --- DTOs ---

// PopTrackDTO exposes track metadata and a boolean lyrics indicator only.
// Full lyric text is never embedded in list/album responses (lazy-loaded via GetTrackLyrics).
type PopTrackDTO struct {
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	Title       string `json:"title"`
	Artist      string `json:"artist,omitempty"`
	Duration    string `json:"duration,omitempty"`
	HasLyrics   bool   `json:"has_lyrics"`
}

// PopTrackLyricTranslationDTO exposes one isolated lyric translation row with
// a staleness indicator computed against the current original lyrics hash.
type PopTrackLyricTranslationDTO struct {
	TargetLang       string `json:"target_lang"`
	SourceLang       string `json:"source_lang,omitempty"`
	PlainText        string `json:"plain_text,omitempty"`
	SyncedLRC        string `json:"synced_lrc,omitempty"`
	Provider         string `json:"provider"`
	Model            string `json:"model,omitempty"`
	SourceHash       string `json:"source_hash"`
	UpdatedAt        string `json:"updated_at"`
	TranslationStale bool   `json:"translation_stale"`
}

// PopTrackLyricsResponse preserves every top-level GalleryTrackLyricsRow field
// for backward compatibility and adds a non-nil translations slice.
type PopTrackLyricsResponse struct {
	storage.GalleryTrackLyricsRow
	Translations []PopTrackLyricTranslationDTO `json:"translations"`
}

// PopAlbumReleaseDTO represents one Core release grouped under a PopAlbum.
type PopAlbumReleaseDTO struct {
	Release       apiReleaseDTO             `json:"release"`
	Copies        []apiCopySummaryDTO       `json:"copies"`
	Tracks        []PopTrackDTO             `json:"tracks"`
	Archive       gallery.ArchiveTierResult `json:"archive"`
	ArchiveSource string                    `json:"archive_source,omitempty"`
	Repertoire    string                    `json:"repertoire"`
	CoverID       string                    `json:"cover_id,omitempty"`
	CoverURL      string                    `json:"cover_url,omitempty"`
	DominantRGB   string                    `json:"dominant_rgb,omitempty"`
}

// PopAlbumDTO aggregates one or more Pop releases belonging to the same Work
// (or a single unlinked release when gallery tables are empty).
type PopAlbumDTO struct {
	ID                 string                    `json:"id"`
	WorkID             string                    `json:"work_id,omitempty"`
	Title              string                    `json:"title"`
	PrimaryArtistID    string                    `json:"primary_artist_id,omitempty"`
	ArtistDisplay      string                    `json:"artist_display"`
	ReleaseType        string                    `json:"release_type,omitempty"`
	FirstReleaseYear   *int                      `json:"first_release_year"`
	FirstReleaseDate   string                    `json:"first_release_date,omitempty"`
	VinylAvailable     bool                      `json:"vinyl_available"`
	StudioCatalogOrder *int                      `json:"studio_catalog_order"`
	CoverID            string                    `json:"cover_id,omitempty"`
	CoverURL           string                    `json:"cover_url,omitempty"`
	DominantRGB        string                    `json:"dominant_rgb,omitempty"`
	Archive            gallery.ArchiveTierResult `json:"archive"`
	LastViewedAt       *string                   `json:"last_viewed_at"`
	ViewCount          int                       `json:"view_count"`
	CopyCount          int                       `json:"copy_count"`
	ReleaseCount       int                       `json:"release_count"`
	Releases           []PopAlbumReleaseDTO      `json:"releases"`
}

// PopAlbumsResponse wraps the /api/v1/pop/albums payload.
type PopAlbumsResponse struct {
	Albums []PopAlbumDTO `json:"albums"`
	Total  int           `json:"total"`
}

// PopArtistWorkDTO summarizes one Pop album work in an artist's discography view.
type PopArtistWorkDTO struct {
	WorkID             string `json:"work_id"`
	Title              string `json:"title"`
	ReleaseType        string `json:"release_type,omitempty"`
	FirstReleaseYear   *int   `json:"first_release_year"`
	FirstReleaseDate   string `json:"first_release_date,omitempty"`
	VinylAvailable     bool   `json:"vinyl_available"`
	StudioCatalogOrder *int   `json:"studio_catalog_order"`
	Owned              bool   `json:"owned"`
	HasVinylCopy       bool   `json:"has_vinyl_copy"`
	LosslessVerified   bool   `json:"lossless_verified"`
	CoverURL           string `json:"cover_url,omitempty"`
	DominantRGB        string `json:"dominant_rgb,omitempty"`
}

// PopArtistDTO exposes an artist's Pop Gallery profile, badges, wishlist, and works.
type PopArtistDTO struct {
	ArtistID             string                       `json:"artist_id"`
	CanonicalName        string                       `json:"canonical_name"`
	DisplayName          string                       `json:"display_name"`
	BioShort             string                       `json:"bio_short,omitempty"`
	HeroImageURL         string                       `json:"hero_image_url,omitempty"`
	StudioTotalOverride  *int                         `json:"studio_total_override"`
	StudioTotalSource    string                       `json:"studio_total_source,omitempty"`
	Badges               gallery.ArtistBadgeState     `json:"badges"`
	CelebratedStudioAt   *string                      `json:"celebrated_studio_at"`
	CelebratedVinylAt    *string                      `json:"celebrated_vinyl_at"`
	CelebratedLosslessAt *string                      `json:"celebrated_lossless_at"`
	Wishlist             []storage.GalleryWishlistRow `json:"wishlist"`
	MissingStudioAlbums  []gallery.MissingStudioAlbum `json:"missing_studio_albums"`
	Works                []PopArtistWorkDTO           `json:"works"`
}

// PopArtistsResponse wraps the /api/v1/pop/artists payload.
type PopArtistsResponse struct {
	Artists []PopArtistDTO `json:"artists"`
	Total   int            `json:"total"`
}

// UpsertWishlistRequest is the input payload for PUT /api/v1/pop/wishlist.
type UpsertWishlistRequest struct {
	ID           string `json:"id"`
	ArtistID     string `json:"artist_id"`
	WorkTitle    string `json:"work_title"`
	ReleaseYear  *int   `json:"release_year"`
	ReleaseType  string `json:"release_type"`
	ExternalMBID string `json:"external_mbid"`
	Note         string `json:"note"`
}

// RecordCelebrationResult is returned by POST /api/v1/pop/celebrations.
type RecordCelebrationResult struct {
	ArtistID      string `json:"artist_id"`
	Badge         string `json:"badge"`
	CelebratedAt  string `json:"celebrated_at"`
	NewlyRecorded bool   `json:"newly_recorded"`
}

// --- Read orchestration ---

type popLibrarySnapshot struct {
	albums               []PopAlbumDTO
	albumsByArtist       map[string][]PopAlbumDTO
	worksByArtist        map[string][]storage.GalleryWorkRow
	classicalComposerIDs map[string]bool
	profiles             map[string]storage.GalleryArtistProfileRow
	workCovers           map[string]storage.GalleryCoverRow
	artists              map[string]storage.ArtistDisplayRow
	wishlist             []storage.GalleryWishlistRow
}

func (s *GalleryService) loadPopSnapshot(ctx context.Context, opts storage.PopGalleryBatchOptions) (*popLibrarySnapshot, error) {
	batch, err := s.ledger.LoadActiveCollectionBatch(ctx)
	if err != nil {
		return nil, err
	}
	dupCounts, dupIndices := computeDuplicateIndex(batch.Items)

	statusMap := map[string]asset.ItemAssetStatus{}
	if s.assets != nil {
		statuses, _, serr := s.assets.ComputeListStatusesFromBatch(ctx, batch.Items, batch.Releases)
		if serr != nil {
			return nil, serr
		}
		for _, st := range statuses {
			statusMap[st.ItemID] = st
		}
	}

	gBatch, err := s.readStore.LoadPopGalleryBatch(ctx, opts)
	if err != nil {
		return nil, err
	}

	worksByID := make(map[string]storage.GalleryWorkRow, len(gBatch.Works))
	worksByArtist := make(map[string][]storage.GalleryWorkRow)
	classicalComposerIDs := make(map[string]bool)
	for _, w := range gBatch.Works {
		worksByID[w.ID] = w
		if w.Kind == string(gallery.WorkKindAlbum) && w.PrimaryArtistID != "" {
			worksByArtist[w.PrimaryArtistID] = append(worksByArtist[w.PrimaryArtistID], w)
		} else if w.Kind == string(gallery.WorkKindComposition) && w.PrimaryArtistID != "" {
			classicalComposerIDs[w.PrimaryArtistID] = true
		}
	}

	workCovers := make(map[string]storage.GalleryCoverRow)
	releaseCovers := make(map[string]storage.GalleryCoverRow)
	for _, c := range gBatch.Covers {
		if c.WorkID != "" {
			if _, exists := workCovers[c.WorkID]; !exists {
				workCovers[c.WorkID] = c
			}
		}
		if c.ReleaseID != "" {
			if _, exists := releaseCovers[c.ReleaseID]; !exists {
				releaseCovers[c.ReleaseID] = c
			}
		}
	}

	// Group active items by release_id in deterministic order.
	itemsByRelease := make(map[string][]core.CollectionItem)
	releaseOrder := make([]string, 0)
	for _, it := range batch.Items {
		if it.Status != core.ItemActive {
			continue
		}
		if _, seen := itemsByRelease[it.ReleaseID]; !seen {
			releaseOrder = append(releaseOrder, it.ReleaseID)
		}
		itemsByRelease[it.ReleaseID] = append(itemsByRelease[it.ReleaseID], it)
	}

	albumsByKey := make(map[string]*PopAlbumDTO)
	albumKeys := make([]string, 0)

	for _, relID := range releaseOrder {
		profile, hasProfile := gBatch.ReleaseProfiles[relID]
		repertoire := string(gallery.RepertoirePop)
		if hasProfile && profile.Repertoire != "" {
			repertoire = profile.Repertoire
		}
		// Strictly exclude classical releases; unprofiled releases default to pop.
		if repertoire == string(gallery.RepertoireClassical) {
			continue
		}

		rel, ok := batch.Releases[relID]
		if !ok {
			return nil, fmt.Errorf("%w: release %s referenced by active item missing from batch", core.ErrNotFound, relID)
		}
		relDTO := enrichReleaseDTOFromMap(rel, batch.Artists)

		copyDTOs := make([]apiCopySummaryDTO, 0, len(itemsByRelease[relID]))
		for _, it := range itemsByRelease[relID] {
			st, hasSt := statusMap[it.ID]
			copyDTOs = append(copyDTOs, apiCopySummaryDTO{
				Item:           it,
				Release:        relDTO,
				DuplicateCount: dupCounts[it.ReleaseID],
				DuplicateIndex: dupIndices[it.ID],
				AssetStatus:    toAssetStatusDTO(st, hasSt),
			})
		}

		var tracks []PopTrackDTO
		if opts.IncludeArchiveAndLyrics {
			lyricKeys := gBatch.LyricTracks[relID]
			lyricSet := make(map[storage.GalleryLyricTrackKey]bool, len(lyricKeys))
			for _, k := range lyricKeys {
				lyricSet[k] = true
			}
			tracks = parseTracklistWithLyrics(profile.TracklistJSON, lyricSet)
		} else {
			tracks = []PopTrackDTO{}
		}

		var credits []gallery.CreditEntry
		linerNotes := ""
		if opts.IncludeArchiveAndLyrics {
			if strings.TrimSpace(profile.CreditsJSON) != "" {
				if parsed, perr := gallery.ParseCreditsJSON(profile.CreditsJSON); perr == nil {
					credits = parsed
				}
			}
			linerNotes = profile.LinerNotes
		}
		// Approved rule #1: ResolveArchiveTier downgrades pending_confirmation to minimal.
		archiveRes := gallery.ResolveArchiveTier(credits, linerNotes, string(rel.Status))

		relCov, hasRelCov := releaseCovers[relID]
		relAlbumDTO := PopAlbumReleaseDTO{
			Release:       relDTO,
			Copies:        copyDTOs,
			Tracks:        tracks,
			Archive:       archiveRes,
			ArchiveSource: profile.ArchiveSource,
			Repertoire:    repertoire,
		}
		if hasRelCov {
			relAlbumDTO.CoverID = relCov.ID
			relAlbumDTO.CoverURL = coverURL(relCov.ID)
			relAlbumDTO.DominantRGB = relCov.DominantRGB
		}

		linkedWork := resolveLinkedWork(gBatch.ReleaseWorkIDs[relID], worksByID)

		groupKey := "release:" + relID
		if linkedWork != nil {
			groupKey = linkedWork.ID
		}

		album, exists := albumsByKey[groupKey]
		if !exists {
			if linkedWork != nil {
				primaryArtist := linkedWork.PrimaryArtistID
				artistDisplay := relDTO.ArtistDisplay
				if primaryArtist != "" {
					if a, found := batch.Artists[primaryArtist]; found {
						artistDisplay = preferredArtistDisplay(a)
					}
				}
				album = &PopAlbumDTO{
					ID:                 linkedWork.ID,
					WorkID:             linkedWork.ID,
					Title:              linkedWork.Title,
					PrimaryArtistID:    primaryArtist,
					ArtistDisplay:      artistDisplay,
					ReleaseType:        linkedWork.ReleaseType,
					FirstReleaseYear:   linkedWork.FirstReleaseYear,
					FirstReleaseDate:   linkedWork.FirstReleaseDate,
					VinylAvailable:     linkedWork.VinylAvailable,
					StudioCatalogOrder: linkedWork.StudioCatalogOrder,
					Archive: gallery.ArchiveTierResult{
						Tier:          gallery.ArchiveTierMinimal,
						Credits:       []gallery.CreditEntry{},
						ReleaseStatus: string(rel.Status),
					},
					Releases: []PopAlbumReleaseDTO{},
				}
				if wCov, ok := workCovers[linkedWork.ID]; ok {
					album.CoverID = wCov.ID
					album.CoverURL = coverURL(wCov.ID)
					album.DominantRGB = wCov.DominantRGB
				}
				if act, ok := gBatch.Activities[linkedWork.ID]; ok {
					ts := act.LastViewedAt
					album.LastViewedAt = &ts
					album.ViewCount = act.ViewCount
				}
			} else {
				primaryArtist := ""
				if len(relDTO.Artists) > 0 {
					primaryArtist = relDTO.Artists[0].ArtistID
				}
				album = &PopAlbumDTO{
					ID:               groupKey,
					Title:            relDTO.Title,
					PrimaryArtistID:  primaryArtist,
					ArtistDisplay:    relDTO.ArtistDisplay,
					FirstReleaseYear: relDTO.ReleaseYear,
					FirstReleaseDate: relDTO.ReleaseDateText,
					VinylAvailable:   true,
					Archive: gallery.ArchiveTierResult{
						Tier:          gallery.ArchiveTierMinimal,
						Credits:       []gallery.CreditEntry{},
						ReleaseStatus: string(rel.Status),
					},
					Releases: []PopAlbumReleaseDTO{},
				}
			}
			albumsByKey[groupKey] = album
			albumKeys = append(albumKeys, groupKey)
		}

		album.Releases = append(album.Releases, relAlbumDTO)
		album.CopyCount += len(copyDTOs)
		album.ReleaseCount = len(album.Releases)
		if album.CoverID == "" && relAlbumDTO.CoverID != "" {
			album.CoverID = relAlbumDTO.CoverID
			album.CoverURL = relAlbumDTO.CoverURL
			album.DominantRGB = relAlbumDTO.DominantRGB
		}
		if album.FirstReleaseYear == nil && relDTO.ReleaseYear != nil {
			y := *relDTO.ReleaseYear
			album.FirstReleaseYear = &y
		}
		if album.FirstReleaseDate == "" && relDTO.ReleaseDateText != "" {
			album.FirstReleaseDate = relDTO.ReleaseDateText
		}
		if archiveTierRank(relAlbumDTO.Archive.Tier) > archiveTierRank(album.Archive.Tier) {
			album.Archive = relAlbumDTO.Archive
		} else if len(album.Releases) == 1 {
			album.Archive = relAlbumDTO.Archive
		}
	}

	albums := make([]PopAlbumDTO, 0, len(albumKeys))
	for _, k := range albumKeys {
		a := albumsByKey[k]
		sort.Slice(a.Releases, func(i, j int) bool {
			yi := intOrMax(a.Releases[i].Release.ReleaseYear)
			yj := intOrMax(a.Releases[j].Release.ReleaseYear)
			if yi != yj {
				return yi < yj
			}
			if a.Releases[i].Release.Title != a.Releases[j].Release.Title {
				return a.Releases[i].Release.Title < a.Releases[j].Release.Title
			}
			return a.Releases[i].Release.ID < a.Releases[j].Release.ID
		})
		albums = append(albums, *a)
	}
	sort.Slice(albums, func(i, j int) bool {
		yi := intOrMax(albums[i].FirstReleaseYear)
		yj := intOrMax(albums[j].FirstReleaseYear)
		if yi != yj {
			return yi < yj
		}
		oi := intOrMax(albums[i].StudioCatalogOrder)
		oj := intOrMax(albums[j].StudioCatalogOrder)
		if oi != oj {
			return oi < oj
		}
		if albums[i].Title != albums[j].Title {
			return albums[i].Title < albums[j].Title
		}
		return albums[i].ID < albums[j].ID
	})

	albumsByArtist := make(map[string][]PopAlbumDTO)
	for _, a := range albums {
		if a.PrimaryArtistID != "" {
			albumsByArtist[a.PrimaryArtistID] = append(albumsByArtist[a.PrimaryArtistID], a)
		}
	}

	return &popLibrarySnapshot{
		albums:               albums,
		albumsByArtist:       albumsByArtist,
		worksByArtist:        worksByArtist,
		classicalComposerIDs: classicalComposerIDs,
		profiles:             gBatch.ArtistProfiles,
		workCovers:           workCovers,
		artists:              batch.Artists,
		wishlist:             gBatch.Wishlist,
	}, nil
}

func resolveLinkedWork(workIDs []string, worksByID map[string]storage.GalleryWorkRow) *storage.GalleryWorkRow {
	var first *storage.GalleryWorkRow
	for _, wID := range workIDs {
		w, ok := worksByID[wID]
		if !ok {
			continue
		}
		if w.Kind == string(gallery.WorkKindAlbum) {
			wCopy := w
			return &wCopy
		}
		if first == nil {
			wCopy := w
			first = &wCopy
		}
	}
	return first
}

// PopAlbumsQueryOptions configures optional Mobile V5.3 filtering, projection,
// sorting, and pagination for GET /api/v1/pop/albums. A zero value preserves
// exact PC V4.x full-list behavior.
type PopAlbumsQueryOptions struct {
	View   string // "" | "full" | "summary"
	Decade string // "" | "1970s" | "1970" | "unknown"
	Sort   string // "" | "year" | "recent" | "title"
	Limit  int    // 0 = unlimited
	Offset int
}

// ListPopAlbums returns all active non-classical albums aggregated by Work
// (or single unlinked release when gallery_release_contents has no mapping).
func (s *GalleryService) ListPopAlbums(ctx context.Context) (PopAlbumsResponse, error) {
	return s.ListPopAlbumsWithOptions(ctx, PopAlbumsQueryOptions{})
}

// ListPopAlbumsWithOptions returns active non-classical albums with optional
// summary projection, decade filter, sort mode, and limit/offset pagination.
func (s *GalleryService) ListPopAlbumsWithOptions(ctx context.Context, opts PopAlbumsQueryOptions) (PopAlbumsResponse, error) {
	view := strings.ToLower(strings.TrimSpace(opts.View))
	switch view {
	case "", "full", "summary":
	default:
		return PopAlbumsResponse{}, fmt.Errorf("%w: invalid view %q (use full or summary)", core.ErrInvalidInput, opts.View)
	}
	sortMode := strings.ToLower(strings.TrimSpace(opts.Sort))
	switch sortMode {
	case "", "year", "recent", "title":
	default:
		return PopAlbumsResponse{}, fmt.Errorf("%w: invalid sort %q (use year, recent, or title)", core.ErrInvalidInput, opts.Sort)
	}
	if opts.Limit < 0 {
		return PopAlbumsResponse{}, fmt.Errorf("%w: limit must be non-negative", core.ErrInvalidInput)
	}
	if opts.Offset < 0 {
		return PopAlbumsResponse{}, fmt.Errorf("%w: offset must be non-negative", core.ErrInvalidInput)
	}

	decadeStart, filterUnknownDecade, hasDecadeFilter, err := parseDecadeFilter(opts.Decade)
	if err != nil {
		return PopAlbumsResponse{}, err
	}

	snap, err := s.loadPopSnapshot(ctx, storage.PopGalleryBatchOptions{
		IncludeArchiveAndLyrics: view != "summary",
		IncludeActivity:         true,
	})
	if err != nil {
		return PopAlbumsResponse{}, err
	}

	filtered := snap.albums
	if hasDecadeFilter {
		filtered = make([]PopAlbumDTO, 0, len(snap.albums))
		for _, a := range snap.albums {
			if filterUnknownDecade {
				if a.FirstReleaseYear == nil {
					filtered = append(filtered, a)
				}
				continue
			}
			if a.FirstReleaseYear != nil && *a.FirstReleaseYear >= decadeStart && *a.FirstReleaseYear <= decadeStart+9 {
				filtered = append(filtered, a)
			}
		}
	}

	switch sortMode {
	case "recent":
		sort.Slice(filtered, func(i, j int) bool {
			iHas := filtered[i].LastViewedAt != nil && strings.TrimSpace(*filtered[i].LastViewedAt) != ""
			jHas := filtered[j].LastViewedAt != nil && strings.TrimSpace(*filtered[j].LastViewedAt) != ""
			if iHas != jHas {
				return iHas
			}
			if iHas && *filtered[i].LastViewedAt != *filtered[j].LastViewedAt {
				return *filtered[i].LastViewedAt > *filtered[j].LastViewedAt
			}
			yi := intOrMin(filtered[i].FirstReleaseYear)
			yj := intOrMin(filtered[j].FirstReleaseYear)
			if yi != yj {
				return yi > yj
			}
			if filtered[i].Title != filtered[j].Title {
				return filtered[i].Title < filtered[j].Title
			}
			return filtered[i].ID < filtered[j].ID
		})
	case "title":
		sort.Slice(filtered, func(i, j int) bool {
			ti := strings.ToLower(filtered[i].Title)
			tj := strings.ToLower(filtered[j].Title)
			if ti != tj {
				return ti < tj
			}
			if filtered[i].Title != filtered[j].Title {
				return filtered[i].Title < filtered[j].Title
			}
			return filtered[i].ID < filtered[j].ID
		})
	}

	total := len(filtered)
	start := opts.Offset
	if start > total {
		start = total
	}
	end := total
	if opts.Limit > 0 && start+opts.Limit < end {
		end = start + opts.Limit
	}
	page := make([]PopAlbumDTO, end-start)
	copy(page, filtered[start:end])

	return PopAlbumsResponse{
		Albums: page,
		Total:  total,
	}, nil
}

// GetPopAlbum returns full album detail (including tracks, credits, liner_notes)
// for one Pop album matched by ID or WorkID.
func (s *GalleryService) GetPopAlbum(ctx context.Context, albumID string) (PopAlbumDTO, error) {
	albumID = strings.TrimSpace(albumID)
	if albumID == "" {
		return PopAlbumDTO{}, fmt.Errorf("%w: album id is required", core.ErrInvalidInput)
	}
	snap, err := s.loadPopSnapshot(ctx, storage.PopGalleryBatchOptions{
		IncludeArchiveAndLyrics: true,
		IncludeActivity:         true,
	})
	if err != nil {
		return PopAlbumDTO{}, err
	}
	for _, a := range snap.albums {
		if a.ID == albumID || (a.WorkID != "" && a.WorkID == albumID) {
			return a, nil
		}
	}
	return PopAlbumDTO{}, fmt.Errorf("%w: pop album %q", core.ErrNotFound, albumID)
}

func parseDecadeFilter(raw string) (decadeStart int, unknownOnly bool, active bool, err error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, false, false, nil
	}
	if s == "unknown" {
		return 0, true, true, nil
	}
	s = strings.TrimSuffix(s, "s")
	if len(s) != 4 {
		return 0, false, false, fmt.Errorf("%w: invalid decade %q (use e.g. 1970s or unknown)", core.ErrInvalidInput, raw)
	}
	val := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false, false, fmt.Errorf("%w: invalid decade %q (use e.g. 1970s or unknown)", core.ErrInvalidInput, raw)
		}
		val = val*10 + int(r-'0')
	}
	if val < 1000 || val > 2100 || val%10 != 0 {
		return 0, false, false, fmt.Errorf("%w: invalid decade %q (use e.g. 1970s or unknown)", core.ErrInvalidInput, raw)
	}
	return val, false, true, nil
}

func intOrMin(p *int) int {
	if p == nil {
		return -(1 << 30)
	}
	return *p
}

// GetPopToday evaluates daily curation using the lightweight Today batch path:
// only active release briefs, artist names, gallery_works, gallery_activity,
// and recorded artist celebrations are read (zero assets, covers, lyrics, or
// wishlist).
func (s *GalleryService) GetPopToday(ctx context.Context, now time.Time) (gallery.TodayCuration, error) {
	if now.IsZero() {
		now = s.now()
	}
	briefs, artists, err := s.ledger.LoadActiveReleaseBriefs(ctx)
	if err != nil {
		return gallery.TodayCuration{}, err
	}
	tBatch, err := s.readStore.LoadPopTodayBatch(ctx)
	if err != nil {
		return gallery.TodayCuration{}, err
	}

	worksByID := make(map[string]storage.GalleryWorkRow, len(tBatch.Works))
	for _, w := range tBatch.Works {
		worksByID[w.ID] = w
	}

	type todayGroup struct {
		input gallery.WorkCurationInput
		yrSet bool
		dtSet bool
	}
	groups := make(map[string]*todayGroup)
	groupOrder := make([]string, 0)
	seenWork := make(map[string]bool)

	for _, rel := range briefs {
		if tBatch.ClassicalReleaseIDs[rel.ID] {
			continue
		}
		relArtistDisplay := releaseArtistDisplayFromMap(rel.Artists, artists)
		linkedWork := resolveLinkedWork(tBatch.ReleaseWorkIDs[rel.ID], worksByID)

		groupKey := "release:" + rel.ID
		if linkedWork != nil {
			groupKey = linkedWork.ID
		}
		grp, exists := groups[groupKey]
		if !exists {
			var inp gallery.WorkCurationInput
			var yrSet, dtSet bool
			if linkedWork != nil {
				seenWork[linkedWork.ID] = true
				artistName := relArtistDisplay
				if linkedWork.PrimaryArtistID != "" {
					if a, ok := artists[linkedWork.PrimaryArtistID]; ok {
						artistName = preferredArtistDisplay(a)
					}
				}
				yr := 0
				if linkedWork.FirstReleaseYear != nil {
					yr = *linkedWork.FirstReleaseYear
					yrSet = true
				}
				dt := linkedWork.FirstReleaseDate
				if dt != "" {
					dtSet = true
				}
				inp = gallery.WorkCurationInput{
					WorkID:           linkedWork.ID,
					Title:            linkedWork.Title,
					ArtistID:         linkedWork.PrimaryArtistID,
					ArtistName:       artistName,
					FirstReleaseYear: yr,
					FirstReleaseDate: dt,
					LastViewedAt:     tBatch.Activities[linkedWork.ID],
				}
			} else {
				seenWork[groupKey] = true
				primaryArtist := ""
				if len(rel.Artists) > 0 {
					primaryArtist = rel.Artists[0].ArtistID
				}
				yr := 0
				if rel.ReleaseYear != nil {
					yr = *rel.ReleaseYear
					yrSet = true
				}
				dt := rel.ReleaseDateText
				if dt != "" {
					dtSet = true
				}
				inp = gallery.WorkCurationInput{
					WorkID:           groupKey,
					Title:            rel.Title,
					ArtistID:         primaryArtist,
					ArtistName:       relArtistDisplay,
					FirstReleaseYear: yr,
					FirstReleaseDate: dt,
				}
			}
			grp = &todayGroup{input: inp, yrSet: yrSet, dtSet: dtSet}
			groups[groupKey] = grp
			groupOrder = append(groupOrder, groupKey)
		}
		if !grp.yrSet && rel.ReleaseYear != nil {
			grp.input.FirstReleaseYear = *rel.ReleaseYear
			grp.yrSet = true
		}
		if !grp.dtSet && rel.ReleaseDateText != "" {
			grp.input.FirstReleaseDate = rel.ReleaseDateText
			grp.dtSet = true
		}
	}

	workInputs := make([]gallery.WorkCurationInput, 0, len(groupOrder)+len(tBatch.Works))
	for _, k := range groupOrder {
		workInputs = append(workInputs, groups[k].input)
	}
	for _, w := range tBatch.Works {
		if w.Kind != string(gallery.WorkKindAlbum) || seenWork[w.ID] {
			continue
		}
		yr := 0
		if w.FirstReleaseYear != nil {
			yr = *w.FirstReleaseYear
		}
		artistName := ""
		if w.PrimaryArtistID != "" {
			if a, ok := artists[w.PrimaryArtistID]; ok {
				artistName = preferredArtistDisplay(a)
			}
		}
		workInputs = append(workInputs, gallery.WorkCurationInput{
			WorkID:           w.ID,
			Title:            w.Title,
			ArtistID:         w.PrimaryArtistID,
			ArtistName:       artistName,
			FirstReleaseYear: yr,
			FirstReleaseDate: w.FirstReleaseDate,
			LastViewedAt:     tBatch.Activities[w.ID],
		})
	}

	celebInputs := make([]gallery.ArtistCelebrationInput, 0, len(tBatch.Celebrations))
	for _, p := range tBatch.Celebrations {
		artistName := ""
		if a, ok := artists[p.ArtistID]; ok {
			artistName = preferredArtistDisplay(a)
		}
		celebInputs = append(celebInputs, gallery.ArtistCelebrationInput{
			ArtistID:             p.ArtistID,
			ArtistName:           artistName,
			CelebratedStudioAt:   p.CelebratedStudioAt,
			CelebratedVinylAt:    p.CelebratedVinylAt,
			CelebratedLosslessAt: p.CelebratedLosslessAt,
		})
	}

	return gallery.SelectTodayCuration(now, workInputs, celebInputs), nil
}

// ListPopArtists returns Pop Gallery artist views with evaluated badges,
// celebration timestamps, wishlist, and works.
func (s *GalleryService) ListPopArtists(ctx context.Context) (PopArtistsResponse, error) {
	snap, err := s.loadPopSnapshot(ctx, storage.PopGalleryBatchOptions{
		IncludeArtistProfiles: true,
		IncludeWishlist:       true,
	})
	if err != nil {
		return PopArtistsResponse{}, err
	}
	wishlistByArtist := make(map[string][]storage.GalleryWishlistRow)
	artistIDSet := make(map[string]bool)
	for _, wl := range snap.wishlist {
		if wl.ArtistID == "" {
			continue
		}
		wishlistByArtist[wl.ArtistID] = append(wishlistByArtist[wl.ArtistID], wl)
		artistIDSet[wl.ArtistID] = true
	}
	for artistID := range snap.albumsByArtist {
		artistIDSet[artistID] = true
	}
	for artistID := range snap.worksByArtist {
		artistIDSet[artistID] = true
	}
	for artistID, prof := range snap.profiles {
		hasPopProfileFields := prof.StudioTotalOverride != nil ||
			prof.CelebratedStudioAt != "" ||
			prof.CelebratedVinylAt != "" ||
			prof.CelebratedLosslessAt != ""
		isPureClassical := (prof.Era != "" || prof.BirthYear != nil || prof.DeathYear != nil || snap.classicalComposerIDs[artistID]) && !hasPopProfileFields
		if isPureClassical {
			continue
		}
		artistIDSet[artistID] = true
	}

	out := make([]PopArtistDTO, 0, len(artistIDSet))
	for artistID := range artistIDSet {
		art, ok := snap.artists[artistID]
		if !ok {
			continue
		}
		dto := buildPopArtistDTO(
			art,
			snap.albumsByArtist[artistID],
			snap.worksByArtist[artistID],
			snap.profiles[artistID],
			snap.workCovers,
			wishlistByArtist[artistID],
		)
		out = append(out, dto)
	}
	sort.Slice(out, func(i, j int) bool {
		ni := out[i].DisplayName
		if ni == "" {
			ni = out[i].CanonicalName
		}
		nj := out[j].DisplayName
		if nj == "" {
			nj = out[j].CanonicalName
		}
		if ni != nj {
			return ni < nj
		}
		return out[i].ArtistID < out[j].ArtistID
	})
	return PopArtistsResponse{Artists: out, Total: len(out)}, nil
}

// GetPopArtist returns one artist's Pop Gallery profile, badges, wishlist, and works.
func (s *GalleryService) GetPopArtist(ctx context.Context, artistID string) (PopArtistDTO, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return PopArtistDTO{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	art, err := s.ledger.GetArtist(ctx, artistID)
	if err != nil {
		return PopArtistDTO{}, err
	}
	snap, err := s.loadPopSnapshot(ctx, storage.PopGalleryBatchOptions{
		IncludeArtistProfiles: true,
	})
	if err != nil {
		return PopArtistDTO{}, err
	}
	wishlist, err := s.readStore.ListWishlistByArtist(ctx, artistID)
	if err != nil {
		return PopArtistDTO{}, err
	}
	return buildPopArtistDTO(
		storage.ArtistDisplayRow{
			ID:            art.ID,
			CanonicalName: art.CanonicalName,
			DisplayName:   art.DisplayName,
		},
		snap.albumsByArtist[art.ID],
		snap.worksByArtist[art.ID],
		snap.profiles[art.ID],
		snap.workCovers,
		wishlist,
	), nil
}

func buildPopArtistDTO(
	art storage.ArtistDisplayRow,
	artistAlbums []PopAlbumDTO,
	artistGalleryWorks []storage.GalleryWorkRow,
	prof storage.GalleryArtistProfileRow,
	workCovers map[string]storage.GalleryCoverRow,
	wishlist []storage.GalleryWishlistRow,
) PopArtistDTO {
	if wishlist == nil {
		wishlist = []storage.GalleryWishlistRow{}
	}

	ownedAlbumsByWork := make(map[string]PopAlbumDTO, len(artistAlbums))
	unlinkedAlbums := make([]PopAlbumDTO, 0)
	for _, a := range artistAlbums {
		if a.WorkID != "" {
			ownedAlbumsByWork[a.WorkID] = a
		} else {
			unlinkedAlbums = append(unlinkedAlbums, a)
		}
	}

	badgeWorks := make([]gallery.ArtistWorkBadgeInput, 0, len(artistGalleryWorks)+len(artistAlbums))
	artistWorks := make([]PopArtistWorkDTO, 0, len(artistGalleryWorks)+len(artistAlbums))

	addWork := func(workID, title, releaseType string, year *int, date string, vinylAvail bool, order *int, covURL, rgb string, owned bool, album *PopAlbumDTO) {
		hasVinyl := false
		playbackStatus := "not_recorded"
		backupStatus := "no_files"
		if album != nil {
			anyPlayable := false
			anyVerified := false
			lastBackup := "no_files"
			for _, rel := range album.Releases {
				for _, c := range rel.Copies {
					if c.Item.Kind == core.KindPhysical && isVinylFormat(rel.Release.Format) {
						hasVinyl = true
					}
					if c.AssetStatus.Playable {
						anyPlayable = true
						lastBackup = string(c.AssetStatus.BackupStatus)
						// Approved rule #2: losslessVerified strictly requires playable == true && verified_backed_up.
						if c.AssetStatus.BackupStatus == asset.BackupVerified {
							anyVerified = true
						}
					}
				}
			}
			switch {
			case anyVerified:
				playbackStatus = gallery.PlaybackStatusPlayable
				backupStatus = gallery.BackupStatusBackedUp
			case anyPlayable:
				playbackStatus = gallery.PlaybackStatusPlayable
				backupStatus = lastBackup
			}
		}
		rt := gallery.ReleaseType(releaseType)
		losslessOK := playbackStatus == gallery.PlaybackStatusPlayable && backupStatus == gallery.BackupStatusBackedUp

		badgeWorks = append(badgeWorks, gallery.ArtistWorkBadgeInput{
			WorkID:         workID,
			Kind:           gallery.WorkKindAlbum,
			ReleaseType:    rt,
			Owned:          owned,
			VinylAvailable: vinylAvail,
			HasVinylCopy:   hasVinyl,
			PlaybackStatus: playbackStatus,
			BackupStatus:   backupStatus,
		})
		artistWorks = append(artistWorks, PopArtistWorkDTO{
			WorkID:             workID,
			Title:              title,
			ReleaseType:        releaseType,
			FirstReleaseYear:   year,
			FirstReleaseDate:   date,
			VinylAvailable:     vinylAvail,
			StudioCatalogOrder: order,
			Owned:              owned,
			HasVinylCopy:       hasVinyl,
			LosslessVerified:   losslessOK,
			CoverURL:           covURL,
			DominantRGB:        rgb,
		})
	}

	seenWork := make(map[string]bool, len(artistGalleryWorks))
	for _, w := range artistGalleryWorks {
		seenWork[w.ID] = true
		var albumPtr *PopAlbumDTO
		owned := false
		covURL, rgb := "", ""
		if cov, ok := workCovers[w.ID]; ok {
			covURL = coverURL(cov.ID)
			rgb = cov.DominantRGB
		}
		if a, ok := ownedAlbumsByWork[w.ID]; ok {
			aCopy := a
			albumPtr = &aCopy
			owned = a.CopyCount > 0
			if covURL == "" {
				covURL = a.CoverURL
				rgb = a.DominantRGB
			}
		}
		addWork(w.ID, w.Title, w.ReleaseType, w.FirstReleaseYear, w.FirstReleaseDate, w.VinylAvailable, w.StudioCatalogOrder, covURL, rgb, owned, albumPtr)
	}
	for workID, a := range ownedAlbumsByWork {
		if seenWork[workID] {
			continue
		}
		aCopy := a
		addWork(workID, a.Title, a.ReleaseType, a.FirstReleaseYear, a.FirstReleaseDate, a.VinylAvailable, a.StudioCatalogOrder, a.CoverURL, a.DominantRGB, a.CopyCount > 0, &aCopy)
	}
	for _, a := range unlinkedAlbums {
		aCopy := a
		addWork(a.ID, a.Title, a.ReleaseType, a.FirstReleaseYear, a.FirstReleaseDate, a.VinylAvailable, a.StudioCatalogOrder, a.CoverURL, a.DominantRGB, a.CopyCount > 0, &aCopy)
	}

	sort.Slice(artistWorks, func(i, j int) bool {
		oi := intOrMax(artistWorks[i].StudioCatalogOrder)
		oj := intOrMax(artistWorks[j].StudioCatalogOrder)
		if oi != oj {
			return oi < oj
		}
		yi := intOrMax(artistWorks[i].FirstReleaseYear)
		yj := intOrMax(artistWorks[j].FirstReleaseYear)
		if yi != yj {
			return yi < yj
		}
		if artistWorks[i].Title != artistWorks[j].Title {
			return artistWorks[i].Title < artistWorks[j].Title
		}
		return artistWorks[i].WorkID < artistWorks[j].WorkID
	})

	override := 0
	if prof.StudioTotalOverride != nil && *prof.StudioTotalOverride > 0 {
		override = *prof.StudioTotalOverride
	}
	studioWishlistCount := 0
	wlInputs := make([]gallery.WishlistMatchInput, 0, len(wishlist))
	for _, wl := range wishlist {
		rt := strings.TrimSpace(wl.ReleaseType)
		if rt == "" || rt == string(gallery.ReleaseTypeStudio) {
			studioWishlistCount++
		}
		wlInputs = append(wlInputs, gallery.WishlistMatchInput{
			WorkTitle:    wl.WorkTitle,
			ExternalMBID: wl.ExternalMBID,
		})
	}
	badges := gallery.EvaluateArtistBadges(gallery.ArtistBadgeInput{
		ArtistID:            art.ID,
		StudioTotalOverride: override,
		StudioWishlistCount: studioWishlistCount,
		Works:               badgeWorks,
	})

	ownedTitles := make([]string, 0, len(artistWorks)+len(artistAlbums)*2)
	for _, w := range artistWorks {
		if w.Owned {
			ownedTitles = append(ownedTitles, w.Title)
		}
	}
	for _, w := range artistGalleryWorks {
		if a, ok := ownedAlbumsByWork[w.ID]; ok && a.CopyCount > 0 {
			ownedTitles = append(ownedTitles, w.Title)
			if strings.TrimSpace(w.TitleAliasesJSON) != "" {
				var aliases []string
				if err := json.Unmarshal([]byte(w.TitleAliasesJSON), &aliases); err == nil {
					ownedTitles = append(ownedTitles, aliases...)
				}
			}
		}
	}
	for _, a := range artistAlbums {
		if a.CopyCount > 0 {
			ownedTitles = append(ownedTitles, a.Title)
			for _, rel := range a.Releases {
				ownedTitles = append(ownedTitles, rel.Release.Title)
			}
		}
	}
	discog, _ := gallery.ParseStudioDiscographyJSON(prof.StudioDiscographyJSON)
	missingAlbums := gallery.ComputeMissingStudioAlbums(discog, ownedTitles, wlInputs)

	heroURL := ""
	if strings.TrimSpace(prof.HeroImageRelPath) != "" {
		heroURL = "/api/v1/gallery/artists/" + art.ID + "/hero"
	}

	return PopArtistDTO{
		ArtistID:             art.ID,
		CanonicalName:        art.CanonicalName,
		DisplayName:          art.DisplayName,
		BioShort:             prof.BioShort,
		HeroImageURL:         heroURL,
		StudioTotalOverride:  prof.StudioTotalOverride,
		StudioTotalSource:    prof.StudioTotalSource,
		Badges:               badges,
		CelebratedStudioAt:   stringPtrOrNil(prof.CelebratedStudioAt),
		CelebratedVinylAt:    stringPtrOrNil(prof.CelebratedVinylAt),
		CelebratedLosslessAt: stringPtrOrNil(prof.CelebratedLosslessAt),
		Wishlist:             wishlist,
		MissingStudioAlbums:  missingAlbums,
		Works:                artistWorks,
	}
}

// GetArtistProfile returns an artist's gallery profile metadata (or core.ErrNotFound).
func (s *GalleryService) GetArtistProfile(ctx context.Context, artistID string) (storage.GalleryArtistProfileRow, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return storage.GalleryArtistProfileRow{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	return s.readStore.GetArtistProfile(ctx, artistID)
}

// GetTrackLyrics lazy-loads one track's lyrics row (returns core.ErrNotFound if absent).
func (s *GalleryService) GetTrackLyrics(ctx context.Context, releaseID string, disc, track int) (storage.GalleryTrackLyricsRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	if releaseID == "" || disc < 1 || track < 1 {
		return storage.GalleryTrackLyricsRow{}, fmt.Errorf("%w: release_id is required and disc/track must be >= 1", core.ErrInvalidInput)
	}
	return s.readStore.GetTrackLyrics(ctx, releaseID, disc, track)
}

// GetTrackLyricsWithTranslations returns the original lyrics row together with
// its isolated translations (filtered case-insensitively when targetLang is
// non-empty). Missing original lyrics returns core.ErrNotFound; missing
// translations return an empty non-nil slice.
func (s *GalleryService) GetTrackLyricsWithTranslations(ctx context.Context, releaseID string, disc, track int, targetLang string) (PopTrackLyricsResponse, error) {
	row, err := s.GetTrackLyrics(ctx, releaseID, disc, track)
	if err != nil {
		return PopTrackLyricsResponse{}, err
	}
	trRows, err := s.readStore.ListTrackLyricTranslationsForTrack(ctx, row.ReleaseID, disc, track, strings.TrimSpace(targetLang))
	if err != nil {
		return PopTrackLyricsResponse{}, err
	}
	currentHash := gallery.ComputeLyricSourceHash(row.PlainText, row.SyncedLRC)
	translations := make([]PopTrackLyricTranslationDTO, 0, len(trRows))
	for _, tr := range trRows {
		stale := strings.TrimSpace(tr.SourceHash) != "" && tr.SourceHash != currentHash
		translations = append(translations, PopTrackLyricTranslationDTO{
			TargetLang:       tr.TargetLang,
			SourceLang:       tr.SourceLang,
			PlainText:        tr.PlainText,
			SyncedLRC:        tr.SyncedLRC,
			Provider:         tr.Provider,
			Model:            tr.Model,
			SourceHash:       tr.SourceHash,
			UpdatedAt:        tr.UpdatedAt,
			TranslationStale: stale,
		})
	}
	return PopTrackLyricsResponse{
		GalleryTrackLyricsRow: row,
		Translations:          translations,
	}, nil
}

// GetCover fetches cover metadata by ID (returns core.ErrNotFound if absent).
func (s *GalleryService) GetCover(ctx context.Context, coverID string) (storage.GalleryCoverRow, error) {
	coverID = strings.TrimSpace(coverID)
	if coverID == "" {
		return storage.GalleryCoverRow{}, fmt.Errorf("%w: cover id is required", core.ErrInvalidInput)
	}
	return s.readStore.GetCover(ctx, coverID)
}

// --- Catalog & lightweight state write orchestration ---

// UpsertWork writes a gallery_works row and, when kind == "album", automatically
// ensures 1 default gallery_recordings row exists (reusing an existing one).
func (s *GalleryService) UpsertWork(ctx context.Context, row storage.GalleryWorkRow) (storage.GalleryWorkRow, error) {
	ws, err := s.requireWriteStore()
	if err != nil {
		return storage.GalleryWorkRow{}, err
	}
	saved, err := ws.UpsertWork(ctx, row)
	if err != nil {
		return storage.GalleryWorkRow{}, err
	}
	if saved.Kind == string(gallery.WorkKindAlbum) {
		if _, err := ws.EnsureAlbumDefaultRecording(ctx, saved.ID); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

// EnsureAlbumDefaultRecording ensures an album-kind gallery_works row has at
// least 1 gallery_recordings row in a single write transaction, reusing an
// existing recording when present and leaving recording_year_start/end nil when
// no real recording-year evidence exists.
func (s *GalleryService) EnsureAlbumDefaultRecording(ctx context.Context, workID string) (storage.GalleryRecordingRow, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return storage.GalleryRecordingRow{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}
	ws, err := s.requireWriteStore()
	if err != nil {
		return storage.GalleryRecordingRow{}, err
	}
	return ws.EnsureAlbumDefaultRecording(ctx, workID)
}

// RecordWorkView records a view in gallery_activity without modifying gallery_works.
// Errors (including busy timeouts or uncertain outcomes) are never auto-retried.
func (s *GalleryService) RecordWorkView(ctx context.Context, workID string) (storage.GalleryActivityRow, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return storage.GalleryActivityRow{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}
	ws, err := s.requireWriteStore()
	if err != nil {
		return storage.GalleryActivityRow{}, err
	}
	if _, err := s.readStore.GetWork(ctx, workID); err != nil {
		return storage.GalleryActivityRow{}, err
	}
	return ws.TouchWorkView(ctx, workID)
}

// UpsertWishlistItem validates and upserts a user wishlist entry.
func (s *GalleryService) UpsertWishlistItem(ctx context.Context, req UpsertWishlistRequest) (storage.GalleryWishlistRow, error) {
	title := strings.TrimSpace(req.WorkTitle)
	if title == "" {
		return storage.GalleryWishlistRow{}, fmt.Errorf("%w: work_title is required", core.ErrInvalidInput)
	}
	relType := strings.TrimSpace(req.ReleaseType)
	if relType == "" {
		relType = string(gallery.ReleaseTypeStudio)
	}
	if !gallery.ValidReleaseType(gallery.ReleaseType(relType)) {
		return storage.GalleryWishlistRow{}, fmt.Errorf("%w: invalid release_type %q", core.ErrInvalidInput, relType)
	}
	if req.ReleaseYear != nil && (*req.ReleaseYear < 1000 || *req.ReleaseYear > 2100) {
		return storage.GalleryWishlistRow{}, fmt.Errorf("%w: release_year must be between 1000 and 2100", core.ErrInvalidInput)
	}
	ws, err := s.requireWriteStore()
	if err != nil {
		return storage.GalleryWishlistRow{}, err
	}
	artistID := strings.TrimSpace(req.ArtistID)
	if artistID != "" {
		if _, err := s.ledger.GetArtist(ctx, artistID); err != nil {
			return storage.GalleryWishlistRow{}, err
		}
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		var err error
		id, err = core.NewUUIDv4()
		if err != nil {
			return storage.GalleryWishlistRow{}, err
		}
	}
	return ws.UpsertWishlistItem(ctx, storage.GalleryWishlistRow{
		ID:           id,
		ArtistID:     artistID,
		WorkTitle:    title,
		ReleaseYear:  req.ReleaseYear,
		ReleaseType:  relType,
		ExternalMBID: strings.TrimSpace(req.ExternalMBID),
		Note:         strings.TrimSpace(req.Note),
	})
}

// DeleteWishlistItem deletes a wishlist entry by ID.
func (s *GalleryService) DeleteWishlistItem(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: wishlist id is required", core.ErrInvalidInput)
	}
	ws, err := s.requireWriteStore()
	if err != nil {
		return err
	}
	return ws.DeleteWishlistItem(ctx, id)
}

// RecordArtistCelebration idempotently records a badge celebration timestamp.
func (s *GalleryService) RecordArtistCelebration(ctx context.Context, artistID, badge string) (RecordCelebrationResult, error) {
	artistID = strings.TrimSpace(artistID)
	badge = strings.TrimSpace(badge)
	if artistID == "" {
		return RecordCelebrationResult{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	if !gallery.ValidCelebrationKind(gallery.CelebrationKind(badge)) {
		return RecordCelebrationResult{}, fmt.Errorf("%w: invalid badge %q (use studio, vinyl, or lossless)", core.ErrInvalidInput, badge)
	}
	ws, err := s.requireWriteStore()
	if err != nil {
		return RecordCelebrationResult{}, err
	}
	if _, err := s.ledger.GetArtist(ctx, artistID); err != nil {
		return RecordCelebrationResult{}, err
	}
	ts, newly, err := ws.RecordCelebration(ctx, artistID, badge)
	if err != nil {
		return RecordCelebrationResult{}, err
	}
	return RecordCelebrationResult{
		ArtistID:      artistID,
		Badge:         badge,
		CelebratedAt:  ts,
		NewlyRecorded: newly,
	}, nil
}

// --- Helpers ---

func coverURL(coverID string) string {
	return "/api/v1/gallery/covers/" + coverID
}

func preferredArtistDisplay(a storage.ArtistDisplayRow) string {
	if a.DisplayName != "" {
		return a.DisplayName
	}
	return a.CanonicalName
}

func stringPtrOrNil(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

func intOrMax(p *int) int {
	if p == nil {
		return 1 << 30
	}
	return *p
}

func archiveTierRank(t gallery.ArchiveTier) int {
	switch t {
	case gallery.ArchiveTierEditorial:
		return 3
	case gallery.ArchiveTierCredits:
		return 2
	default:
		return 1
	}
}

func isVinylFormat(format string) bool {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" {
		return false
	}
	for _, token := range []string{"vinyl", "2lp", "3lp", "lp", "12\"", "10\"", "7\"", "黑胶"} {
		if strings.Contains(f, token) {
			return true
		}
	}
	return false
}

func parseTracklistWithLyrics(raw string, lyricSet map[storage.GalleryLyricTrackKey]bool) []PopTrackDTO {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []PopTrackDTO{}
	}
	var entries []struct {
		DiscNumber  int    `json:"disc_number"`
		Disc        int    `json:"disc"`
		TrackNumber int    `json:"track_number"`
		Track       int    `json:"track"`
		No          int    `json:"no"`
		Number      int    `json:"number"`
		Position    int    `json:"position"`
		Title       string `json:"title"`
		Artist      string `json:"artist"`
		Duration    string `json:"duration"`
	}
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return []PopTrackDTO{}
	}
	out := make([]PopTrackDTO, 0, len(entries))
	for i, e := range entries {
		disc := e.DiscNumber
		if disc <= 0 {
			disc = e.Disc
		}
		if disc <= 0 {
			disc = 1
		}
		track := e.TrackNumber
		if track <= 0 {
			track = e.Track
		}
		if track <= 0 {
			track = e.No
		}
		if track <= 0 {
			track = e.Number
		}
		if track <= 0 {
			track = e.Position
		}
		if track <= 0 {
			track = i + 1
		}
		out = append(out, PopTrackDTO{
			DiscNumber:  disc,
			TrackNumber: track,
			Title:       e.Title,
			Artist:      strings.TrimSpace(e.Artist),
			Duration:    e.Duration,
			HasLyrics:   lyricSet[storage.GalleryLyricTrackKey{DiscNumber: disc, TrackNumber: track}],
		})
	}
	return out
}
