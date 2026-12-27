package storage

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

const goodMigration002 = `
CREATE TABLE migration_probe (
    id   TEXT PRIMARY KEY,
    note TEXT NOT NULL
);
INSERT INTO migration_probe (id, note) VALUES ('probe-1', 'applied-by-002');
`

const badMigration002 = `
CREATE TABLE should_rollback (id TEXT PRIMARY KEY);
INSERT INTO should_rollback (id) VALUES ('x');
INSERT INTO missing_table_for_failure (id) VALUES ('boom');
`

func fixtureMigrationsWith002(t *testing.T, sql002 string) fstest.MapFS {
	t.Helper()
	initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read embedded 001_initial.sql: %v", err)
	}
	return fstest.MapFS{
		"001_initial.sql": &fstest.MapFile{Data: initial},
		"002_probe.sql":   &fstest.MapFile{Data: []byte(sql002)},
	}
}

// openV1FixtureWithData opens a database migrated ONLY to schema version 1
// (initial only, via an explicit 001-only fsys) and seeds a small
// deterministic fixture. Tests that exercise a pending 002 use this base.
func openV1FixtureWithData(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "musiclib-v1.db")
	db, err := openRaw(context.Background(), path)
	if err != nil {
		t.Fatalf("openRaw(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read embedded 001_initial.sql: %v", err)
	}
	if err := Migrate(context.Background(), db, fstest.MapFS{
		"001_initial.sql": &fstest.MapFile{Data: initial},
	}); err != nil {
		t.Fatalf("migrate v1 fixture: %v", err)
	}
	insertArtist(t, db, fixtureArtistID, "David Tao")
	insertRelease(t, db, fixtureRelease1ID, "David Tao", 1997)
	insertCollectionItem(t, db, fixtureItem1ID, fixtureRelease1ID, "physical")
	insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)
	return db, path
}

func assertV1DataUnchanged(t *testing.T, db *sql.DB) {
	t.Helper()
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 1 {
		t.Fatalf("schema_migrations rows = %d, want 1", n)
	}
	if v := queryInt(t, db, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
		t.Fatalf("schema version = %d, want 1", v)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'migration_probe'`); n != 0 {
		t.Fatalf("migration_probe table should not exist, count = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'should_rollback'`); n != 0 {
		t.Fatalf("should_rollback table survived rollback, count = %d", n)
	}
	if got := queryString(t, db, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("artist name = %q, want %q", got, "David Tao")
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); n != 1 {
		t.Fatalf("collection_items rows = %d, want 1", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM source_metadata`); n != 1 {
		t.Fatalf("source_metadata rows = %d, want 1", n)
	}
}

// B1 negative: backup failure blocks all migrations (fail-closed). B1 positive:
// a verified backup is created before the migration is applied.
func TestB1BackupFailureBlocksMigration(t *testing.T) {
	ctx := context.Background()

	t.Run("existing backup target blocks all migrations", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		backupPath := filepath.Join(t.TempDir(), "occupied-backup.db")
		sentinel := []byte("pre-existing-backup")
		if err := os.WriteFile(backupPath, sentinel, 0o600); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		fixture := fixtureMigrationsWith002(t, goodMigration002)

		for attempt := 0; attempt < 2; attempt++ {
			err := MigrateWithBackup(ctx, db, fixture, backupPath)
			if !errors.Is(err, ErrBackupTargetExists) {
				t.Fatalf("attempt %d: error = %v, want ErrBackupTargetExists", attempt, err)
			}
			if !strings.Contains(err.Error(), "no migrations were applied") {
				t.Fatalf("attempt %d: error %q should say no migrations were applied", attempt, err.Error())
			}
			assertV1DataUnchanged(t, db)
			got, readErr := os.ReadFile(backupPath)
			if readErr != nil {
				t.Fatalf("read sentinel: %v", readErr)
			}
			if string(got) != string(sentinel) {
				t.Fatalf("attempt %d: existing backup target overwritten: %q", attempt, got)
			}
		}
	})

	t.Run("missing backup directory blocks all migrations", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		backupPath := filepath.Join(t.TempDir(), "missing-dir", "backup.db")
		fixture := fixtureMigrationsWith002(t, goodMigration002)

		err := MigrateWithBackup(ctx, db, fixture, backupPath)
		if err == nil {
			t.Fatal("MigrateWithBackup succeeded with missing backup directory, want error")
		}
		if !strings.Contains(err.Error(), "no migrations were applied") {
			t.Fatalf("error %q should say no migrations were applied", err.Error())
		}
		assertV1DataUnchanged(t, db)
		if _, statErr := os.Lstat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("backup path should not exist, lstat err = %v", statErr)
		}
	})

	t.Run("positive: verified backup then migration applies", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		backupPath := filepath.Join(t.TempDir(), "verified-pre-002.db")
		fixture := fixtureMigrationsWith002(t, goodMigration002)

		if err := MigrateWithBackup(ctx, db, fixture, backupPath); err != nil {
			t.Fatalf("MigrateWithBackup: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 2 {
			t.Fatalf("schema_migrations rows = %d, want 2", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); n != 1 {
			t.Fatalf("schema_migrations version 2 rows = %d, want 1", n)
		}
		if got := queryString(t, db, `SELECT note FROM migration_probe WHERE id = 'probe-1'`); got != "applied-by-002" {
			t.Fatalf("migration_probe note = %q, want applied-by-002", got)
		}
		if got := queryString(t, db, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
			t.Fatalf("existing artist changed by migration: %q", got)
		}

		// The backup is a verified v1 snapshot of the pre-migration state.
		snapshot := openSnapshotForTest(t, backupPath)
		if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("pre-migration backup integrity_check = %q, want ok", got)
		}
		if n := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); n != 1 {
			t.Fatalf("backup schema version = %d, want 1", n)
		}
		if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'migration_probe'`); n != 0 {
			t.Fatalf("backup should not contain migration_probe, count = %d", n)
		}
		if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM collection_items`); got != 1 {
			t.Fatalf("backup collection_items = %d, want 1", got)
		}
		restorePath := filepath.Join(t.TempDir(), "restored-pre-002.db")
		info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: 1})
		if err != nil {
			t.Fatalf("Restore(pre-migration backup): %v", err)
		}
		if info.SchemaVersion != 1 {
			t.Fatalf("restored backup schema version = %d, want 1", info.SchemaVersion)
		}
	})

	t.Run("positive: fresh database backs up version 0 then applies 001", func(t *testing.T) {
		db, _ := openRawFixtureDB(t)
		initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
		if err != nil {
			t.Fatalf("read embedded 001: %v", err)
		}
		fixture := fstest.MapFS{
			"001_initial.sql": &fstest.MapFile{Data: initial},
		}
		backupPath := filepath.Join(t.TempDir(), "fresh-v0.db")

		if err := MigrateWithBackup(ctx, db, fixture, backupPath); err != nil {
			t.Fatalf("MigrateWithBackup(fresh): %v", err)
		}
		if v := queryInt(t, db, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
			t.Fatalf("fresh db schema version after migration = %d, want 1", v)
		}
		if got := tableNames(t, db); len(got) != len(expectedV1Tables) {
			t.Fatalf("fresh db tables = %v, want %d approved tables", got, len(expectedV1Tables))
		}

		snapshot := openSnapshotForTest(t, backupPath)
		if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("fresh v0 backup integrity_check = %q, want ok", got)
		}
		if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`); n != 0 {
			t.Fatalf("fresh v0 backup user tables = %d, want 0", n)
		}
	})
}

// B2: migration SQL failure after a verified backup leaves the database at its
// pre-migration state and the backup intact and independently verifiable.
func TestB2MigrationFailureAfterBackup(t *testing.T) {
	ctx := context.Background()
	db, _ := openV1FixtureWithData(t)
	fixture := fixtureMigrationsWith002(t, badMigration002)
	backupPath := filepath.Join(t.TempDir(), "pre-002-backup.db")

	err := MigrateWithBackup(ctx, db, fixture, backupPath)
	if err == nil {
		t.Fatal("MigrateWithBackup succeeded with failing 002, want error")
	}
	if !strings.Contains(err.Error(), "migration failed after verified backup") {
		t.Fatalf("error %q should report migration failed after verified backup", err.Error())
	}
	if !strings.Contains(err.Error(), backupPath) {
		t.Fatalf("error %q should mention backup path %q", err.Error(), backupPath)
	}

	// Original database remains at v1 with all data untouched.
	assertV1DataUnchanged(t, db)
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); n != 0 {
		t.Fatalf("residual version 2 row after rollback: %d", n)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("source integrity_check after rollback = %q, want ok", got)
	}

	// Backup file exists, is intact, and independently openable/verifiable.
	backupSHA, _ := fileDigestForTest(t, backupPath)
	snapshot := openSnapshotForTest(t, backupPath)
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("pre-migration backup integrity_check = %q, want ok", got)
	}
	if n := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); n != 1 {
		t.Fatalf("backup schema version = %d, want 1", n)
	}
	if got := tableNames(t, snapshot); len(got) != len(expectedV1Tables) {
		t.Fatalf("backup tables = %v, want %d approved tables", got, len(expectedV1Tables))
	}
	if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'should_rollback'`); n != 0 {
		t.Fatalf("backup should not contain should_rollback, count = %d", n)
	}
	if got := queryString(t, snapshot, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("backup artist name = %q, want David Tao", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("backup collection_items = %d, want 1", got)
	}

	// Independent restore exercise proves the backup can be restored to a new
	// path and fully verified.
	restorePath := filepath.Join(t.TempDir(), "restored-from-failed-migration.db")
	info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: 1})
	if err != nil {
		t.Fatalf("Restore(pre-migration backup): %v", err)
	}
	if info.SchemaVersion != 1 {
		t.Fatalf("restored schema version = %d, want 1", info.SchemaVersion)
	}
	restored := openSnapshotForTest(t, restorePath)
	if got := queryString(t, restored, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("restored artist name = %q, want David Tao", got)
	}
	if got := queryInt(t, restored, `SELECT COUNT(*) FROM collection_items`); got != 1 {
		t.Fatalf("restored collection_items = %d, want 1", got)
	}

	// Re-running with the same backup path fails closed on the existing backup
	// and leaves both the database and the backup untouched.
	err2 := MigrateWithBackup(ctx, db, fixture, backupPath)
	if !errors.Is(err2, ErrBackupTargetExists) {
		t.Fatalf("second MigrateWithBackup error = %v, want ErrBackupTargetExists", err2)
	}
	assertV1DataUnchanged(t, db)
	afterSHA, _ := fileDigestForTest(t, backupPath)
	if afterSHA != backupSHA {
		t.Fatalf("backup changed after re-run: %s -> %s", backupSHA, afterSHA)
	}
}

const goodMigration003 = `
CREATE TABLE third_step (
    id   TEXT PRIMARY KEY,
    note TEXT NOT NULL
);
INSERT INTO third_step (id, note) VALUES ('third-1', 'applied-by-003');
`

const badMigration003 = `
CREATE TABLE third_step (id TEXT PRIMARY KEY);
INSERT INTO third_step (id) VALUES ('x');
INSERT INTO missing_table_for_failure (id) VALUES ('boom');
`

func fixtureMigrationsWith002And003(t *testing.T, sql002, sql003 string) fstest.MapFS {
	t.Helper()
	initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read embedded 001_initial.sql: %v", err)
	}
	return fstest.MapFS{
		"001_initial.sql": &fstest.MapFile{Data: initial},
		"002_probe.sql":   &fstest.MapFile{Data: []byte(sql002)},
		"003_step.sql":    &fstest.MapFile{Data: []byte(sql003)},
	}
}

// B4: with pending migrations 002 and 003, a failure in 003 rolls back the
// whole batch, so the database stays at v1 with no schema, migration-row or
// data residue from 002. A successful multi-migration batch commits all of
// its migrations together.
func TestB4MultiMigrationBatchAtomic(t *testing.T) {
	ctx := context.Background()

	t.Run("002 succeeds then 003 fails: database stays at v1", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		backupPath := filepath.Join(t.TempDir(), "pre-batch-backup.db")
		fixture := fixtureMigrationsWith002And003(t, goodMigration002, badMigration003)

		err := MigrateWithBackup(ctx, db, fixture, backupPath)
		if err == nil {
			t.Fatal("MigrateWithBackup succeeded with failing 003, want error")
		}
		if !strings.Contains(err.Error(), "migration failed after verified backup") {
			t.Fatalf("error %q should report migration failed after verified backup", err.Error())
		}
		if !strings.Contains(err.Error(), backupPath) {
			t.Fatalf("error %q should mention backup path %q", err.Error(), backupPath)
		}

		// No partial commit: version stays 1; schema_migrations has no 2/3 rows;
		// objects created by 002 and 003 are gone; data untouched.
		assertV1DataUnchanged(t, db)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 1 {
			t.Fatalf("schema_migrations rows = %d, want 1", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version IN (2, 3)`); n != 0 {
			t.Fatalf("residual schema_migrations rows for versions 2/3: %d", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('migration_probe', 'third_step')`); n != 0 {
			t.Fatalf("partial tables survived rollback: %d", n)
		}
		if got := tableNames(t, db); !reflect.DeepEqual(got, expectedV1Tables) {
			t.Fatalf("tables after batch rollback = %v, want %v", got, expectedV1Tables)
		}
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("source integrity_check after rollback = %q, want ok", got)
		}

		// The verified pre-migration backup is a v1 snapshot and restores.
		backupSHA, _ := fileDigestForTest(t, backupPath)
		snapshot := openSnapshotForTest(t, backupPath)
		if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("pre-migration backup integrity_check = %q, want ok", got)
		}
		if v := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
			t.Fatalf("backup schema version = %d, want 1", v)
		}
		restorePath := filepath.Join(t.TempDir(), "restored-pre-batch.db")
		info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: 1})
		if err != nil {
			t.Fatalf("Restore(pre-migration backup): %v", err)
		}
		if info.SchemaVersion != 1 {
			t.Fatalf("restored schema version = %d, want 1", info.SchemaVersion)
		}
		restored := openSnapshotForTest(t, restorePath)
		if got := queryString(t, restored, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
			t.Fatalf("restored artist name = %q, want David Tao", got)
		}

		// Re-running with the same backup path fails closed and changes nothing.
		err2 := MigrateWithBackup(ctx, db, fixture, backupPath)
		if !errors.Is(err2, ErrBackupTargetExists) {
			t.Fatalf("second MigrateWithBackup error = %v, want ErrBackupTargetExists", err2)
		}
		assertV1DataUnchanged(t, db)
		afterSHA, _ := fileDigestForTest(t, backupPath)
		if afterSHA != backupSHA {
			t.Fatalf("backup changed after re-run: %s -> %s", backupSHA, afterSHA)
		}

		// The connection pool stays usable after the rolled-back batch: the
		// same *sql.DB can apply a corrected batch with a fresh backup path.
		fixedFixture := fixtureMigrationsWith002And003(t, goodMigration002, goodMigration003)
		fixedBackup := filepath.Join(t.TempDir(), "pre-batch-fixed.db")
		if err := MigrateWithBackup(ctx, db, fixedFixture, fixedBackup); err != nil {
			t.Fatalf("MigrateWithBackup after rolled-back batch: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 3 {
			t.Fatalf("schema_migrations rows after corrected batch = %d, want 3", n)
		}
		if got := queryInt(t, db, `SELECT COUNT(*) FROM collection_items`); got != 1 {
			t.Fatalf("collection_items rows after corrected batch = %d, want 1", got)
		}
	})

	t.Run("positive: pending 002 and 003 commit together", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		backupPath := filepath.Join(t.TempDir(), "pre-batch-ok.db")
		fixture := fixtureMigrationsWith002And003(t, goodMigration002, goodMigration003)

		if err := MigrateWithBackup(ctx, db, fixture, backupPath); err != nil {
			t.Fatalf("MigrateWithBackup: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 3 {
			t.Fatalf("schema_migrations rows = %d, want 3", n)
		}
		if v := queryInt(t, db, `SELECT MAX(version) FROM schema_migrations`); v != 3 {
			t.Fatalf("schema version = %d, want 3", v)
		}
		if got := queryString(t, db, `SELECT note FROM migration_probe WHERE id = 'probe-1'`); got != "applied-by-002" {
			t.Fatalf("migration_probe note = %q, want applied-by-002", got)
		}
		if got := queryString(t, db, `SELECT note FROM third_step WHERE id = 'third-1'`); got != "applied-by-003" {
			t.Fatalf("third_step note = %q, want applied-by-003", got)
		}
		if got := queryString(t, db, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
			t.Fatalf("existing artist changed by migration: %q", got)
		}

		snapshot := openSnapshotForTest(t, backupPath)
		if v := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
			t.Fatalf("pre-migration backup schema version = %d, want 1", v)
		}
		if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('migration_probe', 'third_step')`); n != 0 {
			t.Fatalf("pre-migration backup should not contain 002/003 tables: %d", n)
		}

		// Nothing pending: MigrateWithBackup is a no-op and creates no backup.
		noopBackup := filepath.Join(t.TempDir(), "noop.db")
		if err := MigrateWithBackup(ctx, db, fixture, noopBackup); err != nil {
			t.Fatalf("no-op MigrateWithBackup: %v", err)
		}
		if _, statErr := os.Lstat(noopBackup); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("no-op MigrateWithBackup created a backup, lstat err = %v", statErr)
		}
	})
}

// TestMigrateWithBackupCleanupFailureBlocksMigration proves the fail-closed
// handling of a backup temp-cleanup residue inside MigrateWithBackup: the
// verified backup exists at backupPath, no migration is applied, and the
// cleanup error is reported (not silently dropped).
func TestMigrateWithBackupCleanupFailureBlocksMigration(t *testing.T) {
	ctx := context.Background()
	db, _ := openV1FixtureWithData(t)
	backupPath := filepath.Join(t.TempDir(), "pre-002-cleanup-fails.db")
	fixture := fixtureMigrationsWith002(t, goodMigration002)

	backupRemoveFile = func(string) error { return errors.New("injected cleanup failure") }
	t.Cleanup(func() { backupRemoveFile = os.Remove })

	err := MigrateWithBackup(ctx, db, fixture, backupPath)
	if err == nil {
		t.Fatal("MigrateWithBackup succeeded despite backup cleanup failure")
	}
	for _, want := range []string{
		"no migrations were applied",
		"could not be cleaned up",
		"injected cleanup failure",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q should contain %q", err.Error(), want)
		}
	}
	if errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("cleanup failure must not be mapped to ErrBackupTargetExists: %v", err)
	}

	// No migration ran; the verified backup is intact at backupPath.
	assertV1DataUnchanged(t, db)
	snapshot := openSnapshotForTest(t, backupPath)
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("pre-migration backup integrity_check = %q, want ok", got)
	}
	if v := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
		t.Fatalf("backup schema version = %d, want 1", v)
	}

	// With cleanup restored, a retry using a fresh backup path migrates.
	backupRemoveFile = os.Remove
	retryBackup := filepath.Join(t.TempDir(), "pre-002-retry.db")
	if err := MigrateWithBackup(ctx, db, fixture, retryBackup); err != nil {
		t.Fatalf("MigrateWithBackup retry: %v", err)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); n != 1 {
		t.Fatalf("schema_migrations version 2 rows = %d, want 1", n)
	}
}

func TestMigrateWithBackupValidationBeforeBackup(t *testing.T) {
	ctx := context.Background()

	t.Run("checksum mismatch fails before creating a backup", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		mustExec(t, db, `UPDATE schema_migrations SET checksum = '0000000000000000000000000000000000000000000000000000000000000000' WHERE version = 1`)
		backupPath := filepath.Join(t.TempDir(), "should-not-be-created.db")
		err := MigrateWithBackup(ctx, db, fixtureMigrationsWith002(t, goodMigration002), backupPath)
		if !errors.Is(err, ErrMigrationChecksumMismatch) {
			t.Fatalf("error = %v, want ErrMigrationChecksumMismatch", err)
		}
		if _, statErr := os.Lstat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("backup should not be created on validation failure, lstat err = %v", statErr)
		}
	})

	t.Run("schema too new fails before creating a backup", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		mustExec(t, db,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (999, 'future', 'deadbeef', ?)`,
			fixtureTimestamp)
		backupPath := filepath.Join(t.TempDir(), "should-not-be-created.db")
		err := MigrateWithBackup(ctx, db, fixtureMigrationsWith002(t, goodMigration002), backupPath)
		if !errors.Is(err, ErrSchemaTooNew) {
			t.Fatalf("error = %v, want ErrSchemaTooNew", err)
		}
		if _, statErr := os.Lstat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("backup should not be created on validation failure, lstat err = %v", statErr)
		}
	})
}
