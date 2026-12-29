package storage

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestMigration005UpgradeFromV4WithBackup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v4.db")
	v4FS := fstest.MapFS{}
	for _, name := range []string{
		"001_initial.sql",
		"002_ledger_decisions.sql",
		"003_core_k6.sql",
		"004_asset_tables.sql",
	} {
		data, err := fs.ReadFile(EmbeddedMigrations(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v4FS[name] = &fstest.MapFile{Data: data}
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw v4: %v", err)
	}
	if err := Migrate(ctx, raw, v4FS); err != nil {
		_ = raw.Close()
		t.Fatalf("migrate v4: %v", err)
	}
	insertArtist(t, raw, fixtureArtistID, "David Tao")
	insertRelease(t, raw, fixtureRelease1ID, "David Tao", 1997)
	insertCollectionItem(t, raw, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, raw,
		`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at)
		 VALUES ('loc-1', 'nas', 'NAS', 'primary_library', ?, ?)`, fixtureTimestamp, fixtureTimestamp)
	if err := raw.Close(); err != nil {
		t.Fatalf("close v4: %v", err)
	}

	backupDir := makeBackupDir(t, dbPath)
	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v4->v5: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != 5 {
		t.Fatalf("SchemaVersion = (%d, %v), want 5", sv, err)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v4-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v4 backup, got %v", entries)
	}
	if got := queryString(t, upgraded, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("existing artist lost: %q", got)
	}
	if got := queryInt(t, upgraded, `SELECT COUNT(*) FROM asset_storage_locations`); got != 1 {
		t.Fatalf("existing asset row lost: %d", got)
	}
	if got := tableNames(t, upgraded); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables = %v, want %v", got, expectedTables)
	}

	// Idempotent re-migrate and reopen.
	if err := Migrate(ctx, upgraded, EmbeddedMigrations()); err != nil {
		t.Fatalf("idempotent Migrate v5: %v", err)
	}
	if n := queryInt(t, upgraded, `SELECT COUNT(*) FROM schema_migrations`); n != 5 {
		t.Fatalf("schema_migrations count = %d, want 5", n)
	}
}

func TestCoreTablesHaveNoGalleryReferences(t *testing.T) {
	db, _ := openFixtureDB(t)
	coreTables := []string{
		"artist_aliases",
		"artists",
		"collection_items",
		"display_preference_history",
		"display_preferences",
		"external_identities",
		"idempotency_keys",
		"identity_decisions",
		"ledger_decisions",
		"release_artists",
		"releases",
		"source_metadata",
	}
	for _, tbl := range coreTables {
		rows, err := db.Query(`PRAGMA foreign_key_list(` + tbl + `)`)
		if err != nil {
			t.Fatalf("foreign_key_list(%s): %v", tbl, err)
		}
		for rows.Next() {
			var id, seq int
			var ref, from, to, onUpdate, onDel, match string
			if err := rows.Scan(&id, &seq, &ref, &from, &to, &onUpdate, &onDel, &match); err != nil {
				rows.Close()
				t.Fatalf("scan foreign_key_list(%s): %v", tbl, err)
			}
			if strings.HasPrefix(ref, "gallery_") {
				rows.Close()
				t.Fatalf("core table %s references gallery table %s", tbl, ref)
			}
		}
		rows.Close()

		ddl := queryString(t, db, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, tbl)
		if strings.Contains(strings.ToLower(ddl), "gallery_") {
			t.Fatalf("core table %s DDL mentions gallery_: %s", tbl, ddl)
		}
	}
}

func TestGalleryForeignKeysAndChecks(t *testing.T) {
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)

	// gallery_works FK action and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_works", "primary_artist_id"); ref != "artists" || act != "RESTRICT" {
		t.Fatalf("gallery_works.primary_artist_id -> %s ON DELETE %s, want artists RESTRICT", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, title, created_at, updated_at) VALUES ('w-bad', '   ', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, title, repertoire, created_at, updated_at) VALUES ('w-bad', 'T', 'folk', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, title, release_type, created_at, updated_at) VALUES ('w-bad', 'T', 'mixtape', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, title, first_release_year, created_at, updated_at) VALUES ('w-bad', 'T', 999, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, title, vinyl_available, created_at, updated_at) VALUES ('w-bad', 'T', 2, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_works (id, title, primary_artist_id, created_at, updated_at) VALUES ('w-1', 'Blue', ?, ?, ?)`,
		fixtureArtistID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "FOREIGN KEY constraint failed",
		`DELETE FROM artists WHERE id = ?`, fixtureArtistID)

	// gallery_work_releases FK actions and JSON CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_work_releases", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_work_releases.release_id -> %s ON DELETE %s", ref, act)
	}
	if ref, act := foreignKeyAction(t, db, "gallery_work_releases", "work_id"); ref != "gallery_works" || act != "CASCADE" {
		t.Fatalf("gallery_work_releases.work_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_work_releases (release_id, work_id, tracklist_json, created_at, updated_at) VALUES (?, 'w-1', '{bad', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_work_releases (release_id, work_id, credits_json, created_at, updated_at) VALUES (?, 'w-1', '[bad', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_work_releases (release_id, work_id, tracklist_json, credits_json, created_at, updated_at) VALUES (?, 'w-1', '[]', '{}', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// gallery_covers FK actions and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_covers", "work_id"); ref != "gallery_works" || act != "CASCADE" {
		t.Fatalf("gallery_covers.work_id -> %s ON DELETE %s", ref, act)
	}
	if ref, act := foreignKeyAction(t, db, "gallery_covers", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_covers.release_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_covers (id, work_id, release_id, rel_path, mime_type, sha256, created_at)
		 VALUES ('c-none', NULL, NULL, 'a.jpg', 'image/jpeg', 'abc', ?)`, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_covers (id, work_id, rel_path, mime_type, width, sha256, created_at)
		 VALUES ('c-w', 'w-1', 'a.jpg', 'image/jpeg', -1, 'abc', ?)`, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_covers (id, work_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at)
		 VALUES ('c-1', 'w-1', 'covers/w1.jpg', 'image/jpeg', 1200, 1200, '18,52,86', 'deadbeef', ?)`, fixtureTimestamp)

	// gallery_artist_profiles FK and CHECK.
	if ref, act := foreignKeyAction(t, db, "gallery_artist_profiles", "artist_id"); ref != "artists" || act != "CASCADE" {
		t.Fatalf("gallery_artist_profiles.artist_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, updated_at) VALUES (?, -1, ?)`,
		fixtureArtistID, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, updated_at) VALUES (?, 0, ?)`,
		fixtureArtistID, fixtureTimestamp)

	// gallery_wishlist FK and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_wishlist", "artist_id"); ref != "artists" || act != "CASCADE" {
		t.Fatalf("gallery_wishlist.artist_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_wishlist (id, artist_id, work_title, created_at) VALUES ('wl-bad', ?, '  ', ?)`,
		fixtureArtistID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_wishlist (id, artist_id, work_title, release_year, created_at) VALUES ('wl-bad', ?, 'Album', 2101, ?)`,
		fixtureArtistID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_wishlist (id, artist_id, work_title, release_type, created_at) VALUES ('wl-bad', ?, 'Album', 'bootleg', ?)`,
		fixtureArtistID, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_wishlist (id, artist_id, work_title, release_year, release_type, created_at) VALUES ('wl-1', ?, 'Next Album', 2025, 'studio', ?)`,
		fixtureArtistID, fixtureTimestamp)

	// gallery_activity FK and CHECK.
	if ref, act := foreignKeyAction(t, db, "gallery_activity", "work_id"); ref != "gallery_works" || act != "CASCADE" {
		t.Fatalf("gallery_activity.work_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at) VALUES ('w-1', ?, -1, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at) VALUES ('w-1', ?, 1, ?)`,
		fixtureTimestamp, fixtureTimestamp)

	// gallery_track_lyrics FK, UNIQUE, and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_track_lyrics", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_track_lyrics.release_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-bad', ?, 0, 1, 'hi', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-bad', ?, 1, 0, 'hi', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-bad', ?, 1, 1, 'hi', 'ai_gen', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, synced_lrc, source, updated_at)
		 VALUES ('l-empty', ?, 1, 1, '   ', '', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-1', ?, 1, 1, 'First line', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustFailExec(t, db, "UNIQUE constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-dup', ?, 1, 1, 'Duplicate', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)

	// Verify CASCADE deletes from gallery_works and releases.
	mustExec(t, db, `DELETE FROM gallery_works WHERE id = 'w-1'`)
	for _, tbl := range []string{"gallery_work_releases", "gallery_covers", "gallery_activity"} {
		if n := queryInt(t, db, `SELECT COUNT(*) FROM `+tbl); n != 0 {
			t.Fatalf("%s retained %d rows after gallery_works CASCADE delete", tbl, n)
		}
	}
	mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
	if n := queryInt(t, db, `SELECT COUNT(*) FROM gallery_track_lyrics`); n != 0 {
		t.Fatalf("gallery_track_lyrics retained %d rows after releases CASCADE delete", n)
	}
}

func TestGalleryStoreCRUDAndRecordCelebrationAndLyrics(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)

	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	cur := t0
	store := NewGalleryStore(db)
	store.now = func() time.Time { return cur }

	// Works CRUD.
	year := 1997
	order := 1
	w, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID:                 "work-1",
		Title:              "David Tao",
		PrimaryArtistID:    fixtureArtistID,
		FirstReleaseYear:   &year,
		FirstReleaseDate:   "1997-12-06",
		VinylAvailable:     true,
		StudioCatalogOrder: &order,
	})
	if err != nil {
		t.Fatalf("UpsertWork: %v", err)
	}
	if w.Repertoire != "pop" || w.ReleaseType != "studio" || !w.VinylAvailable {
		t.Fatalf("unexpected work defaults: %+v", w)
	}
	works, err := store.ListWorksByArtist(ctx, fixtureArtistID)
	if err != nil || len(works) != 1 || works[0].ID != "work-1" {
		t.Fatalf("ListWorksByArtist = (%+v, %v)", works, err)
	}

	// WorkRelease CRUD.
	wr, err := store.UpsertWorkRelease(ctx, GalleryWorkReleaseRow{
		ReleaseID:     fixtureRelease1ID,
		WorkID:        "work-1",
		TracklistJSON: `[{"no":1,"title":"Airport 10:30"}]`,
		CreditsJSON:   `{"Producer":"David Tao"}`,
		LinerNotes:    "Debut album.",
		ArchiveSource: "manual",
	})
	if err != nil || wr.LinerNotes != "Debut album." {
		t.Fatalf("UpsertWorkRelease = (%+v, %v)", wr, err)
	}
	wrs, err := store.ListWorkReleasesByWork(ctx, "work-1")
	if err != nil || len(wrs) != 1 {
		t.Fatalf("ListWorkReleasesByWork = (%+v, %v)", wrs, err)
	}

	// Cover CRUD.
	width, height := 1000, 1000
	cov, err := store.CreateCover(ctx, GalleryCoverRow{
		ID:          "cov-1",
		WorkID:      "work-1",
		RelPath:     "covers/dt-1997.jpg",
		MimeType:    "image/jpeg",
		Width:       &width,
		Height:      &height,
		DominantRGB: "20,40,80",
		SHA256:      "abc123",
	})
	if err != nil || cov.SHA256 != "abc123" {
		t.Fatalf("CreateCover = (%+v, %v)", cov, err)
	}
	covs, err := store.ListCoversByWork(ctx, "work-1")
	if err != nil || len(covs) != 1 {
		t.Fatalf("ListCoversByWork = (%+v, %v)", covs, err)
	}

	// Idempotent RecordCelebration.
	if _, _, err := store.RecordCelebration(ctx, fixtureArtistID, "invalid"); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("invalid celebration kind err = %v, want ErrInvalidInput", err)
	}
	ts1, newly1, err := store.RecordCelebration(ctx, fixtureArtistID, "studio")
	if err != nil || !newly1 || ts1 != formatTimestamp(t0) {
		t.Fatalf("first studio celebration = (%q, %v, %v)", ts1, newly1, err)
	}
	cur = t0.Add(2 * time.Hour)
	ts2, newly2, err := store.RecordCelebration(ctx, fixtureArtistID, "studio")
	if err != nil || newly2 || ts2 != ts1 {
		t.Fatalf("second studio celebration overwrote or re-triggered: (%q, %v, %v)", ts2, newly2, err)
	}
	vTS, vNew, err := store.RecordCelebration(ctx, fixtureArtistID, "vinyl")
	if err != nil || !vNew || vTS != formatTimestamp(cur) {
		t.Fatalf("vinyl celebration = (%q, %v, %v)", vTS, vNew, err)
	}

	// UpsertArtistProfile preserves existing celebrated_*_at timestamps.
	override := 7
	prof, err := store.UpsertArtistProfile(ctx, GalleryArtistProfileRow{
		ArtistID:            fixtureArtistID,
		StudioTotalOverride: &override,
		BioShort:            "Pioneer of Mandarin R&B",
	})
	if err != nil {
		t.Fatalf("UpsertArtistProfile: %v", err)
	}
	if prof.CelebratedStudioAt != ts1 || prof.CelebratedVinylAt != vTS || prof.BioShort != "Pioneer of Mandarin R&B" {
		t.Fatalf("profile lost celebration timestamps: %+v", prof)
	}

	// Wishlist CRUD.
	wYear := 2005
	if _, err := store.CreateWishlistItem(ctx, GalleryWishlistRow{
		ID:          "wl-1",
		ArtistID:    fixtureArtistID,
		WorkTitle:   "The Great Leap",
		ReleaseYear: &wYear,
	}); err != nil {
		t.Fatalf("CreateWishlistItem: %v", err)
	}
	wls, err := store.ListWishlistByArtist(ctx, fixtureArtistID)
	if err != nil || len(wls) != 1 || wls[0].ReleaseType != "studio" {
		t.Fatalf("ListWishlistByArtist = (%+v, %v)", wls, err)
	}
	if err := store.DeleteWishlistItem(ctx, "wl-1"); err != nil {
		t.Fatalf("DeleteWishlistItem: %v", err)
	}

	// TouchWorkView increments view_count and advances last_viewed_at.
	act1, err := store.TouchWorkView(ctx, "work-1")
	if err != nil || act1.ViewCount != 1 || act1.LastViewedAt != formatTimestamp(cur) {
		t.Fatalf("first TouchWorkView = (%+v, %v)", act1, err)
	}
	cur = cur.Add(24 * time.Hour)
	act2, err := store.TouchWorkView(ctx, "work-1")
	if err != nil || act2.ViewCount != 2 || act2.LastViewedAt != formatTimestamp(cur) {
		t.Fatalf("second TouchWorkView = (%+v, %v)", act2, err)
	}

	// Lyrics CRUD, upsert overwrite, multi-disc sorting, empty rejection.
	emptyKeys, err := store.ListReleaseLyricTracks(ctx, fixtureRelease1ID)
	if err != nil || emptyKeys == nil || len(emptyKeys) != 0 {
		t.Fatalf("empty ListReleaseLyricTracks = (%#v, %v)", emptyKeys, err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID:          "lyr-bad",
		ReleaseID:   fixtureRelease1ID,
		DiscNumber:  1,
		TrackNumber: 1,
		PlainText:   "   ",
		SyncedLRC:   "\t\n",
		Source:      "manual",
	}); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("expected CHECK error for whitespace lyrics, got %v", err)
	}

	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID:          "lyr-d2-t1",
		ReleaseID:   fixtureRelease1ID,
		DiscNumber:  2,
		TrackNumber: 1,
		PlainText:   "Disc 2 Track 1",
		Source:      "local_file",
	}); err != nil {
		t.Fatalf("UpsertTrackLyrics d2 t1: %v", err)
	}
	l1, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID:          "lyr-d1-t2",
		ReleaseID:   fixtureRelease1ID,
		DiscNumber:  1,
		TrackNumber: 2,
		TrackTitle:  "Track 2",
		PlainText:   "Initial",
		Source:      "lrclib",
	})
	if err != nil || l1.PlainText != "Initial" {
		t.Fatalf("UpsertTrackLyrics d1 t2: (%+v, %v)", l1, err)
	}
	l1Upd, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID:          "lyr-d1-t2-new-id",
		ReleaseID:   fixtureRelease1ID,
		DiscNumber:  1,
		TrackNumber: 2,
		TrackTitle:  "Track 2",
		SyncedLRC:   "[00:01.00]Updated",
		Source:      "manual",
	})
	if err != nil || l1Upd.ID != "lyr-d1-t2" || l1Upd.Source != "manual" || l1Upd.SyncedLRC != "[00:01.00]Updated" {
		t.Fatalf("UpsertTrackLyrics overwrite = (%+v, %v)", l1Upd, err)
	}

	keys, err := store.ListReleaseLyricTracks(ctx, fixtureRelease1ID)
	wantKeys := []GalleryLyricTrackKey{{DiscNumber: 1, TrackNumber: 2}, {DiscNumber: 2, TrackNumber: 1}}
	if err != nil || !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("ListReleaseLyricTracks = (%+v, %v), want %+v", keys, err, wantKeys)
	}

	if err := store.DeleteTrackLyrics(ctx, fixtureRelease1ID, 1, 2); err != nil {
		t.Fatalf("DeleteTrackLyrics: %v", err)
	}
	if _, err := store.GetTrackLyrics(ctx, fixtureRelease1ID, 1, 2); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetTrackLyrics after delete err = %v, want ErrNotFound", err)
	}
}
