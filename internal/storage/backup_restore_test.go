package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedBackupFixture seeds the design fixture plus extra synthetic rows so the
// database spans multiple pages (needed for meaningful structural-corruption
// tests) and covers append-only / identity tables.
func seedBackupFixture(t *testing.T, db *sql.DB) {
	t.Helper()
	seedDesignStatsFixture(t, db)
	insertSourceMetadata(t, db, fixtureSourceID, "artist", fixtureArtistID)
	insertExternalIdentity(t, db, fixtureExtID, "artist", fixtureArtistID)
	for i := 0; i < 120; i++ {
		id := fmt.Sprintf("99999999-9999-4999-8999-%012d", i)
		name := fmt.Sprintf("Backup Fixture Artist %03d", i)
		notes := strings.Repeat("x", 120)
		mustExec(t, db,
			`INSERT INTO artists (id, canonical_name, notes, version, created_at, updated_at)
			 VALUES (?, ?, ?, 1, ?, ?)`,
			id, name, notes, fixtureTimestamp, fixtureTimestamp)
	}
}

func fileDigestForTest(t *testing.T, path string) (string, int64) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), int64(len(data))
}

// openSnapshotForTest opens a database file read-only, independently of the
// production openReadOnly helper.
func openSnapshotForTest(t *testing.T, path string) *sql.DB {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("abs %q: %v", path, err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := url.Values{}
	q.Set("mode", "ro")
	u.RawQuery = q.Encode()
	db, err := sql.Open(sqliteDriverName, u.String())
	if err != nil {
		t.Fatalf("open snapshot %q: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatalf("ping snapshot %q: %v", path, err)
	}
	return db
}

func assertNotUsable(t *testing.T, path string) {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("abs %q: %v", path, err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := url.Values{}
	q.Set("mode", "ro")
	u.RawQuery = q.Encode()
	db, err := sql.Open(sqliteDriverName, u.String())
	if err != nil {
		return
	}
	defer db.Close()

	rows, err := db.Query(`PRAGMA integrity_check`)
	if err != nil {
		return
	}
	defer rows.Close()
	var results []string
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return
	}
	if len(results) == 1 && results[0] == "ok" {
		t.Fatalf("expected %q to be unusable, but integrity_check returned ok", path)
	}
}

func assertSnapshotMatchesSource(t *testing.T, snapshot, source *sql.DB) {
	t.Helper()
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("snapshot integrity_check = %q, want ok", got)
	}
	for _, table := range expectedTables {
		if got, want := countRows(t, snapshot, table), countRows(t, source, table); got != want {
			t.Fatalf("snapshot table %s rows = %d, source rows = %d", table, got, want)
		}
	}
}

func TestBackupFileName(t *testing.T) {
	cases := []struct {
		name    string
		version int
		at      time.Time
		want    string
	}{
		{
			name:    "approved example timestamp",
			version: 1,
			at:      time.Date(2026, 12, 26, 10, 52, 0, 0, time.UTC),
			want:    "musiclib-v1-20261226T105200Z.db",
		},
		{
			name:    "non-UTC time normalized to UTC",
			version: 2,
			at:      time.Date(2026, 12, 26, 18, 52, 0, 0, time.FixedZone("CST", 8*3600)),
			want:    "musiclib-v2-20261226T105200Z.db",
		},
		{
			name:    "version zero backup",
			version: 0,
			at:      time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			want:    "musiclib-v0-20260102T030405Z.db",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BackupFileName(tc.version, tc.at); got != tc.want {
				t.Fatalf("BackupFileName(%d, %v) = %q, want %q", tc.version, tc.at, got, tc.want)
			}
		})
	}
}

func TestBackupCreatesVerifiedSnapshot(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)
	// Leave a recent write in the WAL to confirm VACUUM INTO is WAL-safe.
	insertArtist(t, db, fixtureArtist2ID, "WAL Only Artist")

	sourceArtistCount := countRows(t, db, "artists")
	dest := filepath.Join(t.TempDir(), BackupFileName(1, time.Date(2026, 12, 26, 10, 52, 0, 0, time.UTC)))

	info, err := Backup(ctx, db, dest)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if info.Path != dest {
		t.Fatalf("BackupInfo.Path = %q, want %q", info.Path, dest)
	}
	if info.SchemaVersion != 1 {
		t.Fatalf("BackupInfo.SchemaVersion = %d, want 1", info.SchemaVersion)
	}
	actualSHA, actualSize := fileDigestForTest(t, dest)
	if info.SHA256 != actualSHA {
		t.Fatalf("BackupInfo.SHA256 = %q, want %q", info.SHA256, actualSHA)
	}
	if info.SizeBytes != actualSize || info.SizeBytes == 0 {
		t.Fatalf("BackupInfo.SizeBytes = %d, actual size = %d, want matching non-zero", info.SizeBytes, actualSize)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(dest + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("backup sidecar %s%s should not exist (err=%v)", dest, suffix, err)
		}
	}

	snapshot := openSnapshotForTest(t, dest)
	assertSnapshotMatchesSource(t, snapshot, db)
	if got := queryString(t, snapshot, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtist2ID); got != "WAL Only Artist" {
		t.Fatalf("WAL-resident artist missing from backup, got %q", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM collection_items WHERE kind = 'physical'`); got != 2 {
		t.Fatalf("backup physical_items = %d, want 2", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM source_metadata`); got != 1 {
		t.Fatalf("backup source_metadata rows = %d, want 1", got)
	}

	if got := countRows(t, db, "artists"); got != sourceArtistCount {
		t.Fatalf("source artists changed by backup: %d -> %d", sourceArtistCount, got)
	}
}

func TestBackupRefusesExistingTarget(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)

	dest := filepath.Join(t.TempDir(), "occupied.db")
	sentinel := []byte("do-not-overwrite")
	if err := os.WriteFile(dest, sentinel, 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, err := Backup(ctx, db, dest)
		if !errors.Is(err, ErrBackupTargetExists) {
			t.Fatalf("attempt %d: error = %v, want ErrBackupTargetExists", attempt, err)
		}
		if !strings.Contains(err.Error(), dest) {
			t.Fatalf("attempt %d: error %q should mention target path", attempt, err.Error())
		}
		got, readErr := os.ReadFile(dest)
		if readErr != nil {
			t.Fatalf("read sentinel: %v", readErr)
		}
		if !bytes.Equal(got, sentinel) {
			t.Fatalf("attempt %d: existing target was modified: got %q, want %q", attempt, got, sentinel)
		}
	}

	dirTarget := filepath.Join(t.TempDir(), "existing-dir")
	if err := os.Mkdir(dirTarget, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := Backup(ctx, db, dirTarget); !errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("directory target error = %v, want ErrBackupTargetExists", err)
	}
}

func TestBackupMissingParentDirectory(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	dest := filepath.Join(t.TempDir(), "missing", "backup.db")

	_, err := Backup(ctx, db, dest)
	if err == nil {
		t.Fatal("Backup succeeded with missing parent directory, want error")
	}
	if !strings.Contains(err.Error(), "target directory") {
		t.Fatalf("error %q should mention missing target directory", err.Error())
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("backup target should not exist, lstat err = %v", statErr)
	}
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		t.Fatalf("source database should be unchanged/usable: %v", err)
	}
}

func TestBackupEmptyDatabase(t *testing.T) {
	ctx := context.Background()
	db, _ := openRawFixtureDB(t)
	dest := filepath.Join(t.TempDir(), BackupFileName(0, time.Now()))

	info, err := Backup(ctx, db, dest)
	if err != nil {
		t.Fatalf("Backup of empty database: %v", err)
	}
	if info.SchemaVersion != 0 {
		t.Fatalf("empty database schema version = %d, want 0", info.SchemaVersion)
	}
	snapshot := openSnapshotForTest(t, dest)
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("empty backup integrity_check = %q, want ok", got)
	}
	if got := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`); got != 0 {
		t.Fatalf("empty backup user tables = %d, want 0", got)
	}
}

func TestRestoreVerifiedCopy(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	backupPath := filepath.Join(t.TempDir(), "backup.db")
	backupInfo, err := Backup(ctx, db, backupPath)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	backupSHA, backupSize := fileDigestForTest(t, backupPath)
	if backupInfo.SHA256 != backupSHA || backupInfo.SizeBytes != backupSize {
		t.Fatalf("backup metadata mismatch: info=(%s,%d) actual=(%s,%d)",
			backupInfo.SHA256, backupInfo.SizeBytes, backupSHA, backupSize)
	}

	restorePath := filepath.Join(t.TempDir(), "restored.db")
	info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: 1})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if info.Path != restorePath {
		t.Fatalf("RestoreInfo.Path = %q, want %q", info.Path, restorePath)
	}
	if info.SchemaVersion != 1 {
		t.Fatalf("RestoreInfo.SchemaVersion = %d, want 1", info.SchemaVersion)
	}
	if info.SHA256 != backupSHA || info.SizeBytes != backupSize {
		t.Fatalf("restored metadata = (%s,%d), want backup (%s,%d)",
			info.SHA256, info.SizeBytes, backupSHA, backupSize)
	}

	afterBackupSHA, _ := fileDigestForTest(t, backupPath)
	if afterBackupSHA != backupSHA {
		t.Fatalf("backup file changed during restore: %s -> %s", backupSHA, afterBackupSHA)
	}

	restored := openSnapshotForTest(t, restorePath)
	assertSnapshotMatchesSource(t, restored, db)
	if got := queryInt(t, restored, `SELECT COUNT(*) FROM schema_migrations`); got != 1 {
		t.Fatalf("restored schema_migrations rows = %d, want 1", got)
	}

	// The restored copy opens normally through the application path as well.
	appDB, err := Open(ctx, restorePath)
	if err != nil {
		t.Fatalf("Open(restored): %v", err)
	}
	defer appDB.Close()
	if got := queryInt(t, appDB, `SELECT COUNT(*) FROM collection_items`); got != 3 {
		t.Fatalf("restored collection_items = %d, want 3", got)
	}
}

func TestRestoreRefusesExistingTarget(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedDesignStatsFixture(t, db)
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if _, err := Backup(ctx, db, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}

	dest := filepath.Join(t.TempDir(), "existing.db")
	sentinel := []byte("existing-restore-target")
	if err := os.WriteFile(dest, sentinel, 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 1, Max: 1})
		if !errors.Is(err, ErrRestoreTargetExists) {
			t.Fatalf("attempt %d: error = %v, want ErrRestoreTargetExists", attempt, err)
		}
		got, readErr := os.ReadFile(dest)
		if readErr != nil {
			t.Fatalf("read sentinel: %v", readErr)
		}
		if !bytes.Equal(got, sentinel) {
			t.Fatalf("attempt %d: existing target modified: got %q, want %q", attempt, got, sentinel)
		}
	}
}

func TestRestoreMissingBackupFile(t *testing.T) {
	ctx := context.Background()
	missing := filepath.Join(t.TempDir(), "does-not-exist.db")
	dest := filepath.Join(t.TempDir(), "restored.db")
	_, err := Restore(ctx, missing, dest, SchemaVersionRange{Min: 1, Max: 1})
	if !errors.Is(err, ErrBackupFileMissing) {
		t.Fatalf("error = %v, want ErrBackupFileMissing", err)
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destination should not exist, lstat err = %v", statErr)
	}
}

func TestRestoreInvalidSupportedRange(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if _, err := Backup(ctx, db, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "restored.db")
	if _, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 2, Max: 1}); err == nil {
		t.Fatal("Restore accepted invalid range, want error")
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destination should not exist after range validation failure, lstat err = %v", statErr)
	}
}

func TestRestoreFailsOnCorruptedBackup(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)
	validPath := filepath.Join(t.TempDir(), "valid.db")
	if _, err := Backup(ctx, db, validPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	validData, err := os.ReadFile(validPath)
	if err != nil {
		t.Fatalf("read valid backup: %v", err)
	}

	t.Run("truncated backup", func(t *testing.T) {
		corruptPath := filepath.Join(t.TempDir(), "truncated.db")
		if err := os.WriteFile(corruptPath, validData[:len(validData)/2], 0o600); err != nil {
			t.Fatalf("write truncated backup: %v", err)
		}
		dest := filepath.Join(t.TempDir(), "restored.db")
		info, err := Restore(ctx, corruptPath, dest, SchemaVersionRange{Min: 1, Max: 1})
		if err == nil {
			t.Fatal("Restore succeeded from truncated backup, want verification failure")
		}
		if !errors.Is(err, ErrRestoreVerificationFailed) {
			t.Fatalf("error = %v, want ErrRestoreVerificationFailed", err)
		}
		if !strings.Contains(err.Error(), "restore verification failed") {
			t.Fatalf("error %q should clearly report restore verification failure", err.Error())
		}
		if info != (RestoreInfo{}) {
			t.Fatalf("failed restore returned info %+v, want zero RestoreInfo", info)
		}
		assertNotUsable(t, dest)
	})

	t.Run("tampered backup page header", func(t *testing.T) {
		if len(validData) < 8192 {
			t.Fatalf("backup too small for multi-page tamper test: %d bytes", len(validData))
		}
		pageSize := int(validData[16])<<8 | int(validData[17])
		if pageSize == 1 {
			pageSize = 65536
		}
		if len(validData) < 2*pageSize {
			t.Fatalf("backup has fewer than two pages (%d bytes, page size %d)", len(validData), pageSize)
		}
		tampered := append([]byte(nil), validData...)
		for i := 0; i < 16; i++ {
			tampered[pageSize+i] = 0xff
		}
		corruptPath := filepath.Join(t.TempDir(), "tampered.db")
		if err := os.WriteFile(corruptPath, tampered, 0o600); err != nil {
			t.Fatalf("write tampered backup: %v", err)
		}
		dest := filepath.Join(t.TempDir(), "restored.db")
		info, err := Restore(ctx, corruptPath, dest, SchemaVersionRange{Min: 1, Max: 1})
		if err == nil {
			t.Fatal("Restore succeeded from tampered backup, want verification failure")
		}
		if !errors.Is(err, ErrRestoreVerificationFailed) {
			t.Fatalf("error = %v, want ErrRestoreVerificationFailed", err)
		}
		if info != (RestoreInfo{}) {
			t.Fatalf("failed restore returned info %+v, want zero RestoreInfo", info)
		}
		assertNotUsable(t, dest)
	})
}

func TestRestoreRejectsIncompatibleSchemaVersion(t *testing.T) {
	ctx := context.Background()

	t.Run("too new", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedDesignStatsFixture(t, db)
		mustExec(t, db,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (999, 'future', 'deadbeef', ?)`,
			fixtureTimestamp)
		backupPath := filepath.Join(t.TempDir(), "future-backup.db")
		backupInfo, err := Backup(ctx, db, backupPath)
		if err != nil {
			t.Fatalf("Backup of future-version db: %v", err)
		}
		if backupInfo.SchemaVersion != 999 {
			t.Fatalf("backup schema version = %d, want 999", backupInfo.SchemaVersion)
		}
		dest := filepath.Join(t.TempDir(), "restored.db")
		info, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 1, Max: 1})
		if err == nil {
			t.Fatal("Restore accepted schema version 999 for supported [1,1], want error")
		}
		if !errors.Is(err, ErrRestoreVerificationFailed) || !errors.Is(err, ErrSchemaTooNew) {
			t.Fatalf("error = %v, want ErrRestoreVerificationFailed and ErrSchemaTooNew", err)
		}
		if errors.Is(err, ErrSchemaTooOld) {
			t.Fatalf("too-new error should not match ErrSchemaTooOld: %v", err)
		}
		for _, want := range []string{"999", "supported maximum 1"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q should mention %q", err.Error(), want)
			}
		}
		if info != (RestoreInfo{}) {
			t.Fatalf("failed restore returned info %+v, want zero RestoreInfo", info)
		}
	})

	t.Run("too old", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedDesignStatsFixture(t, db)
		backupPath := filepath.Join(t.TempDir(), "v1-backup.db")
		if _, err := Backup(ctx, db, backupPath); err != nil {
			t.Fatalf("Backup: %v", err)
		}
		dest := filepath.Join(t.TempDir(), "restored.db")
		info, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 2, Max: 2})
		if err == nil {
			t.Fatal("Restore accepted schema version 1 for supported [2,2], want error")
		}
		if !errors.Is(err, ErrRestoreVerificationFailed) || !errors.Is(err, ErrSchemaTooOld) {
			t.Fatalf("error = %v, want ErrRestoreVerificationFailed and ErrSchemaTooOld", err)
		}
		for _, want := range []string{"1", "supported minimum 2"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q should mention %q", err.Error(), want)
			}
		}
		if info != (RestoreInfo{}) {
			t.Fatalf("failed restore returned info %+v, want zero RestoreInfo", info)
		}
	})
}

func TestDatabaseStateComparisonDetectsContentAndSchemaMismatch(t *testing.T) {
	ctx := context.Background()

	t.Run("same row count different content is detected", func(t *testing.T) {
		dbA, _ := openFixtureDB(t)
		dbB, _ := openFixtureDB(t)
		insertArtist(t, dbA, fixtureArtistID, "Same Count A")
		insertArtist(t, dbB, fixtureArtistID, "Same Count B")

		stateA, err := captureDatabaseState(ctx, dbA)
		if err != nil {
			t.Fatalf("capture A: %v", err)
		}
		stateB, err := captureDatabaseState(ctx, dbB)
		if err != nil {
			t.Fatalf("capture B: %v", err)
		}
		if err := compareDatabaseStates(stateA, "A", stateB, "B"); err == nil {
			t.Fatal("compare with different content but same row count returned nil, want error")
		} else if !strings.Contains(err.Error(), "content mismatch") || !strings.Contains(err.Error(), "artists") {
			t.Fatalf("error = %v, want content mismatch for table artists", err)
		}
	})

	t.Run("different row count is detected", func(t *testing.T) {
		dbA, _ := openFixtureDB(t)
		dbB, _ := openFixtureDB(t)
		insertArtist(t, dbA, fixtureArtistID, "One")
		insertArtist(t, dbB, fixtureArtistID, "One")
		insertArtist(t, dbB, fixtureArtist2ID, "Two")

		stateA, _ := captureDatabaseState(ctx, dbA)
		stateB, _ := captureDatabaseState(ctx, dbB)
		if err := compareDatabaseStates(stateA, "A", stateB, "B"); err == nil || !strings.Contains(err.Error(), "row count mismatch") {
			t.Fatalf("error = %v, want row count mismatch", err)
		}
	})

	t.Run("different schema definition is detected", func(t *testing.T) {
		dbA, _ := openFixtureDB(t)
		dbB, _ := openFixtureDB(t)
		mustExec(t, dbB, `CREATE INDEX ix_extra_artist_name ON artists(canonical_name)`)

		stateA, _ := captureDatabaseState(ctx, dbA)
		stateB, _ := captureDatabaseState(ctx, dbB)
		if err := compareDatabaseStates(stateA, "A", stateB, "B"); err == nil || !strings.Contains(err.Error(), "schema") {
			t.Fatalf("error = %v, want schema mismatch", err)
		}
	})
}

func TestA6RepeatedOperationsStable(t *testing.T) {
	ctx := context.Background()

	t.Run("multiple Open and MigrateWithBackup no-op are stable", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "musiclib.db")
		for i := 0; i < 3; i++ {
			db, err := Open(ctx, path)
			if err != nil {
				t.Fatalf("Open iteration %d: %v", i, err)
			}
			if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 1 {
				t.Fatalf("iteration %d: schema_migrations rows = %d, want 1", i, n)
			}
			backupPath := filepath.Join(t.TempDir(), fmt.Sprintf("noop-%d.db", i))
			if err := MigrateWithBackup(ctx, db, EmbeddedMigrations(), backupPath); err != nil {
				t.Fatalf("iteration %d: MigrateWithBackup(no pending): %v", i, err)
			}
			if _, statErr := os.Lstat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("iteration %d: unexpected backup created on no-op, lstat err = %v", i, statErr)
			}
			if err := MigrateWithBackup(ctx, db, EmbeddedMigrations(), ""); err != nil {
				t.Fatalf("iteration %d: MigrateWithBackup(no pending, empty path): %v", i, err)
			}
			existingBackup := filepath.Join(t.TempDir(), fmt.Sprintf("noop-existing-%d.db", i))
			sentinel := []byte("existing-backup-file")
			if err := os.WriteFile(existingBackup, sentinel, 0o600); err != nil {
				t.Fatalf("iteration %d: write sentinel: %v", i, err)
			}
			if err := MigrateWithBackup(ctx, db, EmbeddedMigrations(), existingBackup); err != nil {
				t.Fatalf("iteration %d: MigrateWithBackup(no pending, existing target): %v", i, err)
			}
			got, err := os.ReadFile(existingBackup)
			if err != nil {
				t.Fatalf("iteration %d: read sentinel: %v", i, err)
			}
			if !bytes.Equal(got, sentinel) {
				t.Fatalf("iteration %d: no-op modified existing backup target", i)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("iteration %d: close: %v", i, err)
			}
		}
	})

	t.Run("backup target conflict is stable", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		dest := filepath.Join(t.TempDir(), "occupied.db")
		sentinel := []byte("occupied")
		if err := os.WriteFile(dest, sentinel, 0o600); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		for i := 0; i < 2; i++ {
			if _, err := Backup(ctx, db, dest); !errors.Is(err, ErrBackupTargetExists) {
				t.Fatalf("attempt %d: error = %v, want ErrBackupTargetExists", i, err)
			}
			got, err := os.ReadFile(dest)
			if err != nil {
				t.Fatalf("read sentinel: %v", err)
			}
			if !bytes.Equal(got, sentinel) {
				t.Fatalf("attempt %d: existing file changed", i)
			}
		}
	})

	t.Run("restore verification conclusions are repeatable", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedBackupFixture(t, db)
		backupPath := filepath.Join(t.TempDir(), "backup.db")
		backupInfo, err := Backup(ctx, db, backupPath)
		if err != nil {
			t.Fatalf("Backup: %v", err)
		}
		for i := 0; i < 2; i++ {
			dest := filepath.Join(t.TempDir(), fmt.Sprintf("good-restore-%d.db", i))
			info, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 1, Max: 1})
			if err != nil {
				t.Fatalf("good restore %d: %v", i, err)
			}
			if info.SHA256 != backupInfo.SHA256 || info.SizeBytes != backupInfo.SizeBytes || info.SchemaVersion != 1 {
				t.Fatalf("good restore %d metadata = %+v, want matching backup", i, info)
			}
			snapshot := openSnapshotForTest(t, dest)
			assertSnapshotMatchesSource(t, snapshot, db)
		}

		validData, err := os.ReadFile(backupPath)
		if err != nil {
			t.Fatalf("read backup: %v", err)
		}
		corruptPath := filepath.Join(t.TempDir(), "corrupt.db")
		if err := os.WriteFile(corruptPath, validData[:len(validData)/2], 0o600); err != nil {
			t.Fatalf("write corrupt backup: %v", err)
		}
		for i := 0; i < 2; i++ {
			dest := filepath.Join(t.TempDir(), fmt.Sprintf("corrupt-restore-%d.db", i))
			info, err := Restore(ctx, corruptPath, dest, SchemaVersionRange{Min: 1, Max: 1})
			if !errors.Is(err, ErrRestoreVerificationFailed) {
				t.Fatalf("corrupt restore %d: error = %v, want ErrRestoreVerificationFailed", i, err)
			}
			if info != (RestoreInfo{}) {
				t.Fatalf("corrupt restore %d returned info %+v, want zero", i, info)
			}
			assertNotUsable(t, dest)
		}
	})
}
