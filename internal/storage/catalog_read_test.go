package storage

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

// addAliasAndDisplayPref seeds an alias and a custom display preference for an
// artist. Only used inside temp test databases.
func seedAliasAndDisplayPref(t *testing.T, db *sql.DB, aliasID, artistID, alias, prefID, prefValue string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO artist_aliases (id, artist_id, alias, kind, created_at) VALUES (?, ?, ?, 'alternate', ?)`,
		aliasID, artistID, alias, fixtureTimestamp)
	mustExec(t, db,
		`INSERT INTO display_preferences (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
		 VALUES (?, 'artist', ?, 'display_name', ?, ?, ?, ?)`,
		prefID, artistID, prefValue, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
}

func TestCatalogLookupArtistMatchesCanonicalAliasAndDisplayPreference(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	insertArtist(t, db, fixtureArtistID, "David Tao")
	seedAliasAndDisplayPref(t, db, fixtureAliasID, fixtureArtistID, "陶喆", fixturePrefID, "陶喆 (David Tao)")

	cat := NewCatalog(db)
	got, err := cat.LookupArtist(ctx, "David Tao")
	if err != nil {
		t.Fatalf("LookupArtist canonical: %v", err)
	}
	if len(got.Matches) != 1 || got.Matches[0].ID != fixtureArtistID || got.Matches[0].MatchedVia != "canonical_name" ||
		got.Matches[0].DisplayName != "陶喆 (David Tao)" {
		t.Fatalf("canonical lookup = %+v", got.Matches)
	}
	got, err = cat.LookupArtist(ctx, " 陶喆 ")
	if err != nil {
		t.Fatalf("LookupArtist alias: %v", err)
	}
	if len(got.Matches) != 1 || got.Matches[0].ID != fixtureArtistID || got.Matches[0].MatchedVia != "alias" {
		t.Fatalf("alias lookup = %+v", got.Matches)
	}
	if got.Matches[0].DisplayName != "陶喆 (David Tao)" {
		t.Fatalf("alias display name = %q", got.Matches[0].DisplayName)
	}
}

func TestCatalogLookupArtistAmbiguousReturnsAllMatches(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	insertArtist(t, db, fixtureArtistID, "同名歌手")
	insertArtist(t, db, fixtureArtist2ID, "同名歌手")

	got, err := NewCatalog(db).LookupArtist(ctx, "同名歌手")
	if err != nil {
		t.Fatalf("LookupArtist: %v", err)
	}
	if len(got.Matches) != 2 {
		t.Fatalf("matches = %d, want 2 (ambiguous names are legal)", len(got.Matches))
	}
	if got.Matches[0].ID != fixtureArtistID || got.Matches[1].ID != fixtureArtist2ID {
		t.Fatalf("unexpected order/ids: %+v", got.Matches)
	}
}

func TestCatalogLookupArtistNoMatchAndEmpty(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	cat := NewCatalog(db)
	if got, err := cat.LookupArtist(ctx, "不存在"); err != nil || len(got.Matches) != 0 {
		t.Fatalf("no-match lookup = %+v err=%v", got, err)
	}
	if got, err := cat.LookupArtist(ctx, "   "); err != nil || len(got.Matches) != 0 {
		t.Fatalf("blank lookup = %+v err=%v", got, err)
	}
}

func TestCatalogLookupReleaseByTitleAndArtist(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertArtist(t, db, fixtureArtist2ID, "Other Artist")
	insertRelease(t, db, fixtureRelease1ID, "I'm OK", 1999)
	insertRelease(t, db, fixtureRelease2ID, "I'm OK", 2000)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`, fixtureRelease1ID, fixtureArtistID)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`, fixtureRelease2ID, fixtureArtistID)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'Other Artist')`, fixtureRelease1ID, fixtureArtist2ID)

	cat := NewCatalog(db)
	got, err := cat.LookupRelease(ctx, "I'm OK", fixtureArtistID)
	if err != nil {
		t.Fatalf("LookupRelease: %v", err)
	}
	if len(got.Matches) != 2 {
		t.Fatalf("matches = %d, want 2 same-title releases for the same artist", len(got.Matches))
	}
	if got.Matches[0].ID != fixtureRelease1ID || got.Matches[0].ReleaseYear != 1999 || got.Matches[1].ID != fixtureRelease2ID {
		t.Fatalf("unexpected matches: %+v", got.Matches)
	}
	other, err := cat.LookupRelease(ctx, "I'm OK", "no-such-artist")
	if err != nil || len(other.Matches) != 0 {
		t.Fatalf("unknown artist lookup = %+v err=%v", other, err)
	}
	if _, err := cat.LookupRelease(ctx, "", fixtureArtistID); err != nil {
		t.Fatalf("empty title: %v", err)
	}
}

func TestCatalogLookupsAreReadOnly(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	insertArtist(t, db, fixtureArtistID, "David Tao")
	seedAliasAndDisplayPref(t, db, fixtureAliasID, fixtureArtistID, "陶喆", fixturePrefID, "陶喆")
	insertRelease(t, db, fixtureRelease1ID, "I'm OK", 1999)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`, fixtureRelease1ID, fixtureArtistID)

	countAll := func() map[string]int {
		out := map[string]int{}
		for _, tbl := range []string{"artists", "artist_aliases", "releases", "release_artists", "display_preferences", "identity_decisions", "external_identities", "source_metadata", "idempotency_keys"} {
			out[tbl] = queryInt(t, db, `SELECT COUNT(*) FROM `+tbl)
		}
		return out
	}
	before := countAll()

	cat := NewCatalog(db)
	if _, err := cat.LookupArtist(ctx, "陶喆"); err != nil {
		t.Fatalf("LookupArtist: %v", err)
	}
	if _, err := cat.LookupRelease(ctx, "I'm OK", fixtureArtistID); err != nil {
		t.Fatalf("LookupRelease: %v", err)
	}

	after := countAll()
	for tbl, n := range before {
		if after[tbl] != n {
			t.Fatalf("table %s row count changed %d -> %d during read-only lookups", tbl, n, after[tbl])
		}
	}
	// Also verify the catalog satisfies the core.CatalogReader interface.
	var _ core.CatalogReader = cat
}

func TestCatalogLookupReleaseMetadataFields(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	t.Cleanup(func() { _ = db.Close() })
	insertArtist(t, db, fixtureArtistID, "David Tao")
	mustExec(t, db, `INSERT INTO releases (id, title, catalog_number, label, country, format, release_year, status, version, created_at, updated_at)
		VALUES (?, 'I''m OK', 'TEST-JP', 'Shock', 'JP', 'CD', 1999, 'confirmed', 1, ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, db, `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', 'David Tao')`,
		fixtureRelease1ID, fixtureArtistID)

	got, err := NewCatalog(db).LookupRelease(ctx, "I'm OK", fixtureArtistID)
	if err != nil {
		t.Fatalf("LookupRelease: %v", err)
	}
	if len(got.Matches) != 1 {
		t.Fatalf("matches len = %d, want 1", len(got.Matches))
	}
	m := got.Matches[0]
	if m.CatalogNumber != "TEST-JP" || m.Label != "Shock" || m.Country != "JP" || m.Format != "CD" {
		t.Fatalf("unexpected release metadata fields: %+v", m)
	}
}
