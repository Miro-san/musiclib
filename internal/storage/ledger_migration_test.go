package storage

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"testing"
	"testing/fstest"
)

func TestMigration002UpgradeFromV1WithBackup(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}
	backupDir := makeBackupDir(t, dbPath)

	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup upgrade v1->v2: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	v, err := SchemaVersion(ctx, upgraded)
	if err != nil || v != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", v, err, LatestSchemaVersion)
	}
	if got := queryString(t, upgraded, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("existing artist lost during upgrade: %q", got)
	}
	if got := queryInt(t, upgraded, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("existing collection_items = %d, want 1", got)
	}

	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v1-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v1 backup, got %v", entries)
	}
	snap := openSnapshotForTest(t, filepath.Join(backupDir, entries[0]))
	if sv, _ := SchemaVersion(ctx, snap); sv != 1 {
		t.Fatalf("backup schema version = %d, want 1", sv)
	}
}

func TestLedgerDecisionsConstraintsAndTriggers(t *testing.T) {
	db, _ := openFixtureDB(t)
	insertArtist(t, db, fixtureArtistID, "Artist")
	insertRelease(t, db, fixtureRelease1ID, "Release 1", 2020)
	insertRelease(t, db, fixtureRelease2ID, "Release 2", 2021)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")

	// Valid claim_collection decision.
	mustExec(t, db,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-1', 'claim_collection', 'collection_item', ?, ?, 'bought CD', '{"intent":"initial"}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Valid confirm_release decision.
	mustExec(t, db,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-2', 'confirm_release', 'release', ?, ?, 'checked obi', '{"barcode":"123"}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Duplicate claim_collection for the same item fails unique partial index.
	mustFailExec(t, db, "UNIQUE constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-dup', 'claim_collection', 'collection_item', ?, ?, 'dup', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Action / entity_type mismatch fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-chk1', 'claim_collection', 'release', ?, ?, 'bad', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// confirm_release with entity_id != release_id fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-chk2', 'confirm_release', 'release', ?, ?, 'bad', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Non-object evidence_json fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-ev', 'confirm_release', 'release', ?, ?, 'bad', '[]', 'owner', ?, ?)`,
		fixtureRelease2ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Blank reason fails CHECK.
	mustFailExec(t, db, "CHECK constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-rsn', 'confirm_release', 'release', ?, ?, '   ', '{}', 'owner', ?, ?)`,
		fixtureRelease2ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Mismatched release_id on claim_collection fails ref trigger.
	mustFailExec(t, db, "not found or release_id mismatch",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-mismatch', 'claim_collection', 'collection_item', ?, ?, 'bad rel', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease2ID, fixtureTimestamp, fixtureTimestamp)

	// Missing collection_item fails ref trigger.
	mustFailExec(t, db, "not found or release_id mismatch",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-missing', 'claim_collection', 'collection_item', 'no-such-item', ?, 'missing', '{}', 'owner', ?, ?)`,
		fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)

	// Append-only triggers forbid UPDATE and DELETE.
	mustFailExec(t, db, "ledger_decisions is append-only",
		`UPDATE ledger_decisions SET reason = 'edited' WHERE id = 'd-1'`)
	mustFailExec(t, db, "ledger_decisions is append-only",
		`DELETE FROM ledger_decisions WHERE id = 'd-1'`)

	// Delete protection trigger prevents removing a referenced collection_item.
	mustFailExec(t, db, "collection_item referenced by ledger_decisions",
		`DELETE FROM collection_items WHERE id = ?`, fixtureItem1ID)

	// Immutability trigger blocks changing kind or release_id on collection_items.
	mustFailExec(t, db, "collection_items.kind and release_id are immutable",
		`UPDATE collection_items SET kind = 'digital' WHERE id = ?`, fixtureItem1ID)
	mustFailExec(t, db, "collection_items.kind and release_id are immutable",
		`UPDATE collection_items SET release_id = ? WHERE id = ?`, fixtureRelease2ID, fixtureItem1ID)
	// Updating non-identity fields still succeeds.
	mustExec(t, db, `UPDATE collection_items SET notes = 'edited' WHERE id = ?`, fixtureItem1ID)
}

func TestOpenNoMigrateRejectsV1WithoutModifying(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}

	if opened, err := OpenNoMigrate(ctx, dbPath); err == nil {
		_ = opened.Close()
		t.Fatal("OpenNoMigrate succeeded on v1 DB, want ErrSchemaUpgradeRequired")
	} else if !errors.Is(err, ErrSchemaUpgradeRequired) {
		t.Fatalf("OpenNoMigrate err = %v, want ErrSchemaUpgradeRequired", err)
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	if sv, err := SchemaVersion(ctx, raw); err != nil || sv != 1 {
		t.Fatalf("schema version after OpenNoMigrate refusal = (%d, %v), want 1", sv, err)
	}
	if n := queryInt(t, raw, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ledger_decisions'`); n != 0 {
		t.Fatalf("ledger_decisions table unexpectedly created (count=%d)", n)
	}
}

func TestMigration003UpgradeFromV2WithBackup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v2.db")
	m1, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read 001: %v", err)
	}
	m2, err := fs.ReadFile(EmbeddedMigrations(), "002_ledger_decisions.sql")
	if err != nil {
		t.Fatalf("read 002: %v", err)
	}
	v2FS := fstest.MapFS{
		"001_initial.sql":          &fstest.MapFile{Data: m1},
		"002_ledger_decisions.sql": &fstest.MapFile{Data: m2},
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw v2: %v", err)
	}
	if err := Migrate(ctx, raw, v2FS); err != nil {
		_ = raw.Close()
		t.Fatalf("migrate v2: %v", err)
	}
	insertArtist(t, raw, fixtureArtistID, "David Tao")
	insertRelease(t, raw, fixtureRelease1ID, "David Tao", 1997)
	insertCollectionItem(t, raw, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, raw,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-v2-1', 'claim_collection', 'collection_item', ?, ?, 'initial claim', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	if err := raw.Close(); err != nil {
		t.Fatalf("close v2: %v", err)
	}

	backupDir := makeBackupDir(t, dbPath)
	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v2->v3: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", sv, err, LatestSchemaVersion)
	}
	if got := queryString(t, upgraded, `SELECT status FROM collection_items WHERE id = ?`, fixtureItem1ID); got != "active" {
		t.Fatalf("migrated item status = %q, want active", got)
	}
	if n := queryInt(t, upgraded, `SELECT COUNT(*) FROM ledger_decisions WHERE id = 'd-v2-1'`); n != 1 {
		t.Fatalf("existing ledger_decisions row lost: count=%d", n)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v2-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v2 backup, got %v", entries)
	}

	// Revocation triggers: revoked_at required when revoked; revoked is terminal/immutable.
	mustFailExec(t, upgraded, "revoked_at is required",
		`UPDATE collection_items SET status = 'revoked' WHERE id = ?`, fixtureItem1ID)
	mustExec(t, upgraded,
		`UPDATE collection_items SET status = 'revoked', revoked_at = ? WHERE id = ?`, fixtureTimestamp, fixtureItem1ID)
	mustFailExec(t, upgraded, "revoked item is immutable",
		`UPDATE collection_items SET status = 'active', revoked_at = NULL WHERE id = ?`, fixtureItem1ID)
	mustFailExec(t, upgraded, "revoked item is immutable",
		`UPDATE collection_items SET notes = 'cant edit' WHERE id = ?`, fixtureItem1ID)

	// New revoke_collection action allowed once per item; duplicate rejected.
	mustExec(t, upgraded,
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-rev-1', 'revoke_collection', 'collection_item', ?, ?, 'sold', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, upgraded, "UNIQUE constraint failed",
		`INSERT INTO ledger_decisions (id, action, entity_type, entity_id, release_id, reason, evidence_json, decided_by, decided_at, created_at)
		 VALUES ('d-rev-2', 'revoke_collection', 'collection_item', ?, ?, 'dup', '{}', 'owner', ?, ?)`,
		fixtureItem1ID, fixtureRelease1ID, fixtureTimestamp, fixtureTimestamp)
	mustFailExec(t, upgraded, "ledger_decisions is append-only",
		`DELETE FROM ledger_decisions WHERE id = 'd-rev-1'`)
}

func TestOpenForBackupAllowsV1AndRejectsV0AndNewer(t *testing.T) {
	ctx := context.Background()

	// v1 DB can be opened for backup without migrating.
	v1DB, v1Path := openV1FixtureWithData(t)
	if err := v1DB.Close(); err != nil {
		t.Fatalf("close v1: %v", err)
	}
	bDB, err := OpenForBackup(ctx, v1Path)
	if err != nil {
		t.Fatalf("OpenForBackup(v1): %v", err)
	}
	if sv, err := SchemaVersion(ctx, bDB); err != nil || sv != 1 {
		_ = bDB.Close()
		t.Fatalf("schema_version on v1 backup open = (%d, %v), want 1", sv, err)
	}
	dest := filepath.Join(t.TempDir(), "v1-backup.db")
	info, err := Backup(ctx, bDB, dest)
	_ = bDB.Close()
	if err != nil || info.SchemaVersion != 1 {
		t.Fatalf("Backup(v1) = (%+v, %v), want schema_version=1", info, err)
	}
	// Original DB must still be v1.
	raw, err := openRaw(ctx, v1Path)
	if err != nil {
		t.Fatalf("reopen v1 raw: %v", err)
	}
	defer raw.Close()
	if sv, err := SchemaVersion(ctx, raw); err != nil || sv != 1 {
		t.Fatalf("v1 schema_version after backup = (%d, %v), want 1", sv, err)
	}

	// Empty (v0) DB rejected with ErrSchemaTooOld.
	emptyPath := filepath.Join(t.TempDir(), "empty.db")
	eDB, err := openRaw(ctx, emptyPath)
	if err != nil {
		t.Fatalf("openRaw empty: %v", err)
	}
	_ = eDB.Close()
	if opened, err := OpenForBackup(ctx, emptyPath); !errors.Is(err, ErrSchemaTooOld) {
		if opened != nil {
			_ = opened.Close()
		}
		t.Fatalf("OpenForBackup(v0) err = %v, want ErrSchemaTooOld", err)
	}

	// Future schema_version rejected with ErrSchemaTooNew.
	futurePath := filepath.Join(t.TempDir(), "future.db")
	fDB, err := Open(ctx, futurePath)
	if err != nil {
		t.Fatalf("Open future: %v", err)
	}
	mustExec(t, fDB,
		`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (999, 'future', 'abc', ?)`,
		fixtureTimestamp)
	_ = fDB.Close()
	if opened, err := OpenForBackup(ctx, futurePath); !errors.Is(err, ErrSchemaTooNew) {
		if opened != nil {
			_ = opened.Close()
		}
		t.Fatalf("OpenForBackup(v999) err = %v, want ErrSchemaTooNew", err)
	}

	// Tampered checksum rejected with ErrMigrationChecksumMismatch.
	badPath := filepath.Join(t.TempDir(), "badsum.db")
	cDB, err := Open(ctx, badPath)
	if err != nil {
		t.Fatalf("Open badsum: %v", err)
	}
	mustExec(t, cDB, `UPDATE schema_migrations SET checksum = 'deadbeef' WHERE version = 1`)
	_ = cDB.Close()
	if opened, err := OpenForBackup(ctx, badPath); !errors.Is(err, ErrMigrationChecksumMismatch) {
		if opened != nil {
			_ = opened.Close()
		}
		t.Fatalf("OpenForBackup(badsum) err = %v, want ErrMigrationChecksumMismatch", err)
	}

	// Suppress unused sql import if refactored later.
	var _ *sql.DB = raw
}

func TestMigration004UpgradeFromV3WithBackup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v3.db")
	v3FS := fstest.MapFS{}
	for _, name := range []string{"001_initial.sql", "002_ledger_decisions.sql", "003_core_k6.sql"} {
		data, err := fs.ReadFile(EmbeddedMigrations(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v3FS[name] = &fstest.MapFile{Data: data}
	}

	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw v3: %v", err)
	}
	if err := Migrate(ctx, raw, v3FS); err != nil {
		_ = raw.Close()
		t.Fatalf("migrate v3: %v", err)
	}
	insertArtist(t, raw, fixtureArtistID, "David Tao")
	insertRelease(t, raw, fixtureRelease1ID, "David Tao", 1997)
	insertCollectionItem(t, raw, fixtureItem1ID, fixtureRelease1ID, "physical")
	if err := raw.Close(); err != nil {
		t.Fatalf("close v3: %v", err)
	}

	backupDir := makeBackupDir(t, dbPath)
	upgraded, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v3->v4: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want %d", sv, err, LatestSchemaVersion)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v3-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("expected one pre-migration v3 backup, got %v", entries)
	}

	// Verify asset_verify_logs is append-only and FK protections hold.
	mustExec(t, upgraded,
		`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at)
		 VALUES ('loc-1', 'nas', 'NAS', 'primary_library', ?, ?)`, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, upgraded,
		`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at)
		 VALUES ('copy-1', ?, 'cd_rip', ?, ?)`, fixtureItem1ID, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, upgraded,
		`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, verify_status, created_at, updated_at)
		 VALUES ('set-1', 'copy-1', 'loc-1', 'David Tao/1997 - David Tao', 'primary', 'verified', ?, ?)`, fixtureTimestamp, fixtureTimestamp)
	mustExec(t, upgraded,
		`INSERT INTO asset_verify_logs (id, file_set_id, result, checked_files, failed_files, detail_json, verified_at)
		 VALUES ('log-1', 'set-1', 'passed', 1, 0, '{}', ?)`, fixtureTimestamp)
	mustFailExec(t, upgraded, "asset_verify_logs is append-only",
		`UPDATE asset_verify_logs SET result = 'failed' WHERE id = 'log-1'`)
	mustFailExec(t, upgraded, "asset_verify_logs is append-only",
		`DELETE FROM asset_verify_logs WHERE id = 'log-1'`)
	mustFailExec(t, upgraded, "FOREIGN KEY constraint failed",
		`DELETE FROM collection_items WHERE id = ?`, fixtureItem1ID)
}
