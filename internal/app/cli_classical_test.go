package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestRunClassicalSeedDryRunApplyIdempotentAndCoreProtection(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "seed.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}

	ts := "2026-12-01T00:00:00Z"
	for _, stmt := range []string{
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-bach', 'Johann Sebastian Bach', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-gould', 'Glenn Gould', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-pop', 'Pop Artist', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_artist_profiles (artist_id, studio_total_override, celebrated_studio_at, updated_at) VALUES ('art-bach', 5, '` + ts + `', '` + ts + `')`,
		`INSERT INTO releases (id, title, version, created_at, updated_at) VALUES ('rel-im37779', 'Goldberg 1981', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO releases (id, title, version, created_at, updated_at) VALUES ('rel-pop', 'Pop Release', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, created_at, updated_at) VALUES ('rel-pop', 'pop', '` + ts + `', '` + ts + `')`,
		`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES ('item-1', 'rel-im37779', 'physical', 'active', 1, '` + ts + `', '` + ts + `')`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	seedYAML := `
schema_version: 1
composers:
  - artist_id: art-bach
    era: baroque
    birth_year: 1685
    death_year: 1750
works:
  - id: w-bwv988
    composer_artist_id: art-bach
    title: 哥德堡变奏曲
    original_title: Goldberg-Variationen
    catalogue_system: BWV
    catalogue_number: "988"
    work_form: keyboard
    key_signature: G major
    composition_year_text: "1741"
    title_aliases: ["Goldberg", "BWV 988"]
recordings:
  - id: rec-gould-1981
    work_id: w-bwv988
    performers:
      - role: soloist
        name: Glenn Gould
        artist_id: art-gould
    recording_year_start: 1981
    recording_date_text: "1981-04/05"
    audio_channel: stereo
    personal_note: 二次录音
release_profiles:
  - release_id: rel-im37779
    is_box_set: false
    disc_count: 1
release_contents:
  - id: rc-01
    release_id: rel-im37779
    recording_id: rec-gould-1981
    position: 1
    disc_start: 1
    track_start: 1
    disc_end: 1
    track_end: 32
`
	seedPath := filepath.Join(t.TempDir(), "seed.yaml")
	if err := os.WriteFile(seedPath, []byte(seedYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run: exit 0, zero writes.
	var out, errBuf bytes.Buffer
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("dry-run exit = %d, stderr = %s", code, errBuf.String())
	}
	var dryRep classicalSeedReport
	if err := json.Unmarshal(out.Bytes(), &dryRep); err != nil {
		t.Fatal(err)
	}
	if dryRep.Applied || dryRep.Summary.Composers.Update != 1 || dryRep.Summary.Works.Create != 1 || dryRep.Summary.Recordings.Create != 1 {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}

	// Verify DB untouched after dry-run.
	roDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var workCount int
	if err := roDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gallery_works`).Scan(&workCount); err != nil {
		t.Fatal(err)
	}
	_ = roDB.Close()
	if workCount != 0 {
		t.Fatalf("dry-run wrote %d gallery_works rows, want 0", workCount)
	}

	// 2. Apply: writes all rows and preserves Pop studio_total_override/celebrated_studio_at.
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--apply", "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("apply exit = %d, stderr = %s", code, errBuf.String())
	}
	var applyRep classicalSeedReport
	if err := json.Unmarshal(out.Bytes(), &applyRep); err != nil {
		t.Fatal(err)
	}
	if !applyRep.Applied || applyRep.Summary.ReleaseContents.Create != 1 {
		t.Fatalf("unexpected apply report: %+v", applyRep)
	}

	// 3. Re-run apply: idempotent (all updates, 0 creates).
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--apply", "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("re-apply exit = %d, stderr = %s", code, errBuf.String())
	}
	var reApplyRep classicalSeedReport
	if err := json.Unmarshal(out.Bytes(), &reApplyRep); err != nil {
		t.Fatal(err)
	}
	if reApplyRep.Summary.Works.Create != 0 || reApplyRep.Summary.Works.Update != 1 || reApplyRep.Summary.Recordings.Update != 1 {
		t.Fatalf("re-apply not idempotent: %+v", reApplyRep)
	}

	// Verify Pop fields on art-bach preserved.
	checkDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	var override int
	var era, cel string
	if err := checkDB.QueryRowContext(ctx,
		`SELECT studio_total_override, era, celebrated_studio_at FROM gallery_artist_profiles WHERE artist_id = 'art-bach'`).
		Scan(&override, &era, &cel); err != nil {
		t.Fatal(err)
	}
	if override != 5 || era != "baroque" || cel != ts {
		t.Fatalf("art-bach profile = (%d, %q, %q)", override, era, cel)
	}

	// 4. Reject missing Core release_id and missing Core artist_id (no auto-creation).
	badRelPath := filepath.Join(t.TempDir(), "bad_rel.yaml")
	if err := os.WriteFile(badRelPath, []byte(`
release_profiles:
  - release_id: rel-does-not-exist
    is_box_set: false
`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", badRelPath, "--apply"}, &out, &errBuf); code == ExitOK {
		t.Fatal("expected error for missing release_id")
	}
	if !strings.Contains(errBuf.String(), "rel-does-not-exist") {
		t.Fatalf("stderr = %s", errBuf.String())
	}

	badArtPath := filepath.Join(t.TempDir(), "bad_art.yaml")
	if err := os.WriteFile(badArtPath, []byte(`
composers:
  - artist_id: art-missing
    era: romantic
`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", badArtPath, "--apply"}, &out, &errBuf); code == ExitOK {
		t.Fatal("expected error for missing artist_id")
	}
	if !strings.Contains(errBuf.String(), "art-missing") {
		t.Fatalf("stderr = %s", errBuf.String())
	}

	// 5. Refuse implicit reclassification of existing pop release.
	popPath := filepath.Join(t.TempDir(), "pop_reclass.yaml")
	if err := os.WriteFile(popPath, []byte(`
release_profiles:
  - release_id: rel-pop
    is_box_set: false
`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", popPath, "--apply"}, &out, &errBuf); code == ExitOK {
		t.Fatal("expected error when attempting to reclassify pop release")
	}
	if !strings.Contains(errBuf.String(), "repertoire") {
		t.Fatalf("stderr = %s", errBuf.String())
	}
}

func TestClassicalSeedConfirmReclassifyAndPopArtistIsolation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "reclass.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}

	ts := "2027-01-02T00:00:00Z"
	for _, stmt := range []string{
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-pop', 'Pop Singer', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-karajan', 'Herbert von Karajan', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-beethoven', 'Ludwig van Beethoven', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES ('rel-pop', 'Pop Album', 2020, 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES ('rel-karajan', 'Beethoven Sym 5', 2018, 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('rel-pop', 'art-pop', 1, 'main', 'Pop Singer')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('rel-karajan', 'art-karajan', 1, 'main', 'Herbert von Karajan')`,
		`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES ('item-pop', 'rel-pop', 'digital', 'active', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES ('item-karajan', 'rel-karajan', 'digital', 'active', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, album_fingerprint, created_at, updated_at) VALUES ('copy-karajan', 'item-karajan', 'tidy_archive', 'sha256:abc', '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_covers (id, release_id, rel_path, mime_type, dominant_rgb, sha256, created_at) VALUES ('cov-karajan', 'rel-karajan', 'by-sha256/aa/aa.jpg', 'image/jpeg', '200,160,100', 'sha256-cov', '` + ts + `')`,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, tracklist_json, archive_source, created_at, updated_at) VALUES ('rel-pop', 'pop', '[]', 'local_audio', '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_release_profiles (release_id, repertoire, tracklist_json, archive_source, created_at, updated_at) VALUES ('rel-karajan', 'pop', '[{"disc_number":1,"track_number":1,"title":"I. Allegro con brio"}]', 'local_audio', '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_works (id, kind, title, primary_artist_id, created_at, updated_at) VALUES ('work-old-pop-karajan', 'album', 'Beethoven Sym 5', 'art-karajan', '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_recordings (id, work_id, performers_json, created_at, updated_at) VALUES ('rec-old-pop-karajan', 'work-old-pop-karajan', '[]', '` + ts + `', '` + ts + `')`,
		`INSERT INTO gallery_release_contents (id, release_id, recording_id, position) VALUES ('rc-old-pop-karajan', 'rel-karajan', 'rec-old-pop-karajan', 1)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	seedYAML := `
schema_version: 1
composers:
  - artist_id: art-beethoven
    era: classical
    birth_year: 1770
    death_year: 1827
    bio_short: "德意志作曲家，维也纳古典乐派集大成者。"
works:
  - id: w-beethoven-5
    composer_artist_id: art-beethoven
    title: C小调第五交响曲
    nickname: 命运
    catalogue_system: Op.
    catalogue_number: "67"
recordings:
  - id: rec-b5-karajan
    work_id: w-beethoven-5
    performers:
      - role: conductor
        name: Herbert von Karajan
        artist_id: art-karajan
    recording_year_start: 1961
    audio_channel: stereo
release_profiles:
  - release_id: rel-karajan
    repertoire: classical
    is_box_set: false
    disc_count: 1
release_contents:
  - id: rc-b5-karajan
    release_id: rel-karajan
    recording_id: rec-b5-karajan
    position: 1
    disc_start: 1
    track_start: 1
    disc_end: 1
    track_end: 4
`
	seedPath := filepath.Join(t.TempDir(), "karajan.yaml")
	if err := os.WriteFile(seedPath, []byte(seedYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	// Without --confirm-reclassify: must refuse and leave DB unchanged.
	var out, errBuf bytes.Buffer
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--apply"}, &out, &errBuf); code == ExitOK {
		t.Fatal("expected refusal without --confirm-reclassify")
	}
	if !strings.Contains(errBuf.String(), "confirm-reclassify") {
		t.Fatalf("stderr = %s", errBuf.String())
	}

	// With --confirm-reclassify: succeeds, cleans old album link, preserves cover/tracklist/assets.
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--apply", "--confirm-reclassify", "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("reclassify apply exit = %d, stderr = %s", code, errBuf.String())
	}

	// Re-run WITHOUT --confirm-reclassify is now idempotent (already classical).
	out.Reset()
	errBuf.Reset()
	if code := RunClassical([]string{"seed", "--db", dbPath, "--file", seedPath, "--apply", "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("idempotent re-apply exit = %d, stderr = %s", code, errBuf.String())
	}

	checkDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()

	// Verify old album work/recording/content removed, cover/tracklist/asset preserved.
	var oldWorkCnt, oldRecCnt, covCnt, copyCnt int
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gallery_works WHERE id = 'work-old-pop-karajan'`).Scan(&oldWorkCnt); err != nil {
		t.Fatal(err)
	}
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gallery_recordings WHERE id = 'rec-old-pop-karajan'`).Scan(&oldRecCnt); err != nil {
		t.Fatal(err)
	}
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM gallery_covers WHERE id = 'cov-karajan' AND release_id = 'rel-karajan'`).Scan(&covCnt); err != nil {
		t.Fatal(err)
	}
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_digital_copies WHERE id = 'copy-karajan'`).Scan(&copyCnt); err != nil {
		t.Fatal(err)
	}
	if oldWorkCnt != 0 || oldRecCnt != 0 || covCnt != 1 || copyCnt != 1 {
		t.Fatalf("post-reclassify counts = (oldWork=%d, oldRec=%d, cov=%d, copy=%d)", oldWorkCnt, oldRecCnt, covCnt, copyCnt)
	}
	var tlJSON, archiveSrc, rep string
	if err := checkDB.QueryRowContext(ctx, `SELECT repertoire, tracklist_json, archive_source FROM gallery_release_profiles WHERE release_id = 'rel-karajan'`).Scan(&rep, &tlJSON, &archiveSrc); err != nil {
		t.Fatal(err)
	}
	if rep != "classical" || archiveSrc != "local_audio" || !strings.Contains(tlJSON, "Allegro con brio") {
		t.Fatalf("preserved profile mismatch: rep=%q src=%q tl=%q", rep, archiveSrc, tlJSON)
	}

	// Verify Pop Hall excludes reclassified release/artist AND pure-classical composer.
	ledger := NewLedgerService(checkDB)
	assets := NewAssetService(checkDB)
	gSvc := NewGalleryService(checkDB, ledger, assets)
	popAlbums, err := gSvc.ListPopAlbums(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(popAlbums.Albums) != 1 || popAlbums.Albums[0].Title != "Pop Album" {
		t.Fatalf("unexpected pop albums after reclassify: %+v", popAlbums.Albums)
	}
	popArtists, err := gSvc.ListPopArtists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(popArtists.Artists) != 1 || popArtists.Artists[0].ArtistID != "art-pop" {
		t.Fatalf("unexpected pop artists after reclassify (classical composer leaked?): %+v", popArtists.Artists)
	}

	// Verify Classical Hall contains composer and work with inherited cover.
	cSvc := NewClassicalService(checkDB, ledger, assets)
	composers, err := cSvc.ListComposers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(composers.Composers) != 1 || composers.Composers[0].ArtistID != "art-beethoven" {
		t.Fatalf("unexpected composers: %+v", composers.Composers)
	}
	works, err := cSvc.ListWorks(ctx, ClassicalWorksFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(works.Works) != 1 || works.Works[0].WorkID != "w-beethoven-5" {
		t.Fatalf("unexpected classical works: %+v", works.Works)
	}
	cw, err := cSvc.GetComposerWorks(ctx, "art-beethoven")
	if err != nil {
		t.Fatal(err)
	}
	if cw.Composer.BioShort == nil || *cw.Composer.BioShort != "德意志作曲家，维也纳古典乐派集大成者。" {
		t.Fatalf("expected composer bio_short, got %+v", cw.Composer.BioShort)
	}
	if len(cw.Works) != 1 || cw.Works[0].CoverURL == nil || *cw.Works[0].CoverURL != "/api/v1/gallery/covers/cov-karajan" {
		t.Fatalf("expected inherited work cover_url on composer works, got %+v", cw.Works)
	}
	wd, err := cSvc.GetWorkDetail(ctx, "w-beethoven-5")
	if err != nil {
		t.Fatal(err)
	}
	if wd.Work.Nickname == nil || *wd.Work.Nickname != "命运" {
		t.Fatalf("expected work nickname 命运, got %+v", wd.Work.Nickname)
	}
	if len(wd.Recordings) != 1 || len(wd.Recordings[0].Releases) != 1 || len(wd.Recordings[0].Releases[0].Tracks) != 1 {
		t.Fatalf("expected 1 release track on work detail, got %+v", wd.Recordings)
	}
	if wd.Recordings[0].Releases[0].Tracks[0].Title != "I. Allegro con brio" {
		t.Fatalf("unexpected release track title: %+v", wd.Recordings[0].Releases[0].Tracks[0])
	}
}

func TestTidyPlanRepertoireValidationAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	inbox := filepath.Join(tmp, "inbox")
	lib := filepath.Join(tmp, "lib")
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}

	// --repertoire classical without --claim / --attach-item must return ExitUsage.
	var out, errBuf bytes.Buffer
	if code := RunTidy([]string{"plan", "--dir", inbox, "--archive-root", lib, "--repertoire", "classical"}, &out, &errBuf); code != ExitUsage {
		t.Fatalf("expected ExitUsage for --repertoire classical without claim/attach, got %d (stderr=%s)", code, errBuf.String())
	}

	// Invalid --repertoire value must return ExitUsage.
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{"plan", "--dir", inbox, "--archive-root", lib, "--repertoire", "jazz", "--claim", "--kind", "digital"}, &out, &errBuf); code != ExitUsage {
		t.Fatalf("expected ExitUsage for invalid --repertoire, got %d (stderr=%s)", code, errBuf.String())
	}

	// applyTidyLedgerAndAsset with Repertoire="classical" writes gallery_release_profiles.repertoire='classical'.
	ctx := context.Background()
	dbPath := filepath.Join(tmp, "tidy-classical.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	targetDir := filepath.Join(lib, "Karajan", "2018 - Sym")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := tidy.TidyManifest{
		SchemaVersion:    tidy.ManifestSchemaVersion,
		ArchiveRootID:    "library",
		TargetRelDir:     "Karajan/2018 - Sym",
		AlbumArtist:      "Herbert von Karajan",
		AlbumTitle:       "Symphony No. 5",
		Year:             2018,
		AlbumFingerprint: "sha256:test-classical-fp",
		CollectionIntent: tidy.CollectionIntent{
			Claim:      true,
			Kind:       "digital",
			Repertoire: "classical",
		},
	}
	if err := applyTidyLedgerAndAsset(ctx, dbPath, "sha256:req-classical-1", 0, targetDir, manifest); err != nil {
		t.Fatalf("applyTidyLedgerAndAsset: %v", err)
	}

	roDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer roDB.Close()
	var rep string
	if err := roDB.QueryRowContext(ctx, `SELECT repertoire FROM gallery_release_profiles`).Scan(&rep); err != nil {
		t.Fatalf("expected gallery_release_profiles row: %v", err)
	}
	if rep != "classical" {
		t.Fatalf("repertoire = %q, want classical", rep)
	}
}
