package app

import (
	"context"
	"database/sql"
	"encoding/json"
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
// and storage.GalleryStore. It never writes to Core ledger tables.
type GalleryService struct {
	ledger *LedgerService
	assets *AssetService
	store  *storage.GalleryStore
	now    func() time.Time
}

// NewGalleryService builds a GalleryService backed by an open schema >= v5 DB.
func NewGalleryService(db *sql.DB, ledger *LedgerService, assets *AssetService) *GalleryService {
	if ledger == nil {
		ledger = NewLedgerService(db)
	}
	if assets == nil {
		assets = NewAssetService(db)
	}
	return &GalleryService{
		ledger: ledger,
		assets: assets,
		store:  storage.NewGalleryStore(db),
		now:    time.Now,
	}
}

// SetClock overrides the clock used by GalleryService and its underlying store.
func (s *GalleryService) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	s.now = fn
	s.store.SetClock(fn)
}

// --- DTOs ---

// PopTrackDTO exposes track metadata and a boolean lyrics indicator only.
// Full lyric text is never embedded in list/album responses (lazy-loaded via GetTrackLyrics).
type PopTrackDTO struct {
	DiscNumber  int    `json:"disc_number"`
	TrackNumber int    `json:"track_number"`
	Title       string `json:"title"`
	Duration    string `json:"duration,omitempty"`
	HasLyrics   bool   `json:"has_lyrics"`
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
	Badges               gallery.ArtistBadgeState     `json:"badges"`
	CelebratedStudioAt   *string                      `json:"celebrated_studio_at"`
	CelebratedVinylAt    *string                      `json:"celebrated_vinyl_at"`
	CelebratedLosslessAt *string                      `json:"celebrated_lossless_at"`
	Wishlist             []storage.GalleryWishlistRow `json:"wishlist"`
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
	albums     []PopAlbumDTO
	works      []storage.GalleryWorkRow
	worksByID  map[string]storage.GalleryWorkRow
	profiles   map[string]storage.GalleryArtistProfileRow
	activities map[string]storage.GalleryActivityRow
	workCovers map[string]storage.GalleryCoverRow
	artists    map[string]core.Artist
}

func (s *GalleryService) loadPopSnapshot(ctx context.Context) (*popLibrarySnapshot, error) {
	items, err := listAllActiveItems(ctx, s.ledger, storage.ItemFilter{})
	if err != nil {
		return nil, err
	}
	dupCounts, dupIndices := computeDuplicateIndex(items)

	statusMap := map[string]asset.ItemAssetStatus{}
	if s.assets != nil {
		statuses, _, serr := s.assets.ComputeStatuses(ctx, "")
		if serr != nil {
			return nil, serr
		}
		for _, st := range statuses {
			statusMap[st.ItemID] = st
		}
	}

	relProfilesList, err := s.store.ListReleaseProfiles(ctx)
	if err != nil {
		return nil, err
	}
	relProfiles := make(map[string]storage.GalleryReleaseProfileRow, len(relProfilesList))
	for _, p := range relProfilesList {
		relProfiles[p.ReleaseID] = p
	}

	works, err := s.store.ListWorks(ctx)
	if err != nil {
		return nil, err
	}
	worksByID := make(map[string]storage.GalleryWorkRow, len(works))
	for _, w := range works {
		worksByID[w.ID] = w
	}

	covers, err := s.store.ListAllCovers(ctx)
	if err != nil {
		return nil, err
	}
	workCovers := map[string]storage.GalleryCoverRow{}
	releaseCovers := map[string]storage.GalleryCoverRow{}
	for _, c := range covers {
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

	activitiesList, err := s.store.ListWorkActivities(ctx)
	if err != nil {
		return nil, err
	}
	activities := make(map[string]storage.GalleryActivityRow, len(activitiesList))
	for _, a := range activitiesList {
		activities[a.WorkID] = a
	}

	artistProfilesList, err := s.store.ListArtistProfiles(ctx)
	if err != nil {
		return nil, err
	}
	artistProfiles := make(map[string]storage.GalleryArtistProfileRow, len(artistProfilesList))
	for _, p := range artistProfilesList {
		artistProfiles[p.ArtistID] = p
	}

	// Group active items by release_id.
	itemsByRelease := map[string][]core.CollectionItem{}
	releaseOrder := []string{}
	for _, it := range items {
		if it.Status != core.ItemActive {
			continue
		}
		if _, seen := itemsByRelease[it.ReleaseID]; !seen {
			releaseOrder = append(releaseOrder, it.ReleaseID)
		}
		itemsByRelease[it.ReleaseID] = append(itemsByRelease[it.ReleaseID], it)
	}

	artistCache := map[string]core.Artist{}
	albumsByKey := map[string]*PopAlbumDTO{}
	albumKeys := []string{}

	for _, relID := range releaseOrder {
		profile, hasProfile := relProfiles[relID]
		repertoire := string(gallery.RepertoirePop)
		if hasProfile && profile.Repertoire != "" {
			repertoire = profile.Repertoire
		}
		// Strictly exclude classical releases; unprofiled releases default to pop.
		if repertoire == string(gallery.RepertoireClassical) {
			continue
		}

		rel, err := s.ledger.GetRelease(ctx, relID)
		if err != nil {
			return nil, err
		}
		relDTO := enrichReleaseDTO(ctx, s.ledger, rel, artistCache)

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

		lyricKeys, err := s.store.ListReleaseLyricTracks(ctx, relID)
		if err != nil {
			return nil, err
		}
		lyricSet := make(map[storage.GalleryLyricTrackKey]bool, len(lyricKeys))
		for _, k := range lyricKeys {
			lyricSet[k] = true
		}
		tracks := parseTracklistWithLyrics(profile.TracklistJSON, lyricSet)

		var credits []gallery.CreditEntry
		if strings.TrimSpace(profile.CreditsJSON) != "" {
			if parsed, perr := gallery.ParseCreditsJSON(profile.CreditsJSON); perr == nil {
				credits = parsed
			}
		}
		// Approved rule #1: ResolveArchiveTier downgrades pending_confirmation to minimal.
		archiveRes := gallery.ResolveArchiveTier(credits, profile.LinerNotes, string(rel.Status))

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

		contents, err := s.store.ListContentsByRelease(ctx, relID)
		if err != nil {
			return nil, err
		}

		var linkedWork *storage.GalleryWorkRow
		for i := range contents {
			if contents[i].Work.Kind == string(gallery.WorkKindAlbum) {
				w := contents[i].Work
				linkedWork = &w
				break
			}
		}
		if linkedWork == nil && len(contents) > 0 {
			w := contents[0].Work
			linkedWork = &w
		}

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
					if a, ok := artistCache[primaryArtist]; ok {
						artistDisplay = preferredArtistName(a)
					} else if a, aerr := s.ledger.GetArtist(ctx, primaryArtist); aerr == nil {
						artistCache[primaryArtist] = a
						artistDisplay = preferredArtistName(a)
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
				if act, ok := activities[linkedWork.ID]; ok {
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

	return &popLibrarySnapshot{
		albums:     albums,
		works:      works,
		worksByID:  worksByID,
		profiles:   artistProfiles,
		activities: activities,
		workCovers: workCovers,
		artists:    artistCache,
	}, nil
}

// ListPopAlbums returns all active non-classical albums aggregated by Work
// (or single unlinked release when gallery_release_contents has no mapping).
func (s *GalleryService) ListPopAlbums(ctx context.Context) (PopAlbumsResponse, error) {
	snap, err := s.loadPopSnapshot(ctx)
	if err != nil {
		return PopAlbumsResponse{}, err
	}
	return PopAlbumsResponse{
		Albums: snap.albums,
		Total:  len(snap.albums),
	}, nil
}

// GetPopToday evaluates daily curation strictly from real Pop works,
// gallery_activity timestamps, and recorded artist celebrations.
func (s *GalleryService) GetPopToday(ctx context.Context, now time.Time) (gallery.TodayCuration, error) {
	if now.IsZero() {
		now = s.now()
	}
	snap, err := s.loadPopSnapshot(ctx)
	if err != nil {
		return gallery.TodayCuration{}, err
	}

	seenWork := map[string]bool{}
	workInputs := make([]gallery.WorkCurationInput, 0, len(snap.albums))
	for _, a := range snap.albums {
		workID := a.ID
		if a.WorkID != "" {
			workID = a.WorkID
		}
		seenWork[workID] = true
		yr := 0
		if a.FirstReleaseYear != nil {
			yr = *a.FirstReleaseYear
		}
		lastViewed := ""
		if a.LastViewedAt != nil {
			lastViewed = *a.LastViewedAt
		}
		workInputs = append(workInputs, gallery.WorkCurationInput{
			WorkID:           workID,
			Title:            a.Title,
			ArtistID:         a.PrimaryArtistID,
			ArtistName:       a.ArtistDisplay,
			FirstReleaseYear: yr,
			FirstReleaseDate: a.FirstReleaseDate,
			LastViewedAt:     lastViewed,
		})
	}
	for _, w := range snap.works {
		if w.Kind != string(gallery.WorkKindAlbum) || seenWork[w.ID] {
			continue
		}
		yr := 0
		if w.FirstReleaseYear != nil {
			yr = *w.FirstReleaseYear
		}
		artistName := ""
		if w.PrimaryArtistID != "" {
			if a, ok := snap.artists[w.PrimaryArtistID]; ok {
				artistName = preferredArtistName(a)
			} else if a, aerr := s.ledger.GetArtist(ctx, w.PrimaryArtistID); aerr == nil {
				snap.artists[w.PrimaryArtistID] = a
				artistName = preferredArtistName(a)
			}
		}
		lastViewed := ""
		if act, ok := snap.activities[w.ID]; ok {
			lastViewed = act.LastViewedAt
		}
		workInputs = append(workInputs, gallery.WorkCurationInput{
			WorkID:           w.ID,
			Title:            w.Title,
			ArtistID:         w.PrimaryArtistID,
			ArtistName:       artistName,
			FirstReleaseYear: yr,
			FirstReleaseDate: w.FirstReleaseDate,
			LastViewedAt:     lastViewed,
		})
	}

	celebInputs := make([]gallery.ArtistCelebrationInput, 0, len(snap.profiles))
	for _, p := range snap.profiles {
		if p.CelebratedStudioAt == "" && p.CelebratedVinylAt == "" && p.CelebratedLosslessAt == "" {
			continue
		}
		artistName := ""
		if a, ok := snap.artists[p.ArtistID]; ok {
			artistName = preferredArtistName(a)
		} else if a, aerr := s.ledger.GetArtist(ctx, p.ArtistID); aerr == nil {
			snap.artists[p.ArtistID] = a
			artistName = preferredArtistName(a)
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
	snap, err := s.loadPopSnapshot(ctx)
	if err != nil {
		return PopArtistsResponse{}, err
	}
	allWishlist, err := s.store.ListAllWishlist(ctx)
	if err != nil {
		return PopArtistsResponse{}, err
	}
	wishlistByArtist := map[string][]storage.GalleryWishlistRow{}
	artistIDSet := map[string]bool{}
	for _, wl := range allWishlist {
		if wl.ArtistID == "" {
			continue
		}
		wishlistByArtist[wl.ArtistID] = append(wishlistByArtist[wl.ArtistID], wl)
		artistIDSet[wl.ArtistID] = true
	}
	for _, a := range snap.albums {
		if a.PrimaryArtistID != "" {
			artistIDSet[a.PrimaryArtistID] = true
		}
	}
	for _, w := range snap.works {
		if w.Kind == string(gallery.WorkKindAlbum) && w.PrimaryArtistID != "" {
			artistIDSet[w.PrimaryArtistID] = true
		}
	}
	for artistID := range snap.profiles {
		artistIDSet[artistID] = true
	}

	out := make([]PopArtistDTO, 0, len(artistIDSet))
	for artistID := range artistIDSet {
		art, ok := snap.artists[artistID]
		if !ok {
			var aerr error
			art, aerr = s.ledger.GetArtist(ctx, artistID)
			if aerr != nil {
				continue
			}
			snap.artists[artistID] = art
		}
		dto := buildPopArtistDTO(art, snap, wishlistByArtist[artistID])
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
	snap, err := s.loadPopSnapshot(ctx)
	if err != nil {
		return PopArtistDTO{}, err
	}
	wishlist, err := s.store.ListWishlistByArtist(ctx, artistID)
	if err != nil {
		return PopArtistDTO{}, err
	}
	return buildPopArtistDTO(art, snap, wishlist), nil
}

func buildPopArtistDTO(art core.Artist, snap *popLibrarySnapshot, wishlist []storage.GalleryWishlistRow) PopArtistDTO {
	if wishlist == nil {
		wishlist = []storage.GalleryWishlistRow{}
	}
	prof := snap.profiles[art.ID]

	ownedAlbumsByWork := map[string]PopAlbumDTO{}
	unlinkedAlbums := []PopAlbumDTO{}
	for _, a := range snap.albums {
		if a.PrimaryArtistID != art.ID {
			continue
		}
		if a.WorkID != "" {
			ownedAlbumsByWork[a.WorkID] = a
		} else {
			unlinkedAlbums = append(unlinkedAlbums, a)
		}
	}

	badgeWorks := []gallery.ArtistWorkBadgeInput{}
	artistWorks := []PopArtistWorkDTO{}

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

	seenWork := map[string]bool{}
	for _, w := range snap.works {
		if w.Kind != string(gallery.WorkKindAlbum) || w.PrimaryArtistID != art.ID {
			continue
		}
		seenWork[w.ID] = true
		var albumPtr *PopAlbumDTO
		owned := false
		covURL, rgb := "", ""
		if cov, ok := snap.workCovers[w.ID]; ok {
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
	badges := gallery.EvaluateArtistBadges(gallery.ArtistBadgeInput{
		ArtistID:            art.ID,
		StudioTotalOverride: override,
		Works:               badgeWorks,
	})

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
		Badges:               badges,
		CelebratedStudioAt:   stringPtrOrNil(prof.CelebratedStudioAt),
		CelebratedVinylAt:    stringPtrOrNil(prof.CelebratedVinylAt),
		CelebratedLosslessAt: stringPtrOrNil(prof.CelebratedLosslessAt),
		Wishlist:             wishlist,
		Works:                artistWorks,
	}
}

// GetArtistProfile returns an artist's gallery profile metadata (or core.ErrNotFound).
func (s *GalleryService) GetArtistProfile(ctx context.Context, artistID string) (storage.GalleryArtistProfileRow, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return storage.GalleryArtistProfileRow{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	return s.store.GetArtistProfile(ctx, artistID)
}

// GetTrackLyrics lazy-loads one track's lyrics row (returns core.ErrNotFound if absent).
func (s *GalleryService) GetTrackLyrics(ctx context.Context, releaseID string, disc, track int) (storage.GalleryTrackLyricsRow, error) {
	releaseID = strings.TrimSpace(releaseID)
	if releaseID == "" || disc < 1 || track < 1 {
		return storage.GalleryTrackLyricsRow{}, fmt.Errorf("%w: release_id is required and disc/track must be >= 1", core.ErrInvalidInput)
	}
	return s.store.GetTrackLyrics(ctx, releaseID, disc, track)
}

// GetCover fetches cover metadata by ID (returns core.ErrNotFound if absent).
func (s *GalleryService) GetCover(ctx context.Context, coverID string) (storage.GalleryCoverRow, error) {
	coverID = strings.TrimSpace(coverID)
	if coverID == "" {
		return storage.GalleryCoverRow{}, fmt.Errorf("%w: cover id is required", core.ErrInvalidInput)
	}
	return s.store.GetCover(ctx, coverID)
}

// --- Catalog & lightweight state write orchestration ---

// UpsertWork writes a gallery_works row and, when kind == "album", automatically
// ensures 1 default gallery_recordings row exists (reusing an existing one).
func (s *GalleryService) UpsertWork(ctx context.Context, row storage.GalleryWorkRow) (storage.GalleryWorkRow, error) {
	saved, err := s.store.UpsertWork(ctx, row)
	if err != nil {
		return storage.GalleryWorkRow{}, err
	}
	if saved.Kind == string(gallery.WorkKindAlbum) {
		if _, err := s.EnsureAlbumDefaultRecording(ctx, saved.ID); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

// EnsureAlbumDefaultRecording ensures an album-kind gallery_works row has at
// least 1 gallery_recordings row, reusing an existing recording when present.
func (s *GalleryService) EnsureAlbumDefaultRecording(ctx context.Context, workID string) (storage.GalleryRecordingRow, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return storage.GalleryRecordingRow{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}
	work, err := s.store.GetWork(ctx, workID)
	if err != nil {
		return storage.GalleryRecordingRow{}, err
	}
	if work.Kind != string(gallery.WorkKindAlbum) {
		return storage.GalleryRecordingRow{}, fmt.Errorf("%w: work %q has kind %q, expected album", core.ErrInvalidInput, workID, work.Kind)
	}
	existing, err := s.store.ListRecordingsByWork(ctx, workID)
	if err != nil {
		return storage.GalleryRecordingRow{}, err
	}
	if len(existing) > 0 {
		return existing[0].Recording, nil
	}
	recID, err := core.NewUUIDv4()
	if err != nil {
		return storage.GalleryRecordingRow{}, err
	}
	return s.store.UpsertRecording(ctx, storage.GalleryRecordingRow{
		ID:                 recID,
		WorkID:             workID,
		PerformersJSON:     "[]",
		RecordingYearStart: work.FirstReleaseYear,
		RecordingYearEnd:   work.FirstReleaseYear,
		AudioChannel:       string(gallery.AudioChannelUnknown),
	})
}

// RecordWorkView records a view in gallery_activity without modifying gallery_works.
func (s *GalleryService) RecordWorkView(ctx context.Context, workID string) (storage.GalleryActivityRow, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return storage.GalleryActivityRow{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}
	if _, err := s.store.GetWork(ctx, workID); err != nil {
		return storage.GalleryActivityRow{}, err
	}
	return s.store.TouchWorkView(ctx, workID)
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
	return s.store.UpsertWishlistItem(ctx, storage.GalleryWishlistRow{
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
	return s.store.DeleteWishlistItem(ctx, id)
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
	if _, err := s.ledger.GetArtist(ctx, artistID); err != nil {
		return RecordCelebrationResult{}, err
	}
	ts, newly, err := s.store.RecordCelebration(ctx, artistID, badge)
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

func preferredArtistName(a core.Artist) string {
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
			Duration:    e.Duration,
			HasLyrics:   lyricSet[storage.GalleryLyricTrackKey{DiscNumber: disc, TrackNumber: track}],
		})
	}
	return out
}
