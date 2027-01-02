package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// PopGalleryBatchOptions selects which optional gallery_* tables/columns are
// included in LoadPopGalleryBatch so each endpoint reads only what it needs.
type PopGalleryBatchOptions struct {
	IncludeArchiveAndLyrics bool
	IncludeActivity         bool
	IncludeArtistProfiles   bool
	IncludeWishlist         bool
}

// PopGalleryBatch holds the narrow gallery_* data loaded in a single short
// read-only transaction.
type PopGalleryBatch struct {
	ReleaseProfiles map[string]GalleryReleaseProfileRow
	Works           []GalleryWorkRow
	Covers          []GalleryCoverRow
	Activities      map[string]GalleryActivityRow
	ArtistProfiles  map[string]GalleryArtistProfileRow
	LyricTracks     map[string][]GalleryLyricTrackKey
	ReleaseWorkIDs  map[string][]string
	Wishlist        []GalleryWishlistRow
}

// LoadPopGalleryBatch loads gallery_* branch tables needed by Pop Gallery list
// and artist endpoints in one short read-only transaction.
func (s *GalleryStore) LoadPopGalleryBatch(ctx context.Context, opts PopGalleryBatchOptions) (PopGalleryBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PopGalleryBatch{}, fmt.Errorf("storage: begin read-only tx for gallery batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	batch := PopGalleryBatch{
		ReleaseProfiles: make(map[string]GalleryReleaseProfileRow),
		Works:           []GalleryWorkRow{},
		Covers:          []GalleryCoverRow{},
		Activities:      make(map[string]GalleryActivityRow),
		ArtistProfiles:  make(map[string]GalleryArtistProfileRow),
		LyricTracks:     make(map[string][]GalleryLyricTrackKey),
		ReleaseWorkIDs:  make(map[string][]string),
		Wishlist:        []GalleryWishlistRow{},
	}

	// 1. gallery_release_profiles (narrow when archive/lyrics are not needed).
	if opts.IncludeArchiveAndLyrics {
		pRows, err := tx.QueryContext(ctx,
			`SELECT release_id, repertoire, tracklist_json, credits_json, liner_notes, archive_source
			   FROM gallery_release_profiles`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_release_profiles batch: %w", err)
		}
		for pRows.Next() {
			var r GalleryReleaseProfileRow
			var tracklist, credits, notes, source sql.NullString
			if err := pRows.Scan(&r.ReleaseID, &r.Repertoire, &tracklist, &credits, &notes, &source); err != nil {
				_ = pRows.Close()
				return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_release_profile batch: %w", err)
			}
			r.TracklistJSON = tracklist.String
			r.CreditsJSON = credits.String
			r.LinerNotes = notes.String
			r.ArchiveSource = source.String
			batch.ReleaseProfiles[r.ReleaseID] = r
		}
		if err := pRows.Err(); err != nil {
			_ = pRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_release_profiles batch: %w", err)
		}
		if err := pRows.Close(); err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_release_profiles batch: %w", err)
		}
	} else {
		pRows, err := tx.QueryContext(ctx,
			`SELECT release_id, repertoire FROM gallery_release_profiles`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_release_profiles repertoire batch: %w", err)
		}
		for pRows.Next() {
			var r GalleryReleaseProfileRow
			if err := pRows.Scan(&r.ReleaseID, &r.Repertoire); err != nil {
				_ = pRows.Close()
				return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_release_profile repertoire batch: %w", err)
			}
			batch.ReleaseProfiles[r.ReleaseID] = r
		}
		if err := pRows.Err(); err != nil {
			_ = pRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_release_profiles repertoire batch: %w", err)
		}
		if err := pRows.Close(); err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_release_profiles repertoire batch: %w", err)
		}
	}

	// 2. gallery_works.
	wRows, err := tx.QueryContext(ctx,
		`SELECT `+galleryWorkCols+` FROM gallery_works
		  ORDER BY COALESCE(first_release_year, 9999), COALESCE(studio_catalog_order, 9999), title, id`)
	if err != nil {
		return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_works batch: %w", err)
	}
	for wRows.Next() {
		w, err := scanGalleryWorkInto(wRows.Scan)
		if err != nil {
			_ = wRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_work batch: %w", err)
		}
		batch.Works = append(batch.Works, w)
	}
	if err := wRows.Err(); err != nil {
		_ = wRows.Close()
		return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_works batch: %w", err)
	}
	if err := wRows.Close(); err != nil {
		return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_works batch: %w", err)
	}

	// 3. gallery_covers (narrow fields).
	covRows, err := tx.QueryContext(ctx,
		`SELECT id, work_id, release_id, dominant_rgb
		   FROM gallery_covers ORDER BY created_at, id`)
	if err != nil {
		return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_covers batch: %w", err)
	}
	for covRows.Next() {
		var c GalleryCoverRow
		var workID, releaseID, rgb sql.NullString
		if err := covRows.Scan(&c.ID, &workID, &releaseID, &rgb); err != nil {
			_ = covRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_cover batch: %w", err)
		}
		c.WorkID = workID.String
		c.ReleaseID = releaseID.String
		c.DominantRGB = rgb.String
		batch.Covers = append(batch.Covers, c)
	}
	if err := covRows.Err(); err != nil {
		_ = covRows.Close()
		return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_covers batch: %w", err)
	}
	if err := covRows.Close(); err != nil {
		return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_covers batch: %w", err)
	}

	// 4. gallery_release_contents -> work_id mapping for active releases.
	rcMap, err := loadActiveReleaseWorkIDsTx(ctx, tx)
	if err != nil {
		return PopGalleryBatch{}, err
	}
	batch.ReleaseWorkIDs = rcMap

	// 5. Optional non-empty lyric track keys for active releases.
	if opts.IncludeArchiveAndLyrics {
		lRows, err := tx.QueryContext(ctx,
			`SELECT tl.release_id, tl.disc_number, tl.track_number
			   FROM gallery_track_lyrics tl
			  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = tl.release_id AND ci.status = 'active')
			    AND (length(trim(coalesce(tl.plain_text, ''), ' ' || char(9) || char(10) || char(13))) > 0
			         OR length(trim(coalesce(tl.synced_lrc, ''), ' ' || char(9) || char(10) || char(13))) > 0)
			  ORDER BY tl.release_id, tl.disc_number, tl.track_number`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_track_lyrics keys batch: %w", err)
		}
		for lRows.Next() {
			var relID string
			var k GalleryLyricTrackKey
			if err := lRows.Scan(&relID, &k.DiscNumber, &k.TrackNumber); err != nil {
				_ = lRows.Close()
				return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_track_lyrics key batch: %w", err)
			}
			batch.LyricTracks[relID] = append(batch.LyricTracks[relID], k)
		}
		if err := lRows.Err(); err != nil {
			_ = lRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_track_lyrics keys batch: %w", err)
		}
		if err := lRows.Close(); err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_track_lyrics keys batch: %w", err)
		}
	}

	// 6. Optional gallery_activity.
	if opts.IncludeActivity {
		aRows, err := tx.QueryContext(ctx,
			`SELECT work_id, last_viewed_at, view_count, updated_at FROM gallery_activity`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_activity batch: %w", err)
		}
		for aRows.Next() {
			var r GalleryActivityRow
			if err := aRows.Scan(&r.WorkID, &r.LastViewedAt, &r.ViewCount, &r.UpdatedAt); err != nil {
				_ = aRows.Close()
				return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_activity batch: %w", err)
			}
			batch.Activities[r.WorkID] = r
		}
		if err := aRows.Err(); err != nil {
			_ = aRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_activity batch: %w", err)
		}
		if err := aRows.Close(); err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_activity batch: %w", err)
		}
	}

	// 7. Optional gallery_artist_profiles.
	if opts.IncludeArtistProfiles {
		apRows, err := tx.QueryContext(ctx,
			`SELECT artist_id, studio_total_override, studio_total_source, musicbrainz_artist_id,
			        studio_discography_json, discography_synced_at,
			        hero_image_rel_path, bio_short,
			        era, birth_year, death_year,
			        celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
			   FROM gallery_artist_profiles`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_artist_profiles batch: %w", err)
		}
		for apRows.Next() {
			var r GalleryArtistProfileRow
			var override, birthYear, deathYear sql.NullInt64
			var totalSource, mbid, discogJSON, syncedAt sql.NullString
			var hero, bio, era, cStudio, cVinyl, cLossless sql.NullString
			if err := apRows.Scan(&r.ArtistID, &override, &totalSource, &mbid, &discogJSON, &syncedAt,
				&hero, &bio, &era, &birthYear, &deathYear, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt); err != nil {
				_ = apRows.Close()
				return PopGalleryBatch{}, fmt.Errorf("storage: scan gallery_artist_profile batch: %w", err)
			}
			r.StudioTotalOverride = intPtrFromNull(override)
			r.StudioTotalSource = totalSource.String
			r.MusicBrainzArtistID = mbid.String
			r.StudioDiscographyJSON = discogJSON.String
			r.DiscographySyncedAt = syncedAt.String
			r.HeroImageRelPath = hero.String
			r.BioShort = bio.String
			r.Era = era.String
			r.BirthYear = intPtrFromNull(birthYear)
			r.DeathYear = intPtrFromNull(deathYear)
			r.CelebratedStudioAt = cStudio.String
			r.CelebratedVinylAt = cVinyl.String
			r.CelebratedLosslessAt = cLossless.String
			batch.ArtistProfiles[r.ArtistID] = r
		}
		if err := apRows.Err(); err != nil {
			_ = apRows.Close()
			return PopGalleryBatch{}, fmt.Errorf("storage: iterate gallery_artist_profiles batch: %w", err)
		}
		if err := apRows.Close(); err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: close gallery_artist_profiles batch: %w", err)
		}
	}

	// 8. Optional gallery_wishlist.
	if opts.IncludeWishlist {
		wlRows, err := tx.QueryContext(ctx,
			`SELECT id, artist_id, work_title, release_year, release_type, external_mbid, note, created_at
			   FROM gallery_wishlist
			  ORDER BY COALESCE(release_year, 9999), work_title, id`)
		if err != nil {
			return PopGalleryBatch{}, fmt.Errorf("storage: load gallery_wishlist batch: %w", err)
		}
		wl, err := scanGalleryWishlist(wlRows)
		_ = wlRows.Close()
		if err != nil {
			return PopGalleryBatch{}, err
		}
		batch.Wishlist = wl
	}

	return batch, nil
}

// PopTodayBatch holds the lightweight gallery_* rows needed by /api/v1/pop/today
// without loading assets, covers, lyrics, wishlist, or release archive blobs.
type PopTodayBatch struct {
	ClassicalReleaseIDs map[string]bool
	Works               []GalleryWorkRow
	Activities          map[string]string
	Celebrations        []GalleryArtistProfileRow
	ReleaseWorkIDs      map[string][]string
}

// LoadPopTodayBatch loads only classical exclusions, narrow work metadata,
// activity last_viewed_at timestamps, recorded artist celebrations, and active
// release-to-work mappings in one short read-only transaction.
func (s *GalleryStore) LoadPopTodayBatch(ctx context.Context) (PopTodayBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: begin read-only tx for pop today batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	batch := PopTodayBatch{
		ClassicalReleaseIDs: make(map[string]bool),
		Works:               []GalleryWorkRow{},
		Activities:          make(map[string]string),
		Celebrations:        []GalleryArtistProfileRow{},
		ReleaseWorkIDs:      make(map[string][]string),
	}

	cRows, err := tx.QueryContext(ctx,
		`SELECT release_id FROM gallery_release_profiles WHERE repertoire = 'classical'`)
	if err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: load classical release ids: %w", err)
	}
	for cRows.Next() {
		var relID string
		if err := cRows.Scan(&relID); err != nil {
			_ = cRows.Close()
			return PopTodayBatch{}, fmt.Errorf("storage: scan classical release id: %w", err)
		}
		batch.ClassicalReleaseIDs[relID] = true
	}
	if err := cRows.Err(); err != nil {
		_ = cRows.Close()
		return PopTodayBatch{}, fmt.Errorf("storage: iterate classical release ids: %w", err)
	}
	if err := cRows.Close(); err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: close classical release ids: %w", err)
	}

	wRows, err := tx.QueryContext(ctx,
		`SELECT id, kind, title, primary_artist_id, first_release_year, first_release_date
		   FROM gallery_works
		  ORDER BY COALESCE(first_release_year, 9999), COALESCE(studio_catalog_order, 9999), title, id`)
	if err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: load today works batch: %w", err)
	}
	for wRows.Next() {
		var w GalleryWorkRow
		var artistID, releaseDate sql.NullString
		var releaseYear sql.NullInt64
		if err := wRows.Scan(&w.ID, &w.Kind, &w.Title, &artistID, &releaseYear, &releaseDate); err != nil {
			_ = wRows.Close()
			return PopTodayBatch{}, fmt.Errorf("storage: scan today work batch: %w", err)
		}
		w.PrimaryArtistID = artistID.String
		w.FirstReleaseYear = intPtrFromNull(releaseYear)
		w.FirstReleaseDate = releaseDate.String
		batch.Works = append(batch.Works, w)
	}
	if err := wRows.Err(); err != nil {
		_ = wRows.Close()
		return PopTodayBatch{}, fmt.Errorf("storage: iterate today works batch: %w", err)
	}
	if err := wRows.Close(); err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: close today works batch: %w", err)
	}

	aRows, err := tx.QueryContext(ctx,
		`SELECT work_id, last_viewed_at FROM gallery_activity`)
	if err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: load today activity batch: %w", err)
	}
	for aRows.Next() {
		var workID, lastViewed string
		if err := aRows.Scan(&workID, &lastViewed); err != nil {
			_ = aRows.Close()
			return PopTodayBatch{}, fmt.Errorf("storage: scan today activity batch: %w", err)
		}
		batch.Activities[workID] = lastViewed
	}
	if err := aRows.Err(); err != nil {
		_ = aRows.Close()
		return PopTodayBatch{}, fmt.Errorf("storage: iterate today activity batch: %w", err)
	}
	if err := aRows.Close(); err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: close today activity batch: %w", err)
	}

	celRows, err := tx.QueryContext(ctx,
		`SELECT artist_id, celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at
		   FROM gallery_artist_profiles
		  WHERE coalesce(celebrated_studio_at, '') <> ''
		     OR coalesce(celebrated_vinyl_at, '') <> ''
		     OR coalesce(celebrated_lossless_at, '') <> ''`)
	if err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: load today celebrations batch: %w", err)
	}
	for celRows.Next() {
		var r GalleryArtistProfileRow
		var cStudio, cVinyl, cLossless sql.NullString
		if err := celRows.Scan(&r.ArtistID, &cStudio, &cVinyl, &cLossless); err != nil {
			_ = celRows.Close()
			return PopTodayBatch{}, fmt.Errorf("storage: scan today celebration batch: %w", err)
		}
		r.CelebratedStudioAt = cStudio.String
		r.CelebratedVinylAt = cVinyl.String
		r.CelebratedLosslessAt = cLossless.String
		batch.Celebrations = append(batch.Celebrations, r)
	}
	if err := celRows.Err(); err != nil {
		_ = celRows.Close()
		return PopTodayBatch{}, fmt.Errorf("storage: iterate today celebrations batch: %w", err)
	}
	if err := celRows.Close(); err != nil {
		return PopTodayBatch{}, fmt.Errorf("storage: close today celebrations batch: %w", err)
	}

	rcMap, err := loadActiveReleaseWorkIDsTx(ctx, tx)
	if err != nil {
		return PopTodayBatch{}, err
	}
	batch.ReleaseWorkIDs = rcMap

	return batch, nil
}

func loadActiveReleaseWorkIDsTx(ctx context.Context, tx *sql.Tx) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT rc.release_id, r.work_id
		   FROM gallery_release_contents rc
		   JOIN gallery_recordings r ON r.id = rc.recording_id
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = rc.release_id AND ci.status = 'active')
		  ORDER BY rc.release_id ASC, rc.position ASC, rc.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("storage: load active release work mappings: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]string)
	for rows.Next() {
		var relID, workID string
		if err := rows.Scan(&relID, &workID); err != nil {
			return nil, fmt.Errorf("storage: scan active release work mapping: %w", err)
		}
		out[relID] = append(out[relID], workID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate active release work mappings: %w", err)
	}
	return out, nil
}

// ActiveReleasePrimaryAsset pairs an active Core release with its primary local
// asset directory and existing gallery metadata for batch offline sync.
type ActiveReleasePrimaryAsset struct {
	ReleaseID         string
	Title             string
	ReleaseYear       *int
	ReleaseDateText   string
	PrimaryArtistID   string
	PrimaryArtistName string
	RootID            string
	RelDir            string
	FileSetID         string
	Repertoire        string
	TracklistJSON     string
	ArchiveSource     string
	HasLinkedWork     bool
}

// GallerySyncSnapshot holds the data needed by `musiclib gallery sync`, loaded
// in a single read-only transaction (no N+1 per-release queries).
type GallerySyncSnapshot struct {
	Releases       []ActiveReleasePrimaryAsset
	ExistingLyrics map[string]map[GalleryLyricTrackKey]string
}

// LoadGallerySyncSnapshot lists all active releases that have a primary
// asset_file_sets row (or only releaseID when non-empty), ordered by
// release_id ASC, together with their existing lyric track sources.
func (s *GalleryStore) LoadGallerySyncSnapshot(ctx context.Context, releaseID string) (GallerySyncSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GallerySyncSnapshot{}, fmt.Errorf("storage: begin read-only tx for gallery sync snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	snap := GallerySyncSnapshot{
		Releases:       []ActiveReleasePrimaryAsset{},
		ExistingLyrics: make(map[string]map[GalleryLyricTrackKey]string),
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT r.id, r.title, r.release_year, COALESCE(r.release_date_text, ''),
		       COALESCE(ra_main.artist_id, ''),
		       COALESCE(NULLIF(trim(ra_main.credited_name), ''), ra_main.canonical_name, ''),
		       sl.root_id, fs.rel_dir, fs.id,
		       COALESCE(p.repertoire, ''), COALESCE(p.tracklist_json, ''), COALESCE(p.archive_source, ''),
		       EXISTS (SELECT 1 FROM gallery_release_contents rc WHERE rc.release_id = r.id)
		  FROM releases r
		  JOIN collection_items ci ON ci.release_id = r.id AND ci.status = 'active'
		  JOIN asset_digital_copies c ON c.collection_item_id = ci.id
		  JOIN asset_file_sets fs ON fs.digital_copy_id = c.id AND fs.role = 'primary'
		  JOIN asset_storage_locations sl ON sl.id = fs.storage_location_id
		  LEFT JOIN (
		      SELECT ra.release_id, ra.artist_id, ra.credited_name, a.canonical_name,
		             ROW_NUMBER() OVER (
		                 PARTITION BY ra.release_id
		                 ORDER BY CASE WHEN ra.role = 'main' THEN 0 ELSE 1 END, ra.position ASC, ra.artist_id ASC
		             ) AS rn
		        FROM release_artists ra
		        LEFT JOIN artists a ON a.id = ra.artist_id
		  ) ra_main ON ra_main.release_id = r.id AND ra_main.rn = 1
		  LEFT JOIN gallery_release_profiles p ON p.release_id = r.id
		 WHERE (? = '' OR r.id = ?)
		 ORDER BY r.id ASC, fs.created_at ASC, fs.id ASC`, releaseID, releaseID)
	if err != nil {
		return GallerySyncSnapshot{}, fmt.Errorf("storage: query active releases with primary assets: %w", err)
	}
	seenRelease := make(map[string]bool)
	for rows.Next() {
		var row ActiveReleasePrimaryAsset
		var year sql.NullInt64
		var hasLinked int
		if err := rows.Scan(
			&row.ReleaseID, &row.Title, &year, &row.ReleaseDateText, &row.PrimaryArtistID, &row.PrimaryArtistName,
			&row.RootID, &row.RelDir, &row.FileSetID,
			&row.Repertoire, &row.TracklistJSON, &row.ArchiveSource, &hasLinked,
		); err != nil {
			_ = rows.Close()
			return GallerySyncSnapshot{}, fmt.Errorf("storage: scan gallery sync release: %w", err)
		}
		if seenRelease[row.ReleaseID] {
			continue
		}
		seenRelease[row.ReleaseID] = true
		row.ReleaseYear = intPtrFromNull(year)
		row.HasLinkedWork = hasLinked != 0
		snap.Releases = append(snap.Releases, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return GallerySyncSnapshot{}, fmt.Errorf("storage: iterate gallery sync releases: %w", err)
	}
	if err := rows.Close(); err != nil {
		return GallerySyncSnapshot{}, fmt.Errorf("storage: close gallery sync releases: %w", err)
	}

	if len(snap.Releases) == 0 {
		return snap, nil
	}

	lRows, err := tx.QueryContext(ctx,
		`SELECT release_id, disc_number, track_number, source
		   FROM gallery_track_lyrics
		  WHERE (? = '' OR release_id = ?)
		  ORDER BY release_id, disc_number, track_number`, releaseID, releaseID)
	if err != nil {
		return GallerySyncSnapshot{}, fmt.Errorf("storage: query existing gallery_track_lyrics sources: %w", err)
	}
	for lRows.Next() {
		var relID, src string
		var key GalleryLyricTrackKey
		if err := lRows.Scan(&relID, &key.DiscNumber, &key.TrackNumber, &src); err != nil {
			_ = lRows.Close()
			return GallerySyncSnapshot{}, fmt.Errorf("storage: scan gallery_track_lyrics source: %w", err)
		}
		if snap.ExistingLyrics[relID] == nil {
			snap.ExistingLyrics[relID] = make(map[GalleryLyricTrackKey]string)
		}
		snap.ExistingLyrics[relID][key] = src
	}
	if err := lRows.Err(); err != nil {
		_ = lRows.Close()
		return GallerySyncSnapshot{}, fmt.Errorf("storage: iterate gallery_track_lyrics sources: %w", err)
	}
	if err := lRows.Close(); err != nil {
		return GallerySyncSnapshot{}, fmt.Errorf("storage: close gallery_track_lyrics sources: %w", err)
	}

	return snap, nil
}

// EnrichBatchReleaseRow holds one active release plus its active external IDs
// and current gallery profile metadata loaded in a single read-only snapshot.
type EnrichBatchReleaseRow struct {
	ReleaseID            string
	Title                string
	ReleaseYear          *int
	ReleaseDateText      string
	PrimaryArtistID      string
	PrimaryArtistName    string
	CanonicalArtistName  string
	MusicBrainzReleaseID string
	DiscogsReleaseID     int64
	Repertoire           string
	TracklistJSON        string
	CreditsJSON          string
	ArchiveSource        string
}

// GalleryEnrichBatchSnapshot holds all data needed by `musiclib gallery enrich-batch`
// loaded inside a single short read-only transaction (zero N+1 queries).
type GalleryEnrichBatchSnapshot struct {
	Releases             []EnrichBatchReleaseRow
	ExistingLyrics       map[string]map[GalleryLyricTrackKey]GalleryTrackLyricsRow
	ExistingTranslations map[string]map[GalleryLyricTrackKey]GalleryTrackLyricTranslationMeta
}

// LoadGalleryEnrichBatchSnapshot loads active releases (or only releaseID when
// non-empty) together with active external_identities (musicbrainz/discogs),
// gallery_release_profiles, gallery_track_lyrics, and
// gallery_track_lyric_translations metadata for targetLang.
func (s *GalleryStore) LoadGalleryEnrichBatchSnapshot(ctx context.Context, releaseID, targetLang string) (GalleryEnrichBatchSnapshot, error) {
	releaseID = strings.TrimSpace(releaseID)
	targetLang = strings.TrimSpace(targetLang)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: begin read-only tx for gallery enrich-batch snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	snap := GalleryEnrichBatchSnapshot{
		Releases:             []EnrichBatchReleaseRow{},
		ExistingLyrics:       make(map[string]map[GalleryLyricTrackKey]GalleryTrackLyricsRow),
		ExistingTranslations: make(map[string]map[GalleryLyricTrackKey]GalleryTrackLyricTranslationMeta),
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT r.id, r.title, r.release_year, COALESCE(r.release_date_text, ''),
		       COALESCE(ra_main.artist_id, ''),
		       COALESCE(NULLIF(trim(ra_main.credited_name), ''), ra_main.canonical_name, ''),
		       COALESCE(ra_main.canonical_name, ''),
		       COALESCE(p.repertoire, ''),
		       COALESCE(p.tracklist_json, ''),
		       COALESCE(p.credits_json, ''),
		       COALESCE(p.archive_source, '')
		  FROM releases r
		  LEFT JOIN (
		      SELECT ra.release_id, ra.artist_id, ra.credited_name, a.canonical_name,
		             ROW_NUMBER() OVER (
		                 PARTITION BY ra.release_id
		                 ORDER BY CASE WHEN ra.role = 'main' THEN 0 ELSE 1 END, ra.position ASC, ra.artist_id ASC
		             ) AS rn
		        FROM release_artists ra
		        LEFT JOIN artists a ON a.id = ra.artist_id
		  ) ra_main ON ra_main.release_id = r.id AND ra_main.rn = 1
		  LEFT JOIN gallery_release_profiles p ON p.release_id = r.id
		 WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = r.id AND ci.status = 'active')
		   AND (? = '' OR r.id = ?)
		 ORDER BY r.id ASC`, releaseID, releaseID)
	if err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: query active releases for enrich-batch: %w", err)
	}
	idxByRelease := make(map[string]int)
	for rows.Next() {
		var row EnrichBatchReleaseRow
		var year sql.NullInt64
		if err := rows.Scan(
			&row.ReleaseID, &row.Title, &year, &row.ReleaseDateText,
			&row.PrimaryArtistID, &row.PrimaryArtistName, &row.CanonicalArtistName,
			&row.Repertoire, &row.TracklistJSON, &row.CreditsJSON, &row.ArchiveSource,
		); err != nil {
			_ = rows.Close()
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: scan enrich-batch release: %w", err)
		}
		row.ReleaseYear = intPtrFromNull(year)
		idxByRelease[row.ReleaseID] = len(snap.Releases)
		snap.Releases = append(snap.Releases, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: iterate enrich-batch releases: %w", err)
	}
	if err := rows.Close(); err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: close enrich-batch releases: %w", err)
	}

	if len(snap.Releases) == 0 {
		return snap, nil
	}

	// Load active external_identities (musicbrainz/discogs) for releases.
	extRows, err := tx.QueryContext(ctx, `
		SELECT entity_id, provider, external_id
		  FROM external_identities
		 WHERE entity_type = 'release'
		   AND status = 'active'
		   AND provider IN ('musicbrainz', 'discogs')
		   AND length(trim(external_id)) > 0
		   AND (? = '' OR entity_id = ?)
		 ORDER BY entity_id ASC, provider ASC, created_at ASC, id ASC`, releaseID, releaseID)
	if err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: query external_identities for enrich-batch: %w", err)
	}
	for extRows.Next() {
		var relID, provider, extID string
		if err := extRows.Scan(&relID, &provider, &extID); err != nil {
			_ = extRows.Close()
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: scan external_identity for enrich-batch: %w", err)
		}
		pos, ok := idxByRelease[relID]
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(extID)
		switch strings.ToLower(strings.TrimSpace(provider)) {
		case "musicbrainz":
			if snap.Releases[pos].MusicBrainzReleaseID == "" {
				snap.Releases[pos].MusicBrainzReleaseID = trimmed
			}
		case "discogs":
			if snap.Releases[pos].DiscogsReleaseID == 0 {
				if id, perr := strconv.ParseInt(trimmed, 10, 64); perr == nil && id > 0 {
					snap.Releases[pos].DiscogsReleaseID = id
				}
			}
		}
	}
	if err := extRows.Err(); err != nil {
		_ = extRows.Close()
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: iterate external_identities for enrich-batch: %w", err)
	}
	if err := extRows.Close(); err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: close external_identities for enrich-batch: %w", err)
	}

	// Load existing gallery_track_lyrics rows for active releases.
	lRows, err := tx.QueryContext(ctx, `
		SELECT id, release_id, disc_number, track_number, track_title, plain_text, synced_lrc, source, updated_at
		  FROM gallery_track_lyrics
		 WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = gallery_track_lyrics.release_id AND ci.status = 'active')
		   AND (? = '' OR release_id = ?)
		 ORDER BY release_id, disc_number, track_number`, releaseID, releaseID)
	if err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: query gallery_track_lyrics for enrich-batch: %w", err)
	}
	for lRows.Next() {
		var r GalleryTrackLyricsRow
		var title, plain, synced sql.NullString
		if err := lRows.Scan(&r.ID, &r.ReleaseID, &r.DiscNumber, &r.TrackNumber, &title, &plain, &synced, &r.Source, &r.UpdatedAt); err != nil {
			_ = lRows.Close()
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: scan gallery_track_lyrics for enrich-batch: %w", err)
		}
		r.TrackTitle = title.String
		r.PlainText = plain.String
		r.SyncedLRC = synced.String
		key := GalleryLyricTrackKey{DiscNumber: r.DiscNumber, TrackNumber: r.TrackNumber}
		if snap.ExistingLyrics[r.ReleaseID] == nil {
			snap.ExistingLyrics[r.ReleaseID] = make(map[GalleryLyricTrackKey]GalleryTrackLyricsRow)
		}
		snap.ExistingLyrics[r.ReleaseID][key] = r
	}
	if err := lRows.Err(); err != nil {
		_ = lRows.Close()
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: iterate gallery_track_lyrics for enrich-batch: %w", err)
	}
	if err := lRows.Close(); err != nil {
		return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: close gallery_track_lyrics for enrich-batch: %w", err)
	}

	// Load existing translation metadata when targetLang is specified.
	if targetLang != "" {
		tRows, err := tx.QueryContext(ctx, `
			SELECT release_id, disc_number, track_number, provider, source_hash
			  FROM gallery_track_lyric_translations
			 WHERE target_lang = ?
			   AND EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = gallery_track_lyric_translations.release_id AND ci.status = 'active')
			   AND (? = '' OR release_id = ?)
			 ORDER BY release_id, disc_number, track_number`, targetLang, releaseID, releaseID)
		if err != nil {
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: query gallery_track_lyric_translations for enrich-batch: %w", err)
		}
		for tRows.Next() {
			var relID string
			var key GalleryLyricTrackKey
			var meta GalleryTrackLyricTranslationMeta
			if err := tRows.Scan(&relID, &key.DiscNumber, &key.TrackNumber, &meta.Provider, &meta.SourceHash); err != nil {
				_ = tRows.Close()
				return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: scan gallery_track_lyric_translations for enrich-batch: %w", err)
			}
			if snap.ExistingTranslations[relID] == nil {
				snap.ExistingTranslations[relID] = make(map[GalleryLyricTrackKey]GalleryTrackLyricTranslationMeta)
			}
			snap.ExistingTranslations[relID][key] = meta
		}
		if err := tRows.Err(); err != nil {
			_ = tRows.Close()
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: iterate gallery_track_lyric_translations for enrich-batch: %w", err)
		}
		if err := tRows.Close(); err != nil {
			return GalleryEnrichBatchSnapshot{}, fmt.Errorf("storage: close gallery_track_lyric_translations for enrich-batch: %w", err)
		}
	}

	return snap, nil
}
