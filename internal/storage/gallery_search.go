package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// GallerySearchRebuildStats summarizes document counts written to gallery_search_fts.
type GallerySearchRebuildStats struct {
	Works    int `json:"works"`
	Albums   int `json:"albums"`
	People   int `json:"people"`
	Catalogs int `json:"catalogs"`
	Total    int `json:"total"`
}

// GallerySearchDoc mirrors one row inserted into gallery_search_fts.
type GallerySearchDoc struct {
	DocKey      string
	EntityGroup string
	EntityID    string
	Repertoire  string
	Title       string
	Subtitle    string
	CoverURL    string
	NavJSON     string
	PrimaryText string
	AliasText   string
	CatalogText string
	PeopleText  string
	ExtraText   string
}

// GallerySearchRow is one hit returned from gallery_search_fts.
type GallerySearchRow struct {
	DocKey      string
	EntityGroup string
	EntityID    string
	Repertoire  string
	Title       string
	Subtitle    string
	CoverURL    string
	NavJSON     string
	PrimaryText string
	AliasText   string
	CatalogText string
	PeopleText  string
	ExtraText   string
	Score       float64
}

var (
	searchKochelKRe  = regexp.MustCompile(`^k([0-9]+[a-z]?)$`)
	searchKochelKVRe = regexp.MustCompile(`^kv([0-9]+[a-z]?)$`)
	searchDigitsRe   = regexp.MustCompile(`[0-9]+`)
)

// RebuildSearchIndex completely rebuilds gallery_search_fts inside a single
// BEGIN IMMEDIATE transaction strictly over active collection items (Issue #27).
func (s *GalleryStore) RebuildSearchIndex(ctx context.Context) (GallerySearchRebuildStats, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: acquire connection for search reindex: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: begin search reindex tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()

	stats, err := s.rebuildSearchIndexConn(ctx, conn)
	if err != nil {
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return GallerySearchRebuildStats{}, err
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			discardConn(conn)
		}
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: commit search reindex tx: %w", err)
	}
	inTx = false
	return stats, nil
}

// rebuildSearchIndexConn repopulates gallery_search_fts using the caller's
// active transaction/connection so classical seeds can reindex atomically.
func (s *GalleryStore) rebuildSearchIndexConn(ctx context.Context, exec DBTX) (GallerySearchRebuildStats, error) {
	type releaseInfo struct {
		id               string
		title            string
		label            string
		catalogNumber    string
		barcode          string
		releaseYear      *int
		country          string
		format           string
		repertoire       string
		editionNote      string
		reviewBadgesJSON string
		tracklistJSON    string
		creditsJSON      string
	}
	type releaseArtistInfo struct {
		releaseID    string
		artistID     string
		position     int
		role         string
		creditedName string
	}
	type artistInfo struct {
		id            string
		canonicalName string
		displayName   string
		era           string
		heroRelPath   string
		bioShort      string
		aliases       []string
	}
	type workInfo struct {
		id                  string
		kind                string
		title               string
		titleAliasesJSON    string
		primaryArtistID     string
		catalogueSystem     string
		catalogueNumber     string
		workForm            string
		keySignature        string
		originalTitle       string
		nickname            string
		compositionYearText string
	}
	type recordingInfo struct {
		id                 string
		workID             string
		performersJSON     string
		recordingYearStart *int
		recordingVenue     string
	}
	type contentInfo struct {
		releaseID   string
		recordingID string
		position    int
	}
	type perfEntry struct {
		Role     string  `json:"role"`
		Name     string  `json:"name"`
		ArtistID *string `json:"artist_id"`
	}

	// 1. Active releases (Issue #27).
	releases := make(map[string]releaseInfo)
	relOrder := make([]string, 0)
	relRows, err := exec.QueryContext(ctx,
		`SELECT r.id, r.title, r.label, r.catalog_number, r.barcode, r.release_year,
		        r.country, r.format, COALESCE(p.repertoire, 'pop'),
		        p.edition_note, p.review_badges_json, p.tracklist_json, p.credits_json
		   FROM releases r
		   LEFT JOIN gallery_release_profiles p ON p.release_id = r.id
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = r.id AND ci.status = 'active')
		  ORDER BY r.id`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load active releases for search index: %w", err)
	}
	for relRows.Next() {
		var ri releaseInfo
		var label, catNo, barcode, country, format, editionNote, reviewBadges, tracklistJSON, creditsJSON sql.NullString
		var year sql.NullInt64
		if err := relRows.Scan(
			&ri.id, &ri.title, &label, &catNo, &barcode, &year,
			&country, &format, &ri.repertoire, &editionNote, &reviewBadges, &tracklistJSON, &creditsJSON,
		); err != nil {
			_ = relRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan active release for search index: %w", err)
		}
		ri.label = label.String
		ri.catalogNumber = catNo.String
		ri.barcode = barcode.String
		ri.releaseYear = intPtrFromNull(year)
		ri.country = country.String
		ri.format = format.String
		if strings.TrimSpace(ri.repertoire) == "" {
			ri.repertoire = "pop"
		}
		ri.editionNote = editionNote.String
		ri.reviewBadgesJSON = reviewBadges.String
		ri.tracklistJSON = tracklistJSON.String
		ri.creditsJSON = creditsJSON.String
		releases[ri.id] = ri
		relOrder = append(relOrder, ri.id)
	}
	if err := relRows.Err(); err != nil {
		_ = relRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate active releases for search index: %w", err)
	}
	_ = relRows.Close()

	// 2. Release artists for active releases.
	releaseArtists := make(map[string][]releaseArtistInfo)
	raRows, err := exec.QueryContext(ctx,
		`SELECT ra.release_id, ra.artist_id, ra.position, ra.role, ra.credited_name
		   FROM release_artists ra
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = ra.release_id AND ci.status = 'active')
		  ORDER BY ra.release_id ASC, ra.position ASC, ra.artist_id ASC`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load release_artists for search index: %w", err)
	}
	for raRows.Next() {
		var ra releaseArtistInfo
		var credited sql.NullString
		if err := raRows.Scan(&ra.releaseID, &ra.artistID, &ra.position, &ra.role, &credited); err != nil {
			_ = raRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan release_artist for search index: %w", err)
		}
		ra.creditedName = credited.String
		releaseArtists[ra.releaseID] = append(releaseArtists[ra.releaseID], ra)
	}
	if err := raRows.Err(); err != nil {
		_ = raRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate release_artists for search index: %w", err)
	}
	_ = raRows.Close()

	// 3. Covers (release-level and work-level fallback).
	coverByRelease := make(map[string]string)
	coverByWork := make(map[string]string)
	covRows, err := exec.QueryContext(ctx,
		`SELECT id, release_id, work_id FROM gallery_covers ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load covers for search index: %w", err)
	}
	for covRows.Next() {
		var cid string
		var relID, workID sql.NullString
		if err := covRows.Scan(&cid, &relID, &workID); err != nil {
			_ = covRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan cover for search index: %w", err)
		}
		if relID.Valid && relID.String != "" {
			if _, ok := coverByRelease[relID.String]; !ok {
				coverByRelease[relID.String] = cid
			}
		}
		if workID.Valid && workID.String != "" {
			if _, ok := coverByWork[workID.String]; !ok {
				coverByWork[workID.String] = cid
			}
		}
	}
	if err := covRows.Err(); err != nil {
		_ = covRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate covers for search index: %w", err)
	}
	_ = covRows.Close()

	// 4. Works, recordings, and release contents.
	works := make(map[string]workInfo)
	wRows, err := exec.QueryContext(ctx,
		`SELECT id, kind, title, title_aliases_json, primary_artist_id,
		        catalogue_system, catalogue_number, work_form, key_signature,
		        original_title, nickname, composition_year_text
		   FROM gallery_works ORDER BY id`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load works for search index: %w", err)
	}
	for wRows.Next() {
		var wi workInfo
		var aliases, primaryArtist, catSys, catNum, form, keySig, orig, nick, compYear sql.NullString
		if err := wRows.Scan(
			&wi.id, &wi.kind, &wi.title, &aliases, &primaryArtist,
			&catSys, &catNum, &form, &keySig, &orig, &nick, &compYear,
		); err != nil {
			_ = wRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan work for search index: %w", err)
		}
		wi.titleAliasesJSON = aliases.String
		wi.primaryArtistID = primaryArtist.String
		wi.catalogueSystem = catSys.String
		wi.catalogueNumber = catNum.String
		wi.workForm = form.String
		wi.keySignature = keySig.String
		wi.originalTitle = orig.String
		wi.nickname = nick.String
		wi.compositionYearText = compYear.String
		works[wi.id] = wi
	}
	if err := wRows.Err(); err != nil {
		_ = wRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate works for search index: %w", err)
	}
	_ = wRows.Close()

	recordings := make(map[string]recordingInfo)
	recRows, err := exec.QueryContext(ctx,
		`SELECT id, work_id, performers_json, recording_year_start, recording_venue
		   FROM gallery_recordings ORDER BY id`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load recordings for search index: %w", err)
	}
	for recRows.Next() {
		var rec recordingInfo
		var perfJSON, venue sql.NullString
		var yearStart sql.NullInt64
		if err := recRows.Scan(&rec.id, &rec.workID, &perfJSON, &yearStart, &venue); err != nil {
			_ = recRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan recording for search index: %w", err)
		}
		rec.performersJSON = perfJSON.String
		rec.recordingYearStart = intPtrFromNull(yearStart)
		rec.recordingVenue = venue.String
		recordings[rec.id] = rec
	}
	if err := recRows.Err(); err != nil {
		_ = recRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate recordings for search index: %w", err)
	}
	_ = recRows.Close()

	contentsByRelease := make(map[string][]contentInfo)
	contentsByWork := make(map[string][]contentInfo)
	rcRows, err := exec.QueryContext(ctx,
		`SELECT rc.release_id, rc.recording_id, rc.position
		   FROM gallery_release_contents rc
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = rc.release_id AND ci.status = 'active')
		  ORDER BY rc.release_id ASC, rc.position ASC, rc.id ASC`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load release_contents for search index: %w", err)
	}
	for rcRows.Next() {
		var ci contentInfo
		if err := rcRows.Scan(&ci.releaseID, &ci.recordingID, &ci.position); err != nil {
			_ = rcRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan release_content for search index: %w", err)
		}
		if _, active := releases[ci.releaseID]; !active {
			continue
		}
		contentsByRelease[ci.releaseID] = append(contentsByRelease[ci.releaseID], ci)
		if rec, ok := recordings[ci.recordingID]; ok {
			contentsByWork[rec.workID] = append(contentsByWork[rec.workID], ci)
		}
	}
	if err := rcRows.Err(); err != nil {
		_ = rcRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate release_contents for search index: %w", err)
	}
	_ = rcRows.Close()

	// 5. Artists, display names, classical profiles, and aliases.
	artists := make(map[string]artistInfo)
	aRows, err := exec.QueryContext(ctx,
		`SELECT a.id, a.canonical_name,
		        COALESCE((SELECT dp.value FROM display_preferences dp
		                   WHERE dp.entity_type = 'artist' AND dp.entity_id = a.id AND dp.field = 'display_name'
		                   ORDER BY dp.updated_at DESC, dp.id DESC LIMIT 1), ''),
		        COALESCE(ap.era, ''), COALESCE(ap.hero_image_rel_path, ''), COALESCE(ap.bio_short, '')
		   FROM artists a
		   LEFT JOIN gallery_artist_profiles ap ON ap.artist_id = a.id
		  ORDER BY a.id`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load artists for search index: %w", err)
	}
	for aRows.Next() {
		var ai artistInfo
		if err := aRows.Scan(&ai.id, &ai.canonicalName, &ai.displayName, &ai.era, &ai.heroRelPath, &ai.bioShort); err != nil {
			_ = aRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan artist for search index: %w", err)
		}
		if strings.TrimSpace(ai.displayName) == "" {
			ai.displayName = ai.canonicalName
		}
		artists[ai.id] = ai
	}
	if err := aRows.Err(); err != nil {
		_ = aRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate artists for search index: %w", err)
	}
	_ = aRows.Close()

	alRows, err := exec.QueryContext(ctx, `SELECT artist_id, alias FROM artist_aliases ORDER BY artist_id, alias`)
	if err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: load artist_aliases for search index: %w", err)
	}
	for alRows.Next() {
		var artistID, alias string
		if err := alRows.Scan(&artistID, &alias); err != nil {
			_ = alRows.Close()
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: scan artist_alias for search index: %w", err)
		}
		if ai, ok := artists[artistID]; ok {
			ai.aliases = append(ai.aliases, alias)
			artists[artistID] = ai
		}
	}
	if err := alRows.Err(); err != nil {
		_ = alRows.Close()
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: iterate artist_aliases for search index: %w", err)
	}
	_ = alRows.Close()

	// Wipe and rebuild.
	if _, err := exec.ExecContext(ctx, `DELETE FROM gallery_search_fts`); err != nil {
		return GallerySearchRebuildStats{}, fmt.Errorf("storage: clear gallery_search_fts: %w", err)
	}

	insertDoc := func(doc GallerySearchDoc) error {
		_, err := exec.ExecContext(ctx,
			`INSERT INTO gallery_search_fts
			    (doc_key, entity_group, entity_id, repertoire, title, subtitle, cover_url, nav_json,
			     primary_text, alias_text, catalog_text, people_text, extra_text)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			doc.DocKey, doc.EntityGroup, doc.EntityID, doc.Repertoire,
			doc.Title, doc.Subtitle, doc.CoverURL, doc.NavJSON,
			doc.PrimaryText, doc.AliasText, doc.CatalogText, doc.PeopleText, doc.ExtraText,
		)
		return err
	}

	var stats GallerySearchRebuildStats

	// Helper to format cover URL aligned with /api/v1/gallery/covers/<coverID>.
	coverURLForRelease := func(releaseID, workID string) string {
		if cid := coverByRelease[releaseID]; cid != "" {
			return "/api/v1/gallery/covers/" + cid
		}
		if workID != "" {
			if cid := coverByWork[workID]; cid != "" {
				return "/api/v1/gallery/covers/" + cid
			}
		}
		return ""
	}
	parseAliases := func(raw string) []string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "null" {
			return nil
		}
		var out []string
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil
		}
		return out
	}
	parsePerformers := func(raw string) []perfEntry {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "null" {
			return nil
		}
		var out []perfEntry
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil
		}
		return out
	}

	// Track active people referenced across active releases & classical compositions.
	type personTrack struct {
		artistID           string
		name               string
		roles              map[string]bool
		hasClassicalWork   bool
		hasClassicalRel    bool
		hasPopRel          bool
		primaryWorkID      string
		primaryRecordingID string
	}
	artistPeople := make(map[string]*personTrack)
	unboundPeople := make(map[string]*personTrack)
	touchArtist := func(artistID, role string, isClassicalWork, isClassicalRel bool) *personTrack {
		if artistID == "" {
			return nil
		}
		ai, ok := artists[artistID]
		if !ok {
			return nil
		}
		pt, exists := artistPeople[artistID]
		if !exists {
			pt = &personTrack{artistID: artistID, name: ai.displayName, roles: make(map[string]bool)}
			artistPeople[artistID] = pt
		}
		if role != "" {
			pt.roles[role] = true
		}
		if isClassicalWork {
			pt.hasClassicalWork = true
		}
		if isClassicalRel {
			pt.hasClassicalRel = true
		} else if !isClassicalWork {
			pt.hasPopRel = true
		}
		return pt
	}

	// --- Group 1: works (classical compositions with >= 1 active release) ---
	workIDs := make([]string, 0, len(contentsByWork))
	for wid := range contentsByWork {
		workIDs = append(workIDs, wid)
	}
	sort.Strings(workIDs)

	for _, wid := range workIDs {
		w, ok := works[wid]
		if !ok || w.kind != "composition" {
			continue
		}
		slots := contentsByWork[wid]
		if len(slots) == 0 {
			continue
		}
		composer := artists[w.primaryArtistID]
		if w.primaryArtistID != "" {
			pt := touchArtist(w.primaryArtistID, "composer", true, true)
			if pt != nil && pt.primaryWorkID == "" {
				pt.primaryWorkID = w.id
			}
		}

		catFull := strings.TrimSpace(strings.TrimSpace(w.catalogueSystem) + " " + strings.TrimSpace(w.catalogueNumber))
		subtitleParts := make([]string, 0, 2)
		if composer.displayName != "" {
			subtitleParts = append(subtitleParts, composer.displayName)
		}
		if catFull != "" {
			subtitleParts = append(subtitleParts, catFull)
		}

		coverURL := ""
		if cid := coverByWork[w.id]; cid != "" {
			coverURL = "/api/v1/gallery/covers/" + cid
		}
		peopleParts := []string{}
		if composer.displayName != "" {
			peopleParts = append(peopleParts, composer.displayName)
		}
		if composer.canonicalName != "" && composer.canonicalName != composer.displayName {
			peopleParts = append(peopleParts, composer.canonicalName)
		}
		extraParts := []string{w.workForm, w.keySignature, w.compositionYearText}
		seenRec := make(map[string]bool)
		for _, sl := range slots {
			if coverURL == "" {
				coverURL = coverURLForRelease(sl.releaseID, "")
			}
			if ri, ok := releases[sl.releaseID]; ok {
				extraParts = append(extraParts, ri.editionNote)
				extraParts = append(extraParts, parseAliases(ri.reviewBadgesJSON)...)
			}
			if !seenRec[sl.recordingID] {
				seenRec[sl.recordingID] = true
				if rec, ok := recordings[sl.recordingID]; ok {
					for _, p := range parsePerformers(rec.performersJSON) {
						peopleParts = append(peopleParts, p.Name)
						if p.ArtistID != nil && strings.TrimSpace(*p.ArtistID) != "" {
							pt := touchArtist(strings.TrimSpace(*p.ArtistID), p.Role, false, true)
							if pt != nil && pt.primaryWorkID == "" {
								pt.primaryWorkID = w.id
								pt.primaryRecordingID = rec.id
							}
						} else if norm := strings.ToLower(strings.TrimSpace(p.Name)); norm != "" {
							up, exists := unboundPeople[norm]
							if !exists {
								up = &personTrack{
									name:               strings.TrimSpace(p.Name),
									roles:              make(map[string]bool),
									hasClassicalRel:    true,
									primaryWorkID:      w.id,
									primaryRecordingID: rec.id,
								}
								unboundPeople[norm] = up
							}
							if p.Role != "" {
								up.roles[p.Role] = true
							}
						}
					}
				}
			}
		}

		aliasParts := append([]string{}, parseAliases(w.titleAliasesJSON)...)
		aliasParts = append(aliasParts, composer.aliases...)

		nav := map[string]string{
			"view":    "classical",
			"work_id": w.id,
		}
		if w.primaryArtistID != "" {
			nav["artist_id"] = w.primaryArtistID
		}
		navBytes, _ := json.Marshal(nav)

		doc := GallerySearchDoc{
			DocKey:      "work:" + w.id,
			EntityGroup: "works",
			EntityID:    w.id,
			Repertoire:  "classical",
			Title:       w.title,
			Subtitle:    strings.Join(subtitleParts, " · "),
			CoverURL:    coverURL,
			NavJSON:     string(navBytes),
			PrimaryText: joinSearchText(w.title, w.originalTitle, w.nickname),
			AliasText:   joinSearchText(aliasParts...),
			CatalogText: expandSearchCatalogText(catFull, w.catalogueNumber),
			PeopleText:  joinSearchText(peopleParts...),
			ExtraText:   joinSearchText(extraParts...),
		}
		if err := insertDoc(doc); err != nil {
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert work search doc %q: %w", w.id, err)
		}
		stats.Works++
		stats.Total++
	}

	// --- Group 2 & 4: albums & catalogs (active releases) ---
	for _, rid := range relOrder {
		ri := releases[rid]
		ras := releaseArtists[rid]
		primaryArtistID := ""
		primaryArtistName := ""
		peopleParts := []string{}
		aliasParts := []string{}
		for i, ra := range ras {
			ai := artists[ra.artistID]
			if i == 0 {
				primaryArtistID = ra.artistID
				primaryArtistName = ai.displayName
				if primaryArtistName == "" {
					primaryArtistName = ra.creditedName
				}
			}
			peopleParts = append(peopleParts, ai.displayName, ai.canonicalName, ra.creditedName)
			aliasParts = append(aliasParts, ai.aliases...)
			touchArtist(ra.artistID, ra.role, false, ri.repertoire == "classical")
		}

		slots := contentsByRelease[rid]
		firstWorkID := ""
		firstRecID := ""
		primaryParts := []string{ri.title}
		catInputs := []string{
			strings.TrimSpace(ri.label + " " + ri.catalogNumber),
			ri.catalogNumber,
			ri.barcode,
		}
		extraParts := []string{ri.label, ri.format, ri.country, ri.editionNote}
		extraParts = append(extraParts, parseAliases(ri.reviewBadgesJSON)...)
		extraParts = append(extraParts, extractSearchTrackTitles(ri.tracklistJSON)...)
		extraParts = append(extraParts, extractSearchCreditValues(ri.creditsJSON)...)
		if ri.releaseYear != nil {
			extraParts = append(extraParts, strconv.Itoa(*ri.releaseYear))
		}
		for _, sl := range slots {
			if firstRecID == "" {
				firstRecID = sl.recordingID
			}
			if rec, ok := recordings[sl.recordingID]; ok {
				if firstWorkID == "" {
					firstWorkID = rec.workID
				}
				if rec.recordingVenue != "" {
					extraParts = append(extraParts, rec.recordingVenue)
				}
				if rec.recordingYearStart != nil {
					extraParts = append(extraParts, strconv.Itoa(*rec.recordingYearStart))
				}
				for _, p := range parsePerformers(rec.performersJSON) {
					peopleParts = append(peopleParts, p.Name)
				}
				if w, ok := works[rec.workID]; ok {
					primaryParts = append(primaryParts, w.title, w.originalTitle, w.nickname)
					aliasParts = append(aliasParts, parseAliases(w.titleAliasesJSON)...)
					catFull := strings.TrimSpace(w.catalogueSystem + " " + w.catalogueNumber)
					if catFull != "" {
						catInputs = append(catInputs, catFull, w.catalogueNumber)
					}
					if w.primaryArtistID != "" {
						comp := artists[w.primaryArtistID]
						peopleParts = append(peopleParts, comp.displayName, comp.canonicalName)
						aliasParts = append(aliasParts, comp.aliases...)
					}
				}
			}
		}

		subtitleParts := []string{}
		if primaryArtistName != "" {
			subtitleParts = append(subtitleParts, primaryArtistName)
		}
		if ri.releaseYear != nil {
			subtitleParts = append(subtitleParts, strconv.Itoa(*ri.releaseYear))
		}
		if ri.catalogNumber != "" {
			labelCat := strings.TrimSpace(ri.label + " " + ri.catalogNumber)
			subtitleParts = append(subtitleParts, labelCat)
		}

		coverURL := coverURLForRelease(ri.id, firstWorkID)
		nav := map[string]string{
			"view":       ri.repertoire,
			"release_id": ri.id,
		}
		if firstWorkID != "" {
			nav["work_id"] = firstWorkID
		}
		if ri.repertoire == "classical" && firstRecID != "" {
			nav["recording_id"] = firstRecID
		}
		if primaryArtistID != "" {
			nav["artist_id"] = primaryArtistID
		}
		navBytes, _ := json.Marshal(nav)

		albumDoc := GallerySearchDoc{
			DocKey:      "album:" + ri.id,
			EntityGroup: "albums",
			EntityID:    ri.id,
			Repertoire:  ri.repertoire,
			Title:       ri.title,
			Subtitle:    strings.Join(subtitleParts, " · "),
			CoverURL:    coverURL,
			NavJSON:     string(navBytes),
			PrimaryText: joinSearchText(primaryParts...),
			AliasText:   joinSearchText(aliasParts...),
			CatalogText: expandSearchCatalogText(catInputs...),
			PeopleText:  joinSearchText(peopleParts...),
			ExtraText:   joinSearchText(extraParts...),
		}
		if err := insertDoc(albumDoc); err != nil {
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert album search doc %q: %w", ri.id, err)
		}
		stats.Albums++
		stats.Total++

		// Label/catalog doc for releases carrying a catalog number or barcode.
		catTitle := strings.TrimSpace(ri.label + " " + ri.catalogNumber)
		if ri.catalogNumber == "" {
			catTitle = strings.TrimSpace(ri.barcode)
		}
		if catTitle != "" {
			catDoc := GallerySearchDoc{
				DocKey:      "catalog:release:" + ri.id,
				EntityGroup: "catalogs",
				EntityID:    ri.id,
				Repertoire:  ri.repertoire,
				Title:       catTitle,
				Subtitle:    ri.title,
				CoverURL:    coverURL,
				NavJSON:     string(navBytes),
				PrimaryText: joinSearchText(catTitle, ri.catalogNumber),
				AliasText:   joinSearchText(aliasParts...),
				CatalogText: expandSearchCatalogText(catInputs...),
				PeopleText:  joinSearchText(peopleParts...),
				ExtraText:   joinSearchText(extraParts...),
			}
			if err := insertDoc(catDoc); err != nil {
				return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert catalog release search doc %q: %w", ri.id, err)
			}
			stats.Catalogs++
			stats.Total++
		}
	}

	// --- Group 4b: classical work catalogue entries ---
	for _, wid := range workIDs {
		w, ok := works[wid]
		if !ok || w.kind != "composition" || strings.TrimSpace(w.catalogueNumber) == "" {
			continue
		}
		catTitle := strings.TrimSpace(strings.TrimSpace(w.catalogueSystem) + " " + strings.TrimSpace(w.catalogueNumber))
		if catTitle == "" {
			continue
		}
		composer := artists[w.primaryArtistID]
		sub := w.title
		if composer.displayName != "" {
			sub = composer.displayName + " · " + w.title
		}
		coverURL := ""
		if cid := coverByWork[w.id]; cid != "" {
			coverURL = "/api/v1/gallery/covers/" + cid
		} else {
			for _, sl := range contentsByWork[wid] {
				if coverURL = coverURLForRelease(sl.releaseID, ""); coverURL != "" {
					break
				}
			}
		}
		nav := map[string]string{
			"view":    "classical",
			"work_id": w.id,
		}
		if w.primaryArtistID != "" {
			nav["artist_id"] = w.primaryArtistID
		}
		navBytes, _ := json.Marshal(nav)

		doc := GallerySearchDoc{
			DocKey:      "catalog:work:" + w.id,
			EntityGroup: "catalogs",
			EntityID:    w.id,
			Repertoire:  "classical",
			Title:       catTitle,
			Subtitle:    sub,
			CoverURL:    coverURL,
			NavJSON:     string(navBytes),
			PrimaryText: joinSearchText(catTitle, w.catalogueNumber),
			AliasText:   joinSearchText(parseAliases(w.titleAliasesJSON)...),
			CatalogText: expandSearchCatalogText(catTitle, w.catalogueNumber),
			PeopleText:  joinSearchText(composer.displayName, composer.canonicalName),
			ExtraText:   joinSearchText(w.title, w.originalTitle, w.nickname),
		}
		if err := insertDoc(doc); err != nil {
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert catalog work search doc %q: %w", w.id, err)
		}
		stats.Catalogs++
		stats.Total++
	}

	// --- Group 3: people (Core artists + unbound classical performers) ---
	personIDs := make([]string, 0, len(artistPeople))
	for id := range artistPeople {
		personIDs = append(personIDs, id)
	}
	sort.Strings(personIDs)
	for _, aid := range personIDs {
		pt := artistPeople[aid]
		ai := artists[aid]
		rep := "pop"
		if pt.hasClassicalWork || (pt.hasClassicalRel && !pt.hasPopRel) {
			rep = "classical"
		}
		roles := sortedBoolMapKeys(pt.roles)
		subtitleParts := []string{}
		if len(roles) > 0 {
			subtitleParts = append(subtitleParts, strings.Join(roles, " / "))
		}
		if ai.era != "" {
			subtitleParts = append(subtitleParts, ai.era)
		}
		coverURL := ""
		if strings.TrimSpace(ai.heroRelPath) != "" {
			coverURL = "/api/v1/gallery/artists/" + aid + "/hero"
		}
		nav := map[string]string{
			"view":      rep,
			"artist_id": aid,
		}
		if pt.primaryWorkID != "" && rep == "classical" && !pt.hasClassicalWork {
			nav["work_id"] = pt.primaryWorkID
		}
		if pt.primaryRecordingID != "" && rep == "classical" && !pt.hasClassicalWork {
			nav["recording_id"] = pt.primaryRecordingID
		}
		navBytes, _ := json.Marshal(nav)

		doc := GallerySearchDoc{
			DocKey:      "person:artist:" + aid,
			EntityGroup: "people",
			EntityID:    aid,
			Repertoire:  rep,
			Title:       ai.displayName,
			Subtitle:    strings.Join(subtitleParts, " · "),
			CoverURL:    coverURL,
			NavJSON:     string(navBytes),
			PrimaryText: joinSearchText(ai.displayName, ai.canonicalName),
			AliasText:   joinSearchText(ai.aliases...),
			PeopleText:  joinSearchText(append([]string{ai.displayName, ai.canonicalName}, roles...)...),
			ExtraText:   joinSearchText(ai.era, ai.bioShort),
		}
		if err := insertDoc(doc); err != nil {
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert artist search doc %q: %w", aid, err)
		}
		stats.People++
		stats.Total++
	}

	unboundKeys := make([]string, 0, len(unboundPeople))
	for k := range unboundPeople {
		unboundKeys = append(unboundKeys, k)
	}
	sort.Strings(unboundKeys)
	for _, k := range unboundKeys {
		up := unboundPeople[k]
		roles := sortedBoolMapKeys(up.roles)
		nav := map[string]string{
			"view":    "classical",
			"work_id": up.primaryWorkID,
		}
		if up.primaryRecordingID != "" {
			nav["recording_id"] = up.primaryRecordingID
		}
		navBytes, _ := json.Marshal(nav)

		doc := GallerySearchDoc{
			DocKey:      "person:perf:" + k,
			EntityGroup: "people",
			EntityID:    "",
			Repertoire:  "classical",
			Title:       up.name,
			Subtitle:    strings.Join(roles, " / "),
			NavJSON:     string(navBytes),
			PrimaryText: joinSearchText(up.name),
			PeopleText:  joinSearchText(append([]string{up.name}, roles...)...),
		}
		if err := insertDoc(doc); err != nil {
			return GallerySearchRebuildStats{}, fmt.Errorf("storage: insert performer search doc %q: %w", k, err)
		}
		stats.People++
		stats.Total++
	}

	return stats, nil
}

// SearchGalleryFTS queries gallery_search_fts for one entity group using either
// FTS5 trigram MATCH (when useFTSMatch is true) or parameterized LIKE fallback
// (for 1-2 rune tokens such as "命运", "月光", "贝五").
func (s *GalleryStore) SearchGalleryFTS(
	ctx context.Context,
	entityGroup string,
	useFTSMatch bool,
	ftsMatchExpr string,
	likeTokenGroups [][]string,
	limit int,
) ([]GallerySearchRow, error) {
	if limit <= 0 {
		limit = 10
	}
	if useFTSMatch && strings.TrimSpace(ftsMatchExpr) != "" {
		rows, err := s.db.QueryContext(ctx,
			`SELECT doc_key, entity_group, entity_id, repertoire, title, subtitle, cover_url, nav_json,
			        primary_text, alias_text, catalog_text, people_text, extra_text,
			        bm25(gallery_search_fts, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 10.0, 6.0, 8.0, 5.0, 2.0) AS score
			   FROM gallery_search_fts
			  WHERE gallery_search_fts MATCH ? AND entity_group = ?
			  ORDER BY score ASC, title ASC, doc_key ASC
			  LIMIT ?`,
			ftsMatchExpr, entityGroup, limit)
		if err != nil {
			return nil, fmt.Errorf("storage: fts search %q in group %q: %w", ftsMatchExpr, entityGroup, err)
		}
		defer rows.Close()
		return scanGallerySearchRows(rows)
	}

	if len(likeTokenGroups) == 0 {
		return []GallerySearchRow{}, nil
	}

	clauses := []string{`entity_group = ?`}
	args := []any{entityGroup}
	const combinedExpr = `(lower(primary_text) || ' ' || lower(alias_text) || ' ' || lower(catalog_text) || ' ' || lower(people_text) || ' ' || lower(extra_text))`

	var firstNonEmptyGroup []string
	for _, group := range likeTokenGroups {
		if len(group) == 0 {
			continue
		}
		orParts := make([]string, 0, len(group))
		nonEmpty := make([]string, 0, len(group))
		for _, tok := range group {
			t := strings.TrimSpace(tok)
			if t == "" {
				continue
			}
			nonEmpty = append(nonEmpty, t)
			pat := "%" + escapeSQLiteLike(strings.ToLower(t)) + "%"
			orParts = append(orParts, combinedExpr+` LIKE ? ESCAPE '\'`)
			args = append(args, pat)
		}
		if len(orParts) == 0 {
			continue
		}
		if len(firstNonEmptyGroup) == 0 {
			firstNonEmptyGroup = nonEmpty
		}
		clauses = append(clauses, "("+strings.Join(orParts, " OR ")+")")
	}
	if len(firstNonEmptyGroup) == 0 {
		return []GallerySearchRow{}, nil
	}

	// Score by first non-empty token group match priority (title > catalog > alias > people > extra),
	// evaluating every synonym in that group so alias/catalog expansions rank accurately.
	buildColMatch := func(col string) (string, []any) {
		parts := make([]string, 0, len(firstNonEmptyGroup))
		cArgs := make([]any, 0, len(firstNonEmptyGroup))
		for _, tok := range firstNonEmptyGroup {
			parts = append(parts, "lower("+col+") LIKE ? ESCAPE '\\'")
			cArgs = append(cArgs, "%"+escapeSQLiteLike(strings.ToLower(tok))+"%")
		}
		return "(" + strings.Join(parts, " OR ") + ")", cArgs
	}
	primCond, primArgs := buildColMatch("primary_text")
	catCond, catArgs := buildColMatch("catalog_text")
	aliasCond, aliasArgs := buildColMatch("alias_text")
	peopleCond, peopleArgs := buildColMatch("people_text")

	orderArgs := make([]any, 0, len(firstNonEmptyGroup)*4)
	orderArgs = append(orderArgs, primArgs...)
	orderArgs = append(orderArgs, catArgs...)
	orderArgs = append(orderArgs, aliasArgs...)
	orderArgs = append(orderArgs, peopleArgs...)
	queryArgs := append(orderArgs, args...)
	queryArgs = append(queryArgs, limit)

	rows, err := s.db.QueryContext(ctx,
		`SELECT doc_key, entity_group, entity_id, repertoire, title, subtitle, cover_url, nav_json,
		        primary_text, alias_text, catalog_text, people_text, extra_text,
		        CASE
		            WHEN `+primCond+` THEN -10.0
		            WHEN `+catCond+` THEN -8.0
		            WHEN `+aliasCond+` THEN -6.0
		            WHEN `+peopleCond+` THEN -5.0
		            ELSE -2.0
		        END AS score
		   FROM gallery_search_fts
		  WHERE `+strings.Join(clauses, " AND ")+`
		  ORDER BY score ASC, title ASC, doc_key ASC
		  LIMIT ?`,
		queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("storage: like search in group %q: %w", entityGroup, err)
	}
	defer rows.Close()
	return scanGallerySearchRows(rows)
}

func scanGallerySearchRows(rows *sql.Rows) ([]GallerySearchRow, error) {
	out := []GallerySearchRow{}
	for rows.Next() {
		var r GallerySearchRow
		if err := rows.Scan(
			&r.DocKey, &r.EntityGroup, &r.EntityID, &r.Repertoire,
			&r.Title, &r.Subtitle, &r.CoverURL, &r.NavJSON,
			&r.PrimaryText, &r.AliasText, &r.CatalogText, &r.PeopleText, &r.ExtraText,
			&r.Score,
		); err != nil {
			return nil, fmt.Errorf("storage: scan gallery_search_fts row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func foldSearchDiacritics(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch r {
		case 'ł', 'Ł':
			b.WriteRune('l')
			continue
		case 'ø', 'Ø':
			b.WriteRune('o')
			continue
		case 'đ', 'Đ':
			b.WriteRune('d')
			continue
		case 'ß':
			b.WriteString("ss")
			continue
		case 'æ', 'Æ':
			b.WriteString("ae")
			continue
		case 'œ', 'Œ':
			b.WriteString("oe")
			continue
		case 'þ', 'Þ':
			b.WriteString("th")
			continue
		}
		if r < 128 || !unicode.Is(unicode.Latin, r) {
			b.WriteRune(r)
			continue
		}
		for _, dr := range norm.NFD.String(string(r)) {
			if !unicode.Is(unicode.Mn, dr) {
				b.WriteRune(dr)
			}
		}
	}
	return b.String()
}

func extractSearchTrackTitles(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var entries []struct {
		Title  string `json:"title"`
		Artist string `json:"artist"`
	}
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return nil
	}
	out := make([]string, 0, len(entries)*2)
	for _, e := range entries {
		if t := strings.TrimSpace(e.Title); t != "" {
			out = append(out, t)
		}
		if a := strings.TrimSpace(e.Artist); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func extractSearchCreditValues(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	switch trimmed[0] {
	case '[':
		var entries []struct {
			Role  string `json:"role"`
			Value string `json:"value"`
			Name  string `json:"name"`
		}
		if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
			return nil
		}
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			if v := strings.TrimSpace(e.Value); v != "" {
				out = append(out, v)
			} else if n := strings.TrimSpace(e.Name); n != "" {
				out = append(out, n)
			}
		}
		return out
	case '{':
		var m map[string]string
		if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
			return nil
		}
		out := make([]string, 0, len(m))
		for _, v := range m {
			if tv := strings.TrimSpace(v); tv != "" {
				out = append(out, tv)
			}
		}
		sort.Strings(out)
		return out
	default:
		return nil
	}
}

func joinSearchText(parts ...string) string {
	seen := make(map[string]bool, len(parts)*2)
	out := make([]string, 0, len(parts)*2)
	add := func(s string) {
		t := strings.TrimSpace(s)
		if t == "" {
			return
		}
		key := strings.ToLower(t)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, t)
	}
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		add(t)
		if folded := foldSearchDiacritics(t); folded != t {
			add(folded)
		}
	}
	return strings.Join(out, " ")
}

func normalizeSearchCatalogNorm(raw string) string {
	folded := foldSearchDiacritics(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range strings.ToLower(folded) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func expandSearchCatalogText(inputs ...string) string {
	parts := make([]string, 0, len(inputs)*3)
	for _, raw := range inputs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		parts = append(parts, trimmed)
		norm := normalizeSearchCatalogNorm(trimmed)
		if norm != "" {
			parts = append(parts, norm)
			if m := searchKochelKRe.FindStringSubmatch(norm); len(m) == 2 {
				parts = append(parts, "kv"+m[1])
			} else if m := searchKochelKVRe.FindStringSubmatch(norm); len(m) == 2 {
				parts = append(parts, "k"+m[1])
			}
		}
		// Add contiguous digit-run concatenation for label catalog numbers like "DG 447 401-2" -> "4474012".
		digits := strings.Join(searchDigitsRe.FindAllString(trimmed, -1), "")
		if len(digits) >= 3 {
			parts = append(parts, digits)
		}
	}
	return joinSearchText(parts...)
}

func escapeSQLiteLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func sortedBoolMapKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
