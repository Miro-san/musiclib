package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
