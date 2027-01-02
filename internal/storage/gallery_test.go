package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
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

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", sv, err, LatestSchemaVersion)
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
		t.Fatalf("idempotent Migrate latest: %v", err)
	}
	if n := queryInt(t, upgraded, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
		t.Fatalf("schema_migrations count = %d, want %d", n, LatestSchemaVersion)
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
	if _, err := store.SetReleaseRepertoire(ctx, fixtureRelease1ID, "classical"); err != nil {
		t.Fatalf("set release repertoire: %v", err)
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

func strPtrTest(s string) *string { return &s }

func TestGalleryTrackLyricsManualProtection(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)

	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	cur := t0
	store := NewGalleryStore(db)
	store.SetClock(func() time.Time { return cur })

	manual, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-manual-1", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TrackTitle: "Manual Title", PlainText: "Handcrafted lyrics", Source: "manual",
	})
	if err != nil {
		t.Fatalf("insert manual lyrics: %v", err)
	}

	// Non-manual sources must never overwrite manual lyrics.
	for _, src := range []string{"lrclib", "local_file", "embedded_tag"} {
		cur = cur.Add(time.Minute)
		got, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
			ID: "lyr-auto-" + src, ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
			TrackTitle: "Auto Title " + src, PlainText: "Auto lyrics " + src, Source: src,
		})
		if err != nil {
			t.Fatalf("upsert %s over manual: %v", src, err)
		}
		if got.Source != "manual" || got.PlainText != "Handcrafted lyrics" ||
			got.TrackTitle != "Manual Title" || got.UpdatedAt != manual.UpdatedAt {
			t.Fatalf("source %s overwrote manual lyrics: got=%+v want=%+v", src, got, manual)
		}
	}

	// Explicit manual edit updates normally.
	cur = cur.Add(time.Minute)
	edited, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-manual-edit", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TrackTitle: "Manual Title v2", PlainText: "Edited handcrafted lyrics", Source: "manual",
	})
	if err != nil {
		t.Fatalf("manual edit: %v", err)
	}
	if edited.ID != "lyr-manual-1" || edited.Source != "manual" ||
		edited.PlainText != "Edited handcrafted lyrics" || edited.TrackTitle != "Manual Title v2" ||
		edited.UpdatedAt != formatTimestamp(cur) {
		t.Fatalf("manual edit did not take effect: %+v", edited)
	}

	// ClearCachedTrackLyrics must exclude manual rows.
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-cache-2", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 2,
		PlainText: "Cached lyrics", Source: "lrclib",
	}); err != nil {
		t.Fatalf("insert cached lyrics: %v", err)
	}
	deleted, err := store.ClearCachedTrackLyrics(ctx, fixtureRelease1ID)
	if err != nil || deleted != 1 {
		t.Fatalf("ClearCachedTrackLyrics = (%d, %v), want (1, nil)", deleted, err)
	}
	if _, err := store.GetTrackLyrics(ctx, fixtureRelease1ID, 1, 2); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("cached lyrics not cleared: err=%v", err)
	}
	stillManual, err := store.GetTrackLyrics(ctx, fixtureRelease1ID, 1, 1)
	if err != nil || stillManual.Source != "manual" || stillManual.PlainText != "Edited handcrafted lyrics" {
		t.Fatalf("manual lyrics damaged by ClearCachedTrackLyrics: (%+v, %v)", stillManual, err)
	}
}

func TestGalleryReleaseProfileGuards(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertRelease(t, db, fixtureRelease1ID, "Goldberg Variations", 1981)
	insertRelease(t, db, fixtureRelease2ID, "Pop Album", 1997)

	store := NewGalleryStore(db)

	// Set repertoire='classical' then populate liner_notes and tracklist_json.
	prof, err := store.SetReleaseRepertoire(ctx, fixtureRelease1ID, "classical")
	if err != nil || prof.Repertoire != "classical" {
		t.Fatalf("SetReleaseRepertoire classical = (%+v, %v)", prof, err)
	}
	prof, err = store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:     fixtureRelease1ID,
		TracklistJSON: strPtrTest(`[{"title":"Aria"}]`),
		LinerNotes:    strPtrTest("Original liner notes"),
		ArchiveSource: strPtrTest("musicbrainz"),
	})
	if err != nil {
		t.Fatalf("UpsertReleaseArchiveCache initial: %v", err)
	}
	if prof.Repertoire != "classical" || prof.LinerNotes != "Original liner notes" || prof.TracklistJSON != `[{"title":"Aria"}]` {
		t.Fatalf("unexpected initial archive cache profile: %+v", prof)
	}

	// Update credits_json ONLY; repertoire, liner_notes, tracklist_json, archive_source must be preserved.
	prof, err = store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:   fixtureRelease1ID,
		CreditsJSON: strPtrTest(`[{"role":"Piano","value":"Glenn Gould"}]`),
	})
	if err != nil {
		t.Fatalf("UpsertReleaseArchiveCache credits only: %v", err)
	}
	if prof.Repertoire != "classical" ||
		prof.LinerNotes != "Original liner notes" ||
		prof.TracklistJSON != `[{"title":"Aria"}]` ||
		prof.ArchiveSource != "musicbrainz" ||
		prof.CreditsJSON != `[{"role":"Piano","value":"Glenn Gould"}]` {
		t.Fatalf("partial archive cache update overwrote preserved fields: %+v", prof)
	}

	// Passing &"" explicitly clears only that column.
	prof, err = store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:  fixtureRelease1ID,
		LinerNotes: strPtrTest(""),
	})
	if err != nil {
		t.Fatalf("UpsertReleaseArchiveCache clear liner_notes: %v", err)
	}
	if prof.LinerNotes != "" || prof.Repertoire != "classical" || prof.CreditsJSON != `[{"role":"Piano","value":"Glenn Gould"}]` {
		t.Fatalf("explicit clear behaved unexpectedly: %+v", prof)
	}

	// SetReleaseRepertoire updates only repertoire and preserves cache columns.
	prof, err = store.SetReleaseRepertoire(ctx, fixtureRelease1ID, "other")
	if err != nil {
		t.Fatalf("SetReleaseRepertoire other: %v", err)
	}
	if prof.Repertoire != "other" || prof.TracklistJSON != `[{"title":"Aria"}]` || prof.CreditsJSON != `[{"role":"Piano","value":"Glenn Gould"}]` {
		t.Fatalf("SetReleaseRepertoire cleared cache fields: %+v", prof)
	}

	// ClearReleaseArchiveCache NULLs external cache columns without deleting the row or touching repertoire.
	cleared, err := store.ClearReleaseArchiveCache(ctx, fixtureRelease1ID)
	if err != nil || cleared != 1 {
		t.Fatalf("ClearReleaseArchiveCache = (%d, %v), want (1, nil)", cleared, err)
	}
	prof, err = store.GetReleaseProfile(ctx, fixtureRelease1ID)
	if err != nil {
		t.Fatalf("GetReleaseProfile after clear: %v", err)
	}
	if prof.Repertoire != "other" || prof.TracklistJSON != "" || prof.CreditsJSON != "" || prof.LinerNotes != "" || prof.ArchiveSource != "" {
		t.Fatalf("ClearReleaseArchiveCache damaged row: %+v", prof)
	}

	// New row created via UpsertReleaseArchiveCache defaults repertoire to 'pop'.
	popProf, err := store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:  fixtureRelease2ID,
		LinerNotes: strPtrTest("Pop notes"),
	})
	if err != nil || popProf.Repertoire != "pop" || popProf.LinerNotes != "Pop notes" {
		t.Fatalf("new archive cache profile = (%+v, %v), want repertoire='pop'", popProf, err)
	}
}

func TestGalleryEnsureAlbumDefaultRecordingConcurrencyAndNilYears(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewGalleryStore(db)

	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-album-1997", Kind: "album", Title: "David Tao", FirstReleaseYear: intPtrTest(1997), ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("UpsertWork album: %v", err)
	}
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-comp-1997", Kind: "composition", Title: "BWV 988",
	}); err != nil {
		t.Fatalf("UpsertWork composition: %v", err)
	}

	// Composition rejected; nonexistent rejected.
	if _, err := store.EnsureAlbumDefaultRecording(ctx, "w-comp-1997"); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("composition err = %v, want ErrInvalidInput", err)
	}
	if _, err := store.EnsureAlbumDefaultRecording(ctx, "w-does-not-exist"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing work err = %v, want ErrNotFound", err)
	}

	// 16 concurrent callers must produce exactly one default recording with nil years.
	const workers = 16
	start := make(chan struct{})
	type result struct {
		rec GalleryRecordingRow
		err error
	}
	results := make([]result, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			rec, err := store.EnsureAlbumDefaultRecording(ctx, "w-album-1997")
			results[idx] = result{rec: rec, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	var firstID string
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("worker %d failed: %v", i, res.err)
		}
		if res.rec.RecordingYearStart != nil || res.rec.RecordingYearEnd != nil {
			t.Fatalf("worker %d returned fabricated recording years: start=%v end=%v",
				i, res.rec.RecordingYearStart, res.rec.RecordingYearEnd)
		}
		if firstID == "" {
			firstID = res.rec.ID
		} else if res.rec.ID != firstID {
			t.Fatalf("worker %d got recording %s, want %s", i, res.rec.ID, firstID)
		}
	}

	recs, err := store.ListRecordingsByWork(ctx, "w-album-1997")
	if err != nil {
		t.Fatalf("ListRecordingsByWork: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 default recording, got %d", len(recs))
	}
	if recs[0].Recording.RecordingYearStart != nil || recs[0].Recording.RecordingYearEnd != nil {
		t.Fatalf("stored default recording has non-nil years: %+v", recs[0].Recording)
	}
}

func TestTouchWorkViewReturningAndCelebrationConcurrency(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "David Tao")
	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-conc-1", Kind: "album", Title: "Concurrent Album", PrimaryArtistID: fixtureArtistID, ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("UpsertWork: %v", err)
	}

	// OpenGalleryWriter refuses missing files without creating them.
	missingPath := filepath.Join(t.TempDir(), "missing.db")
	if _, err := OpenGalleryWriter(ctx, missingPath); err == nil {
		t.Fatal("OpenGalleryWriter succeeded on missing file")
	}
	if _, err := os.Stat(missingPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenGalleryWriter created missing file: %v", err)
	}

	writer, err := OpenGalleryWriter(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGalleryWriter: %v", err)
	}
	defer writer.Close()
	wStore := NewGalleryStore(writer)

	const workers = 20
	start := make(chan struct{})
	viewCounts := make([]int, workers)
	viewErrs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers * 2)

	type celRes struct {
		ts    string
		newly bool
		err   error
	}
	celResults := make([]celRes, workers)

	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			row, err := wStore.TouchWorkView(ctx, "w-conc-1")
			viewCounts[idx] = row.ViewCount
			viewErrs[idx] = err
		}(i)
		go func(idx int) {
			defer wg.Done()
			<-start
			ts, newly, err := wStore.RecordCelebration(ctx, fixtureArtistID, "studio")
			celResults[idx] = celRes{ts: ts, newly: newly, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	seen := make(map[int]bool, workers)
	for i := 0; i < workers; i++ {
		if viewErrs[i] != nil {
			t.Fatalf("TouchWorkView worker %d error: %v", i, viewErrs[i])
		}
		if viewCounts[i] < 1 || viewCounts[i] > workers {
			t.Fatalf("TouchWorkView worker %d returned out-of-range count %d", i, viewCounts[i])
		}
		if seen[viewCounts[i]] {
			t.Fatalf("duplicate view_count %d returned by RETURNING", viewCounts[i])
		}
		seen[viewCounts[i]] = true
	}
	act, err := store.GetWorkActivity(ctx, "w-conc-1")
	if err != nil || act.ViewCount != workers {
		t.Fatalf("final view_count = (%+v, %v), want %d", act, err, workers)
	}

	newlyCount := 0
	var firstTS string
	for i, res := range celResults {
		if res.err != nil {
			t.Fatalf("RecordCelebration worker %d error: %v", i, res.err)
		}
		if res.newly {
			newlyCount++
		}
		if firstTS == "" {
			firstTS = res.ts
		} else if res.ts != firstTS {
			t.Fatalf("celebration timestamp mismatch: got %q want %q", res.ts, firstTS)
		}
	}
	if newlyCount != 1 {
		t.Fatalf("newlyRecorded count = %d, want exactly 1", newlyCount)
	}
}

func TestGalleryUpsertCoverByTargetAndSHA256(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Cover Artist")
	insertRelease(t, db, fixtureRelease1ID, "Cover Release", 2001)
	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-cov-1", Kind: "album", Title: "Cover Work", PrimaryArtistID: fixtureArtistID,
	}); err != nil {
		t.Fatalf("upsert work: %v", err)
	}

	w1, h1 := 500, 500
	first, created, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		ReleaseID:   fixtureRelease1ID,
		RelPath:     "albums/a.jpg",
		MimeType:    "image/jpeg",
		Width:       &w1,
		Height:      &h1,
		DominantRGB: "10,20,30",
		SHA256:      "abc123",
	})
	if err != nil || !created {
		t.Fatalf("first upsert = (%+v, created=%v, err=%v)", first, created, err)
	}

	// Same release + sha256 updates in place without inserting a duplicate row.
	second, created, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		ReleaseID:   fixtureRelease1ID,
		RelPath:     "albums/a-renamed.jpg",
		MimeType:    "image/jpeg",
		Width:       &w1,
		Height:      &h1,
		DominantRGB: "40,50,60",
		SHA256:      "abc123",
	})
	if err != nil || created {
		t.Fatalf("second upsert = (%+v, created=%v, err=%v)", second, created, err)
	}
	if second.ID != first.ID || second.RelPath != "albums/a-renamed.jpg" || second.DominantRGB != "40,50,60" {
		t.Fatalf("expected in-place update, got first=%+v second=%+v", first, second)
	}
	list, err := store.ListCoversByRelease(ctx, fixtureRelease1ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 cover row for release, got %d (%v)", len(list), err)
	}

	// Same sha256 on a different target (work) inserts a distinct row.
	workCov, created, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		WorkID:      "w-cov-1",
		RelPath:     "works/a.jpg",
		MimeType:    "image/jpeg",
		Width:       &w1,
		Height:      &h1,
		DominantRGB: "40,50,60",
		SHA256:      "abc123",
	})
	if err != nil || !created || workCov.ID == first.ID {
		t.Fatalf("work cover upsert = (%+v, created=%v, err=%v)", workCov, created, err)
	}

	// Ambiguous target (both or neither) must fail.
	if _, _, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		WorkID: "w-cov-1", ReleaseID: fixtureRelease1ID, RelPath: "x.jpg", MimeType: "image/jpeg", SHA256: "z",
	}); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for dual target, got %v", err)
	}
	if _, _, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		RelPath: "x.jpg", MimeType: "image/jpeg", SHA256: "z",
	}); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for missing target, got %v", err)
	}
}

func TestGalleryLinkReleaseToAlbumWorkAndIngestStatus(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Link Artist")
	insertRelease(t, db, fixtureRelease1ID, "Shared Album", 1999)
	insertRelease(t, db, fixtureRelease2ID, "Shared Album", 2005)
	insertRelease(t, db, "rel-revoked", "Revoked Album", 2010)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES (?, ?, 'physical', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, "item-1", fixtureRelease1ID)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES (?, ?, 'physical', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, "item-2", fixtureRelease2ID)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES (?, ?, 'physical', 'revoked', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, "item-3", "rel-revoked")

	store := NewGalleryStore(db)
	y1999 := 1999
	res1, err := store.LinkReleaseToAlbumWork(ctx, LinkReleaseAlbumWorkParams{
		ReleaseID:        fixtureRelease1ID,
		Title:            "Shared Album",
		PrimaryArtistID:  fixtureArtistID,
		FirstReleaseYear: &y1999,
	})
	if err != nil {
		t.Fatalf("LinkReleaseToAlbumWork res1: %v", err)
	}
	if !res1.WorkCreated || res1.AlreadyLinked || res1.Work.Kind != "album" {
		t.Fatalf("unexpected res1: %+v", res1)
	}
	if res1.Recording.RecordingYearStart != nil || res1.Recording.RecordingYearEnd != nil {
		t.Fatalf("default recording years must stay nil, got %+v", res1.Recording)
	}

	// Re-running on same release is an idempotent no-op.
	res1Again, err := store.LinkReleaseToAlbumWork(ctx, LinkReleaseAlbumWorkParams{
		ReleaseID:       fixtureRelease1ID,
		Title:           "Shared Album",
		PrimaryArtistID: fixtureArtistID,
	})
	if err != nil || !res1Again.AlreadyLinked || res1Again.Work.ID != res1.Work.ID {
		t.Fatalf("unexpected res1Again: %+v err=%v", res1Again, err)
	}

	// Second release with same normalized title & primary artist reuses the work.
	res2, err := store.LinkReleaseToAlbumWork(ctx, LinkReleaseAlbumWorkParams{
		ReleaseID:       fixtureRelease2ID,
		Title:           "  shared album  ",
		PrimaryArtistID: fixtureArtistID,
	})
	if err != nil || res2.WorkCreated || res2.Work.ID != res1.Work.ID || res2.Recording.ID != res1.Recording.ID {
		t.Fatalf("expected res2 to reuse work & recording, got %+v err=%v", res2, err)
	}

	// Add cover on work (should satisfy both linked releases), empty tracklist on rel2, real tracklist+credits on rel1, lyrics on rel1.
	if _, _, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		WorkID: res1.Work.ID, RelPath: "w.jpg", MimeType: "image/jpeg", DominantRGB: "12,34,56", SHA256: "sha-w",
	}); err != nil {
		t.Fatalf("upsert work cover: %v", err)
	}
	tl := `[{"disc_number":1,"track_number":1,"title":"T1"}]`
	cr := `[{"role":"Producer","value":"P1"}]`
	if _, err := store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID: fixtureRelease1ID, TracklistJSON: &tl, CreditsJSON: &cr,
	}); err != nil {
		t.Fatalf("upsert archive rel1: %v", err)
	}
	emptyArr, emptyObj := "[]", "{}"
	if _, err := store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID: fixtureRelease2ID, TracklistJSON: &emptyArr, CreditsJSON: &emptyObj,
	}); err != nil {
		t.Fatalf("upsert archive rel2: %v", err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-1", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1, PlainText: "Hello", Source: "local_file",
	}); err != nil {
		t.Fatalf("upsert lyrics: %v", err)
	}

	st, err := store.GetGalleryIngestStatus(ctx)
	if err != nil {
		t.Fatalf("GetGalleryIngestStatus: %v", err)
	}
	want := GalleryIngestStatus{
		ActiveReleases:          2,
		LinkedWorkReleases:      2,
		ReleasesWithCover:       2,
		ReleasesWithDominantRGB: 2,
		ReleasesWithTracklist:   1,
		ReleasesWithCredits:     1,
		ReleasesWithLyrics:      1,
		LyricTracks:             1,
	}
	if st != want {
		t.Fatalf("status = %+v, want %+v", st, want)
	}
}

func TestGalleryTrackLyricsSourcePriority(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertRelease(t, db, fixtureRelease1ID, "Priority Album", 2002)

	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cur := t0
	store := NewGalleryStore(db)
	store.SetClock(func() time.Time { return cur })

	// 1. Start at lrclib -> upgrade to embedded_tag -> update embedded_tag -> upgrade to local_file.
	got, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "lrclib text", Source: "lrclib",
	})
	if err != nil || got.Source != "lrclib" {
		t.Fatalf("insert lrclib = (%+v, %v)", got, err)
	}

	cur = cur.Add(time.Minute)
	got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-emb", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "embedded v1", Source: "embedded_tag",
	})
	if err != nil || got.Source != "embedded_tag" || got.PlainText != "embedded v1" {
		t.Fatalf("upgrade lrclib->embedded_tag = (%+v, %v)", got, err)
	}

	// lrclib must not downgrade embedded_tag.
	cur = cur.Add(time.Minute)
	got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-lrc-low", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "lrclib downgrade", Source: "lrclib",
	})
	if err != nil || got.Source != "embedded_tag" || got.PlainText != "embedded v1" {
		t.Fatalf("lrclib downgraded embedded_tag: (%+v, %v)", got, err)
	}

	// embedded_tag can update embedded_tag.
	cur = cur.Add(time.Minute)
	got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-emb2", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "embedded v2", Source: "embedded_tag",
	})
	if err != nil || got.Source != "embedded_tag" || got.PlainText != "embedded v2" {
		t.Fatalf("update embedded_tag = (%+v, %v)", got, err)
	}

	// local_file upgrades embedded_tag.
	cur = cur.Add(time.Minute)
	localRow, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-local", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "local file text", SyncedLRC: "[00:01.00]local file text", Source: "local_file",
	})
	if err != nil || localRow.Source != "local_file" || localRow.PlainText != "local file text" {
		t.Fatalf("upgrade embedded_tag->local_file = (%+v, %v)", localRow, err)
	}

	// embedded_tag and lrclib must NEVER downgrade local_file.
	for _, lower := range []string{"embedded_tag", "lrclib"} {
		cur = cur.Add(time.Minute)
		got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
			ID: "lyr-t1-down-" + lower, ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
			PlainText: "should not win " + lower, Source: lower,
		})
		if err != nil || got.Source != "local_file" || got.PlainText != "local file text" || got.UpdatedAt != localRow.UpdatedAt {
			t.Fatalf("%s downgraded local_file: got=%+v want=%+v err=%v", lower, got, localRow, err)
		}
	}

	// local_file can update local_file.
	cur = cur.Add(time.Minute)
	got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-local2", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "local file v2", Source: "local_file",
	})
	if err != nil || got.Source != "local_file" || got.PlainText != "local file v2" {
		t.Fatalf("update local_file = (%+v, %v)", got, err)
	}

	// manual upgrades local_file and blocks all lower sources.
	cur = cur.Add(time.Minute)
	manualRow, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-t1-manual", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		PlainText: "manual text", Source: "manual",
	})
	if err != nil || manualRow.Source != "manual" || manualRow.PlainText != "manual text" {
		t.Fatalf("upgrade local_file->manual = (%+v, %v)", manualRow, err)
	}
	for _, lower := range []string{"local_file", "embedded_tag", "lrclib"} {
		cur = cur.Add(time.Minute)
		got, err = store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
			ID: "lyr-t1-over-manual-" + lower, ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
			PlainText: "blocked " + lower, Source: lower,
		})
		if err != nil || got.Source != "manual" || got.PlainText != "manual text" || got.UpdatedAt != manualRow.UpdatedAt {
			t.Fatalf("%s overwrote manual: got=%+v want=%+v err=%v", lower, got, manualRow, err)
		}
	}
}

func TestLoadGallerySyncSnapshot(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, "art-main", "Main Artist")
	insertArtist(t, db, "art-feat", "Feat Artist")
	insertRelease(t, db, "rel-b", "Album B", 2005)
	insertRelease(t, db, "rel-a", "Album A", 1999)
	insertRelease(t, db, "rel-backup-only", "Backup Only", 2010)
	insertRelease(t, db, "rel-revoked", "Revoked Album", 2012)

	ts := fixtureTimestamp
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('rel-a', 'art-feat', 1, 'featured', 'Feat')`)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('rel-a', 'art-main', 2, 'main', 'Main')`)

	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES ('ci-a', 'rel-a', 'digital', 'active', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES ('ci-b', 'rel-b', 'digital', 'active', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES ('ci-bk', 'rel-backup-only', 'digital', 'active', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO collection_items (id, release_id, kind, status, created_at, updated_at) VALUES ('ci-rev', 'rel-revoked', 'digital', 'revoked', ?, ?)`, ts, ts)

	mustExec(t, db, `INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at) VALUES ('loc-1', 'primary-nas', 'Primary NAS', 'primary_library', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at) VALUES ('dc-a', 'ci-a', 'digital_purchase', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at) VALUES ('dc-b', 'ci-b', 'digital_purchase', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at) VALUES ('dc-bk', 'ci-bk', 'digital_purchase', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at) VALUES ('dc-rev', 'ci-rev', 'digital_purchase', ?, ?)`, ts, ts)

	mustExec(t, db, `INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-a1', 'dc-a', 'loc-1', 'Artist/Album A', 'primary', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-a2', 'dc-a', 'loc-1', 'Artist/Album A Dup', 'primary', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-b', 'dc-b', 'loc-1', 'Artist/Album B', 'primary', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-bk', 'dc-bk', 'loc-1', 'Artist/Backup', 'backup', ?, ?)`, ts, ts)
	mustExec(t, db, `INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-rev', 'dc-rev', 'loc-1', 'Artist/Revoked', 'primary', ?, ?)`, ts, ts)

	store := NewGalleryStore(db)
	if _, err := store.SetReleaseRepertoire(ctx, "rel-b", "classical"); err != nil {
		t.Fatalf("SetReleaseRepertoire: %v", err)
	}
	tl := `[{"disc_number":1,"track_number":1,"title":"MB Track"}]`
	src := "musicbrainz:mb-1"
	if _, err := store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID: "rel-a", TracklistJSON: &tl, ArchiveSource: &src,
	}); err != nil {
		t.Fatalf("UpsertReleaseArchiveCache: %v", err)
	}
	if _, err := store.LinkReleaseToAlbumWork(ctx, LinkReleaseAlbumWorkParams{
		ReleaseID: "rel-a", Title: "Album A", PrimaryArtistID: "art-main",
	}); err != nil {
		t.Fatalf("LinkReleaseToAlbumWork: %v", err)
	}
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-a-1", ReleaseID: "rel-a", DiscNumber: 1, TrackNumber: 1, PlainText: "Manual", Source: "manual",
	}); err != nil {
		t.Fatalf("UpsertTrackLyrics: %v", err)
	}

	snap, err := store.LoadGallerySyncSnapshot(ctx, "")
	if err != nil {
		t.Fatalf("LoadGallerySyncSnapshot all: %v", err)
	}
	if len(snap.Releases) != 2 {
		t.Fatalf("releases len = %d, want 2 (rel-a, rel-b): %+v", len(snap.Releases), snap.Releases)
	}
	if snap.Releases[0].ReleaseID != "rel-a" || snap.Releases[1].ReleaseID != "rel-b" {
		t.Fatalf("expected deterministic release_id ASC order, got %+v", snap.Releases)
	}
	ra := snap.Releases[0]
	if ra.PrimaryArtistID != "art-main" || ra.RootID != "primary-nas" || ra.RelDir != "Artist/Album A" ||
		ra.FileSetID != "fs-a1" || ra.ArchiveSource != "musicbrainz:mb-1" || ra.TracklistJSON != tl || !ra.HasLinkedWork {
		t.Fatalf("unexpected rel-a row: %+v", ra)
	}
	rb := snap.Releases[1]
	if rb.Repertoire != "classical" || rb.HasLinkedWork {
		t.Fatalf("unexpected rel-b row: %+v", rb)
	}
	if got := snap.ExistingLyrics["rel-a"][GalleryLyricTrackKey{DiscNumber: 1, TrackNumber: 1}]; got != "manual" {
		t.Fatalf("ExistingLyrics rel-a d1t1 = %q, want manual", got)
	}

	// Single-release filter.
	single, err := store.LoadGallerySyncSnapshot(ctx, "rel-b")
	if err != nil || len(single.Releases) != 1 || single.Releases[0].ReleaseID != "rel-b" {
		t.Fatalf("single release filter = (%+v, %v)", single.Releases, err)
	}
	if len(single.ExistingLyrics) != 0 {
		t.Fatalf("expected no lyrics for rel-b, got %+v", single.ExistingLyrics)
	}
}

func TestMigration006UpgradeFromV5WithBackup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v5.db")
	v5FS := fstest.MapFS{}
	for _, name := range []string{
		"001_initial.sql",
		"002_ledger_decisions.sql",
		"003_core_k6.sql",
		"004_asset_tables.sql",
		"005_gallery_tables.sql",
	} {
		data, err := fs.ReadFile(EmbeddedMigrations(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v5FS[name] = &fstest.MapFile{Data: data}
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw v5: %v", err)
	}
	if err := Migrate(ctx, raw, v5FS); err != nil {
		_ = raw.Close()
		t.Fatalf("migrate v5: %v", err)
	}
	insertRelease(t, raw, fixtureRelease1ID, "Existing Album", 2005)
	mustExec(t, raw,
		`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
		 VALUES ('lyr-v5', ?, 1, 1, 'Original', 'local_file', ?)`, fixtureRelease1ID, fixtureTimestamp)
	if err := raw.Close(); err != nil {
		t.Fatalf("close v5: %v", err)
	}

	backupDir := makeBackupDir(t, dbPath)
	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v5->v6: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", sv, err, LatestSchemaVersion)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v5-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v5 backup, got %v", entries)
	}
	if got := tableNames(t, upgraded); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables = %v, want %v", got, expectedTables)
	}
	if got := queryString(t, upgraded, `SELECT plain_text FROM gallery_track_lyrics WHERE id = 'lyr-v5'`); got != "Original" {
		t.Fatalf("existing lyrics lost: %q", got)
	}
}

func TestTrackLyricTranslationUpsertManualProtectionAndSnapshot(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Hikaru Utada")
	insertRelease(t, db, fixtureRelease1ID, "First Love", 1999)
	mustExec(t, db,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
		 VALUES (?, ?, 1, 'main', 'Utada Hikaru')`, fixtureRelease1ID, fixtureArtistID)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "digital")
	insertRelease(t, db, fixtureRelease2ID, "Goldberg Variations", 1981)
	insertCollectionItem(t, db, fixtureItem2ID, fixtureRelease2ID, "physical")
	mustExec(t, db,
		`INSERT INTO external_identities (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
		 VALUES ('ext-mb-1', 'musicbrainz', 'release', ?, 'mb-rel-1111', 'active', ?, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO external_identities (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
		 VALUES ('ext-dg-1', 'discogs', 'release', ?, '12345', 'active', ?, ?, ?)`,
		fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)

	store := NewGalleryStore(db)
	if _, err := store.UpsertTrackLyrics(ctx, GalleryTrackLyricsRow{
		ID: "lyr-1", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1, PlainText: "最後のキスは", Source: "lrclib",
	}); err != nil {
		t.Fatal(err)
	}

	// Blank translation rejected by CHECK.
	if _, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-bad", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-Hans", PlainText: "  \n ", Provider: "openai_compat", SourceHash: "h1",
	}); err == nil {
		t.Fatal("expected blank translation CHECK error")
	}

	// Insert openai_compat translation then update on source_hash change.
	tr1, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-1", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-Hans", SourceLang: "ja", PlainText: "最后的吻 v1", SyncedLRC: "[00:01.00]最后的吻 v1",
		Provider: "openai_compat", Model: "gpt-test", SourceHash: "hash-v1",
	})
	if err != nil || tr1.PlainText != "最后的吻 v1" || tr1.SourceHash != "hash-v1" {
		t.Fatalf("insert tr1 = (%+v, %v)", tr1, err)
	}
	tr2, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-2", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-Hans", SourceLang: "ja", PlainText: "最后的吻 v2", SyncedLRC: "[00:01.00]最后的吻 v2",
		Provider: "openai_compat", Model: "gpt-test", SourceHash: "hash-v2",
	})
	if err != nil || tr2.PlainText != "最后的吻 v2" || tr2.SourceHash != "hash-v2" {
		t.Fatalf("update openai_compat tr2 = (%+v, %v)", tr2, err)
	}

	// Manual translation overwrites openai_compat, and openai_compat CANNOT overwrite manual.
	manual, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-m", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-Hans", SourceLang: "ja", PlainText: "人工精译",
		Provider: "manual", SourceHash: "hash-v2",
	})
	if err != nil || manual.Provider != "manual" || manual.PlainText != "人工精译" {
		t.Fatalf("manual upsert = (%+v, %v)", manual, err)
	}
	blocked, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-overwrite", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-Hans", SourceLang: "ja", PlainText: "被覆盖",
		Provider: "openai_compat", Model: "gpt-test", SourceHash: "hash-v3",
	})
	if err != nil || blocked.Provider != "manual" || blocked.PlainText != "人工精译" || blocked.SourceHash != "hash-v2" {
		t.Fatalf("manual translation was overwritten: (%+v, %v)", blocked, err)
	}

	// Second target language on same track is counted as 1 distinct translated track in status.
	if _, err := store.UpsertTrackLyricTranslation(ctx, GalleryTrackLyricTranslationRow{
		ID: "tr-en", ReleaseID: fixtureRelease1ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "en", SourceLang: "ja", PlainText: "The last kiss",
		Provider: "openai_compat", Model: "gpt-test", SourceHash: "hash-v2",
	}); err != nil {
		t.Fatal(err)
	}
	st, err := store.GetGalleryIngestStatus(ctx)
	if err != nil || st.TranslatedLyricTracks != 1 {
		t.Fatalf("GetGalleryIngestStatus TranslatedLyricTracks = (%+v, %v), want 1", st, err)
	}

	// Batch snapshot loads external IDs, lyrics, and translations in one read-only tx.
	snap, err := store.LoadGalleryEnrichBatchSnapshot(ctx, "", "zh-Hans")
	if err != nil {
		t.Fatalf("LoadGalleryEnrichBatchSnapshot: %v", err)
	}
	if len(snap.Releases) != 2 {
		t.Fatalf("expected 2 active releases, got %d", len(snap.Releases))
	}
	if snap.Releases[0].MusicBrainzReleaseID != "mb-rel-1111" || snap.Releases[0].PrimaryArtistName != "Utada Hikaru" || snap.Releases[0].CanonicalArtistName != "Hikaru Utada" {
		t.Fatalf("unexpected rel1 in snapshot: %+v", snap.Releases[0])
	}
	if snap.Releases[1].DiscogsReleaseID != 12345 {
		t.Fatalf("unexpected rel2 discogs ID: %+v", snap.Releases[1])
	}
	meta := snap.ExistingTranslations[fixtureRelease1ID][GalleryLyricTrackKey{DiscNumber: 1, TrackNumber: 1}]
	if meta.Provider != "manual" || meta.SourceHash != "hash-v2" {
		t.Fatalf("unexpected translation meta: %+v", meta)
	}

	// ClearCachedTrackLyricTranslations deletes only non-manual rows.
	deleted, err := store.ClearCachedTrackLyricTranslations(ctx, fixtureRelease1ID)
	if err != nil || deleted != 1 {
		t.Fatalf("ClearCachedTrackLyricTranslations = (%d, %v), want (1, nil)", deleted, err)
	}
	rem, err := store.ListTrackLyricTranslations(ctx, fixtureRelease1ID, "")
	if err != nil || len(rem) != 1 || rem[0].Provider != "manual" {
		t.Fatalf("remaining translations = (%+v, %v), want 1 manual", rem, err)
	}
}

func TestMigration007UpgradeFromV6WithBackup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v6.db")
	v6FS := fstest.MapFS{}
	for _, name := range []string{
		"001_initial.sql",
		"002_ledger_decisions.sql",
		"003_core_k6.sql",
		"004_asset_tables.sql",
		"005_gallery_tables.sql",
		"006_gallery_lyric_translations.sql",
	} {
		data, err := fs.ReadFile(EmbeddedMigrations(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v6FS[name] = &fstest.MapFile{Data: data}
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw v6: %v", err)
	}
	if err := Migrate(ctx, raw, v6FS); err != nil {
		_ = raw.Close()
		t.Fatalf("migrate v6: %v", err)
	}
	insertArtist(t, raw, fixtureArtistID, "Pop Artist")
	insertRelease(t, raw, fixtureRelease1ID, "Pop Album", 2001)
	mustExec(t, raw,
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, bio_short, celebrated_studio_at, updated_at)
		 VALUES (?, 10, 'bio', ?, ?)`, fixtureArtistID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, raw,
		`INSERT INTO gallery_works (id, kind, title, primary_artist_id, first_release_year, vinyl_available, created_at, updated_at)
		 VALUES ('w-pop-v6', 'album', 'Pop Album', ?, 2001, 1, ?, ?)`, fixtureArtistID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, raw,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, liner_notes, created_at, updated_at)
		 VALUES (?, 'pop', 'notes', ?, ?)`, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	if err := raw.Close(); err != nil {
		t.Fatalf("close v6: %v", err)
	}

	backupDir := makeBackupDir(t, dbPath)
	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v6->v7: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", sv, err, LatestSchemaVersion)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v6-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v6 backup, got %v", entries)
	}
	if got := queryInt(t, upgraded, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'ix_gallery_works_kind_artist'`); got != 1 {
		t.Fatalf("expected ix_gallery_works_kind_artist index, got count=%d", got)
	}
	if got := tableNames(t, upgraded); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables = %v, want %v", got, expectedTables)
	}
	// Existing Pop rows preserved intact with defaults on new columns.
	if got := queryString(t, upgraded, `SELECT bio_short FROM gallery_artist_profiles WHERE artist_id = ?`, fixtureArtistID); got != "bio" {
		t.Fatalf("bio_short lost: %q", got)
	}
	if got := queryInt(t, upgraded, `SELECT is_box_set FROM gallery_release_profiles WHERE release_id = ?`, fixtureRelease1ID); got != 0 {
		t.Fatalf("default is_box_set = %d, want 0", got)
	}
	if got := queryString(t, upgraded, `SELECT title FROM gallery_works WHERE id = 'w-pop-v6'`); got != "Pop Album" {
		t.Fatalf("existing work lost: %q", got)
	}
}

func TestMigration007ConstraintsAndCRUD(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Johann Sebastian Bach")
	insertRelease(t, db, fixtureRelease1ID, "Goldberg Box", 2015)

	// Negative CHECK constraint tests.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_artist_profiles (artist_id, era, updated_at) VALUES (?, 'medieval', ?)`,
		fixtureArtistID, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, created_at, updated_at) VALUES (?, 'classical', 2, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, disc_count, created_at, updated_at) VALUES (?, 'classical', 1, 0, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Populate Pop fields first, then verify classical patch preserves them.
	store := NewGalleryStore(db)
	override := 12
	if _, err := store.UpsertArtistProfile(ctx, GalleryArtistProfileRow{
		ArtistID:            fixtureArtistID,
		StudioTotalOverride: &override,
		BioShort:            "Original bio",
		CelebratedStudioAt:  fixtureTimestamp,
	}); err != nil {
		t.Fatal(err)
	}
	era := "baroque"
	birth, death := 1685, 1750
	prof, err := store.UpsertArtistClassicalProfile(ctx, GalleryArtistClassicalPatch{
		ArtistID:  fixtureArtistID,
		Era:       &era,
		BirthYear: &birth,
		DeathYear: &death,
	})
	if err != nil {
		t.Fatal(err)
	}
	if prof.Era != "baroque" || prof.BirthYear == nil || *prof.BirthYear != 1685 || prof.DeathYear == nil || *prof.DeathYear != 1750 {
		t.Fatalf("unexpected classical artist profile: %+v", prof)
	}
	if prof.StudioTotalOverride == nil || *prof.StudioTotalOverride != 12 || prof.BioShort != "Original bio" || prof.CelebratedStudioAt != fixtureTimestamp {
		t.Fatalf("Pop artist profile fields were clobbered: %+v", prof)
	}

	// Work & recording round-trip with new v7 columns.
	work, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID:                  "w-bwv988",
		Kind:                "composition",
		Title:               "哥德堡变奏曲",
		OriginalTitle:       "Goldberg-Variationen",
		Nickname:            "哥德堡",
		CompositionYearText: "1741",
		PrimaryArtistID:     fixtureArtistID,
		CatalogueSystem:     "BWV",
		CatalogueNumber:     "988",
	})
	if err != nil {
		t.Fatal(err)
	}
	if work.OriginalTitle != "Goldberg-Variationen" || work.Nickname != "哥德堡" || work.CompositionYearText != "1741" {
		t.Fatalf("unexpected work v7 fields: %+v", work)
	}
	rec, err := store.UpsertRecording(ctx, GalleryRecordingRow{
		ID:                "rec-1",
		WorkID:            work.ID,
		RecordingDateText: "1981-04/05",
		PersonalNote:      "二次录音",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.RecordingDateText != "1981-04/05" || rec.PersonalNote != "二次录音" {
		t.Fatalf("unexpected recording v7 fields: %+v", rec)
	}

	// Release profile cache preservation across UpsertReleaseClassicalProfile.
	notes := "Existing liner notes"
	src := "musicbrainz"
	if _, err := store.UpsertReleaseArchiveCache(ctx, GalleryReleaseArchiveCachePatch{
		ReleaseID:     fixtureRelease1ID,
		LinerNotes:    &notes,
		ArchiveSource: &src,
	}); err != nil {
		t.Fatal(err)
	}
	discs := 10
	rp, err := store.UpsertReleaseClassicalProfile(ctx, fixtureRelease1ID, "classical", true, &discs)
	if err != nil {
		t.Fatal(err)
	}
	if rp.Repertoire != "classical" || !rp.IsBoxSet || rp.DiscCount == nil || *rp.DiscCount != 10 {
		t.Fatalf("unexpected classical release profile: %+v", rp)
	}
	if rp.LinerNotes != "Existing liner notes" || rp.ArchiveSource != "musicbrainz" {
		t.Fatalf("archive cache fields were clobbered: %+v", rp)
	}
}

func TestGalleryArtistDiscographyCacheAndOverridePrecedence(t *testing.T) {
	db, _ := openFixtureDB(t)
	ctx := context.Background()
	insertArtist(t, db, fixtureArtistID, "Legacy Artist")
	insertArtist(t, db, fixtureArtist2ID, "Auto Artist")
	store := NewGalleryStore(db)

	// 1. Legacy row with non-NULL studio_total_override and NULL studio_total_source
	// MUST be treated as manual and never overwritten by MusicBrainz cache sync.
	mustExec(t, db,
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, updated_at)
		 VALUES (?, 12, ?)`, fixtureArtistID, fixtureTimestamp)
	total5 := 5
	prof, updated, err := store.UpsertArtistDiscographyCache(ctx, GalleryArtistDiscographyPatch{
		ArtistID:              fixtureArtistID,
		MusicBrainzArtistID:   "mb-legacy",
		StudioTotal:           &total5,
		StudioDiscographyJSON: `[{"mbid":"a1","title":"Album 1","first_release_year":1999}]`,
		SyncedAt:              fixtureTimestamp,
	})
	if err != nil {
		t.Fatalf("UpsertArtistDiscographyCache legacy: %v", err)
	}
	if updated || prof.StudioTotalOverride == nil || *prof.StudioTotalOverride != 12 || prof.StudioTotalSource != "" {
		t.Fatalf("legacy manual override was overwritten: updated=%v prof=%+v", updated, prof)
	}
	if prof.MusicBrainzArtistID != "mb-legacy" || prof.DiscographySyncedAt != fixtureTimestamp {
		t.Fatalf("discography cache not written alongside preserved override: %+v", prof)
	}

	// 2. Empty override is populated by MusicBrainz and can be refreshed by MusicBrainz.
	prof2, updated2, err := store.UpsertArtistDiscographyCache(ctx, GalleryArtistDiscographyPatch{
		ArtistID:              fixtureArtist2ID,
		MusicBrainzArtistID:   "mb-auto",
		StudioTotal:           &total5,
		StudioDiscographyJSON: `[{"mbid":"a1","title":"A1","first_release_year":2000}]`,
		SyncedAt:              fixtureTimestamp,
	})
	if err != nil || !updated2 || prof2.StudioTotalOverride == nil || *prof2.StudioTotalOverride != 5 || prof2.StudioTotalSource != "musicbrainz" {
		t.Fatalf("auto insert failed: updated=%v prof=%+v err=%v", updated2, prof2, err)
	}
	total6 := 6
	prof2b, updated2b, err := store.UpsertArtistDiscographyCache(ctx, GalleryArtistDiscographyPatch{
		ArtistID:              fixtureArtist2ID,
		MusicBrainzArtistID:   "mb-auto",
		StudioTotal:           &total6,
		StudioDiscographyJSON: `[{"mbid":"a1","title":"A1","first_release_year":2000}]`,
		SyncedAt:              fixtureTimestamp,
	})
	if err != nil || !updated2b || prof2b.StudioTotalOverride == nil || *prof2b.StudioTotalOverride != 6 || prof2b.StudioTotalSource != "musicbrainz" {
		t.Fatalf("auto refresh failed: updated=%v prof=%+v err=%v", updated2b, prof2b, err)
	}

	// 3. Explicit manual edit marks source='manual' and blocks subsequent MusicBrainz overwrite.
	manual9 := 9
	prof2c, err := store.UpsertArtistManualProfile(ctx, GalleryArtistProfileManualPatch{
		ArtistID:            fixtureArtist2ID,
		StudioTotalOverride: &manual9,
	})
	if err != nil || prof2c.StudioTotalOverride == nil || *prof2c.StudioTotalOverride != 9 || prof2c.StudioTotalSource != "manual" {
		t.Fatalf("manual patch failed: prof=%+v err=%v", prof2c, err)
	}
	prof2d, updated2d, err := store.UpsertArtistDiscographyCache(ctx, GalleryArtistDiscographyPatch{
		ArtistID:              fixtureArtist2ID,
		StudioTotal:           &total5,
		StudioDiscographyJSON: `[{"mbid":"a2","title":"A2","first_release_year":2001}]`,
		SyncedAt:              fixtureTimestamp,
	})
	if err != nil || updated2d || prof2d.StudioTotalOverride == nil || *prof2d.StudioTotalOverride != 9 || prof2d.StudioTotalSource != "manual" {
		t.Fatalf("musicbrainz overwrote manual override: updated=%v prof=%+v err=%v", updated2d, prof2d, err)
	}

	// 4. Clearing manual override resets both override and source to empty/nil.
	prof2e, err := store.UpsertArtistManualProfile(ctx, GalleryArtistProfileManualPatch{
		ArtistID:         fixtureArtist2ID,
		ClearStudioTotal: true,
	})
	if err != nil || prof2e.StudioTotalOverride != nil || prof2e.StudioTotalSource != "" {
		t.Fatalf("clear studio total failed: prof=%+v err=%v", prof2e, err)
	}
}

func TestGalleryReplaceReleaseCover(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	insertRelease(t, db, fixtureRelease1ID, "In Aller Stille", 2008)

	store := NewGalleryStore(db)
	wOld, hOld := 600, 520
	oldCov, _, err := store.UpsertCoverByTargetAndSHA256(ctx, GalleryCoverRow{
		ReleaseID:   fixtureRelease1ID,
		RelPath:     "ab/old.jpg",
		MimeType:    "image/jpeg",
		Width:       &wOld,
		Height:      &hOld,
		DominantRGB: "230,194,41",
		SHA256:      "oldsha",
	})
	if err != nil {
		t.Fatalf("insert old cover: %v", err)
	}

	wNew, hNew := 1200, 1200
	newCov, err := store.ReplaceReleaseCover(ctx, GalleryCoverRow{
		ReleaseID:   fixtureRelease1ID,
		RelPath:     "cd/new.jpg",
		MimeType:    "image/jpeg",
		Width:       &wNew,
		Height:      &hNew,
		DominantRGB: "16,17,19",
		SHA256:      "newsha",
	})
	if err != nil {
		t.Fatalf("ReplaceReleaseCover: %v", err)
	}
	if newCov.ID == oldCov.ID || newCov.SHA256 != "newsha" || newCov.DominantRGB != "16,17,19" {
		t.Fatalf("unexpected replacement cover: %+v (old=%+v)", newCov, oldCov)
	}

	covers, err := store.ListCoversByRelease(ctx, fixtureRelease1ID)
	if err != nil {
		t.Fatalf("ListCoversByRelease: %v", err)
	}
	if len(covers) != 1 || covers[0].ID != newCov.ID || covers[0].Width == nil || *covers[0].Width != 1200 {
		t.Fatalf("expected single replaced cover, got %+v", covers)
	}
}
