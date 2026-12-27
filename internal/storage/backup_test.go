package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// seedDesignStatsFixture inserts the synthetic fixture from DEV-003 §3.3
// verbatim: 陶喆 / David Tao, two releases (R1 physical x2, R2 digital x1).
func seedDesignStatsFixture(t *testing.T, db *sql.DB) {
	t.Helper()
	statements := []string{
		`INSERT INTO artists (id, canonical_name, disambiguation, notes, version, created_at, updated_at)
		 VALUES ('11111111-1111-4111-8111-111111111111','David Tao',NULL,NULL,1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO artist_aliases (id, artist_id, alias, kind, locale, source_metadata_id, created_at)
		 VALUES ('22222222-2222-4222-8222-222222222222','11111111-1111-4111-8111-111111111111','陶喆','personal','zh',NULL,'2026-12-26T02:00:00Z')`,
		`INSERT INTO display_preferences (id, entity_type, entity_id, field, value, reason, decided_at, created_at, updated_at)
		 VALUES ('33333333-3333-4333-8333-333333333333','artist','11111111-1111-4111-8111-111111111111','display_name','陶喆','个人偏好','2026-12-26T02:00:00Z','2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO releases (id, title, label, catalog_number, barcode, release_year, year_precision, release_date_text, country, format, status, notes, version, created_at, updated_at)
		 VALUES ('44444444-4444-4444-8444-444444444444','David Tao','Shock Records','SR-1997','4710149620972',1997,'exact',NULL,'TW','CD','confirmed',NULL,1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
		 VALUES ('44444444-4444-4444-8444-444444444444','11111111-1111-4111-8111-111111111111',1,'main','David Tao')`,
		`INSERT INTO releases (id, title, label, catalog_number, barcode, release_year, year_precision, release_date_text, country, format, status, notes, version, created_at, updated_at)
		 VALUES ('55555555-5555-4555-8555-555555555555','David Tao (Digital)','Shock Records',NULL,NULL,2020,'exact',NULL,'TW','Digital','confirmed',NULL,1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO collection_items (id, release_id, kind, acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, version, created_at, updated_at)
		 VALUES ('66666666-6666-4666-8666-666666666666','44444444-4444-4444-8444-444444444444','physical','shop','2026-12-20',4500,'TWD','near_mint','A-03',NULL,1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO collection_items (id, release_id, kind, acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, version, created_at, updated_at)
		 VALUES ('77777777-7777-4777-8777-777777777777','44444444-4444-4444-8444-444444444444','physical','gift',NULL,NULL,NULL,'good','A-03','第二张',1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
		`INSERT INTO collection_items (id, release_id, kind, acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, version, created_at, updated_at)
		 VALUES ('88888888-8888-4888-8888-888888888888','55555555-5555-4555-8555-555555555555','digital','digital_store','2026-12-21',3000,'TWD',NULL,NULL,'独立数字版',1,'2026-12-26T02:00:00Z','2026-12-26T02:00:00Z')`,
	}
	for _, stmt := range statements {
		mustExec(t, db, stmt)
	}
}

// Checklist 10: driver capability smoke test — VACUUM INTO snapshot.
func TestVACUUMINTOSnapshot(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedDesignStatsFixture(t, db)
	// Add one evidence row so the snapshot covers an append-only table too.
	insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)

	snapshotPath := filepath.Join(t.TempDir(), "snapshot.db")
	mustExec(t, db, `VACUUM INTO ?`, snapshotPath)

	// Open the snapshot as a normal database (re-validates migrations) and
	// compare row counts against the source database.
	snapshot, err := Open(ctx, snapshotPath)
	if err != nil {
		t.Fatalf("Open snapshot: %v", err)
	}
	defer snapshot.Close()

	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("snapshot integrity_check = %q, want ok", got)
	}

	tables := []string{
		"schema_migrations",
		"artists",
		"artist_aliases",
		"releases",
		"release_artists",
		"collection_items",
		"display_preferences",
		"source_metadata",
		"external_identities",
		"display_preference_history",
		"identity_decisions",
		"ledger_decisions",
		"idempotency_keys",
	}
	for _, table := range tables {
		want := countRows(t, db, table)
		got := countRows(t, snapshot, table)
		if got != want {
			t.Fatalf("snapshot table %s rows = %d, want %d (source)", table, got, want)
		}
	}

	// Spot-check the stats queries and migration state on the snapshot.
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM collection_items WHERE kind = 'physical'`); got != 2 {
		t.Fatalf("snapshot physical_items = %d, want 2", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(DISTINCT release_id) FROM collection_items`); got != 2 {
		t.Fatalf("snapshot distinct_releases = %d, want 2", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM collection_items WHERE kind = 'digital'`); got != 1 {
		t.Fatalf("snapshot digital_items = %d, want 1", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM schema_migrations`); got != LatestSchemaVersion {
		t.Fatalf("snapshot schema_migrations rows = %d, want %d", got, LatestSchemaVersion)
	}
}
