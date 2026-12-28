package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

func dirListing(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		info, ierr := e.Info()
		if ierr != nil {
			t.Fatalf("info %s: %v", e.Name(), ierr)
		}
		out = append(out, e.Name()+":"+info.Mode().Type().String())
	}
	sort.Strings(out)
	return out
}

func TestOpenReadOnlyMissingDoesNotCreate(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "missing.db")
	_, err := OpenReadOnly(ctx, p)
	if err == nil {
		t.Fatal("OpenReadOnly succeeded for missing database")
	}
	if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing database file was created: %v", statErr)
	}
	if _, err := OpenReadOnly(ctx, ""); err == nil {
		t.Fatal("empty path accepted")
	}
	dir := t.TempDir()
	if _, err := OpenReadOnly(ctx, dir); err == nil {
		t.Fatal("directory accepted as database")
	}
}

func TestOpenReadOnlyRefusesWALCompanionsWithoutModifying(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	insertArtist(t, db, fixtureArtistID, "David Tao")
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		wal := dbPath + suffix
		content := []byte("wal-companion-" + suffix)
		if err := os.WriteFile(wal, content, 0o644); err != nil {
			t.Fatalf("write companion %s: %v", suffix, err)
		}
		before := dirListing(t, filepath.Dir(dbPath))
		_, openErr := OpenReadOnly(ctx, dbPath)
		if openErr == nil || !strings.Contains(openErr.Error(), "WAL companion") || !strings.Contains(openErr.Error(), "read-only mode refuses") {
			t.Fatalf("OpenReadOnly with %s: err=%v, want WAL companion refusal", suffix, openErr)
		}
		if got, rerr := os.ReadFile(wal); rerr != nil || string(got) != string(content) {
			t.Fatalf("companion %s changed: content=%q err=%v", suffix, got, rerr)
		}
		if got := dirListing(t, filepath.Dir(dbPath)); !reflect.DeepEqual(got, before) {
			t.Fatalf("directory listing changed: %v -> %v", before, got)
		}
		if err := os.Remove(wal); err != nil {
			t.Fatalf("remove companion: %v", err)
		}
	}
}

func TestOpenReadOnlyPathWithSpacesAndUnicode(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "歌词 目录", "catalog 库.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	insertArtist(t, db, fixtureArtistID, "David Tao")
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	ro, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly unicode/space path: %v", err)
	}
	defer ro.Close()
	cat := NewCatalog(ro)
	got, err := cat.LookupArtist(ctx, "David Tao")
	if err != nil || len(got.Matches) != 1 {
		t.Fatalf("lookup via unicode/space db path = %+v err=%v", got, err)
	}
}

func TestOpenReadOnlySymlinkResolvesRealDatabaseAndChecksRealWAL(t *testing.T) {
	ctx := context.Background()
	realDir := t.TempDir()
	realDB := filepath.Join(realDir, "catalog.db")
	db, err := Open(ctx, realDB)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	insertArtist(t, db, fixtureArtistID, "David Tao")
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	aliasDir := t.TempDir()
	aliasDB := filepath.Join(aliasDir, "alias.db")
	if err := os.Symlink(realDB, aliasDB); err != nil {
		t.Fatalf("symlink db: %v", err)
	}
	realBefore := dirListing(t, realDir)
	aliasBefore := dirListing(t, aliasDir)

	// Clean symlinked catalog opens read-only via the real path, with no side effects.
	ro, err := OpenReadOnly(ctx, aliasDB)
	if err != nil {
		t.Fatalf("OpenReadOnly(symlink): %v", err)
	}
	cat := NewCatalog(ro)
	got, err := cat.LookupArtist(ctx, "David Tao")
	if err != nil || len(got.Matches) != 1 || got.Matches[0].ID != fixtureArtistID {
		t.Fatalf("lookup via symlink db = %+v err=%v", got, err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("close ro: %v", err)
	}
	if !reflect.DeepEqual(realBefore, dirListing(t, realDir)) || !reflect.DeepEqual(aliasBefore, dirListing(t, aliasDir)) {
		t.Fatalf("symlink read-only open changed directories: real %v alias %v", dirListing(t, realDir), dirListing(t, aliasDir))
	}

	// A WAL companion at the REAL database location must be detected through the alias.
	for _, suffix := range []string{"-wal", "-shm"} {
		companion := realDB + suffix
		content := []byte("real-side-" + suffix)
		if err := os.WriteFile(companion, content, 0o644); err != nil {
			t.Fatalf("write real companion %s: %v", suffix, err)
		}
		_, openErr := OpenReadOnly(ctx, aliasDB)
		if openErr == nil || !strings.Contains(openErr.Error(), "WAL companion") || !strings.Contains(openErr.Error(), "real path") {
			t.Fatalf("symlink DB with real %s: err=%v, want WAL companion refusal naming real path", suffix, openErr)
		}
		if b, rerr := os.ReadFile(companion); rerr != nil || string(b) != string(content) {
			t.Fatalf("real companion %s modified: %q err=%v", suffix, b, rerr)
		}
		// No files created next to the alias (fail closed, zero side effects).
		if got := dirListing(t, aliasDir); !reflect.DeepEqual(got, aliasBefore) {
			t.Fatalf("alias dir changed during refusal: %v -> %v", aliasBefore, got)
		}
		if err := os.Remove(companion); err != nil {
			t.Fatalf("remove real companion: %v", err)
		}
	}

	// A companion next to the alias path is also refused (fail closed).
	aliasCompanion := aliasDB + "-wal"
	if err := os.WriteFile(aliasCompanion, []byte("alias-side"), 0o644); err != nil {
		t.Fatalf("write alias companion: %v", err)
	}
	if _, err := OpenReadOnly(ctx, aliasDB); err == nil || !strings.Contains(err.Error(), "WAL companion") {
		t.Fatalf("alias-side companion not refused: %v", err)
	}
	if err := os.Remove(aliasCompanion); err != nil {
		t.Fatalf("remove alias companion: %v", err)
	}

	// Broken symlink: error, target never created.
	missingTarget := filepath.Join(t.TempDir(), "missing-target.db")
	brokenAlias := filepath.Join(aliasDir, "broken.db")
	if err := os.Symlink(missingTarget, brokenAlias); err != nil {
		t.Fatalf("broken symlink: %v", err)
	}
	if _, err := OpenReadOnly(ctx, brokenAlias); err == nil {
		t.Fatal("OpenReadOnly accepted broken symlink")
	}
	if _, err := os.Stat(missingTarget); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("broken symlink target was created: %v", err)
	}
}

func TestOpenReadOnlyLeavesDirectoryUntouchedAndWorksInReadOnlyDir(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "catalog.db")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "I'm OK", 1999)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`, fixtureRelease1ID, fixtureArtistID)
	if err := db.Close(); err != nil {
		t.Fatalf("close setup db: %v", err)
	}
	beforeListing := dirListing(t, dir)
	if !reflect.DeepEqual(beforeListing, []string{"catalog.db:----------"}) {
		t.Fatalf("unexpected clean catalog listing: %v", beforeListing)
	}
	before, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat before: %v", err)
	}
	beforeContent, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}

	// Read-only directory + file: immutable read-only access must work and
	// create no -wal/-shm files.
	if err := os.Chmod(dbPath, 0o444); err != nil {
		t.Fatalf("chmod db: %v", err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
		_ = os.Chmod(dbPath, 0o644)
	})

	ro, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly on read-only dir: %v", err)
	}
	cat := NewCatalog(ro)
	artist, err := cat.LookupArtist(ctx, "David Tao")
	if err != nil || len(artist.Matches) != 1 || artist.Matches[0].ID != fixtureArtistID {
		t.Fatalf("read-only artist lookup = %+v err=%v", artist, err)
	}
	rel, err := cat.LookupRelease(ctx, "I'm OK", fixtureArtistID)
	if err != nil || len(rel.Matches) != 1 || rel.Matches[0].ID != fixtureRelease1ID {
		t.Fatalf("read-only release lookup = %+v err=%v", rel, err)
	}
	if _, err := ro.ExecContext(ctx, `INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('x','x',1,'t','t')`); err == nil {
		t.Fatal("write through OpenReadOnly succeeded, want failure")
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("close read-only db: %v", err)
	}

	afterListing := dirListing(t, dir)
	if !reflect.DeepEqual(beforeListing, afterListing) {
		t.Fatalf("directory listing changed: %v -> %v", beforeListing, afterListing)
	}
	after, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	afterContent, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if string(beforeContent) != string(afterContent) {
		t.Fatal("database file content changed by read-only open/query")
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("database metadata changed by read-only open/query: size %d->%d mod %v->%v",
			before.Size(), after.Size(), before.ModTime(), after.ModTime())
	}
}

func TestOpenQueryOnlyBehavior(t *testing.T) {
	ctx := context.Background()

	t.Run("missing empty and dir rejected without creating", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "missing.db")
		if _, err := OpenQueryOnly(ctx, p); err == nil {
			t.Fatal("OpenQueryOnly succeeded for missing db")
		}
		if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("missing db created: %v", statErr)
		}
		if _, err := OpenQueryOnly(ctx, ""); err == nil {
			t.Fatal("empty path accepted")
		}
		if _, err := OpenQueryOnly(ctx, t.TempDir()); err == nil {
			t.Fatal("directory accepted")
		}
	})

	t.Run("reads v4, rejects writes, and sees live WAL commits", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "live.db")
		rw, err := Open(ctx, dbPath)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer rw.Close()
		insertArtist(t, rw, fixtureArtistID, "Initial Artist")

		qo, err := OpenQueryOnly(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenQueryOnly: %v", err)
		}
		defer qo.Close()

		ver, err := SchemaVersion(ctx, qo)
		if err != nil || ver != LatestSchemaVersion {
			t.Fatalf("schema version = %d err=%v, want %d", ver, err, LatestSchemaVersion)
		}
		if _, err := qo.ExecContext(ctx, `INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('w','w',1,'t','t')`); err == nil {
			t.Fatal("write succeeded through OpenQueryOnly, want failure")
		}

		// Write through the concurrent writer connection and verify qo sees it.
		const secondArtistID = "00000000-0000-4000-8000-000000000099"
		insertArtist(t, rw, secondArtistID, "Concurrent Artist")

		var gotName string
		if err := qo.QueryRowContext(ctx, `SELECT canonical_name FROM artists WHERE id = ?`, secondArtistID).Scan(&gotName); err != nil {
			t.Fatalf("query newly committed row via OpenQueryOnly: %v", err)
		}
		if gotName != "Concurrent Artist" {
			t.Fatalf("got %q, want Concurrent Artist", gotName)
		}
	})

	t.Run("outdated schema returns ErrSchemaUpgradeRequired", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "old.db")
		raw, err := openRaw(ctx, dbPath)
		if err != nil {
			t.Fatalf("openRaw: %v", err)
		}
		all := EmbeddedMigrations()
		sqlV1, err := fs.ReadFile(all, "001_initial.sql")
		if err != nil {
			t.Fatalf("read 001_initial.sql: %v", err)
		}
		v1FS := fstest.MapFS{
			"001_initial.sql": &fstest.MapFile{Data: sqlV1},
		}
		if err := Migrate(ctx, raw, v1FS); err != nil {
			t.Fatalf("Migrate v1: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close old db: %v", err)
		}
		_, qoErr := OpenQueryOnly(ctx, dbPath)
		if !errors.Is(qoErr, ErrSchemaUpgradeRequired) {
			t.Fatalf("OpenQueryOnly(v1) err = %v, want ErrSchemaUpgradeRequired", qoErr)
		}
	})

	t.Run("uninitialized db returns ErrSchemaUpgradeRequired", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "empty.db")
		raw, err := openRaw(ctx, dbPath)
		if err != nil {
			t.Fatalf("openRaw: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close empty db: %v", err)
		}
		_, qoErr := OpenQueryOnly(ctx, dbPath)
		if !errors.Is(qoErr, ErrSchemaUpgradeRequired) {
			t.Fatalf("OpenQueryOnly(empty) err = %v, want ErrSchemaUpgradeRequired", qoErr)
		}
	})
}
