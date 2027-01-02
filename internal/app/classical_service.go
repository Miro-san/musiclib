package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// ClassicalService builds strictly read-only HTTP DTOs for Classical Hall
// (P1-P3 and Command-K search index). Every nullable scalar uses *string / *int
// without omitempty so missing values serialize as explicit JSON null; every
// slice is initialized non-nil so empty collections serialize as [].
type ClassicalService struct {
	ledger    *LedgerService
	assets    *AssetService
	readStore *storage.GalleryStore
}

// NewClassicalService builds a ClassicalService backed by an open schema >= v7 DB.
func NewClassicalService(readDB *sql.DB, ledger *LedgerService, assets *AssetService) *ClassicalService {
	if ledger == nil {
		ledger = NewLedgerService(readDB)
	}
	if assets == nil {
		assets = NewAssetService(readDB)
	}
	return &ClassicalService{
		ledger:    ledger,
		assets:    assets,
		readStore: storage.NewGalleryStore(readDB),
	}
}

// --- DTOs matching MusicLib_Classical_Hall_Contract_V3.2.md §3.2 ---

// ClassicalSummaryDTO carries P1 aggregate counts (no release_count or item_count).
type ClassicalSummaryDTO struct {
	ComposerCount  int `json:"composer_count"`
	WorkCount      int `json:"work_count"`
	RecordingCount int `json:"recording_count"`
}

// ClassicalCurationWorkDTO summarizes one multi-recording work for P1 curation.
type ClassicalCurationWorkDTO struct {
	WorkID              string  `json:"work_id"`
	ComposerArtistID    string  `json:"composer_artist_id"`
	ComposerDisplayName string  `json:"composer_display_name"`
	Title               string  `json:"title"`
	Nickname            *string `json:"nickname"`
	CatalogueSystem     *string `json:"catalogue_system"`
	CatalogueNumber     *string `json:"catalogue_number"`
	RecordingCount      int     `json:"recording_count"`
}

// ClassicalComposerDTO summarizes one composer on P1 (no release_count or item_count).
type ClassicalComposerDTO struct {
	ArtistID       string  `json:"artist_id"`
	CanonicalName  string  `json:"canonical_name"`
	DisplayName    string  `json:"display_name"`
	Era            *string `json:"era"`
	BirthYear      *int    `json:"birth_year"`
	DeathYear      *int    `json:"death_year"`
	WorkCount      int     `json:"work_count"`
	RecordingCount int     `json:"recording_count"`
	HeroImageURL   *string `json:"hero_image_url"`
}

// ClassicalComposersResponse is the payload for GET /api/v1/classical/composers.
type ClassicalComposersResponse struct {
	Summary              ClassicalSummaryDTO               `json:"summary"`
	CurationWorks        []ClassicalCurationWorkDTO        `json:"curation_works"`
	Composers            []ClassicalComposerDTO            `json:"composers"`
	UncataloguedReleases []ClassicalUncataloguedReleaseDTO `json:"uncatalogued_releases"`
}

// ClassicalComposerProfileDTO describes the composer header on P2.
type ClassicalComposerProfileDTO struct {
	ArtistID      string  `json:"artist_id"`
	CanonicalName string  `json:"canonical_name"`
	DisplayName   string  `json:"display_name"`
	Era           *string `json:"era"`
	BirthYear     *int    `json:"birth_year"`
	DeathYear     *int    `json:"death_year"`
	HeroImageURL  *string `json:"hero_image_url"`
	BioShort      *string `json:"bio_short,omitempty"`
}

// ClassicalComposerWorkDTO summarizes one composition on P2 (no release_count or item_count).
type ClassicalComposerWorkDTO struct {
	WorkID              string  `json:"work_id"`
	Title               string  `json:"title"`
	OriginalTitle       *string `json:"original_title"`
	Nickname            *string `json:"nickname"`
	CatalogueSystem     *string `json:"catalogue_system"`
	CatalogueNumber     *string `json:"catalogue_number"`
	WorkForm            *string `json:"work_form"`
	KeySignature        *string `json:"key_signature"`
	CompositionYearText *string `json:"composition_year_text"`
	RecordingCount      int     `json:"recording_count"`
	HasLive             bool    `json:"has_live"`
	HasExcerptOnly      bool    `json:"has_excerpt_only"`
	CoverURL            *string `json:"cover_url,omitempty"`
}

// ClassicalComposerWorksResponse is the payload for GET /api/v1/classical/composers/{artist_id}/works.
type ClassicalComposerWorksResponse struct {
	Composer ClassicalComposerProfileDTO `json:"composer"`
	Works    []ClassicalComposerWorkDTO  `json:"works"`
}

// ClassicalWorkHeaderDTO describes the work header on P3.
type ClassicalWorkHeaderDTO struct {
	WorkID                string  `json:"work_id"`
	ComposerArtistID      string  `json:"composer_artist_id"`
	ComposerDisplayName   string  `json:"composer_display_name"`
	ComposerCanonicalName string  `json:"composer_canonical_name"`
	Title                 string  `json:"title"`
	OriginalTitle         *string `json:"original_title"`
	Nickname              *string `json:"nickname"`
	CatalogueSystem       *string `json:"catalogue_system"`
	CatalogueNumber       *string `json:"catalogue_number"`
	WorkForm              *string `json:"work_form"`
	KeySignature          *string `json:"key_signature"`
	CompositionYearText   *string `json:"composition_year_text"`
}

// ClassicalDigitalCopyDTO describes one B2 digital copy attached to an Item on P3.
type ClassicalDigitalCopyDTO struct {
	ID            string  `json:"id"`
	Provenance    string  `json:"provenance"`
	FormatSummary *string `json:"format_summary"`
	VerifyStatus  string  `json:"verify_status"`
	HasBackup     bool    `json:"has_backup"`
}

// ClassicalCollectionItemDTO describes one active collection item on P3.
type ClassicalCollectionItemDTO struct {
	ID            string                    `json:"id"`
	Kind          string                    `json:"kind"`
	Status        string                    `json:"status"`
	Condition     *string                   `json:"condition"`
	ShelfLocation *string                   `json:"shelf_location"`
	AcquiredOn    *string                   `json:"acquired_on"`
	Notes         *string                   `json:"notes"`
	DigitalCopies []ClassicalDigitalCopyDTO `json:"digital_copies"`
}

// ClassicalRecordingReleaseDTO describes one classical release carrying a recording on P3.
type ClassicalRecordingReleaseDTO struct {
	ReleaseID     string                       `json:"release_id"`
	ContentID     string                       `json:"content_id"`
	Title         string                       `json:"title"`
	Label         *string                      `json:"label"`
	CatalogNumber *string                      `json:"catalog_number"`
	ReleaseYear   *int                         `json:"release_year"`
	Country       *string                      `json:"country"`
	Format        *string                      `json:"format"`
	Status        string                       `json:"status"`
	Notes         *string                      `json:"notes"`
	IsBoxSet      bool                         `json:"is_box_set"`
	DiscCount     *int                         `json:"disc_count"`
	EditionNote   *string                      `json:"edition_note,omitempty"`
	ReviewBadges  []string                     `json:"review_badges,omitempty"`
	DiscStart     *int                         `json:"disc_start"`
	DiscEnd       *int                         `json:"disc_end"`
	TrackStart    *int                         `json:"track_start"`
	TrackEnd      *int                         `json:"track_end"`
	CoverURL      *string                      `json:"cover_url"`
	Tracks        []PopTrackDTO                `json:"tracks,omitempty"`
	Items         []ClassicalCollectionItemDTO `json:"items"`
}

// ClassicalRecordingDTO describes one deduplicated recording on P3.
type ClassicalRecordingDTO struct {
	RecordingID        string                         `json:"recording_id"`
	Performers         []gallery.Performer            `json:"performers"`
	RecordingYearStart *int                           `json:"recording_year_start"`
	RecordingYearEnd   *int                           `json:"recording_year_end"`
	RecordingDateText  *string                        `json:"recording_date_text"`
	RecordingVenue     *string                        `json:"recording_venue"`
	AudioChannel       string                         `json:"audio_channel"`
	IsLive             bool                           `json:"is_live"`
	IsExcerpt          bool                           `json:"is_excerpt"`
	ExcerptNote        *string                        `json:"excerpt_note"`
	PersonalNote       *string                        `json:"personal_note"`
	Releases           []ClassicalRecordingReleaseDTO `json:"releases"`
}

// ClassicalWorkDetailResponse is the payload for GET /api/v1/classical/works/{work_id}.
type ClassicalWorkDetailResponse struct {
	Work       ClassicalWorkHeaderDTO  `json:"work"`
	Recordings []ClassicalRecordingDTO `json:"recordings"`
}

// ClassicalSearchWorkDTO is a work entry inside search-index.
type ClassicalSearchWorkDTO struct {
	WorkID              string   `json:"work_id"`
	ComposerArtistID    string   `json:"composer_artist_id"`
	ComposerDisplayName string   `json:"composer_display_name"`
	Title               string   `json:"title"`
	OriginalTitle       *string  `json:"original_title"`
	Nickname            *string  `json:"nickname"`
	CatalogueSystem     *string  `json:"catalogue_system"`
	CatalogueNumber     *string  `json:"catalogue_number"`
	Aliases             []string `json:"aliases"`
}

// ClassicalSearchComposerDTO is a composer entry inside search-index.
type ClassicalSearchComposerDTO struct {
	ArtistID      string   `json:"artist_id"`
	CanonicalName string   `json:"canonical_name"`
	DisplayName   string   `json:"display_name"`
	Era           *string  `json:"era"`
	Aliases       []string `json:"aliases"`
}

// ClassicalSearchPerformerDTO is a performer entry inside search-index.
type ClassicalSearchPerformerDTO struct {
	ArtistID           *string  `json:"artist_id"`
	Name               string   `json:"name"`
	Roles              []string `json:"roles"`
	Aliases            []string `json:"aliases"`
	RecordingCount     int      `json:"recording_count"`
	PrimaryWorkID      string   `json:"primary_work_id"`
	PrimaryRecordingID string   `json:"primary_recording_id"`
}

// ClassicalSearchReleaseDTO is a release entry inside search-index.
type ClassicalSearchReleaseDTO struct {
	ReleaseID     string  `json:"release_id"`
	CatalogNumber *string `json:"catalog_number"`
	Label         *string `json:"label"`
	Title         string  `json:"title"`
	ReleaseYear   *int    `json:"release_year"`
	IsBoxSet      bool    `json:"is_box_set"`
	WorkID        string  `json:"work_id"`
	RecordingID   string  `json:"recording_id"`
}

// ClassicalSearchNoteDTO is a personal/item note entry inside search-index.
type ClassicalSearchNoteDTO struct {
	Scope       string  `json:"scope"`
	Snippet     string  `json:"snippet"`
	WorkID      string  `json:"work_id"`
	WorkTitle   string  `json:"work_title"`
	RecordingID string  `json:"recording_id"`
	ReleaseID   *string `json:"release_id"`
	ItemID      *string `json:"item_id"`
}

// ClassicalSearchIndexResponse is the payload for GET /api/v1/classical/search-index.
type ClassicalSearchIndexResponse struct {
	Works      []ClassicalSearchWorkDTO      `json:"works"`
	Composers  []ClassicalSearchComposerDTO  `json:"composers"`
	Performers []ClassicalSearchPerformerDTO `json:"performers"`
	Releases   []ClassicalSearchReleaseDTO   `json:"releases"`
	Notes      []ClassicalSearchNoteDTO      `json:"notes"`
}

// --- Read-only endpoint orchestration ---

// ListComposers serves GET /api/v1/classical/composers (P1).
func (s *ClassicalService) ListComposers(ctx context.Context) (ClassicalComposersResponse, error) {
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{})
	if err != nil {
		return ClassicalComposersResponse{}, err
	}

	activeRecsByWork := activeRecordingsByWork(batch)

	composerWorkCount := make(map[string]int)
	composerRecCount := make(map[string]int)
	curation := make([]ClassicalCurationWorkDTO, 0)
	totalWorks := 0
	totalRecordings := 0

	for workID, recs := range activeRecsByWork {
		if len(recs) == 0 {
			continue
		}
		w, ok := batch.Works[workID]
		if !ok || w.Kind != string(gallery.WorkKindComposition) {
			continue
		}
		totalWorks++
		totalRecordings += len(recs)
		composerID := strings.TrimSpace(w.PrimaryArtistID)
		if composerID != "" {
			composerWorkCount[composerID]++
			composerRecCount[composerID] += len(recs)
		}
		if len(recs) >= 2 {
			curation = append(curation, ClassicalCurationWorkDTO{
				WorkID:              w.ID,
				ComposerArtistID:    composerID,
				ComposerDisplayName: classicalArtistDisplay(batch.Artists, composerID),
				Title:               w.Title,
				Nickname:            stringPtrOrNil(w.Nickname),
				CatalogueSystem:     stringPtrOrNil(w.CatalogueSystem),
				CatalogueNumber:     stringPtrOrNil(w.CatalogueNumber),
				RecordingCount:      len(recs),
			})
		}
	}

	sort.Slice(curation, func(i, j int) bool {
		if curation[i].RecordingCount != curation[j].RecordingCount {
			return curation[i].RecordingCount > curation[j].RecordingCount
		}
		if curation[i].Title != curation[j].Title {
			return curation[i].Title < curation[j].Title
		}
		return curation[i].WorkID < curation[j].WorkID
	})

	composers := make([]ClassicalComposerDTO, 0, len(composerWorkCount))
	for artistID, wc := range composerWorkCount {
		art := batch.Artists[artistID]
		prof := batch.ArtistProfiles[artistID]
		composers = append(composers, ClassicalComposerDTO{
			ArtistID:       artistID,
			CanonicalName:  art.CanonicalName,
			DisplayName:    preferredArtistDisplay(art),
			Era:            stringPtrOrNil(prof.Era),
			BirthYear:      copyIntPtr(prof.BirthYear),
			DeathYear:      copyIntPtr(prof.DeathYear),
			WorkCount:      wc,
			RecordingCount: composerRecCount[artistID],
			HeroImageURL:   classicalHeroURL(artistID, prof.HeroImageRelPath),
		})
	}

	sort.Slice(composers, func(i, j int) bool {
		ei := eraSortOrder(composers[i].Era)
		ej := eraSortOrder(composers[j].Era)
		if ei != ej {
			return ei < ej
		}
		bi := intOrMax(composers[i].BirthYear)
		bj := intOrMax(composers[j].BirthYear)
		if bi != bj {
			return bi < bj
		}
		if composers[i].CanonicalName != composers[j].CanonicalName {
			return composers[i].CanonicalName < composers[j].CanonicalName
		}
		return composers[i].ArtistID < composers[j].ArtistID
	})

	uncatalogued, err := s.loadUncataloguedDTOs(ctx)
	if err != nil {
		return ClassicalComposersResponse{}, err
	}

	return ClassicalComposersResponse{
		Summary: ClassicalSummaryDTO{
			ComposerCount:  len(composers),
			WorkCount:      totalWorks,
			RecordingCount: totalRecordings,
		},
		CurationWorks:        curation,
		Composers:            composers,
		UncataloguedReleases: uncatalogued,
	}, nil
}

// GetComposerWorks serves GET /api/v1/classical/composers/{artist_id}/works (P2).
func (s *ClassicalService) GetComposerWorks(ctx context.Context, artistID string) (ClassicalComposerWorksResponse, error) {
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return ClassicalComposerWorksResponse{}, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{})
	if err != nil {
		return ClassicalComposerWorksResponse{}, err
	}
	art, ok := batch.Artists[artistID]
	if !ok {
		return ClassicalComposerWorksResponse{}, fmt.Errorf("%w: composer %q", core.ErrNotFound, artistID)
	}
	prof := batch.ArtistProfiles[artistID]

	activeRecsByWork := activeRecordingsByWork(batch)
	releaseCoverByWork := make(map[string]string)
	for _, slot := range batch.Contents {
		rec, exists := batch.Recordings[slot.RecordingID]
		if !exists {
			continue
		}
		if _, already := releaseCoverByWork[rec.WorkID]; already {
			continue
		}
		if covID, ok := batch.ReleaseCovers[slot.ReleaseID]; ok && covID != "" {
			releaseCoverByWork[rec.WorkID] = covID
		}
	}
	works := make([]ClassicalComposerWorkDTO, 0)
	for workID, recs := range activeRecsByWork {
		if len(recs) == 0 {
			continue
		}
		w, exists := batch.Works[workID]
		if !exists || w.Kind != string(gallery.WorkKindComposition) || w.PrimaryArtistID != artistID {
			continue
		}
		hasLive := false
		allExcerpt := true
		for _, recID := range recs {
			rec := batch.Recordings[recID]
			if rec.IsLive {
				hasLive = true
			}
			if !rec.IsExcerpt {
				allExcerpt = false
			}
		}
		var covURL *string
		if covID, ok := batch.WorkCovers[workID]; ok && covID != "" {
			u := coverURL(covID)
			covURL = &u
		} else if covID, ok := releaseCoverByWork[workID]; ok && covID != "" {
			u := coverURL(covID)
			covURL = &u
		}
		works = append(works, ClassicalComposerWorkDTO{
			WorkID:              w.ID,
			Title:               w.Title,
			OriginalTitle:       stringPtrOrNil(w.OriginalTitle),
			Nickname:            stringPtrOrNil(w.Nickname),
			CatalogueSystem:     stringPtrOrNil(w.CatalogueSystem),
			CatalogueNumber:     stringPtrOrNil(w.CatalogueNumber),
			WorkForm:            stringPtrOrNil(w.WorkForm),
			KeySignature:        stringPtrOrNil(w.KeySignature),
			CompositionYearText: stringPtrOrNil(w.CompositionYearText),
			RecordingCount:      len(recs),
			HasLive:             hasLive,
			HasExcerptOnly:      len(recs) > 0 && allExcerpt,
			CoverURL:            covURL,
		})
	}

	sort.Slice(works, func(i, j int) bool {
		if c := compareNullLastStr(works[i].WorkForm, works[j].WorkForm); c != 0 {
			return c < 0
		}
		if c := compareNullLastStr(works[i].CatalogueSystem, works[j].CatalogueSystem); c != 0 {
			return c < 0
		}
		if c := compareNullLastStr(works[i].CatalogueNumber, works[j].CatalogueNumber); c != 0 {
			return c < 0
		}
		if c := compareNullLastStr(works[i].CompositionYearText, works[j].CompositionYearText); c != 0 {
			return c < 0
		}
		if works[i].Title != works[j].Title {
			return works[i].Title < works[j].Title
		}
		return works[i].WorkID < works[j].WorkID
	})

	return ClassicalComposerWorksResponse{
		Composer: ClassicalComposerProfileDTO{
			ArtistID:      art.ID,
			CanonicalName: art.CanonicalName,
			DisplayName:   preferredArtistDisplay(art),
			Era:           stringPtrOrNil(prof.Era),
			BirthYear:     copyIntPtr(prof.BirthYear),
			DeathYear:     copyIntPtr(prof.DeathYear),
			HeroImageURL:  classicalHeroURL(art.ID, prof.HeroImageRelPath),
			BioShort:      stringPtrOrNil(prof.BioShort),
		},
		Works: works,
	}, nil
}

// GetWorkDetail serves GET /api/v1/classical/works/{work_id} (P3).
func (s *ClassicalService) GetWorkDetail(ctx context.Context, workID string) (ClassicalWorkDetailResponse, error) {
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return ClassicalWorkDetailResponse{}, fmt.Errorf("%w: work_id is required", core.ErrInvalidInput)
	}
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{
		IncludeAssets: true,
	})
	if err != nil {
		return ClassicalWorkDetailResponse{}, err
	}
	w, ok := batch.Works[workID]
	if !ok || w.Kind != string(gallery.WorkKindComposition) {
		return ClassicalWorkDetailResponse{}, fmt.Errorf("%w: classical work %q", core.ErrNotFound, workID)
	}

	composerID := strings.TrimSpace(w.PrimaryArtistID)
	composerArt := batch.Artists[composerID]

	header := ClassicalWorkHeaderDTO{
		WorkID:                w.ID,
		ComposerArtistID:      composerID,
		ComposerDisplayName:   preferredArtistDisplay(composerArt),
		ComposerCanonicalName: composerArt.CanonicalName,
		Title:                 w.Title,
		OriginalTitle:         stringPtrOrNil(w.OriginalTitle),
		Nickname:              stringPtrOrNil(w.Nickname),
		CatalogueSystem:       stringPtrOrNil(w.CatalogueSystem),
		CatalogueNumber:       stringPtrOrNil(w.CatalogueNumber),
		WorkForm:              stringPtrOrNil(w.WorkForm),
		KeySignature:          stringPtrOrNil(w.KeySignature),
		CompositionYearText:   stringPtrOrNil(w.CompositionYearText),
	}

	// Group active classical release_contents slots by recording_id for this work.
	slotsByRec := make(map[string][]storage.GalleryReleaseContentRow)
	for _, rc := range batch.Contents {
		rec, exists := batch.Recordings[rc.RecordingID]
		if !exists || rec.WorkID != workID {
			continue
		}
		if len(batch.ItemsByRelease[rc.ReleaseID]) == 0 {
			continue
		}
		slotsByRec[rc.RecordingID] = append(slotsByRec[rc.RecordingID], rc)
	}

	recordings := make([]ClassicalRecordingDTO, 0, len(slotsByRec))
	for recID, slots := range slotsByRec {
		rec := batch.Recordings[recID]
		performers := parseNormalizedPerformers(rec.PerformersJSON)

		releaseDTOs := make([]ClassicalRecordingReleaseDTO, 0, len(slots))
		for _, slot := range slots {
			relWrap, exists := batch.Releases[slot.ReleaseID]
			if !exists {
				continue
			}
			rel := relWrap.Release
			var covURL *string
			if covID, hasCov := batch.ReleaseCovers[rel.ID]; hasCov && covID != "" {
				u := coverURL(covID)
				covURL = &u
			}

			rawItems := batch.ItemsByRelease[rel.ID]
			itemDTOs := make([]ClassicalCollectionItemDTO, 0, len(rawItems))
			for _, it := range rawItems {
				if it.Status != core.ItemActive {
					continue
				}
				rawCopies := batch.DigitalCopies[it.ID]
				copyDTOs := make([]ClassicalDigitalCopyDTO, 0, len(rawCopies))
				for _, dc := range rawCopies {
					verifyStatus, hasBackup := deriveClassicalCopyStatus(
						batch.FileSetsByCopy[dc.ID],
						batch.MatchedBackupPairs,
					)
					copyDTOs = append(copyDTOs, ClassicalDigitalCopyDTO{
						ID:            dc.ID,
						Provenance:    dc.Provenance,
						FormatSummary: stringPtrOrNil(dc.FormatSummary),
						VerifyStatus:  verifyStatus,
						HasBackup:     hasBackup,
					})
				}
				itemDTOs = append(itemDTOs, ClassicalCollectionItemDTO{
					ID:            it.ID,
					Kind:          string(it.Kind),
					Status:        string(it.Status),
					Condition:     stringPtrOrNil(it.Condition),
					ShelfLocation: stringPtrOrNil(it.ShelfLocation),
					AcquiredOn:    stringPtrOrNil(it.AcquiredOn),
					Notes:         stringPtrOrNil(it.Notes),
					DigitalCopies: copyDTOs,
				})
			}

			var tracks []PopTrackDTO
			if strings.TrimSpace(relWrap.TracklistJSON) != "" {
				parsed := parseTracklistWithLyrics(relWrap.TracklistJSON, nil)
				if len(parsed) > 0 {
					tracks = parsed
				}
			}

			releaseDTOs = append(releaseDTOs, ClassicalRecordingReleaseDTO{
				ReleaseID:     rel.ID,
				ContentID:     slot.ID,
				Title:         rel.Title,
				Label:         stringPtrOrNil(rel.Label),
				CatalogNumber: stringPtrOrNil(rel.CatalogNumber),
				ReleaseYear:   copyIntPtr(rel.ReleaseYear),
				Country:       stringPtrOrNil(rel.Country),
				Format:        stringPtrOrNil(rel.Format),
				Status:        string(rel.Status),
				Notes:         stringPtrOrNil(rel.Notes),
				IsBoxSet:      relWrap.IsBoxSet,
				DiscCount:     copyIntPtr(relWrap.DiscCount),
				EditionNote:   stringPtrOrNil(relWrap.EditionNote),
				ReviewBadges:  nilIfEmptyStrings(parseStringArrayJSON(relWrap.ReviewBadgesJSON)),
				DiscStart:     copyIntPtr(slot.DiscStart),
				DiscEnd:       copyIntPtr(slot.DiscEnd),
				TrackStart:    copyIntPtr(slot.TrackStart),
				TrackEnd:      copyIntPtr(slot.TrackEnd),
				CoverURL:      covURL,
				Tracks:        tracks,
				Items:         itemDTOs,
			})
		}

		sort.Slice(releaseDTOs, func(i, j int) bool {
			yi := intOrMax(releaseDTOs[i].ReleaseYear)
			yj := intOrMax(releaseDTOs[j].ReleaseYear)
			if yi != yj {
				return yi < yj
			}
			if releaseDTOs[i].Title != releaseDTOs[j].Title {
				return releaseDTOs[i].Title < releaseDTOs[j].Title
			}
			if releaseDTOs[i].ReleaseID != releaseDTOs[j].ReleaseID {
				return releaseDTOs[i].ReleaseID < releaseDTOs[j].ReleaseID
			}
			return releaseDTOs[i].ContentID < releaseDTOs[j].ContentID
		})

		audioChannel := rec.AudioChannel
		if audioChannel == "" {
			audioChannel = string(gallery.AudioChannelUnknown)
		}

		recordings = append(recordings, ClassicalRecordingDTO{
			RecordingID:        rec.ID,
			Performers:         performers,
			RecordingYearStart: copyIntPtr(rec.RecordingYearStart),
			RecordingYearEnd:   copyIntPtr(rec.RecordingYearEnd),
			RecordingDateText:  stringPtrOrNil(rec.RecordingDateText),
			RecordingVenue:     stringPtrOrNil(rec.RecordingVenue),
			AudioChannel:       audioChannel,
			IsLive:             rec.IsLive,
			IsExcerpt:          rec.IsExcerpt,
			ExcerptNote:        stringPtrOrNil(rec.ExcerptNote),
			PersonalNote:       stringPtrOrNil(rec.PersonalNote),
			Releases:           releaseDTOs,
		})
	}

	sort.Slice(recordings, func(i, j int) bool {
		yi := intOrMax(recordings[i].RecordingYearStart)
		yj := intOrMax(recordings[j].RecordingYearStart)
		if yi != yj {
			return yi < yj
		}
		if c := compareNullLastStr(recordings[i].RecordingDateText, recordings[j].RecordingDateText); c != 0 {
			return c < 0
		}
		return recordings[i].RecordingID < recordings[j].RecordingID
	})

	return ClassicalWorkDetailResponse{
		Work:       header,
		Recordings: recordings,
	}, nil
}

// GetSearchIndex serves GET /api/v1/classical/search-index (Command-K).
func (s *ClassicalService) GetSearchIndex(ctx context.Context) (ClassicalSearchIndexResponse, error) {
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{
		IncludeAliases: true,
	})
	if err != nil {
		return ClassicalSearchIndexResponse{}, err
	}

	activeRecsByWork := activeRecordingsByWork(batch)

	// Determine the primary (first position ASC) classical content slot per active release.
	primarySlotByRelease := make(map[string]storage.GalleryReleaseContentRow)
	for _, rc := range batch.Contents {
		if len(batch.ItemsByRelease[rc.ReleaseID]) == 0 {
			continue
		}
		if _, exists := primarySlotByRelease[rc.ReleaseID]; !exists {
			primarySlotByRelease[rc.ReleaseID] = rc
		}
	}

	// 1. Works & 2. Composers (only active classical compositions & their composers).
	works := make([]ClassicalSearchWorkDTO, 0, len(activeRecsByWork))
	composerSet := make(map[string]bool)

	type perfAgg struct {
		artistID    *string
		name        string
		roleSet     map[string]bool
		recSet      map[string]bool
		primaryYear int
		primaryWork string
		primaryRec  string
		hasPrimary  bool
	}
	perfMap := make(map[string]*perfAgg)
	notes := make([]ClassicalSearchNoteDTO, 0)

	for workID, recIDs := range activeRecsByWork {
		if len(recIDs) == 0 {
			continue
		}
		w, ok := batch.Works[workID]
		if !ok || w.Kind != string(gallery.WorkKindComposition) {
			continue
		}
		composerID := strings.TrimSpace(w.PrimaryArtistID)
		if composerID != "" {
			composerSet[composerID] = true
		}
		works = append(works, ClassicalSearchWorkDTO{
			WorkID:              w.ID,
			ComposerArtistID:    composerID,
			ComposerDisplayName: classicalArtistDisplay(batch.Artists, composerID),
			Title:               w.Title,
			OriginalTitle:       stringPtrOrNil(w.OriginalTitle),
			Nickname:            stringPtrOrNil(w.Nickname),
			CatalogueSystem:     stringPtrOrNil(w.CatalogueSystem),
			CatalogueNumber:     stringPtrOrNil(w.CatalogueNumber),
			Aliases:             parseStringArrayJSON(w.TitleAliasesJSON),
		})

		for _, recID := range recIDs {
			rec := batch.Recordings[recID]
			recYear := -1
			if rec.RecordingYearStart != nil {
				recYear = *rec.RecordingYearStart
			}

			// Aggregate performers across active recordings.
			for _, p := range parseNormalizedPerformers(rec.PerformersJSON) {
				var key string
				if p.ArtistID != nil {
					key = "id:" + *p.ArtistID
				} else {
					key = "name:" + strings.ToLower(p.Name)
				}
				agg, exists := perfMap[key]
				if !exists {
					agg = &perfAgg{
						artistID: copyStringPtr(p.ArtistID),
						name:     p.Name,
						roleSet:  make(map[string]bool),
						recSet:   make(map[string]bool),
					}
					perfMap[key] = agg
				}
				agg.roleSet[string(p.Role)] = true
				agg.recSet[rec.ID] = true
				if !agg.hasPrimary || isBetterPrimaryRecording(recYear, w.ID, rec.ID, agg.primaryYear, agg.primaryWork, agg.primaryRec) {
					agg.hasPrimary = true
					agg.primaryYear = recYear
					agg.primaryWork = w.ID
					agg.primaryRec = rec.ID
				}
			}

			// Recording-level personal notes.
			if note := strings.TrimSpace(rec.PersonalNote); note != "" {
				notes = append(notes, ClassicalSearchNoteDTO{
					Scope:       "recording",
					Snippet:     note,
					WorkID:      w.ID,
					WorkTitle:   w.Title,
					RecordingID: rec.ID,
					ReleaseID:   nil,
					ItemID:      nil,
				})
			}
		}
	}

	sort.Slice(works, func(i, j int) bool {
		if works[i].Title != works[j].Title {
			return works[i].Title < works[j].Title
		}
		return works[i].WorkID < works[j].WorkID
	})

	composers := make([]ClassicalSearchComposerDTO, 0, len(composerSet))
	for artistID := range composerSet {
		art := batch.Artists[artistID]
		prof := batch.ArtistProfiles[artistID]
		aliases := dedupeStrings(batch.ArtistAliases[artistID])
		composers = append(composers, ClassicalSearchComposerDTO{
			ArtistID:      artistID,
			CanonicalName: art.CanonicalName,
			DisplayName:   preferredArtistDisplay(art),
			Era:           stringPtrOrNil(prof.Era),
			Aliases:       aliases,
		})
	}
	sort.Slice(composers, func(i, j int) bool {
		if composers[i].CanonicalName != composers[j].CanonicalName {
			return composers[i].CanonicalName < composers[j].CanonicalName
		}
		return composers[i].ArtistID < composers[j].ArtistID
	})

	// 3. Performers.
	performers := make([]ClassicalSearchPerformerDTO, 0, len(perfMap))
	for _, agg := range perfMap {
		roles := make([]string, 0, len(agg.roleSet))
		for role := range agg.roleSet {
			roles = append(roles, role)
		}
		sort.Strings(roles)

		aliasCandidates := []string{}
		if agg.artistID != nil {
			aliasCandidates = append(aliasCandidates, batch.ArtistAliases[*agg.artistID]...)
			if art, ok := batch.Artists[*agg.artistID]; ok {
				if art.DisplayName != "" && !strings.EqualFold(art.DisplayName, agg.name) {
					aliasCandidates = append(aliasCandidates, art.DisplayName)
				}
				if art.CanonicalName != "" && !strings.EqualFold(art.CanonicalName, agg.name) {
					aliasCandidates = append(aliasCandidates, art.CanonicalName)
				}
			}
		}
		performers = append(performers, ClassicalSearchPerformerDTO{
			ArtistID:           agg.artistID,
			Name:               agg.name,
			Roles:              roles,
			Aliases:            dedupeStrings(aliasCandidates),
			RecordingCount:     len(agg.recSet),
			PrimaryWorkID:      agg.primaryWork,
			PrimaryRecordingID: agg.primaryRec,
		})
	}
	sort.Slice(performers, func(i, j int) bool {
		if performers[i].Name != performers[j].Name {
			return performers[i].Name < performers[j].Name
		}
		ai := ""
		if performers[i].ArtistID != nil {
			ai = *performers[i].ArtistID
		}
		aj := ""
		if performers[j].ArtistID != nil {
			aj = *performers[j].ArtistID
		}
		return ai < aj
	})

	// 4. Releases & item-scoped notes.
	releases := make([]ClassicalSearchReleaseDTO, 0, len(primarySlotByRelease))
	for relID, slot := range primarySlotByRelease {
		relWrap, ok := batch.Releases[relID]
		if !ok {
			continue
		}
		rec, hasRec := batch.Recordings[slot.RecordingID]
		if !hasRec {
			continue
		}
		w, hasWork := batch.Works[rec.WorkID]
		if !hasWork {
			continue
		}
		rel := relWrap.Release
		releases = append(releases, ClassicalSearchReleaseDTO{
			ReleaseID:     rel.ID,
			CatalogNumber: stringPtrOrNil(rel.CatalogNumber),
			Label:         stringPtrOrNil(rel.Label),
			Title:         rel.Title,
			ReleaseYear:   copyIntPtr(rel.ReleaseYear),
			IsBoxSet:      relWrap.IsBoxSet,
			WorkID:        w.ID,
			RecordingID:   rec.ID,
		})

		for _, it := range batch.ItemsByRelease[relID] {
			if it.Status != core.ItemActive {
				continue
			}
			if note := strings.TrimSpace(it.Notes); note != "" {
				rID := relID
				iID := it.ID
				notes = append(notes, ClassicalSearchNoteDTO{
					Scope:       "item",
					Snippet:     note,
					WorkID:      w.ID,
					WorkTitle:   w.Title,
					RecordingID: rec.ID,
					ReleaseID:   &rID,
					ItemID:      &iID,
				})
			}
		}
	}
	sort.Slice(releases, func(i, j int) bool {
		if releases[i].ReleaseID != releases[j].ReleaseID {
			return releases[i].ReleaseID < releases[j].ReleaseID
		}
		return releases[i].Title < releases[j].Title
	})

	sort.Slice(notes, func(i, j int) bool {
		if notes[i].Scope != notes[j].Scope {
			return notes[i].Scope < notes[j].Scope
		}
		if notes[i].WorkID != notes[j].WorkID {
			return notes[i].WorkID < notes[j].WorkID
		}
		if notes[i].RecordingID != notes[j].RecordingID {
			return notes[i].RecordingID < notes[j].RecordingID
		}
		ir := ""
		if notes[i].ReleaseID != nil {
			ir = *notes[i].ReleaseID
		}
		jr := ""
		if notes[j].ReleaseID != nil {
			jr = *notes[j].ReleaseID
		}
		if ir != jr {
			return ir < jr
		}
		ii := ""
		if notes[i].ItemID != nil {
			ii = *notes[i].ItemID
		}
		ji := ""
		if notes[j].ItemID != nil {
			ji = *notes[j].ItemID
		}
		return ii < ji
	})

	return ClassicalSearchIndexResponse{
		Works:      works,
		Composers:  composers,
		Performers: performers,
		Releases:   releases,
		Notes:      notes,
	}, nil
}

// --- Pure helpers ---

func activeRecordingsByWork(batch storage.ClassicalBatch) map[string][]string {
	seen := make(map[string]map[string]bool)
	for _, rc := range batch.Contents {
		if len(batch.ItemsByRelease[rc.ReleaseID]) == 0 {
			continue
		}
		rec, ok := batch.Recordings[rc.RecordingID]
		if !ok {
			continue
		}
		w, ok := batch.Works[rec.WorkID]
		if !ok || w.Kind != string(gallery.WorkKindComposition) {
			continue
		}
		if seen[w.ID] == nil {
			seen[w.ID] = make(map[string]bool)
		}
		seen[w.ID][rec.ID] = true
	}
	out := make(map[string][]string, len(seen))
	for workID, recSet := range seen {
		ids := make([]string, 0, len(recSet))
		for recID := range recSet {
			ids = append(ids, recID)
		}
		sort.Strings(ids)
		out[workID] = ids
	}
	return out
}

func deriveClassicalCopyStatus(
	sets []storage.AssetFileSetAggregateRow,
	matchedBackupPairs map[string]map[string]bool,
) (verifyStatus string, hasBackup bool) {
	if len(sets) == 0 {
		return string(asset.VerifyUnverified), false
	}

	var nonStaging []storage.AssetFileSetAggregateRow
	var primary *storage.AssetFileSetAggregateRow
	primaryCount := 0
	hasFailed := false
	allVerified := true

	for i := range sets {
		fs := &sets[i]
		if fs.Role == string(asset.RoleStaging) {
			continue
		}
		nonStaging = append(nonStaging, *fs)
		if fs.VerifyStatus == string(asset.VerifyFailed) {
			hasFailed = true
		}
		if fs.VerifyStatus != string(asset.VerifyVerified) {
			allVerified = false
		}
		if fs.Role == string(asset.RolePrimary) {
			primary = fs
			primaryCount++
		}
	}

	if len(nonStaging) == 0 {
		return string(asset.VerifyUnverified), false
	}
	if hasFailed {
		return string(asset.VerifyFailed), false
	}
	if allVerified {
		verifyStatus = string(asset.VerifyVerified)
	} else {
		verifyStatus = string(asset.VerifyUnverified)
	}

	if primaryCount == 1 && primary != nil && primary.TotalFiles > 0 {
		primaryPhys := asset.ParsePhysicalIdentity(primary.PhysicalIdentity)
		for _, fs := range nonStaging {
			if fs.Role != string(asset.RoleBackup) || fs.StorageLocationID == primary.StorageLocationID {
				continue
			}
			if fs.VerifyStatus != string(asset.VerifyVerified) {
				continue
			}
			backupPhys := asset.ParsePhysicalIdentity(fs.PhysicalIdentity)
			if isAlias, _ := asset.PhysicalAliasReason(primaryPhys, backupPhys); isAlias {
				continue
			}
			if matchedBackupPairs[primary.ID][fs.ID] {
				hasBackup = true
				break
			}
		}
	}
	return verifyStatus, hasBackup
}

func parseNormalizedPerformers(raw string) []gallery.Performer {
	items, err := gallery.ParsePerformersJSON(raw)
	if err != nil || len(items) == 0 {
		return []gallery.Performer{}
	}
	out := make([]gallery.Performer, 0, len(items))
	for _, p := range items {
		var artistID *string
		if p.ArtistID != nil {
			s := strings.TrimSpace(*p.ArtistID)
			if s != "" {
				artistID = &s
			}
		}
		out = append(out, gallery.Performer{
			Role:     p.Role,
			Name:     p.Name,
			ArtistID: artistID,
		})
	}
	return out
}

func parseStringArrayJSON(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return []string{}
	}
	var items []string
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return []string{}
	}
	return dedupeStrings(items)
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func nilIfEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return in
}

func classicalArtistDisplay(artists map[string]storage.ArtistDisplayRow, artistID string) string {
	if artistID == "" {
		return ""
	}
	art, ok := artists[artistID]
	if !ok {
		return ""
	}
	return preferredArtistDisplay(art)
}

func classicalHeroURL(artistID, relPath string) *string {
	if strings.TrimSpace(relPath) == "" || strings.TrimSpace(artistID) == "" {
		return nil
	}
	u := "/api/v1/gallery/artists/" + artistID + "/hero"
	return &u
}

func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func eraSortOrder(era *string) int {
	if era == nil {
		return 99
	}
	switch gallery.ClassicalEra(*era) {
	case gallery.EraBaroque:
		return 0
	case gallery.EraClassical:
		return 1
	case gallery.EraRomantic:
		return 2
	case gallery.EraModern:
		return 3
	case gallery.EraContemporary:
		return 4
	case gallery.EraOther:
		return 5
	default:
		return 99
	}
}

func compareNullLastStr(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return strings.Compare(*a, *b)
	}
}

func isBetterPrimaryRecording(year int, workID, recID string, curYear int, curWorkID, curRecID string) bool {
	if year != curYear {
		return year > curYear
	}
	if workID != curWorkID {
		return workID < curWorkID
	}
	return recID < curRecID
}
