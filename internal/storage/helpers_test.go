package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fixtureArtistID    = "11111111-1111-4111-8111-111111111111"
	fixtureArtist2ID   = "11111111-1111-4111-8111-111111111112"
	fixtureAliasID     = "22222222-2222-4222-8222-222222222222"
	fixturePrefID      = "33333333-3333-4333-8333-333333333333"
	fixturePrefHistID  = "33333333-3333-4333-8333-333333333334"
	fixtureRelease1ID  = "44444444-4444-4444-8444-444444444444"
	fixtureRelease2ID  = "55555555-5555-4555-8555-555555555555"
	fixtureItem1ID     = "66666666-6666-4666-8666-666666666666"
	fixtureItem2ID     = "77777777-7777-4777-8777-777777777777"
	fixtureItem3ID     = "88888888-8888-4888-8888-888888888888"
	fixtureSourceID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	fixtureSource2ID   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	fixtureExtID       = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	fixtureDecisionID  = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	fixtureTimestamp   = "2026-12-26T02:00:00Z"
	fixturePayloadJSON = `{"title":"David Tao"}`
	fixtureContentHash = "sha256:fixture-hash-1"
)

// expectedV1Tables is the initial P0 table set from 001_initial.sql: 12 tables.
var expectedV1Tables = []string{
	"artist_aliases",
	"artists",
	"collection_items",
	"display_preference_history",
	"display_preferences",
	"external_identities",
	"idempotency_keys",
	"identity_decisions",
	"release_artists",
	"releases",
	"schema_migrations",
	"source_metadata",
}

// expectedTables is the full current table set after migration 008: 34 tables
// (28 base tables + 6 tables created by gallery_search_fts virtual table).
var expectedTables = []string{
	"artist_aliases",
	"artists",
	"asset_digital_copies",
	"asset_file_sets",
	"asset_files",
	"asset_storage_locations",
	"asset_verify_logs",
	"collection_items",
	"display_preference_history",
	"display_preferences",
	"external_identities",
	"gallery_activity",
	"gallery_artist_profiles",
	"gallery_covers",
	"gallery_recordings",
	"gallery_release_contents",
	"gallery_release_profiles",
	"gallery_search_fts",
	"gallery_search_fts_config",
	"gallery_search_fts_content",
	"gallery_search_fts_data",
	"gallery_search_fts_docsize",
	"gallery_search_fts_idx",
	"gallery_track_lyric_translations",
	"gallery_track_lyrics",
	"gallery_wishlist",
	"gallery_works",
	"idempotency_keys",
	"identity_decisions",
	"ledger_decisions",
	"release_artists",
	"releases",
	"schema_migrations",
	"source_metadata",
}

// openFixtureDB opens a migrated database under t.TempDir().
func openFixtureDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "musiclib.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

// openRawFixtureDB opens a database under t.TempDir() without migrations.
func openRawFixtureDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "musiclib.db")
	db, err := openRaw(context.Background(), path)
	if err != nil {
		t.Fatalf("openRaw(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("exec failed: %v\nquery: %s", err, query)
	}
}

func mustFailExec(t *testing.T, db *sql.DB, wantSubstr, query string, args ...any) {
	t.Helper()
	_, err := db.Exec(query, args...)
	if err == nil {
		t.Fatalf("expected error containing %q, but exec succeeded\nquery: %s", wantSubstr, query)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("error = %q, want substring %q\nquery: %s", err.Error(), wantSubstr, query)
	}
}

func queryInt(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("query failed: %v\nquery: %s", err, query)
	}
	return n
}

func queryString(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var s string
	if err := db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("query failed: %v\nquery: %s", err, query)
	}
	return s
}

func tableNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}
	return names
}

// insertArtist inserts a minimal valid artist row.
func insertArtist(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
		id, name, fixtureTimestamp, fixtureTimestamp)
}

// insertRelease inserts a minimal valid release row.
func insertRelease(t *testing.T, db *sql.DB, id, title string, year int) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO releases (id, title, release_year, version, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?)`,
		id, title, year, fixtureTimestamp, fixtureTimestamp)
}

// insertCollectionItem inserts a minimal valid collection item row.
func insertCollectionItem(t *testing.T, db *sql.DB, id, releaseID, kind string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO collection_items (id, release_id, kind, version, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?)`,
		id, releaseID, kind, fixtureTimestamp, fixtureTimestamp)
}

// insertSourceMetadata inserts a valid source_metadata row for an existing entity.
func insertSourceMetadata(t *testing.T, db *sql.DB, id, entityType, entityID string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO source_metadata
		 (id, entity_type, entity_id, provider, payload_json, content_hash, fetched_at, created_at)
		 VALUES (?, ?, ?, 'musicbrainz', ?, ?, ?, ?)`,
		id, entityType, entityID, fixturePayloadJSON, fixtureContentHash, fixtureTimestamp, fixtureTimestamp)
}

// insertExternalIdentity inserts a valid active external identity for an entity.
func insertExternalIdentity(t *testing.T, db *sql.DB, id, entityType, entityID string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO external_identities
		 (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
		 VALUES (?, 'musicbrainz', ?, ?, ?, 'active', ?, ?, ?)`,
		id, entityType, entityID, "ext-"+id, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
}

// insertDisplayPreference inserts a valid display preference for an existing entity.
func insertDisplayPreference(t *testing.T, db *sql.DB, id, entityType, entityID string) {
	t.Helper()
	mustExec(t, db,
		`INSERT INTO display_preferences
		 (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
		 VALUES (?, ?, ?, 'display_name', 'Display Name', ?, ?, ?)`,
		id, entityType, entityID, fixtureTimestamp, fixtureTimestamp, fixtureTimestamp)
}
