package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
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
