package storage

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMigrationV8EditionBadgesAndFTS(t *testing.T) {
	db, _ := openFixtureDB(t)
	ctx := context.Background()

	ver, err := SchemaVersion(ctx, db)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if ver != LatestSchemaVersion {
		t.Fatalf("schema version = %d, want %d", ver, LatestSchemaVersion)
	}

	insertArtist(t, db, fixtureArtistID, "Beethoven")
	insertRelease(t, db, fixtureRelease1ID, "Symphony No. 5", 1963)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")

	// Reject invalid review_badges_json.
	mustFailExec(t, db, "CHECK constraint",
		`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, review_badges_json, created_at, updated_at)
		 VALUES (?, 'classical', 0, 'not-json', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Pop backward-compatibility: NULL edition_note and review_badges_json work.
	gs := NewGalleryStore(db)
	prof, err := gs.UpsertReleaseClassicalProfile(ctx, fixtureRelease1ID, "pop", false, nil)
	if err != nil {
		t.Fatalf("UpsertReleaseClassicalProfile(pop): %v", err)
	}
	if prof.EditionNote != "" || prof.ReviewBadgesJSON != "" {
		t.Fatalf("expected empty edition/badges for pop default, got %+v", prof)
	}

	// UpsertReleaseClassicalProfileWithNotes preserves archive cache while updating notes/badges.
	tl := `[{"disc_number":1,"track_number":1,"title":"Allegro"}]`
	if _, err := gs.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:     fixtureRelease1ID,
		TracklistJSON: &tl,
	}); err != nil {
		t.Fatalf("UpsertReleaseArchiveCache: %v", err)
	}
	note := "SACD 首版"
	badges := `["企鹅三星","留声机大奖"]`
	updated, err := gs.UpsertReleaseClassicalProfileWithNotes(ctx, GalleryReleaseClassicalPatch{
		ReleaseID:        fixtureRelease1ID,
		Repertoire:       "classical",
		IsBoxSet:         false,
		EditionNote:      &note,
		ReviewBadgesJSON: &badges,
	})
	if err != nil {
		t.Fatalf("UpsertReleaseClassicalProfileWithNotes: %v", err)
	}
	if updated.EditionNote != note || updated.ReviewBadgesJSON != badges {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}
	if updated.TracklistJSON != tl {
		t.Fatalf("TracklistJSON was overwritten: got %q, want %q", updated.TracklistJSON, tl)
	}

	// Partial nil patch preserves existing edition_note & review_badges_json.
	preserved, err := gs.UpsertReleaseClassicalProfileWithNotes(ctx, GalleryReleaseClassicalPatch{
		ReleaseID:  fixtureRelease1ID,
		Repertoire: "classical",
		IsBoxSet:   true,
	})
	if err != nil {
		t.Fatalf("UpsertReleaseClassicalProfileWithNotes(preserve): %v", err)
	}
	if preserved.EditionNote != note || preserved.ReviewBadgesJSON != badges || !preserved.IsBoxSet {
		t.Fatalf("expected preserved notes/badges with is_box_set=true, got %+v", preserved)
	}
}

func TestUpgradeV7ToV8PreservesData(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v7.db")
	db, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer db.Close()

	migs, err := listMigrations(EmbeddedMigrations())
	if err != nil {
		t.Fatalf("listMigrations: %v", err)
	}
	for _, m := range migs {
		if m.version > 7 {
			continue
		}
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply v%d: %v", m.version, err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
			m.version, m.name, m.checksum, fixtureTimestamp); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}

	insertArtist(t, db, fixtureArtistID, "Mozart")
	insertRelease(t, db, fixtureRelease1ID, "Sonata K. 448", 1985)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, db,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, created_at, updated_at)
		 VALUES (?, 'classical', 0, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Migrate to latest schema version.
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		t.Fatalf("Migrate v7->latest: %v", err)
	}
	ver, err := SchemaVersion(ctx, db)
	if err != nil || ver != LatestSchemaVersion {
		t.Fatalf("post-migrate version = %d, err = %v", ver, err)
	}

	gs := NewGalleryStore(db)
	prof, err := gs.GetReleaseProfile(ctx, fixtureRelease1ID)
	if err != nil {
		t.Fatalf("GetReleaseProfile: %v", err)
	}
	if prof.Repertoire != "classical" || prof.EditionNote != "" || prof.ReviewBadgesJSON != "" {
		t.Fatalf("unexpected migrated profile: %+v", prof)
	}

	stats, err := gs.RebuildSearchIndex(ctx)
	if err != nil {
		t.Fatalf("RebuildSearchIndex: %v", err)
	}
	if stats.Albums != 1 {
		t.Fatalf("stats.Albums = %d, want 1", stats.Albums)
	}
}

func TestRebuildSearchIndexExcludesRevokedAndAtomicOnSeed(t *testing.T) {
	db, _ := openFixtureDB(t)
	ctx := context.Background()

	insertArtist(t, db, fixtureArtistID, "Mozart")
	insertArtist(t, db, fixtureArtist2ID, "Revoked Artist")
	insertRelease(t, db, fixtureRelease1ID, "Two Piano Sonata", 1985)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'Mozart')`,
		fixtureRelease1ID, fixtureArtistID)

	// Revoked-only release must NEVER appear in gallery_search_fts (Issue #27).
	insertRelease(t, db, fixtureRelease2ID, "Secret Revoked Album", 1999)
	mustExec(t, db,
		`INSERT INTO collection_items (id, release_id, kind, status, revoked_at, version, created_at, updated_at)
		 VALUES (?, ?, 'physical', 'revoked', ?, 1, ?, ?)`,
		fixtureItem2ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'Revoked Artist')`,
		fixtureRelease2ID, fixtureArtist2ID)

	gs := NewGalleryStore(db)
	note := "日本首版"
	badges := `["企鹅三星"]`
	err := gs.ApplyClassicalSeed(ctx, ClassicalSeedApplyInput{
		Works: []GalleryWorkRow{
			{
				ID:               "work-k448",
				Kind:             "composition",
				Title:            "D大调双钢琴奏鸣曲",
				TitleAliasesJSON: `["K448双钢琴"]`,
				PrimaryArtistID:  fixtureArtistID,
				CatalogueSystem:  "K.",
				CatalogueNumber:  "448",
				WorkForm:         "室内乐",
			},
		},
		Recordings: []GalleryRecordingRow{
			{
				ID:             "rec-k448-1",
				WorkID:         "work-k448",
				PerformersJSON: `[{"role":"soloist","name":"Martha Argerich"}]`,
				AudioChannel:   "stereo",
			},
		},
		ReleaseProfiles: []GalleryReleaseProfileRow{
			{
				ReleaseID:        fixtureRelease1ID,
				Repertoire:       "classical",
				EditionNote:      note,
				ReviewBadgesJSON: badges,
			},
		},
		ReleaseContents: []GalleryReleaseContentRow{
			{
				ID:          "rc-1",
				ReleaseID:   fixtureRelease1ID,
				RecordingID: "rec-k448-1",
				Position:    1,
			},
		},
	})
	if err != nil {
		t.Fatalf("ApplyClassicalSeed: %v", err)
	}

	// Atomic reindex must already have indexed work-k448 and excluded Secret Revoked Album.
	hits, err := gs.SearchGalleryFTS(ctx, "works", true, `"kv448"`, nil, 10)
	if err != nil {
		t.Fatalf("SearchGalleryFTS(kv448): %v", err)
	}
	if len(hits) != 1 || hits[0].EntityID != "work-k448" {
		t.Fatalf("expected work-k448 via KV equivalence, got %+v", hits)
	}

	revokedHits, err := gs.SearchGalleryFTS(ctx, "albums", true, `"Revoked"`, nil, 10)
	if err != nil {
		t.Fatalf("SearchGalleryFTS(Revoked): %v", err)
	}
	if len(revokedHits) != 0 {
		t.Fatalf("revoked-only release leaked into search index: %+v", revokedHits)
	}
}

func TestSearchGalleryFTSLikeEmptyGroupAndSynonymScoring(t *testing.T) {
	db, _ := openFixtureDB(t)
	ctx := context.Background()

	insertArtist(t, db, fixtureArtistID, "Mozart")
	insertRelease(t, db, fixtureRelease1ID, "Sonata K. 448", 1985)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'Mozart')`,
		fixtureRelease1ID, fixtureArtistID)

	gs := NewGalleryStore(db)
	if _, err := gs.RebuildSearchIndex(ctx); err != nil {
		t.Fatalf("RebuildSearchIndex: %v", err)
	}

	// Empty / whitespace-only token groups must never panic and must return empty results.
	for _, groups := range [][][]string{
		{{}},
		{{}, {"  "}},
		{{""}, {}},
	} {
		rows, err := gs.SearchGalleryFTS(ctx, "albums", false, "", groups, 10)
		if err != nil {
			t.Fatalf("SearchGalleryFTS(%v): unexpected error: %v", groups, err)
		}
		if len(rows) != 0 {
			t.Fatalf("SearchGalleryFTS(%v) = %d rows, want 0", groups, len(rows))
		}
	}

	// Leading empty group followed by synonym group scores against every synonym in first non-empty group.
	rows, err := gs.SearchGalleryFTS(ctx, "albums", false, "", [][]string{{}, {"nonexistent", "Sonata"}}, 10)
	if err != nil {
		t.Fatalf("SearchGalleryFTS(synonym): %v", err)
	}
	if len(rows) != 1 || rows[0].Score != -10.0 {
		t.Fatalf("expected primary_text score -10.0 for synonym match, got %+v", rows)
	}
}

func TestSearchGalleryFTSIndexesTracklistAndCredits(t *testing.T) {
	db, _ := openFixtureDB(t)
	ctx := context.Background()

	insertArtist(t, db, fixtureArtistID, "Test Band")
	insertRelease(t, db, fixtureRelease1ID, "Outer Title", 2001)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'Test Band')`,
		fixtureRelease1ID, fixtureArtistID)

	gs := NewGalleryStore(db)
	tl := `[{"disc_number":1,"track_number":1,"title":"Secret Track Melody"}]`
	cr := `[{"role":"Producer","value":"Legendary Producer"}]`
	src := "musicbrainz:mb-1"
	if _, err := gs.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:     fixtureRelease1ID,
		TracklistJSON: &tl,
		CreditsJSON:   &cr,
		ArchiveSource: &src,
	}); err != nil {
		t.Fatalf("UpsertReleaseArchiveCache: %v", err)
	}
	if _, err := gs.RebuildSearchIndex(ctx); err != nil {
		t.Fatalf("RebuildSearchIndex: %v", err)
	}

	trackHits, err := gs.SearchGalleryFTS(ctx, "albums", true, `"Melody"`, nil, 10)
	if err != nil || len(trackHits) != 1 || trackHits[0].EntityID != fixtureRelease1ID {
		t.Fatalf("track title search = %+v err=%v, want %s", trackHits, err, fixtureRelease1ID)
	}
	creditHits, err := gs.SearchGalleryFTS(ctx, "albums", true, `"Legendary"`, nil, 10)
	if err != nil || len(creditHits) != 1 || creditHits[0].EntityID != fixtureRelease1ID {
		t.Fatalf("credit search = %+v err=%v, want %s", creditHits, err, fixtureRelease1ID)
	}
}
