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

func intPtrTest(v int) *int { return &v }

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

	// Idempotent re-migrate.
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
	insertArtist(t, db, fixtureArtistID, "Johann Sebastian Bach")
	insertRelease(t, db, fixtureRelease1ID, "Release 1", 1981)

	// gallery_works FK action and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_works", "primary_artist_id"); ref != "artists" || act != "SET NULL" {
		t.Fatalf("gallery_works.primary_artist_id -> %s ON DELETE %s, want artists SET NULL", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, created_at, updated_at) VALUES ('w-bad', 'symphony', 'T', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, created_at, updated_at) VALUES ('w-bad', 'album', '   ', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, title_aliases_json, created_at, updated_at) VALUES ('w-bad', 'composition', 'T', '[bad', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, release_type, created_at, updated_at) VALUES ('w-bad', 'album', 'T', 'mixtape', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, first_release_year, created_at, updated_at) VALUES ('w-bad', 'album', 'T', 999, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_works (id, kind, title, vinyl_available, created_at, updated_at) VALUES ('w-bad', 'album', 'T', 2, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_works (id, kind, title, title_aliases_json, primary_artist_id, catalogue_system, catalogue_number, created_at, updated_at)
		 VALUES ('w-1', 'composition', 'Goldberg Variations', '["哥德堡变奏曲"]', ?, 'BWV', '988', ?, ?)`,
		fixtureArtistID, fixtureTimestamp, fixtureTimestamp)

	// gallery_recordings FK action and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_recordings", "work_id"); ref != "gallery_works" || act != "CASCADE" {
		t.Fatalf("gallery_recordings.work_id -> %s ON DELETE %s, want gallery_works CASCADE", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_recordings (id, work_id, performers_json, created_at, updated_at) VALUES ('r-bad', 'w-1', '{bad', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_recordings (id, work_id, recording_year_start, recording_year_end, created_at, updated_at) VALUES ('r-bad', 'w-1', 1982, 1981, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_recordings (id, work_id, recording_year_start, created_at, updated_at) VALUES ('r-bad', 'w-1', 999, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_recordings (id, work_id, audio_channel, created_at, updated_at) VALUES ('r-bad', 'w-1', 'atmos', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_recordings (id, work_id, is_live, created_at, updated_at) VALUES ('r-bad', 'w-1', 2, ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_recordings (id, work_id, performers_json, recording_year_start, recording_year_end, audio_channel, created_at, updated_at)
		 VALUES ('r-1', 'w-1', '[{"role":"soloist","name":"Glenn Gould","artist_id":null}]', 1981, 1981, 'stereo', ?, ?)`,
		fixtureTimestamp, fixtureTimestamp)

	// gallery_release_contents FK actions.
	if ref, act := foreignKeyAction(t, db, "gallery_release_contents", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_release_contents.release_id -> %s ON DELETE %s", ref, act)
	}
	if ref, act := foreignKeyAction(t, db, "gallery_release_contents", "recording_id"); ref != "gallery_recordings" || act != "CASCADE" {
		t.Fatalf("gallery_release_contents.recording_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_contents (id, release_id, recording_id, position) VALUES ('rc-bad', ?, 'r-1', 0)`,
		fixtureRelease1ID)

	// gallery_release_profiles FK action and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_release_profiles", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_release_profiles.release_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_profiles (release_id, repertoire, created_at, updated_at) VALUES (?, 'jazz', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_profiles (release_id, tracklist_json, created_at, updated_at) VALUES (?, '[bad', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_profiles (release_id, credits_json, created_at, updated_at) VALUES (?, '{bad', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at)
		 VALUES (?, 'classical', '[]', '{}', 'Notes', 'manual', ?, ?)`,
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

	// gallery_artist_profiles FK and CHECK.
	if ref, act := foreignKeyAction(t, db, "gallery_artist_profiles", "artist_id"); ref != "artists" || act != "CASCADE" {
		t.Fatalf("gallery_artist_profiles.artist_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, updated_at) VALUES (?, -1, ?)`,
		fixtureArtistID, fixtureTimestamp)

	// gallery_wishlist FK is SET NULL (nullable).
	if ref, act := foreignKeyAction(t, db, "gallery_wishlist", "artist_id"); ref != "artists" || act != "SET NULL" {
		t.Fatalf("gallery_wishlist.artist_id -> %s ON DELETE %s, want artists SET NULL", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_wishlist (id, artist_id, work_title, release_type, created_at) VALUES ('wl-bad', ?, 'Album', 'bootleg', ?)`,
		fixtureArtistID, fixtureTimestamp)

	// gallery_activity FK and CHECK.
	if ref, act := foreignKeyAction(t, db, "gallery_activity", "work_id"); ref != "gallery_works" || act != "CASCADE" {
		t.Fatalf("gallery_activity.work_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at) VALUES ('w-1', ?, -1, ?)`,
		fixtureTimestamp, fixtureTimestamp)

	// gallery_track_lyrics FK, UNIQUE, and CHECKs.
	if ref, act := foreignKeyAction(t, db, "gallery_track_lyrics", "release_id"); ref != "releases" || act != "CASCADE" {
		t.Fatalf("gallery_track_lyrics.release_id -> %s ON DELETE %s", ref, act)
	}
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, synced_lrc, source, updated_at)
		 VALUES ('l-empty', ?, 1, 1, '   ', char(9) || char(10), 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-1', ?, 1, 1, 'Aria', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)
	mustFailExec(t, db, "UNIQUE constraint failed",
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('l-dup', ?, 1, 1, 'Dup', 'manual', ?)`, fixtureRelease1ID, fixtureTimestamp)

	// Deleting work cascades recordings; deleting release cascades profile & lyrics.
	mustExec(t, db, `DELETE FROM gallery_works WHERE id = 'w-1'`)
	if n := queryInt(t, db, `SELECT COUNT(*) FROM gallery_recordings`); n != 0 {
		t.Fatalf("gallery_recordings retained %d rows after work delete", n)
	}
	mustExec(t, db, `DELETE FROM releases WHERE id = ?`, fixtureRelease1ID)
	for _, tbl := range []string{"gallery_release_profiles", "gallery_track_lyrics"} {
		if n := queryInt(t, db, `SELECT COUNT(*) FROM `+tbl); n != 0 {
			t.Fatalf("%s retained %d rows after release delete", tbl, n)
		}
	}
}

// Mandatory #1: 1 classical CD containing 2 symphonies with distinct track ranges;
// duplicate (release_id, position) rejected.
func TestGalleryClassicalCDTwoSymphoniesAndDuplicatePosition(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Ludwig van Beethoven")
	insertRelease(t, db, fixtureRelease1ID, "Beethoven Symphonies 5 & 7", 1975)

	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "sym-5", Kind: "composition", Title: "Symphony No. 5",
		PrimaryArtistID: fixtureArtistID, CatalogueSystem: "Op.", CatalogueNumber: "67",
		WorkForm: "symphony", KeySignature: "C minor",
	}); err != nil {
		t.Fatalf("upsert sym-5: %v", err)
	}
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "sym-7", Kind: "composition", Title: "Symphony No. 7",
		PrimaryArtistID: fixtureArtistID, CatalogueSystem: "Op.", CatalogueNumber: "92",
		WorkForm: "symphony", KeySignature: "A major",
	}); err != nil {
		t.Fatalf("upsert sym-7: %v", err)
	}
	if _, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID: "rec-sym-5", WorkID: "sym-5", RecordingYearStart: intPtrTest(1974), AudioChannel: "stereo",
	}); err != nil {
		t.Fatalf("upsert rec-sym-5: %v", err)
	}
	if _, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID: "rec-sym-7", WorkID: "sym-7", RecordingYearStart: intPtrTest(1975), AudioChannel: "stereo",
	}); err != nil {
		t.Fatalf("upsert rec-sym-7: %v", err)
	}
	if _, err := store.UpsertReleaseProfile(ctx, GalleryReleaseProfileRow{
		ReleaseID: fixtureRelease1ID, Repertoire: "classical",
	}); err != nil {
		t.Fatalf("upsert release profile: %v", err)
	}

	if _, err := store.UpsertReleaseContent(ctx, GalleryReleaseContentRow{
		ID: "rc-2", ReleaseID: fixtureRelease1ID, RecordingID: "rec-sym-7", Position: 2,
		DiscStart: intPtrTest(1), TrackStart: intPtrTest(5), DiscEnd: intPtrTest(1), TrackEnd: intPtrTest(8),
	}); err != nil {
		t.Fatalf("insert slot 2: %v", err)
	}
	if _, err := store.UpsertReleaseContent(ctx, GalleryReleaseContentRow{
		ID: "rc-1", ReleaseID: fixtureRelease1ID, RecordingID: "rec-sym-5", Position: 1,
		DiscStart: intPtrTest(1), TrackStart: intPtrTest(1), DiscEnd: intPtrTest(1), TrackEnd: intPtrTest(4),
	}); err != nil {
		t.Fatalf("insert slot 1: %v", err)
	}

	// Duplicate position on the same release must be rejected.
	if _, err := store.UpsertReleaseContent(ctx, GalleryReleaseContentRow{
		ID: "rc-dup", ReleaseID: fixtureRelease1ID, RecordingID: "rec-sym-5", Position: 1,
	}); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("expected UNIQUE constraint error for duplicate position, got %v", err)
	}

	contents, err := store.ListContentsByRelease(ctx, fixtureRelease1ID)
	if err != nil {
		t.Fatalf("ListContentsByRelease: %v", err)
	}
	if len(contents) != 2 {
		t.Fatalf("contents len = %d, want 2", len(contents))
	}
	if contents[0].Content.Position != 1 || contents[0].Work.ID != "sym-5" || *contents[0].Content.TrackEnd != 4 {
		t.Fatalf("first slot = %+v", contents[0])
	}
	if contents[1].Content.Position != 2 || contents[1].Work.ID != "sym-7" || *contents[1].Content.TrackStart != 5 {
		t.Fatalf("second slot = %+v", contents[1])
	}
}

// Mandatory #2: BWV 988 Goldberg Variations — Gould 1955 & 1981 recordings,
// with 1981 on 2 releases -> ListRecordingsByWork returns 2 (not 3), and 1981
// carries both release references.
func TestGalleryBWV988RecordingsDeduplicatedAcrossReleases(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Johann Sebastian Bach")
	insertRelease(t, db, "rel-1955", "Goldberg Variations 1955", 1956)
	insertRelease(t, db, "rel-1981-lp", "Goldberg Variations 1981 LP", 1982)
	insertRelease(t, db, "rel-1981-sacd", "Goldberg Variations 1981 SACD", 2005)

	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "bwv-988", Kind: "composition", Title: "Goldberg Variations",
		PrimaryArtistID: fixtureArtistID, CatalogueSystem: "BWV", CatalogueNumber: "988",
		WorkForm: "variations", KeySignature: "G major",
	}); err != nil {
		t.Fatalf("upsert bwv-988: %v", err)
	}
	if _, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID: "gould-1955", WorkID: "bwv-988",
		PerformersJSON:     `[{"role":"soloist","name":"Glenn Gould","artist_id":null}]`,
		RecordingYearStart: intPtrTest(1955), AudioChannel: "mono",
	}); err != nil {
		t.Fatalf("upsert gould-1955: %v", err)
	}
	if _, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID: "gould-1981", WorkID: "bwv-988",
		PerformersJSON:     `[{"role":"soloist","name":"Glenn Gould","artist_id":null}]`,
		RecordingYearStart: intPtrTest(1981), AudioChannel: "stereo",
	}); err != nil {
		t.Fatalf("upsert gould-1981: %v", err)
	}

	for _, slot := range []GalleryReleaseContentRow{
		{ID: "c-55", ReleaseID: "rel-1955", RecordingID: "gould-1955", Position: 1},
		{ID: "c-81-lp", ReleaseID: "rel-1981-lp", RecordingID: "gould-1981", Position: 1},
		{ID: "c-81-sacd", ReleaseID: "rel-1981-sacd", RecordingID: "gould-1981", Position: 1},
	} {
		if _, err := store.UpsertReleaseContent(ctx, slot); err != nil {
			t.Fatalf("upsert content %s: %v", slot.ID, err)
		}
	}

	recs, err := store.ListRecordingsByWork(ctx, "bwv-988")
	if err != nil {
		t.Fatalf("ListRecordingsByWork: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("recordings len = %d, want 2 (not 3): %+v", len(recs), recs)
	}
	if recs[0].Recording.ID != "gould-1955" || len(recs[0].Releases) != 1 {
		t.Fatalf("1955 recording = %+v, want 1 release", recs[0])
	}
	if recs[1].Recording.ID != "gould-1981" || len(recs[1].Releases) != 2 {
		t.Fatalf("1981 recording = %+v, want 2 releases", recs[1])
	}
	gotIDs := []string{recs[1].Releases[0].ReleaseID, recs[1].Releases[1].ReleaseID}
	wantIDs := []string{"rel-1981-lp", "rel-1981-sacd"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("1981 release IDs = %v, want %v", gotIDs, wantIDs)
	}
}

// Mandatory #3: Opera cross-disc range d1t5 -> d2t3 allowed; reversed ranges rejected.
func TestGalleryOperaCrossDiscTrackRanges(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertRelease(t, db, fixtureRelease1ID, "Opera Box", 1968)

	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "opera-1", Kind: "composition", Title: "Don Giovanni", CatalogueSystem: "K.", CatalogueNumber: "527",
	}); err != nil {
		t.Fatalf("upsert opera: %v", err)
	}
	if _, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID: "rec-op-1", WorkID: "opera-1", SungLanguage: "Italian",
	}); err != nil {
		t.Fatalf("upsert rec: %v", err)
	}

	// Valid cross-disc range: disc 1 track 5 -> disc 2 track 3.
	if _, err := store.UpsertReleaseContent(ctx, GalleryReleaseContentRow{
		ID: "rc-cross-ok", ReleaseID: fixtureRelease1ID, RecordingID: "rec-op-1", Position: 1,
		DiscStart: intPtrTest(1), TrackStart: intPtrTest(5), DiscEnd: intPtrTest(2), TrackEnd: intPtrTest(3),
	}); err != nil {
		t.Fatalf("valid cross-disc range rejected: %v", err)
	}

	// Reversed ranges must all fail CHECK.
	badCases := []GalleryReleaseContentRow{
		{ID: "bad-xd", ReleaseID: fixtureRelease1ID, RecordingID: "rec-op-1", Position: 2, DiscStart: intPtrTest(2), TrackStart: intPtrTest(1), DiscEnd: intPtrTest(1), TrackEnd: intPtrTest(5)},
		{ID: "bad-sd", ReleaseID: fixtureRelease1ID, RecordingID: "rec-op-1", Position: 3, DiscStart: intPtrTest(1), TrackStart: intPtrTest(5), DiscEnd: intPtrTest(1), TrackEnd: intPtrTest(2)},
		{ID: "bad-t", ReleaseID: fixtureRelease1ID, RecordingID: "rec-op-1", Position: 4, TrackStart: intPtrTest(5), TrackEnd: intPtrTest(2)},
		{ID: "bad-d", ReleaseID: fixtureRelease1ID, RecordingID: "rec-op-1", Position: 5, DiscStart: intPtrTest(2), DiscEnd: intPtrTest(1)},
	}
	for _, tc := range badCases {
		if _, err := store.UpsertReleaseContent(ctx, tc); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Fatalf("case %s: expected CHECK constraint failed, got %v", tc.ID, err)
		}
	}
}

// Mandatory #4: Deleting a Core artist is never blocked by gallery_* tables;
// gallery_works.primary_artist_id and gallery_wishlist.artist_id become NULL
// while preserving rows, and gallery_artist_profiles cascades.
func TestGalleryDeleteCoreArtistNeverBlocked(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")

	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-dt-1", Kind: "album", Title: "David Tao", PrimaryArtistID: fixtureArtistID, ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("upsert work: %v", err)
	}
	if _, err := store.CreateWishlistItem(ctx, GalleryWishlistRow{
		ID: "wl-dt-1", ArtistID: fixtureArtistID, WorkTitle: "Soul Power",
	}); err != nil {
		t.Fatalf("create wishlist: %v", err)
	}
	if _, err := store.UpsertArtistProfile(ctx, GalleryArtistProfileRow{
		ArtistID: fixtureArtistID, BioShort: "Bio",
	}); err != nil {
		t.Fatalf("upsert profile: %v", err)
	}

	mustExec(t, db, `DELETE FROM artists WHERE id = ?`, fixtureArtistID)

	w, err := store.GetWork(ctx, "w-dt-1")
	if err != nil {
		t.Fatalf("work was deleted or missing: %v", err)
	}
	if w.PrimaryArtistID != "" {
		t.Fatalf("work.PrimaryArtistID = %q, want empty (SQL NULL)", w.PrimaryArtistID)
	}
	wl, err := store.GetWishlistItem(ctx, "wl-dt-1")
	if err != nil {
		t.Fatalf("wishlist row was lost: %v", err)
	}
	if wl.ArtistID != "" || wl.WorkTitle != "Soul Power" {
		t.Fatalf("wishlist = %+v, want artist_id NULL and title preserved", wl)
	}
	if _, err := store.GetArtistProfile(ctx, fixtureArtistID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected profile to cascade delete, got err=%v", err)
	}
}

// Mandatory #5: TouchWorkView leaves gallery_works.updated_at unchanged, and
// clearing gallery_covers + non-manual lyrics leaves user state intact.
func TestGalleryActivityIsolationAndCacheClearing(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)

	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	cur := t0
	store := NewGalleryStore(db)
	store.now = func() time.Time { return cur }

	w, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-1", Kind: "album", Title: "David Tao", PrimaryArtistID: fixtureArtistID, ReleaseType: "studio",
	})
	if err != nil {
		t.Fatalf("upsert work: %v", err)
	}
	origUpdated := w.UpdatedAt

	// Advance clock and touch view twice.
	cur = t0.Add(3 * time.Hour)
	act1, err := store.TouchWorkView(ctx, "w-1")
	if err != nil || act1.ViewCount != 1 {
		t.Fatalf("TouchWorkView #1 = (%+v, %v)", act1, err)
	}
	cur = cur.Add(24 * time.Hour)
	act2, err := store.TouchWorkView(ctx, "w-1")
	if err != nil || act2.ViewCount != 2 || act2.LastViewedAt != formatTimestamp(cur) {
		t.Fatalf("TouchWorkView #2 = (%+v, %v)", act2, err)
	}

	wAfter, err := store.GetWork(ctx, "w-1")
	if err != nil || wAfter.UpdatedAt != origUpdated {
		t.Fatalf("gallery_works.updated_at mutated by TouchWorkView: before=%q after=%q err=%v", origUpdated, wAfter.UpdatedAt, err)
	}

	// Seed caches + user state.
	if _, err := store.CreateCover(ctx, GalleryCoverRow{
		ID: "cov-1", WorkID: "w-1", RelPath: "covers/w1.jpg", MimeType: "image/jpeg", SHA256: "abc",
	}); err != nil {
		t.Fatalf("create cover: %v", err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-cache", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1, PlainText: "Cached", Source: "lrclib",
	}); err != nil {
		t.Fatalf("insert cached lyrics: %v", err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-manual", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 2, PlainText: "Manual", Source: "manual",
	}); err != nil {
		t.Fatalf("insert manual lyrics: %v", err)
	}
	if _, err := store.CreateWishlistItem(ctx, GalleryWishlistRow{
		ID: "wl-1", ArtistID: fixtureArtistID, WorkTitle: "Black Tangerine",
	}); err != nil {
		t.Fatalf("create wishlist: %v", err)
	}
	if _, _, err := store.RecordCelebration(ctx, fixtureArtistID, "studio"); err != nil {
		t.Fatalf("record celebration: %v", err)
	}

	// Clear rebuildable caches only.
	mustExec(t, db, `DELETE FROM gallery_covers`)
	mustExec(t, db, `DELETE FROM gallery_track_lyrics WHERE source <> 'manual'`)

	if n := queryInt(t, db, `SELECT COUNT(*) FROM gallery_covers`); n != 0 {
		t.Fatalf("gallery_covers not cleared: %d", n)
	}
	keys, err := store.ListReleaseLyricTracks(ctx, fixtureRelease1ID)
	wantKeys := []GalleryLyricTrackKey{{DiscNumber: 1, TrackNumber: 2}}
	if err != nil || !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("remaining lyric keys = (%+v, %v), want %+v", keys, err, wantKeys)
	}
	if act, err := store.GetWorkActivity(ctx, "w-1"); err != nil || act.ViewCount != 2 {
		t.Fatalf("gallery_activity damaged: (%+v, %v)", act, err)
	}
	if wl, err := store.ListAllWishlist(ctx); err != nil || len(wl) != 1 {
		t.Fatalf("gallery_wishlist damaged: (%+v, %v)", wl, err)
	}
	if prof, err := store.GetArtistProfile(ctx, fixtureArtistID); err != nil || prof.CelebratedStudioAt == "" {
		t.Fatalf("gallery_artist_profiles damaged: (%+v, %v)", prof, err)
	}
}

// Mandatory #6: Idempotent RecordCelebration and lazy lyrics loading.
func TestGalleryStoreRecordCelebrationAndLyrics(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)

	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	cur := t0
	store := NewGalleryStore(db)
	store.now = func() time.Time { return cur }

	if _, _, err := store.RecordCelebration(ctx, fixtureArtistID, "invalid"); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("invalid kind err = %v, want ErrInvalidInput", err)
	}
	ts1, newly1, err := store.RecordCelebration(ctx, fixtureArtistID, "studio")
	if err != nil || !newly1 || ts1 != formatTimestamp(t0) {
		t.Fatalf("first celebration = (%q, %v, %v)", ts1, newly1, err)
	}
	cur = t0.Add(2 * time.Hour)
	ts2, newly2, err := store.RecordCelebration(ctx, fixtureArtistID, "studio")
	if err != nil || newly2 || ts2 != ts1 {
		t.Fatalf("second celebration = (%q, %v, %v)", ts2, newly2, err)
	}
	override := 7
	prof, err := store.UpsertArtistProfile(ctx, GalleryArtistProfileRow{
		ArtistID: fixtureArtistID, StudioTotalOverride: &override, BioShort: "R&B",
	})
	if err != nil || prof.CelebratedStudioAt != ts1 {
		t.Fatalf("UpsertArtistProfile did not preserve celebration: (%+v, %v)", prof, err)
	}

	emptyKeys, err := store.ListReleaseLyricTracks(ctx, fixtureRelease1ID)
	if err != nil || emptyKeys == nil || len(emptyKeys) != 0 {
		t.Fatalf("empty lyric keys = (%#v, %v)", emptyKeys, err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-bad", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "   ", SyncedLRC: "\t\n", Source: "manual",
	}); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("expected CHECK error for whitespace lyrics, got %v", err)
	}

	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-d2-t1", ReleaseID: fixtureRelease1ID, DiscNumber: 2, TrackNumber: 1,
		PlainText: "Disc 2", Source: "local_file",
	}); err != nil {
		t.Fatalf("upsert d2t1: %v", err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-d1-t2", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 2,
		PlainText: "Initial", Source: "lrclib",
	}); err != nil {
		t.Fatalf("upsert d1t2: %v", err)
	}
	upd, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-d1-t2-other", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 2,
		SyncedLRC: "[00:01.00]Updated", Source: "manual",
	})
	if err != nil || upd.ID != "lyr-d1-t2" || upd.Source != "manual" {
		t.Fatalf("overwrite result = (%+v, %v)", upd, err)
	}
	keys, err := store.ListReleaseLyricTracks(ctx, fixtureRelease1ID)
	wantKeys := []GalleryLyricTrackKey{{DiscNumber: 1, TrackNumber: 2}, {DiscNumber: 2, TrackNumber: 1}}
	if err != nil || !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("keys = (%+v, %v), want %+v", keys, err, wantKeys)
	}
	if err := store.DeleteTrackLyrics(ctx, fixtureRelease1ID, 1, 2); err != nil {
		t.Fatalf("DeleteTrackLyrics: %v", err)
	}
	if _, err := store.GetTrackLyrics(ctx, fixtureRelease1ID, 1, 2); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetTrackLyrics after delete = %v, want ErrNotFound", err)
	}
}
