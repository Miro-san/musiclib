package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// --- Mobile V5.3 Classical Hall DTOs (P0-1 Works List & P0-2 Performers) ---

// ClassicalWorksFilter filters and paginates GET /api/v1/classical/works.
type ClassicalWorksFilter struct {
	Era        string
	WorkForm   string
	ComposerID string
	Limit      int
	Offset     int
}

// ClassicalRepresentativeRecordingDTO summarizes one representative recording for a work card.
type ClassicalRepresentativeRecordingDTO struct {
	RecordingID        string              `json:"recording_id"`
	Performers         []gallery.Performer `json:"performers"`
	RecordingYearStart *int                `json:"recording_year_start"`
	RecordingDateText  *string             `json:"recording_date_text"`
	Label              *string             `json:"label"`
	IsLive             bool                `json:"is_live"`
}

// ClassicalWorkSummaryDTO summarizes one active classical composition on the Works home tab.
type ClassicalWorkSummaryDTO struct {
	WorkID                  string                               `json:"work_id"`
	ComposerArtistID        string                               `json:"composer_artist_id"`
	ComposerDisplayName     string                               `json:"composer_display_name"`
	ComposerCanonicalName   string                               `json:"composer_canonical_name"`
	Era                     *string                              `json:"era"`
	Title                   string                               `json:"title"`
	OriginalTitle           *string                              `json:"original_title"`
	Nickname                *string                              `json:"nickname"`
	CatalogueSystem         *string                              `json:"catalogue_system"`
	CatalogueNumber         *string                              `json:"catalogue_number"`
	WorkForm                *string                              `json:"work_form"`
	KeySignature            *string                              `json:"key_signature"`
	CompositionYearText     *string                              `json:"composition_year_text"`
	RecordingCount          int                                  `json:"recording_count"`
	HasLive                 bool                                 `json:"has_live"`
	HasExcerptOnly          bool                                 `json:"has_excerpt_only"`
	CoverURL                *string                              `json:"cover_url"`
	RepresentativeRecording *ClassicalRepresentativeRecordingDTO `json:"representative_recording"`
}

// ClassicalWorksResponse is the payload for GET /api/v1/classical/works.
type ClassicalWorksResponse struct {
	Works []ClassicalWorkSummaryDTO `json:"works"`
	Total int                       `json:"total"`
}

// ClassicalPerformerSummaryDTO aggregates one classical performer (conductor, soloist, ensemble)
// with deduplicated release and box-set counts (same release_id is counted once even if it
// contains multiple works by the performer).
type ClassicalPerformerSummaryDTO struct {
	PerformerKey   string   `json:"performer_key"`
	ArtistID       *string  `json:"artist_id"`
	Name           string   `json:"name"`
	Roles          []string `json:"roles"`
	RecordingCount int      `json:"recording_count"`
	WorkCount      int      `json:"work_count"`
	ReleaseCount   int      `json:"release_count"`
	BoxSetCount    int      `json:"box_set_count"`
	HeroImageURL   *string  `json:"hero_image_url"`
}

// ClassicalPerformersResponse is the payload for GET /api/v1/classical/performers.
type ClassicalPerformersResponse struct {
	Performers []ClassicalPerformerSummaryDTO `json:"performers"`
	Total      int                            `json:"total"`
}

// ClassicalPerformerReleaseDTO summarizes one classical release carrying a performer's recording.
type ClassicalPerformerReleaseDTO struct {
	ReleaseID     string  `json:"release_id"`
	Title         string  `json:"title"`
	Label         *string `json:"label"`
	CatalogNumber *string `json:"catalog_number"`
	ReleaseYear   *int    `json:"release_year"`
	Format        *string `json:"format"`
	IsBoxSet      bool    `json:"is_box_set"`
	DiscCount     *int    `json:"disc_count"`
	CoverURL      *string `json:"cover_url"`
}

// ClassicalPerformerRecordingDTO describes one active classical recording featuring a performer.
type ClassicalPerformerRecordingDTO struct {
	RecordingID         string                         `json:"recording_id"`
	WorkID              string                         `json:"work_id"`
	WorkTitle           string                         `json:"work_title"`
	WorkOriginalTitle   *string                        `json:"work_original_title"`
	ComposerArtistID    string                         `json:"composer_artist_id"`
	ComposerDisplayName string                         `json:"composer_display_name"`
	CatalogueSystem     *string                        `json:"catalogue_system"`
	CatalogueNumber     *string                        `json:"catalogue_number"`
	PerformerRoles      []string                       `json:"performer_roles"`
	Performers          []gallery.Performer            `json:"performers"`
	RecordingYearStart  *int                           `json:"recording_year_start"`
	RecordingDateText   *string                        `json:"recording_date_text"`
	RecordingVenue      *string                        `json:"recording_venue"`
	AudioChannel        string                         `json:"audio_channel"`
	IsLive              bool                           `json:"is_live"`
	IsExcerpt           bool                           `json:"is_excerpt"`
	CoverURL            *string                        `json:"cover_url"`
	Releases            []ClassicalPerformerReleaseDTO `json:"releases"`
}

// ClassicalPerformerDetailResponse is the payload for GET /api/v1/classical/performers/{key}.
type ClassicalPerformerDetailResponse struct {
	Performer  ClassicalPerformerSummaryDTO     `json:"performer"`
	Recordings []ClassicalPerformerRecordingDTO `json:"recordings"`
}

// ListWorks serves GET /api/v1/classical/works (Mobile V5.3 Works home tab).
// Returns all active classical compositions (recording_count >= 1), supporting
// optional era, form, composer_id filters and limit/offset pagination.
func (s *ClassicalService) ListWorks(ctx context.Context, filter ClassicalWorksFilter) (ClassicalWorksResponse, error) {
	if filter.Limit < 0 {
		return ClassicalWorksResponse{}, fmt.Errorf("%w: limit must be non-negative", core.ErrInvalidInput)
	}
	if filter.Offset < 0 {
		return ClassicalWorksResponse{}, fmt.Errorf("%w: offset must be non-negative", core.ErrInvalidInput)
	}

	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{})
	if err != nil {
		return ClassicalWorksResponse{}, err
	}

	activeRecsByWork := activeRecordingsByWork(batch)
	releasesByRec := activeReleasesByRecording(batch)

	wantEra := strings.ToLower(strings.TrimSpace(filter.Era))
	wantForm := strings.ToLower(strings.TrimSpace(filter.WorkForm))
	wantComposer := strings.TrimSpace(filter.ComposerID)

	type workSortEntry struct {
		dto       ClassicalWorkSummaryDTO
		birthYear *int
	}
	entries := make([]workSortEntry, 0, len(activeRecsByWork))

	for workID, recIDs := range activeRecsByWork {
		if len(recIDs) == 0 {
			continue
		}
		w, ok := batch.Works[workID]
		if !ok || w.Kind != string(gallery.WorkKindComposition) {
			continue
		}
		composerID := strings.TrimSpace(w.PrimaryArtistID)
		if wantComposer != "" && composerID != wantComposer {
			continue
		}
		prof := batch.ArtistProfiles[composerID]
		if wantEra != "" && strings.ToLower(strings.TrimSpace(prof.Era)) != wantEra {
			continue
		}
		if wantForm != "" && strings.ToLower(strings.TrimSpace(w.WorkForm)) != wantForm {
			continue
		}

		composerArt := batch.Artists[composerID]

		hasLive := false
		allExcerpt := true
		sortedRecs := make([]storage.GalleryRecordingRow, 0, len(recIDs))
		for _, recID := range recIDs {
			rec := batch.Recordings[recID]
			if rec.IsLive {
				hasLive = true
			}
			if !rec.IsExcerpt {
				allExcerpt = false
			}
			sortedRecs = append(sortedRecs, rec)
		}
		sort.Slice(sortedRecs, func(i, j int) bool {
			// Prefer non-excerpt recordings first, then earliest recording year, then ID.
			if sortedRecs[i].IsExcerpt != sortedRecs[j].IsExcerpt {
				return !sortedRecs[i].IsExcerpt
			}
			yi := intOrMax(sortedRecs[i].RecordingYearStart)
			yj := intOrMax(sortedRecs[j].RecordingYearStart)
			if yi != yj {
				return yi < yj
			}
			return sortedRecs[i].ID < sortedRecs[j].ID
		})

		// Cover priority: work-level cover -> first release cover across sorted recordings.
		var covURL *string
		if covID := batch.WorkCovers[w.ID]; covID != "" {
			u := coverURL(covID)
			covURL = &u
		}
		if covURL == nil {
			for _, rec := range sortedRecs {
				for _, relID := range releasesByRec[rec.ID] {
					if covID := batch.ReleaseCovers[relID]; covID != "" {
						u := coverURL(covID)
						covURL = &u
						break
					}
				}
				if covURL != nil {
					break
				}
			}
		}

		var repDTO *ClassicalRepresentativeRecordingDTO
		if len(sortedRecs) > 0 {
			rep := sortedRecs[0]
			var repLabel *string
			for _, relID := range releasesByRec[rep.ID] {
				if relWrap, ok := batch.Releases[relID]; ok && strings.TrimSpace(relWrap.Release.Label) != "" {
					l := relWrap.Release.Label
					repLabel = &l
					break
				}
			}
			repDTO = &ClassicalRepresentativeRecordingDTO{
				RecordingID:        rep.ID,
				Performers:         parseNormalizedPerformers(rep.PerformersJSON),
				RecordingYearStart: copyIntPtr(rep.RecordingYearStart),
				RecordingDateText:  stringPtrOrNil(rep.RecordingDateText),
				Label:              repLabel,
				IsLive:             rep.IsLive,
			}
		}

		entries = append(entries, workSortEntry{
			dto: ClassicalWorkSummaryDTO{
				WorkID:                  w.ID,
				ComposerArtistID:        composerID,
				ComposerDisplayName:     preferredArtistDisplay(composerArt),
				ComposerCanonicalName:   composerArt.CanonicalName,
				Era:                     stringPtrOrNil(prof.Era),
				Title:                   w.Title,
				OriginalTitle:           stringPtrOrNil(w.OriginalTitle),
				Nickname:                stringPtrOrNil(w.Nickname),
				CatalogueSystem:         stringPtrOrNil(w.CatalogueSystem),
				CatalogueNumber:         stringPtrOrNil(w.CatalogueNumber),
				WorkForm:                stringPtrOrNil(w.WorkForm),
				KeySignature:            stringPtrOrNil(w.KeySignature),
				CompositionYearText:     stringPtrOrNil(w.CompositionYearText),
				RecordingCount:          len(recIDs),
				HasLive:                 hasLive,
				HasExcerptOnly:          len(recIDs) > 0 && allExcerpt,
				CoverURL:                covURL,
				RepresentativeRecording: repDTO,
			},
			birthYear: copyIntPtr(prof.BirthYear),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		ei := eraSortOrder(entries[i].dto.Era)
		ej := eraSortOrder(entries[j].dto.Era)
		if ei != ej {
			return ei < ej
		}
		bi := intOrMax(entries[i].birthYear)
		bj := intOrMax(entries[j].birthYear)
		if bi != bj {
			return bi < bj
		}
		if entries[i].dto.ComposerCanonicalName != entries[j].dto.ComposerCanonicalName {
			return entries[i].dto.ComposerCanonicalName < entries[j].dto.ComposerCanonicalName
		}
		if c := compareNullLastStr(entries[i].dto.WorkForm, entries[j].dto.WorkForm); c != 0 {
			return c < 0
		}
		if c := compareNullLastStr(entries[i].dto.CatalogueSystem, entries[j].dto.CatalogueSystem); c != 0 {
			return c < 0
		}
		if c := compareNullLastStr(entries[i].dto.CatalogueNumber, entries[j].dto.CatalogueNumber); c != 0 {
			return c < 0
		}
		if entries[i].dto.Title != entries[j].dto.Title {
			return entries[i].dto.Title < entries[j].dto.Title
		}
		return entries[i].dto.WorkID < entries[j].dto.WorkID
	})

	total := len(entries)
	start := filter.Offset
	if start > total {
		start = total
	}
	end := total
	if filter.Limit > 0 && start+filter.Limit < end {
		end = start + filter.Limit
	}

	works := make([]ClassicalWorkSummaryDTO, 0, end-start)
	for _, e := range entries[start:end] {
		works = append(works, e.dto)
	}

	return ClassicalWorksResponse{
		Works: works,
		Total: total,
	}, nil
}

type classicalPerformerAggregate struct {
	key        string
	artistID   *string
	name       string
	roleSet    map[string]bool
	recRoles   map[string]map[string]bool
	workSet    map[string]bool
	releaseSet map[string]bool
	boxSetSet  map[string]bool
}

func buildClassicalPerformerAggregates(batch storage.ClassicalBatch) map[string]*classicalPerformerAggregate {
	activeRecsByWork := activeRecordingsByWork(batch)
	releasesByRec := activeReleasesByRecording(batch)

	aggMap := make(map[string]*classicalPerformerAggregate)
	for workID, recIDs := range activeRecsByWork {
		for _, recID := range recIDs {
			rec := batch.Recordings[recID]
			relIDs := releasesByRec[recID]
			for _, p := range parseNormalizedPerformers(rec.PerformersJSON) {
				key := classicalPerformerKey(p)
				if key == "" {
					continue
				}
				agg, exists := aggMap[key]
				if !exists {
					displayName := strings.TrimSpace(p.Name)
					if p.ArtistID != nil {
						if art, ok := batch.Artists[*p.ArtistID]; ok {
							if dn := preferredArtistDisplay(art); dn != "" {
								displayName = dn
							}
						}
					}
					agg = &classicalPerformerAggregate{
						key:        key,
						artistID:   copyStringPtr(p.ArtistID),
						name:       displayName,
						roleSet:    make(map[string]bool),
						recRoles:   make(map[string]map[string]bool),
						workSet:    make(map[string]bool),
						releaseSet: make(map[string]bool),
						boxSetSet:  make(map[string]bool),
					}
					aggMap[key] = agg
				}
				roleStr := string(p.Role)
				if roleStr != "" {
					agg.roleSet[roleStr] = true
				}
				if agg.recRoles[recID] == nil {
					agg.recRoles[recID] = make(map[string]bool)
				}
				if roleStr != "" {
					agg.recRoles[recID][roleStr] = true
				}
				agg.workSet[workID] = true
				for _, relID := range relIDs {
					agg.releaseSet[relID] = true
					if relWrap, ok := batch.Releases[relID]; ok && relWrap.IsBoxSet {
						agg.boxSetSet[relID] = true
					}
				}
			}
		}
	}
	return aggMap
}

func (a *classicalPerformerAggregate) toSummaryDTO(batch storage.ClassicalBatch) ClassicalPerformerSummaryDTO {
	roles := make([]string, 0, len(a.roleSet))
	for role := range a.roleSet {
		roles = append(roles, role)
	}
	sort.Strings(roles)

	var heroURL *string
	if a.artistID != nil {
		prof := batch.ArtistProfiles[*a.artistID]
		heroURL = classicalHeroURL(*a.artistID, prof.HeroImageRelPath)
	}

	return ClassicalPerformerSummaryDTO{
		PerformerKey:   a.key,
		ArtistID:       copyStringPtr(a.artistID),
		Name:           a.name,
		Roles:          roles,
		RecordingCount: len(a.recRoles),
		WorkCount:      len(a.workSet),
		ReleaseCount:   len(a.releaseSet),
		BoxSetCount:    len(a.boxSetSet),
		HeroImageURL:   heroURL,
	}
}

// ListPerformers serves GET /api/v1/classical/performers (P0-2).
func (s *ClassicalService) ListPerformers(ctx context.Context) (ClassicalPerformersResponse, error) {
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{})
	if err != nil {
		return ClassicalPerformersResponse{}, err
	}
	aggMap := buildClassicalPerformerAggregates(batch)
	out := make([]ClassicalPerformerSummaryDTO, 0, len(aggMap))
	for _, agg := range aggMap {
		out = append(out, agg.toSummaryDTO(batch))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RecordingCount != out[j].RecordingCount {
			return out[i].RecordingCount > out[j].RecordingCount
		}
		if out[i].ReleaseCount != out[j].ReleaseCount {
			return out[i].ReleaseCount > out[j].ReleaseCount
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].PerformerKey < out[j].PerformerKey
	})
	return ClassicalPerformersResponse{
		Performers: out,
		Total:      len(out),
	}, nil
}

// GetPerformerDetail serves GET /api/v1/classical/performers/{key} (P0-2).
func (s *ClassicalService) GetPerformerDetail(ctx context.Context, key string) (ClassicalPerformerDetailResponse, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return ClassicalPerformerDetailResponse{}, fmt.Errorf("%w: performer key is required", core.ErrInvalidInput)
	}
	batch, err := s.readStore.LoadClassicalBatch(ctx, storage.ClassicalBatchOptions{})
	if err != nil {
		return ClassicalPerformerDetailResponse{}, err
	}
	aggMap := buildClassicalPerformerAggregates(batch)
	agg, ok := aggMap[key]
	if !ok {
		alt := "name:" + strings.ToLower(strings.TrimPrefix(key, "name:"))
		agg, ok = aggMap[alt]
	}
	if !ok {
		return ClassicalPerformerDetailResponse{}, fmt.Errorf("%w: classical performer %q", core.ErrNotFound, key)
	}

	releasesByRec := activeReleasesByRecording(batch)
	recs := make([]ClassicalPerformerRecordingDTO, 0, len(agg.recRoles))
	for recID, roleSet := range agg.recRoles {
		rec, exists := batch.Recordings[recID]
		if !exists {
			continue
		}
		w, hasWork := batch.Works[rec.WorkID]
		if !hasWork {
			continue
		}
		composerID := strings.TrimSpace(w.PrimaryArtistID)
		roles := make([]string, 0, len(roleSet))
		for r := range roleSet {
			roles = append(roles, r)
		}
		sort.Strings(roles)

		relIDs := releasesByRec[recID]
		relDTOs := make([]ClassicalPerformerReleaseDTO, 0, len(relIDs))
		var recCoverURL *string
		if covID := batch.WorkCovers[w.ID]; covID != "" {
			u := coverURL(covID)
			recCoverURL = &u
		}
		for _, relID := range relIDs {
			relWrap, ok := batch.Releases[relID]
			if !ok {
				continue
			}
			rel := relWrap.Release
			var covURL *string
			if covID := batch.ReleaseCovers[rel.ID]; covID != "" {
				u := coverURL(covID)
				covURL = &u
				if recCoverURL == nil {
					recCoverURL = &u
				}
			}
			relDTOs = append(relDTOs, ClassicalPerformerReleaseDTO{
				ReleaseID:     rel.ID,
				Title:         rel.Title,
				Label:         stringPtrOrNil(rel.Label),
				CatalogNumber: stringPtrOrNil(rel.CatalogNumber),
				ReleaseYear:   copyIntPtr(rel.ReleaseYear),
				Format:        stringPtrOrNil(rel.Format),
				IsBoxSet:      relWrap.IsBoxSet,
				DiscCount:     copyIntPtr(relWrap.DiscCount),
				CoverURL:      covURL,
			})
		}
		sort.Slice(relDTOs, func(i, j int) bool {
			yi := intOrMax(relDTOs[i].ReleaseYear)
			yj := intOrMax(relDTOs[j].ReleaseYear)
			if yi != yj {
				return yi < yj
			}
			if relDTOs[i].Title != relDTOs[j].Title {
				return relDTOs[i].Title < relDTOs[j].Title
			}
			return relDTOs[i].ReleaseID < relDTOs[j].ReleaseID
		})

		audioChannel := rec.AudioChannel
		if audioChannel == "" {
			audioChannel = string(gallery.AudioChannelUnknown)
		}

		recs = append(recs, ClassicalPerformerRecordingDTO{
			RecordingID:         rec.ID,
			WorkID:              w.ID,
			WorkTitle:           w.Title,
			WorkOriginalTitle:   stringPtrOrNil(w.OriginalTitle),
			ComposerArtistID:    composerID,
			ComposerDisplayName: classicalArtistDisplay(batch.Artists, composerID),
			CatalogueSystem:     stringPtrOrNil(w.CatalogueSystem),
			CatalogueNumber:     stringPtrOrNil(w.CatalogueNumber),
			PerformerRoles:      roles,
			Performers:          parseNormalizedPerformers(rec.PerformersJSON),
			RecordingYearStart:  copyIntPtr(rec.RecordingYearStart),
			RecordingDateText:   stringPtrOrNil(rec.RecordingDateText),
			RecordingVenue:      stringPtrOrNil(rec.RecordingVenue),
			AudioChannel:        audioChannel,
			IsLive:              rec.IsLive,
			IsExcerpt:           rec.IsExcerpt,
			CoverURL:            recCoverURL,
			Releases:            relDTOs,
		})
	}

	sort.Slice(recs, func(i, j int) bool {
		yi := intOrMax(recs[i].RecordingYearStart)
		yj := intOrMax(recs[j].RecordingYearStart)
		if yi != yj {
			return yi < yj
		}
		if recs[i].WorkTitle != recs[j].WorkTitle {
			return recs[i].WorkTitle < recs[j].WorkTitle
		}
		return recs[i].RecordingID < recs[j].RecordingID
	})

	return ClassicalPerformerDetailResponse{
		Performer:  agg.toSummaryDTO(batch),
		Recordings: recs,
	}, nil
}

func classicalPerformerKey(p gallery.Performer) string {
	if p.ArtistID != nil && strings.TrimSpace(*p.ArtistID) != "" {
		return strings.TrimSpace(*p.ArtistID)
	}
	norm := strings.ToLower(strings.TrimSpace(p.Name))
	if norm == "" {
		return ""
	}
	return "name:" + norm
}

// ClassicalUncataloguedReleaseDTO describes an active classical release that
// has not yet been linked to any gallery_release_contents / gallery_recordings row.
type ClassicalUncataloguedReleaseDTO struct {
	ReleaseID     string  `json:"release_id"`
	Title         string  `json:"title"`
	ArtistDisplay string  `json:"artist_display"`
	Label         *string `json:"label"`
	CatalogNumber *string `json:"catalog_number"`
	Format        *string `json:"format"`
	ReleaseYear   *int    `json:"release_year"`
	CoverURL      *string `json:"cover_url"`
	CopyCount     int     `json:"copy_count"`
	HasDigital    bool    `json:"has_digital"`
	AddedAt       string  `json:"added_at"`
}

// ClassicalUncataloguedResponse is the payload for GET /api/v1/classical/uncatalogued.
type ClassicalUncataloguedResponse struct {
	UncataloguedReleases []ClassicalUncataloguedReleaseDTO `json:"uncatalogued_releases"`
	Total                int                               `json:"total"`
}

// ListUncatalogued serves GET /api/v1/classical/uncatalogued.
func (s *ClassicalService) ListUncatalogued(ctx context.Context) (ClassicalUncataloguedResponse, error) {
	items, err := s.loadUncataloguedDTOs(ctx)
	if err != nil {
		return ClassicalUncataloguedResponse{}, err
	}
	return ClassicalUncataloguedResponse{
		UncataloguedReleases: items,
		Total:                len(items),
	}, nil
}

func (s *ClassicalService) loadUncataloguedDTOs(ctx context.Context) ([]ClassicalUncataloguedReleaseDTO, error) {
	rows, artists, err := s.readStore.LoadUncataloguedClassicalReleases(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ClassicalUncataloguedReleaseDTO, 0, len(rows))
	for _, row := range rows {
		var covURL *string
		if row.CoverID != "" {
			u := coverURL(row.CoverID)
			covURL = &u
		}
		out = append(out, ClassicalUncataloguedReleaseDTO{
			ReleaseID:     row.ReleaseID,
			Title:         row.Title,
			ArtistDisplay: releaseArtistDisplayFromMap(row.Artists, artists),
			Label:         stringPtrOrNil(row.Label),
			CatalogNumber: stringPtrOrNil(row.CatalogNumber),
			Format:        stringPtrOrNil(row.Format),
			ReleaseYear:   copyIntPtr(row.ReleaseYear),
			CoverURL:      covURL,
			CopyCount:     row.CopyCount,
			HasDigital:    row.HasDigital,
			AddedAt:       row.AddedAt,
		})
	}
	return out, nil
}

func activeReleasesByRecording(batch storage.ClassicalBatch) map[string][]string {
	seen := make(map[string]map[string]bool)
	out := make(map[string][]string)
	for _, rc := range batch.Contents {
		if len(batch.ItemsByRelease[rc.ReleaseID]) == 0 {
			continue
		}
		if seen[rc.RecordingID] == nil {
			seen[rc.RecordingID] = make(map[string]bool)
		}
		if seen[rc.RecordingID][rc.ReleaseID] {
			continue
		}
		seen[rc.RecordingID][rc.ReleaseID] = true
		out[rc.RecordingID] = append(out[rc.RecordingID], rc.ReleaseID)
	}
	return out
}
