package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

// ClassicalBatchOptions selects optional read sections included in LoadClassicalBatch.
type ClassicalBatchOptions struct {
	IncludeAliases bool
	IncludeAssets  bool
}

// ClassicalDigitalCopyRow carries the B2 digital copy fields exposed by P3.
type ClassicalDigitalCopyRow struct {
	ID               string
	CollectionItemID string
	Provenance       string
	FormatSummary    string
}

// ClassicalReleaseRow pairs a Core release with classical profile attributes.
type ClassicalReleaseRow struct {
	Release          core.Release
	IsBoxSet         bool
	DiscCount        *int
	EditionNote      string
	ReviewBadgesJSON string
	TracklistJSON    string
}

// ClassicalBatch holds all read-only data needed by Classical Hall P1-P3 and
// search-index endpoints, loaded inside a single short read-only transaction.
type ClassicalBatch struct {
	Releases           map[string]ClassicalReleaseRow
	ItemsByRelease     map[string][]core.CollectionItem
	ReleaseCovers      map[string]string
	WorkCovers         map[string]string
	Contents           []GalleryReleaseContentRow
	Recordings         map[string]GalleryRecordingRow
	Works              map[string]GalleryWorkRow
	Artists            map[string]ArtistDisplayRow
	ArtistProfiles     map[string]GalleryArtistProfileRow
	ArtistAliases      map[string][]string
	DigitalCopies      map[string][]ClassicalDigitalCopyRow
	FileSetsByCopy     map[string][]AssetFileSetAggregateRow
	MatchedBackupPairs map[string]map[string]bool
}

// LoadClassicalBatch loads active classical releases, their active collection
// items, composition works, recordings, release contents, covers, artist
// profiles, and optional aliases/B2 digital asset states in one read-only tx.
func (s *GalleryStore) LoadClassicalBatch(ctx context.Context, opts ClassicalBatchOptions) (ClassicalBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: begin read-only tx for classical batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	batch := ClassicalBatch{
		Releases:           make(map[string]ClassicalReleaseRow),
		ItemsByRelease:     make(map[string][]core.CollectionItem),
		ReleaseCovers:      make(map[string]string),
		WorkCovers:         make(map[string]string),
		Contents:           []GalleryReleaseContentRow{},
		Recordings:         make(map[string]GalleryRecordingRow),
		Works:              make(map[string]GalleryWorkRow),
		Artists:            make(map[string]ArtistDisplayRow),
		ArtistProfiles:     make(map[string]GalleryArtistProfileRow),
		ArtistAliases:      make(map[string][]string),
		DigitalCopies:      make(map[string][]ClassicalDigitalCopyRow),
		FileSetsByCopy:     make(map[string][]AssetFileSetAggregateRow),
		MatchedBackupPairs: make(map[string]map[string]bool),
	}

	// 1. Active classical releases (repertoire = 'classical' AND >= 1 active item).
	relRows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.title, r.label, r.catalog_number, r.barcode, r.release_year, r.year_precision,
		        r.release_date_text, r.country, r.format, r.status, r.notes, r.version, r.created_at, r.updated_at,
		        p.is_box_set, p.disc_count, p.edition_note, p.review_badges_json, p.tracklist_json
		   FROM releases r
		   JOIN gallery_release_profiles p ON p.release_id = r.id AND p.repertoire = 'classical'
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = r.id AND ci.status = 'active')`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical releases batch: %w", err)
	}
	for relRows.Next() {
		var r core.Release
		var label, catNo, barcode, dateText, country, format, notes, editionNote, reviewBadges, tracklistJSON sql.NullString
		var year, discCount sql.NullInt64
		var prec, status string
		var isBoxSet int
		if err := relRows.Scan(
			&r.ID, &r.Title, &label, &catNo, &barcode, &year, &prec,
			&dateText, &country, &format, &status, &notes, &r.Version, &r.CreatedAt, &r.UpdatedAt,
			&isBoxSet, &discCount, &editionNote, &reviewBadges, &tracklistJSON,
		); err != nil {
			_ = relRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical release batch: %w", err)
		}
		r.Label = label.String
		r.CatalogNumber = catNo.String
		r.Barcode = barcode.String
		r.ReleaseYear = intPtrFromNull(year)
		r.YearPrecision = core.YearPrecision(prec)
		r.ReleaseDateText = dateText.String
		r.Country = country.String
		r.Format = format.String
		r.Status = core.ReleaseStatus(status)
		r.Notes = notes.String
		batch.Releases[r.ID] = ClassicalReleaseRow{
			Release:          r,
			IsBoxSet:         isBoxSet != 0,
			DiscCount:        intPtrFromNull(discCount),
			EditionNote:      editionNote.String,
			ReviewBadgesJSON: reviewBadges.String,
			TracklistJSON:    tracklistJSON.String,
		}
	}
	if err := relRows.Err(); err != nil {
		_ = relRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical releases batch: %w", err)
	}
	if err := relRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical releases batch: %w", err)
	}

	// 2. Active collection items on active classical releases.
	itemRows, err := tx.QueryContext(ctx,
		`SELECT ci.id, ci.release_id, ci.kind, ci.status, ci.revoked_at, ci.acquisition_channel,
		        ci.acquired_on, ci.price_cents, ci.currency, ci.condition, ci.shelf_location,
		        ci.notes, ci.version, ci.created_at, ci.updated_at
		   FROM collection_items ci
		   JOIN gallery_release_profiles p ON p.release_id = ci.release_id AND p.repertoire = 'classical'
		  WHERE ci.status = 'active'
		  ORDER BY ci.created_at ASC, ci.id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical collection_items batch: %w", err)
	}
	for itemRows.Next() {
		var it core.CollectionItem
		var kind, status string
		var revokedAt, ch, on, cur, cond, shelf, notes sql.NullString
		var price sql.NullInt64
		if err := itemRows.Scan(
			&it.ID, &it.ReleaseID, &kind, &status, &revokedAt, &ch,
			&on, &price, &cur, &cond, &shelf,
			&notes, &it.Version, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			_ = itemRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical collection_item batch: %w", err)
		}
		it.Kind = core.CollectionKind(kind)
		it.Status = core.CollectionItemStatus(status)
		it.RevokedAt = revokedAt.String
		it.AcquisitionChannel = ch.String
		it.AcquiredOn = on.String
		it.PriceCents = int64PtrFromNull(price)
		it.Currency = cur.String
		it.Condition = cond.String
		it.ShelfLocation = shelf.String
		it.Notes = notes.String
		batch.ItemsByRelease[it.ReleaseID] = append(batch.ItemsByRelease[it.ReleaseID], it)
	}
	if err := itemRows.Err(); err != nil {
		_ = itemRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical collection_items batch: %w", err)
	}
	if err := itemRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical collection_items batch: %w", err)
	}

	// 3. First cover per classical release.
	covRows, err := tx.QueryContext(ctx,
		`SELECT c.id, c.release_id
		   FROM gallery_covers c
		   JOIN gallery_release_profiles p ON p.release_id = c.release_id AND p.repertoire = 'classical'
		  WHERE c.release_id IS NOT NULL
		  ORDER BY c.created_at ASC, c.id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical covers batch: %w", err)
	}
	for covRows.Next() {
		var id, relID string
		if err := covRows.Scan(&id, &relID); err != nil {
			_ = covRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical cover batch: %w", err)
		}
		if _, exists := batch.ReleaseCovers[relID]; !exists {
			batch.ReleaseCovers[relID] = id
		}
	}
	if err := covRows.Err(); err != nil {
		_ = covRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical covers batch: %w", err)
	}
	if err := covRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical covers batch: %w", err)
	}

	// 3b. First cover per classical composition work.
	wCovRows, err := tx.QueryContext(ctx,
		`SELECT c.id, c.work_id
		   FROM gallery_covers c
		   JOIN gallery_works w ON w.id = c.work_id AND w.kind = 'composition'
		  WHERE c.work_id IS NOT NULL
		  ORDER BY c.created_at ASC, c.id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical work covers batch: %w", err)
	}
	for wCovRows.Next() {
		var id, workID string
		if err := wCovRows.Scan(&id, &workID); err != nil {
			_ = wCovRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical work cover batch: %w", err)
		}
		if _, exists := batch.WorkCovers[workID]; !exists {
			batch.WorkCovers[workID] = id
		}
	}
	if err := wCovRows.Err(); err != nil {
		_ = wCovRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical work covers batch: %w", err)
	}
	if err := wCovRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical work covers batch: %w", err)
	}

	// 4. Composition works.
	wRows, err := tx.QueryContext(ctx,
		`SELECT `+galleryWorkCols+` FROM gallery_works WHERE kind = 'composition'
		  ORDER BY title ASC, id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical works batch: %w", err)
	}
	for wRows.Next() {
		w, err := scanGalleryWorkInto(wRows.Scan)
		if err != nil {
			_ = wRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical work batch: %w", err)
		}
		batch.Works[w.ID] = w
	}
	if err := wRows.Err(); err != nil {
		_ = wRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical works batch: %w", err)
	}
	if err := wRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical works batch: %w", err)
	}

	// 5. Recordings belonging to composition works.
	rRows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.work_id, r.performers_json, r.recording_year_start, r.recording_year_end,
		        r.recording_date_text, r.recording_venue, r.audio_channel, r.is_live, r.is_excerpt,
		        r.excerpt_note, r.personal_note, r.sung_language, r.created_at, r.updated_at
		   FROM gallery_recordings r
		   JOIN gallery_works w ON w.id = r.work_id AND w.kind = 'composition'
		  ORDER BY COALESCE(r.recording_year_start, 9999), r.id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical recordings batch: %w", err)
	}
	for rRows.Next() {
		rec, err := scanGalleryRecordingInto(rRows.Scan)
		if err != nil {
			_ = rRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical recording batch: %w", err)
		}
		batch.Recordings[rec.ID] = rec
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical recordings batch: %w", err)
	}
	if err := rRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical recordings batch: %w", err)
	}

	// 6. Release contents for active classical releases pointing to composition recordings.
	rcRows, err := tx.QueryContext(ctx,
		`SELECT rc.id, rc.release_id, rc.recording_id, rc.position,
		        rc.disc_start, rc.track_start, rc.disc_end, rc.track_end
		   FROM gallery_release_contents rc
		   JOIN gallery_release_profiles p ON p.release_id = rc.release_id AND p.repertoire = 'classical'
		   JOIN gallery_recordings r ON r.id = rc.recording_id
		   JOIN gallery_works w ON w.id = r.work_id AND w.kind = 'composition'
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = rc.release_id AND ci.status = 'active')
		  ORDER BY rc.release_id ASC, rc.position ASC, rc.id ASC`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical release_contents batch: %w", err)
	}
	for rcRows.Next() {
		var rc GalleryReleaseContentRow
		var ds, ts, de, te sql.NullInt64
		if err := rcRows.Scan(&rc.ID, &rc.ReleaseID, &rc.RecordingID, &rc.Position, &ds, &ts, &de, &te); err != nil {
			_ = rcRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical release_content batch: %w", err)
		}
		rc.DiscStart = intPtrFromNull(ds)
		rc.TrackStart = intPtrFromNull(ts)
		rc.DiscEnd = intPtrFromNull(de)
		rc.TrackEnd = intPtrFromNull(te)
		batch.Contents = append(batch.Contents, rc)
	}
	if err := rcRows.Err(); err != nil {
		_ = rcRows.Close()
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical release_contents batch: %w", err)
	}
	if err := rcRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical release_contents batch: %w", err)
	}

	// 7. Artist display names (reused from ledger_batch.go).
	artists, err := loadArtistDisplayMapTx(ctx, tx)
	if err != nil {
		return ClassicalBatch{}, err
	}
	batch.Artists = artists

	// 8. Artist profiles.
	apRows, err := tx.QueryContext(ctx,
		`SELECT artist_id, studio_total_override, hero_image_rel_path, bio_short, era, birth_year, death_year,
		        celebrated_studio_at, celebrated_vinyl_at, celebrated_lossless_at, updated_at
		   FROM gallery_artist_profiles`)
	if err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: load classical artist_profiles batch: %w", err)
	}
	for apRows.Next() {
		var r GalleryArtistProfileRow
		var override, birthYear, deathYear sql.NullInt64
		var hero, bio, era, cStudio, cVinyl, cLossless sql.NullString
		if err := apRows.Scan(&r.ArtistID, &override, &hero, &bio, &era, &birthYear, &deathYear, &cStudio, &cVinyl, &cLossless, &r.UpdatedAt); err != nil {
			_ = apRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: scan classical artist_profile batch: %w", err)
		}
		r.StudioTotalOverride = intPtrFromNull(override)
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
		return ClassicalBatch{}, fmt.Errorf("storage: iterate classical artist_profiles batch: %w", err)
	}
	if err := apRows.Close(); err != nil {
		return ClassicalBatch{}, fmt.Errorf("storage: close classical artist_profiles batch: %w", err)
	}

	// 9. Optional artist aliases for search index.
	if opts.IncludeAliases {
		alRows, err := tx.QueryContext(ctx,
			`SELECT artist_id, alias FROM artist_aliases ORDER BY artist_id ASC, alias ASC, id ASC`)
		if err != nil {
			return ClassicalBatch{}, fmt.Errorf("storage: load artist_aliases batch: %w", err)
		}
		for alRows.Next() {
			var artistID, alias string
			if err := alRows.Scan(&artistID, &alias); err != nil {
				_ = alRows.Close()
				return ClassicalBatch{}, fmt.Errorf("storage: scan artist_alias batch: %w", err)
			}
			alias = strings.TrimSpace(alias)
			if alias == "" {
				continue
			}
			batch.ArtistAliases[artistID] = append(batch.ArtistAliases[artistID], alias)
		}
		if err := alRows.Err(); err != nil {
			_ = alRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: iterate artist_aliases batch: %w", err)
		}
		if err := alRows.Close(); err != nil {
			return ClassicalBatch{}, fmt.Errorf("storage: close artist_aliases batch: %w", err)
		}
	}

	// 10. Optional B2 digital copies, aggregated file sets, and verified backup pairs.
	if opts.IncludeAssets {
		dcRows, err := tx.QueryContext(ctx,
			`SELECT c.id, c.collection_item_id, c.provenance, COALESCE(c.format_summary, '')
			   FROM asset_digital_copies c
			   JOIN collection_items ci ON ci.id = c.collection_item_id AND ci.status = 'active'
			   JOIN gallery_release_profiles p ON p.release_id = ci.release_id AND p.repertoire = 'classical'
			  ORDER BY c.created_at ASC, c.id ASC`)
		if err != nil {
			return ClassicalBatch{}, fmt.Errorf("storage: load classical digital_copies batch: %w", err)
		}
		for dcRows.Next() {
			var dc ClassicalDigitalCopyRow
			if err := dcRows.Scan(&dc.ID, &dc.CollectionItemID, &dc.Provenance, &dc.FormatSummary); err != nil {
				_ = dcRows.Close()
				return ClassicalBatch{}, fmt.Errorf("storage: scan classical digital_copy batch: %w", err)
			}
			batch.DigitalCopies[dc.CollectionItemID] = append(batch.DigitalCopies[dc.CollectionItemID], dc)
		}
		if err := dcRows.Err(); err != nil {
			_ = dcRows.Close()
			return ClassicalBatch{}, fmt.Errorf("storage: iterate classical digital_copies batch: %w", err)
		}
		if err := dcRows.Close(); err != nil {
			return ClassicalBatch{}, fmt.Errorf("storage: close classical digital_copies batch: %w", err)
		}

		if len(batch.DigitalCopies) > 0 {
			fsRows, err := tx.QueryContext(ctx,
				`SELECT fs.id, fs.digital_copy_id, fs.storage_location_id, fs.rel_dir, fs.role,
				        fs.verify_status, COALESCE(fs.last_verified_at, ''), COALESCE(fs.physical_identity, ''),
				        COALESCE(agg.audio_files, 0), COALESCE(agg.total_files, 0), COALESCE(agg.total_bytes, 0)
				   FROM asset_file_sets fs
				   JOIN asset_digital_copies c ON c.id = fs.digital_copy_id
				   JOIN collection_items ci ON ci.id = c.collection_item_id AND ci.status = 'active'
				   JOIN gallery_release_profiles p ON p.release_id = ci.release_id AND p.repertoire = 'classical'
				   LEFT JOIN (
				       SELECT file_set_id,
				              SUM(CASE WHEN file_role = 'audio' THEN 1 ELSE 0 END) AS audio_files,
				              COUNT(*) AS total_files,
				              COALESCE(SUM(size_bytes), 0) AS total_bytes
				         FROM asset_files
				        GROUP BY file_set_id
				   ) agg ON agg.file_set_id = fs.id
				  ORDER BY fs.created_at ASC, fs.id ASC`)
			if err != nil {
				return ClassicalBatch{}, fmt.Errorf("storage: load classical asset_file_sets batch: %w", err)
			}
			for fsRows.Next() {
				var r AssetFileSetAggregateRow
				if err := fsRows.Scan(
					&r.ID, &r.DigitalCopyID, &r.StorageLocationID, &r.RelDir, &r.Role,
					&r.VerifyStatus, &r.LastVerifiedAt, &r.PhysicalIdentity,
					&r.AudioFiles, &r.TotalFiles, &r.TotalBytes,
				); err != nil {
					_ = fsRows.Close()
					return ClassicalBatch{}, fmt.Errorf("storage: scan classical asset_file_set batch: %w", err)
				}
				batch.FileSetsByCopy[r.DigitalCopyID] = append(batch.FileSetsByCopy[r.DigitalCopyID], r)
			}
			if err := fsRows.Err(); err != nil {
				_ = fsRows.Close()
				return ClassicalBatch{}, fmt.Errorf("storage: iterate classical asset_file_sets batch: %w", err)
			}
			if err := fsRows.Close(); err != nil {
				return ClassicalBatch{}, fmt.Errorf("storage: close classical asset_file_sets batch: %w", err)
			}

			mRows, err := tx.QueryContext(ctx,
				`SELECT p.id, b.id
				   FROM asset_file_sets p
				   JOIN asset_file_sets b
				     ON b.digital_copy_id = p.digital_copy_id
				    AND b.role = 'backup'
				    AND b.storage_location_id <> p.storage_location_id
				    AND b.verify_status = 'verified'
				   JOIN asset_digital_copies c ON c.id = p.digital_copy_id
				   JOIN collection_items ci ON ci.id = c.collection_item_id AND ci.status = 'active'
				   JOIN gallery_release_profiles gp ON gp.release_id = ci.release_id AND gp.repertoire = 'classical'
				  WHERE p.role = 'primary'
				    AND EXISTS (SELECT 1 FROM asset_files pf WHERE pf.file_set_id = p.id)
				    AND NOT EXISTS (
				        SELECT 1
				          FROM asset_files pf
				          LEFT JOIN asset_files bf
				            ON bf.file_set_id = b.id
				           AND bf.rel_path = pf.rel_path
				           AND bf.size_bytes = pf.size_bytes
				           AND lower(bf.sha256) = lower(pf.sha256)
				         WHERE pf.file_set_id = p.id
				           AND (pf.sha256 = '' OR bf.id IS NULL)
				    )`)
			if err != nil {
				return ClassicalBatch{}, fmt.Errorf("storage: load classical backup match pairs: %w", err)
			}
			for mRows.Next() {
				var pair AssetBackupMatchPair
				if err := mRows.Scan(&pair.PrimaryFileSetID, &pair.BackupFileSetID); err != nil {
					_ = mRows.Close()
					return ClassicalBatch{}, fmt.Errorf("storage: scan classical backup match pair: %w", err)
				}
				if batch.MatchedBackupPairs[pair.PrimaryFileSetID] == nil {
					batch.MatchedBackupPairs[pair.PrimaryFileSetID] = make(map[string]bool)
				}
				batch.MatchedBackupPairs[pair.PrimaryFileSetID][pair.BackupFileSetID] = true
			}
			if err := mRows.Err(); err != nil {
				_ = mRows.Close()
				return ClassicalBatch{}, fmt.Errorf("storage: iterate classical backup match pairs: %w", err)
			}
			if err := mRows.Close(); err != nil {
				return ClassicalBatch{}, fmt.Errorf("storage: close classical backup match pairs: %w", err)
			}
		}
	}

	return batch, nil
}

// --- Classical Seed Inspection & Atomic Apply ---

// ClassicalSeedState captures the existing Core & Gallery IDs needed to
// validate a classical seed file strictly read-only without mutating the DB.
type ClassicalSeedState struct {
	CoreArtists             map[string]bool
	CoreReleases            map[string]bool
	ActiveItemsByRelease    map[string]int
	ExistingArtistProf      map[string]bool
	ExistingWorks           map[string]string // work_id -> kind
	ExistingRecordings      map[string]bool
	ExistingRelProfiles     map[string]string // release_id -> repertoire
	ExistingContentByID     map[string]bool
	ExistingContentBySlot   map[string]string // "release_id\x1fposition" -> content_id
	ExistingContentWorkKind map[string]string // content_id -> gallery_works.kind
}

// InspectClassicalSeedState loads existing Core and gallery_* IDs inside a
// single read-only transaction (compatible with OpenQueryOnly).
func (s *GalleryStore) InspectClassicalSeedState(ctx context.Context) (ClassicalSeedState, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: begin read-only tx for seed state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	st := ClassicalSeedState{
		CoreArtists:             make(map[string]bool),
		CoreReleases:            make(map[string]bool),
		ActiveItemsByRelease:    make(map[string]int),
		ExistingArtistProf:      make(map[string]bool),
		ExistingWorks:           make(map[string]string),
		ExistingRecordings:      make(map[string]bool),
		ExistingRelProfiles:     make(map[string]string),
		ExistingContentByID:     make(map[string]bool),
		ExistingContentBySlot:   make(map[string]string),
		ExistingContentWorkKind: make(map[string]string),
	}

	readIDSet := func(query string, dst map[string]bool) error {
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			dst[id] = true
		}
		return rows.Err()
	}

	if err := readIDSet(`SELECT id FROM artists`, st.CoreArtists); err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read artists for seed: %w", err)
	}
	if err := readIDSet(`SELECT id FROM releases`, st.CoreReleases); err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read releases for seed: %w", err)
	}
	if err := readIDSet(`SELECT artist_id FROM gallery_artist_profiles`, st.ExistingArtistProf); err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read gallery_artist_profiles for seed: %w", err)
	}
	if err := readIDSet(`SELECT id FROM gallery_recordings`, st.ExistingRecordings); err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read gallery_recordings for seed: %w", err)
	}

	aiRows, err := tx.QueryContext(ctx,
		`SELECT release_id, COUNT(*) FROM collection_items WHERE status = 'active' GROUP BY release_id`)
	if err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: count active items for seed: %w", err)
	}
	for aiRows.Next() {
		var relID string
		var cnt int
		if err := aiRows.Scan(&relID, &cnt); err != nil {
			_ = aiRows.Close()
			return ClassicalSeedState{}, err
		}
		st.ActiveItemsByRelease[relID] = cnt
	}
	if err := aiRows.Err(); err != nil {
		_ = aiRows.Close()
		return ClassicalSeedState{}, err
	}
	_ = aiRows.Close()

	wRows, err := tx.QueryContext(ctx, `SELECT id, kind FROM gallery_works`)
	if err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read gallery_works for seed: %w", err)
	}
	for wRows.Next() {
		var id, kind string
		if err := wRows.Scan(&id, &kind); err != nil {
			_ = wRows.Close()
			return ClassicalSeedState{}, err
		}
		st.ExistingWorks[id] = kind
	}
	if err := wRows.Err(); err != nil {
		_ = wRows.Close()
		return ClassicalSeedState{}, err
	}
	_ = wRows.Close()

	rpRows, err := tx.QueryContext(ctx, `SELECT release_id, repertoire FROM gallery_release_profiles`)
	if err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read gallery_release_profiles for seed: %w", err)
	}
	for rpRows.Next() {
		var relID, rep string
		if err := rpRows.Scan(&relID, &rep); err != nil {
			_ = rpRows.Close()
			return ClassicalSeedState{}, err
		}
		st.ExistingRelProfiles[relID] = rep
	}
	if err := rpRows.Err(); err != nil {
		_ = rpRows.Close()
		return ClassicalSeedState{}, err
	}
	_ = rpRows.Close()

	rcRows, err := tx.QueryContext(ctx,
		`SELECT c.id, c.release_id, c.position, COALESCE(w.kind, '')
		   FROM gallery_release_contents c
		   LEFT JOIN gallery_recordings r ON r.id = c.recording_id
		   LEFT JOIN gallery_works w ON w.id = r.work_id`)
	if err != nil {
		return ClassicalSeedState{}, fmt.Errorf("storage: read gallery_release_contents for seed: %w", err)
	}
	for rcRows.Next() {
		var id, relID, workKind string
		var pos int
		if err := rcRows.Scan(&id, &relID, &pos, &workKind); err != nil {
			_ = rcRows.Close()
			return ClassicalSeedState{}, err
		}
		st.ExistingContentByID[id] = true
		st.ExistingContentBySlot[fmt.Sprintf("%s\x1f%d", relID, pos)] = id
		st.ExistingContentWorkKind[id] = workKind
	}
	if err := rcRows.Err(); err != nil {
		_ = rcRows.Close()
		return ClassicalSeedState{}, err
	}
	_ = rcRows.Close()

	return st, nil
}

// ClassicalSeedApplyInput bundles all gallery_* rows to upsert atomically.
// It never writes to Core tables (artists, releases, collection_items).
type ClassicalSeedApplyInput struct {
	ArtistProfiles       []GalleryArtistClassicalPatch
	Works                []GalleryWorkRow
	Recordings           []GalleryRecordingRow
	ReleaseProfiles      []GalleryReleaseProfileRow
	ReleaseContents      []GalleryReleaseContentRow
	ReclassifyReleaseIDs []string
}

// ApplyClassicalSeed atomically upserts classical gallery_* rows in a single
// BEGIN IMMEDIATE transaction. Core tables are never touched.
func (s *GalleryStore) ApplyClassicalSeed(ctx context.Context, input ClassicalSeedApplyInput) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("storage: acquire connection for classical seed: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("storage: begin classical seed tx: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) error {
		if inTx {
			inTx = false
			if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
				discardConn(conn)
				return errors.Join(cause, fmt.Errorf("storage: rollback classical seed tx: %w", rbErr))
			}
		}
		return cause
	}

	now := s.nowRFC3339()

	// When the owner explicitly confirms reclassification (pop -> classical),
	// detach old album-kind release contents and prune orphaned album
	// recordings/works inside the same transaction BEFORE upserting new
	// classical rows. Covers, tracklists, lyrics, Core tables, and B2 assets
	// remain untouched.
	for _, relID := range input.ReclassifyReleaseIDs {
		relID = strings.TrimSpace(relID)
		if relID == "" {
			continue
		}
		oldRows, qerr := conn.QueryContext(ctx,
			`SELECT c.id, r.id, w.id
			   FROM gallery_release_contents c
			   JOIN gallery_recordings r ON r.id = c.recording_id
			   JOIN gallery_works w ON w.id = r.work_id
			  WHERE c.release_id = ? AND w.kind = 'album'`, relID)
		if qerr != nil {
			return rollback(fmt.Errorf("storage: inspect old album links for release %q: %w", relID, qerr))
		}
		var contentIDs []string
		recSet := make(map[string]bool)
		workSet := make(map[string]bool)
		for oldRows.Next() {
			var cid, rid, wid string
			if serr := oldRows.Scan(&cid, &rid, &wid); serr != nil {
				_ = oldRows.Close()
				return rollback(fmt.Errorf("storage: scan old album link for release %q: %w", relID, serr))
			}
			contentIDs = append(contentIDs, cid)
			recSet[rid] = true
			workSet[wid] = true
		}
		if rerr := oldRows.Err(); rerr != nil {
			_ = oldRows.Close()
			return rollback(fmt.Errorf("storage: iterate old album links for release %q: %w", relID, rerr))
		}
		_ = oldRows.Close()

		for _, cid := range contentIDs {
			if _, derr := conn.ExecContext(ctx,
				`DELETE FROM gallery_release_contents WHERE id = ?`, cid); derr != nil {
				return rollback(fmt.Errorf("storage: delete old album release_content %q: %w", cid, derr))
			}
		}
		for rid := range recSet {
			if _, derr := conn.ExecContext(ctx,
				`DELETE FROM gallery_recordings
				  WHERE id = ?
				    AND NOT EXISTS (SELECT 1 FROM gallery_release_contents WHERE recording_id = ?)`,
				rid, rid); derr != nil {
				return rollback(fmt.Errorf("storage: prune orphaned album recording %q: %w", rid, derr))
			}
		}
		for wid := range workSet {
			if _, derr := conn.ExecContext(ctx,
				`DELETE FROM gallery_works
				  WHERE id = ?
				    AND kind = 'album'
				    AND NOT EXISTS (SELECT 1 FROM gallery_recordings WHERE work_id = ?)
				    AND NOT EXISTS (SELECT 1 FROM gallery_covers WHERE work_id = ?)`,
				wid, wid, wid); derr != nil {
				return rollback(fmt.Errorf("storage: prune orphaned album work %q: %w", wid, derr))
			}
		}
	}

	for _, patch := range input.ArtistProfiles {
		artistID := strings.TrimSpace(patch.ArtistID)
		setEra, valEra := optionalNullString(patch.Era)
		setBirth, valBirth := optionalNullInt(patch.BirthYear)
		setDeath, valDeath := optionalNullInt(patch.DeathYear)
		setHero, valHero := optionalNullString(patch.HeroImageRelPath)
		setBio, valBio := optionalNullString(patch.BioShort)
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO gallery_artist_profiles
			    (artist_id, era, birth_year, death_year, hero_image_rel_path, bio_short, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(artist_id) DO UPDATE SET
			    era                 = CASE WHEN ? = 1 THEN excluded.era                 ELSE gallery_artist_profiles.era END,
			    birth_year          = CASE WHEN ? = 1 THEN excluded.birth_year          ELSE gallery_artist_profiles.birth_year END,
			    death_year          = CASE WHEN ? = 1 THEN excluded.death_year          ELSE gallery_artist_profiles.death_year END,
			    hero_image_rel_path = CASE WHEN ? = 1 THEN excluded.hero_image_rel_path ELSE gallery_artist_profiles.hero_image_rel_path END,
			    bio_short           = CASE WHEN ? = 1 THEN excluded.bio_short           ELSE gallery_artist_profiles.bio_short END,
			    updated_at          = excluded.updated_at`,
			artistID, valEra, valBirth, valDeath, valHero, valBio, now,
			setEra, setBirth, setDeath, setHero, setBio); err != nil {
			return rollback(fmt.Errorf("storage: seed gallery_artist_profile %q: %w", artistID, err))
		}
	}

	for _, w := range input.Works {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO gallery_works
			    (id, kind, title, title_aliases_json, primary_artist_id,
			     first_release_year, first_release_date, release_type, vinyl_available, studio_catalog_order,
			     catalogue_system, catalogue_number, work_form, key_signature,
			     original_title, nickname, composition_year_text, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(id) DO UPDATE SET
			    kind                  = excluded.kind,
			    title                 = excluded.title,
			    title_aliases_json    = excluded.title_aliases_json,
			    primary_artist_id     = excluded.primary_artist_id,
			    first_release_year    = excluded.first_release_year,
			    first_release_date    = excluded.first_release_date,
			    release_type          = excluded.release_type,
			    vinyl_available       = excluded.vinyl_available,
			    studio_catalog_order  = excluded.studio_catalog_order,
			    catalogue_system      = excluded.catalogue_system,
			    catalogue_number      = excluded.catalogue_number,
			    work_form             = excluded.work_form,
			    key_signature         = excluded.key_signature,
			    original_title        = excluded.original_title,
			    nickname              = excluded.nickname,
			    composition_year_text = excluded.composition_year_text,
			    updated_at            = excluded.updated_at`,
			w.ID, w.Kind, w.Title, nullString(w.TitleAliasesJSON), nullString(w.PrimaryArtistID),
			nullInt(w.FirstReleaseYear), nullString(w.FirstReleaseDate), nullString(w.ReleaseType),
			boolToInt(w.VinylAvailable), nullInt(w.StudioCatalogOrder),
			nullString(w.CatalogueSystem), nullString(w.CatalogueNumber),
			nullString(w.WorkForm), nullString(w.KeySignature),
			nullString(w.OriginalTitle), nullString(w.Nickname), nullString(w.CompositionYearText),
			now, now); err != nil {
			return rollback(fmt.Errorf("storage: seed gallery_work %q: %w", w.ID, err))
		}
	}

	for _, r := range input.Recordings {
		perfJSON := strings.TrimSpace(r.PerformersJSON)
		if perfJSON == "" {
			perfJSON = "[]"
		}
		channel := r.AudioChannel
		if channel == "" {
			channel = "unknown"
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO gallery_recordings
			    (id, work_id, performers_json, recording_year_start, recording_year_end,
			     recording_date_text, recording_venue, audio_channel, is_live, is_excerpt, excerpt_note,
			     personal_note, sung_language, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(id) DO UPDATE SET
			    work_id              = excluded.work_id,
			    performers_json      = excluded.performers_json,
			    recording_year_start = excluded.recording_year_start,
			    recording_year_end   = excluded.recording_year_end,
			    recording_date_text  = excluded.recording_date_text,
			    recording_venue      = excluded.recording_venue,
			    audio_channel        = excluded.audio_channel,
			    is_live              = excluded.is_live,
			    is_excerpt           = excluded.is_excerpt,
			    excerpt_note         = excluded.excerpt_note,
			    personal_note        = excluded.personal_note,
			    sung_language        = excluded.sung_language,
			    updated_at           = excluded.updated_at`,
			r.ID, r.WorkID, perfJSON,
			nullInt(r.RecordingYearStart), nullInt(r.RecordingYearEnd),
			nullString(r.RecordingDateText), nullString(r.RecordingVenue), channel,
			boolToInt(r.IsLive), boolToInt(r.IsExcerpt),
			nullString(r.ExcerptNote), nullString(r.PersonalNote), nullString(r.SungLanguage),
			now, now); err != nil {
			return rollback(fmt.Errorf("storage: seed gallery_recording %q: %w", r.ID, err))
		}
	}

	for _, rp := range input.ReleaseProfiles {
		rep := strings.TrimSpace(rp.Repertoire)
		if rep == "" {
			rep = "classical"
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO gallery_release_profiles
			    (release_id, repertoire, is_box_set, disc_count, edition_note, review_badges_json, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(release_id) DO UPDATE SET
			    repertoire         = excluded.repertoire,
			    is_box_set         = excluded.is_box_set,
			    disc_count         = excluded.disc_count,
			    edition_note       = excluded.edition_note,
			    review_badges_json = excluded.review_badges_json,
			    updated_at         = excluded.updated_at`,
			rp.ReleaseID, rep, boolToInt(rp.IsBoxSet), nullInt(rp.DiscCount),
			nullString(rp.EditionNote), nullString(rp.ReviewBadgesJSON), now, now); err != nil {
			return rollback(fmt.Errorf("storage: seed gallery_release_profile %q: %w", rp.ReleaseID, err))
		}
	}

	for _, rc := range input.ReleaseContents {
		if err := upsertReleaseContentExec(ctx, conn, rc); err != nil {
			return rollback(err)
		}
	}

	if _, err := s.rebuildSearchIndexConn(ctx, conn); err != nil {
		return rollback(fmt.Errorf("storage: rebuild search index during classical seed: %w", err))
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return rollback(fmt.Errorf("storage: commit classical seed tx: %w", err))
	}
	inTx = false
	return nil
}

// UncataloguedClassicalReleaseRow represents an active classical release that
// has not yet been linked to any gallery_release_contents / gallery_recordings row.
type UncataloguedClassicalReleaseRow struct {
	ReleaseID     string
	Title         string
	Label         string
	CatalogNumber string
	Format        string
	ReleaseYear   *int
	CoverID       string
	CopyCount     int
	HasDigital    bool
	AddedAt       string
	Artists       []core.ReleaseArtist
}

// LoadUncataloguedClassicalReleases loads active classical releases
// (gallery_release_profiles.repertoire = 'classical') that have no rows in
// gallery_release_contents joining gallery_recordings, ordered by latest active
// collection_item creation time descending.
func (s *GalleryStore) LoadUncataloguedClassicalReleases(ctx context.Context) ([]UncataloguedClassicalReleaseRow, map[string]ArtistDisplayRow, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, fmt.Errorf("storage: begin read-only tx for uncatalogued classical releases: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.title, r.label, r.catalog_number, r.format, r.release_year,
		        COALESCE((SELECT c.id FROM gallery_covers c WHERE c.release_id = r.id ORDER BY c.created_at ASC, c.id ASC LIMIT 1), ''),
		        COUNT(ci.id) AS copy_count,
		        MAX(CASE WHEN ci.kind = 'digital'
		                   OR EXISTS (SELECT 1 FROM asset_digital_copies dc WHERE dc.collection_item_id = ci.id)
		                 THEN 1 ELSE 0 END) AS has_digital,
		        MAX(ci.created_at) AS added_at
		   FROM releases r
		   JOIN gallery_release_profiles p ON p.release_id = r.id AND p.repertoire = 'classical'
		   JOIN collection_items ci ON ci.release_id = r.id AND ci.status = 'active'
		  WHERE NOT EXISTS (
		      SELECT 1
		        FROM gallery_release_contents rc
		        JOIN gallery_recordings gr ON gr.id = rc.recording_id
		       WHERE rc.release_id = r.id
		  )
		  GROUP BY r.id
		  ORDER BY added_at DESC, r.created_at DESC, r.id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: query uncatalogued classical releases: %w", err)
	}
	out := []UncataloguedClassicalReleaseRow{}
	idxByID := make(map[string]int)
	for rows.Next() {
		var row UncataloguedClassicalReleaseRow
		var label, catNo, format sql.NullString
		var year sql.NullInt64
		var hasDig int
		if err := rows.Scan(
			&row.ReleaseID, &row.Title, &label, &catNo, &format, &year,
			&row.CoverID, &row.CopyCount, &hasDig, &row.AddedAt,
		); err != nil {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("storage: scan uncatalogued classical release: %w", err)
		}
		row.Label = label.String
		row.CatalogNumber = catNo.String
		row.Format = format.String
		row.ReleaseYear = intPtrFromNull(year)
		row.HasDigital = hasDig != 0
		idxByID[row.ReleaseID] = len(out)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, fmt.Errorf("storage: iterate uncatalogued classical releases: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close uncatalogued classical releases: %w", err)
	}
	if len(out) == 0 {
		return out, map[string]ArtistDisplayRow{}, nil
	}

	raRows, err := tx.QueryContext(ctx,
		`SELECT ra.release_id, ra.artist_id, ra.position, ra.role, ra.credited_name
		   FROM release_artists ra
		   JOIN gallery_release_profiles p ON p.release_id = ra.release_id AND p.repertoire = 'classical'
		  WHERE EXISTS (SELECT 1 FROM collection_items ci WHERE ci.release_id = ra.release_id AND ci.status = 'active')
		    AND NOT EXISTS (
		        SELECT 1
		          FROM gallery_release_contents rc
		          JOIN gallery_recordings gr ON gr.id = rc.recording_id
		         WHERE rc.release_id = ra.release_id
		    )
		  ORDER BY ra.release_id ASC, ra.position ASC, ra.artist_id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("storage: load uncatalogued classical release_artists: %w", err)
	}
	for raRows.Next() {
		var ra core.ReleaseArtist
		var role string
		if err := raRows.Scan(&ra.ReleaseID, &ra.ArtistID, &ra.Position, &role, &ra.CreditedName); err != nil {
			_ = raRows.Close()
			return nil, nil, fmt.Errorf("storage: scan uncatalogued classical release_artist: %w", err)
		}
		ra.Role = core.ArtistRole(role)
		if idx, ok := idxByID[ra.ReleaseID]; ok {
			out[idx].Artists = append(out[idx].Artists, ra)
		}
	}
	if err := raRows.Err(); err != nil {
		_ = raRows.Close()
		return nil, nil, fmt.Errorf("storage: iterate uncatalogued classical release_artists: %w", err)
	}
	if err := raRows.Close(); err != nil {
		return nil, nil, fmt.Errorf("storage: close uncatalogued classical release_artists: %w", err)
	}

	artists, err := loadArtistDisplayMapTx(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	return out, artists, nil
}
