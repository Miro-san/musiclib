package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func makeBackupDir(t *testing.T, dbPath string) string {
	t.Helper()
	dir := DefaultBackupDir(dbPath)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir default backup dir: %v", err)
	}
	return dir
}

func TestOpenWithBackupFreshDatabaseBacksUpVersion0ThenMigrates(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupDir := makeBackupDir(t, dbPath)

	db, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables after OpenWithBackup = %v, want %v", got, expectedTables)
	}
	if v := queryInt(t, db, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != LatestSchemaVersion {
		t.Fatalf("schema version after OpenWithBackup = %d, want %d", v, LatestSchemaVersion)
	}

	entries := readDirNames(t, backupDir)
	if len(entries) != 1 {
		t.Fatalf("backup dir entries = %v, want exactly 1 backup", entries)
	}
	name := entries[0]
	pattern := regexp.MustCompile(`^musiclib-v0-\d{8}T\d{6}Z\.db$`)
	if !pattern.MatchString(name) {
		t.Fatalf("default backup file name = %q, want musiclib-v0-<UTC timestamp>.db", name)
	}

	// The snapshot is a verified v0 (empty) database that can be restored.
	backupPath := filepath.Join(backupDir, name)
	snapshot := openSnapshotForTest(t, backupPath)
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("v0 backup integrity_check = %q, want ok", got)
	}
	if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`); n != 0 {
		t.Fatalf("v0 backup user tables = %d, want 0", n)
	}
}

func TestOpenWithBackupPendingMigrationBacksUpPreVersion(t *testing.T) {
	ctx := context.Background()
	// Create a v1 database with data, then open it with a filesystem that has
	// pending migration 002: the snapshot name must carry the pre-migration
	// version (v1), the snapshot must hold the v1 state, and the database must
	// move to v2 after a verified backup.
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}
	backupDir := makeBackupDir(t, dbPath)
	fixture := fixtureMigrationsWith002(t, goodMigration002)

	opened, err := openWithBackupFS(ctx, dbPath, fixture)
	if err != nil {
		t.Fatalf("openWithBackupFS: %v", err)
	}
	t.Cleanup(func() { _ = opened.Close() })

	if n := queryInt(t, opened, `SELECT COUNT(*) FROM schema_migrations`); n != 2 {
		t.Fatalf("schema_migrations rows = %d, want 2", n)
	}
	if got := queryString(t, opened, `SELECT note FROM migration_probe WHERE id = 'probe-1'`); got != "applied-by-002" {
		t.Fatalf("migration_probe note = %q, want applied-by-002", got)
	}
	if got := queryString(t, opened, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("artist name = %q, want David Tao", got)
	}

	entries := readDirNames(t, backupDir)
	if len(entries) != 1 {
		t.Fatalf("backup dir entries = %v, want exactly 1 backup", entries)
	}
	if !regexp.MustCompile(`^musiclib-v1-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("backup file name = %q, want musiclib-v1-<UTC timestamp>.db", entries[0])
	}
	backupPath := filepath.Join(backupDir, entries[0])
	snapshot := openSnapshotForTest(t, backupPath)
	if got := queryString(t, snapshot, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("v1 backup integrity_check = %q, want ok", got)
	}
	if v := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
		t.Fatalf("backup schema version = %d, want 1", v)
	}
	if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'migration_probe'`); n != 0 {
		t.Fatalf("v1 backup contains migration_probe: %d", n)
	}

	// The automatic snapshot is restorable to a new path and matches v1.
	restorePath := filepath.Join(t.TempDir(), "restored-auto-snapshot.db")
	info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: 1})
	if err != nil {
		t.Fatalf("Restore(default backup): %v", err)
	}
	if info.SchemaVersion != 1 {
		t.Fatalf("restored schema version = %d, want 1", info.SchemaVersion)
	}
}

func TestOpenWithBackupNoPendingIsNoOp(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openFixtureDB(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close fixture: %v", err)
	}

	// Even without a backups directory, an up-to-date database opens without
	// touching (or creating) the default backup directory.
	if _, statErr := os.Lstat(DefaultBackupDir(dbPath)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("backup dir unexpectedly exists before call: %v", statErr)
	}
	opened, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup on up-to-date db: %v", err)
	}
	t.Cleanup(func() { _ = opened.Close() })

	if got := tableNames(t, opened); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables = %v, want %v", got, expectedTables)
	}
	if n := queryInt(t, opened, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
		t.Fatalf("schema_migrations rows = %d, want %d (re-applied?)", n, LatestSchemaVersion)
	}
	if _, statErr := os.Lstat(DefaultBackupDir(dbPath)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("backup dir was created on no-op call: %v", statErr)
	}
}

func TestOpenWithBackupMissingBackupDirFailsClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")

	db, err := OpenWithBackup(ctx, dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded without a backups directory, want fail-closed error")
	}
	if !strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), "never created automatically") {
		t.Fatalf("error %q should explain the missing backups directory is not created automatically", err.Error())
	}
	if _, statErr := os.Lstat(DefaultBackupDir(dbPath)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("backup dir was created despite fail-closed: %v", statErr)
	}

	// Nothing was migrated: the database file has no user tables.
	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw after failed call: %v", err)
	}
	defer raw.Close()
	if got := tableNames(t, raw); len(got) != 0 {
		t.Fatalf("tables after failed OpenWithBackup = %v, want none", got)
	}
}

func TestOpenWithBackupBackupPathNotDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	if err := os.WriteFile(DefaultBackupDir(dbPath), []byte("not-a-dir"), 0o600); err != nil {
		t.Fatalf("write blocking file: %v", err)
	}
	db, err := OpenWithBackup(ctx, dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded with a non-directory backups path")
	}
	if !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("error %q should say the backups path is not a directory", err.Error())
	}
}

func TestOpenWithBackupSameSecondCollisionRetriesNextSecond(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupDir := makeBackupDir(t, dbPath)

	// Deterministic clock: first attempt uses t0 (whose name is pre-occupied),
	// second attempt uses t0+1s (free). t0 is far in the past so the retry
	// wait is not positive and the test never sleeps on the wall clock.
	t0 := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	sequence := []time.Time{t0, t0.Add(time.Second)}
	calls := 0
	defaultBackupNow = func() time.Time {
		i := calls
		if i >= len(sequence) {
			i = len(sequence) - 1
		}
		calls++
		return sequence[i]
	}
	t.Cleanup(func() { defaultBackupNow = time.Now })

	occupied := filepath.Join(backupDir, BackupFileName(0, t0))
	sentinel := []byte("already-exists-same-second")
	if err := os.WriteFile(occupied, sentinel, 0o600); err != nil {
		t.Fatalf("write occupied backup: %v", err)
	}

	db, err := OpenWithBackup(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenWithBackup with same-second collision: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if calls != 2 {
		t.Fatalf("clock calls = %d, want 2 (one collision then one retry)", calls)
	}
	// The occupied file is untouched; a second, distinct backup exists.
	if got, readErr := os.ReadFile(occupied); readErr != nil || string(got) != string(sentinel) {
		t.Fatalf("occupied backup changed: %q (err=%v)", got, readErr)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 2 {
		t.Fatalf("backup dir entries = %v, want the sentinel plus one new backup", entries)
	}
	second := filepath.Join(backupDir, BackupFileName(0, t0.Add(time.Second)))
	if _, statErr := os.Stat(second); statErr != nil {
		t.Fatalf("retry backup %q missing: %v", filepath.Base(second), statErr)
	}
	// Migration ran after the verified retry backup.
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
		t.Fatalf("schema_migrations rows = %d, want %d", n, LatestSchemaVersion)
	}
	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables after OpenWithBackup = %v, want %v", got, expectedTables)
	}
}

func TestOpenWithBackupRetryBoundFailsClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupDir := makeBackupDir(t, dbPath)

	// A frozen clock returns the same second every attempt, and that name is
	// occupied: after the bounded attempts the call must fail closed, never
	// overwrite, and apply no migration. The frozen time is far in the past so
	// no attempt sleeps on the wall clock.
	frozen := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	defaultBackupNow = func() time.Time { return frozen }
	t.Cleanup(func() { defaultBackupNow = time.Now })

	occupied := filepath.Join(backupDir, BackupFileName(0, frozen))
	sentinel := []byte("occupied-backup")
	if err := os.WriteFile(occupied, sentinel, 0o600); err != nil {
		t.Fatalf("write occupied backup: %v", err)
	}

	db, err := OpenWithBackup(ctx, dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded although every candidate name was occupied")
	}
	if !errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("error = %v, want ErrBackupTargetExists wrapped", err)
	}
	if !strings.Contains(err.Error(), "could not allocate a free backup name") {
		t.Fatalf("error %q should explain exhausted attempts", err.Error())
	}
	if got, readErr := os.ReadFile(occupied); readErr != nil || string(got) != string(sentinel) {
		t.Fatalf("occupied backup changed: %q (err=%v)", got, readErr)
	}
	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer raw.Close()
	if got := tableNames(t, raw); len(got) != 0 {
		t.Fatalf("tables after failed OpenWithBackup = %v, want none", got)
	}
}

func TestOpenWithBackupContextCancellationStopsRetryWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupDir := makeBackupDir(t, dbPath)

	// Freeze the clock far in the future and occupy that exact name: the next
	// second boundary is then hours away, so only a prompt response to
	// context cancellation can end the wait quickly.
	frozen := time.Date(2099, 1, 2, 3, 4, 5, 0, time.UTC)
	defaultBackupNow = func() time.Time { return frozen }
	t.Cleanup(func() { defaultBackupNow = time.Now })
	if err := os.WriteFile(filepath.Join(backupDir, BackupFileName(0, frozen)), []byte("x"), 0o600); err != nil {
		t.Fatalf("write occupied: %v", err)
	}
	// Cancel shortly after the call starts waiting; the huge wait must abort.
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	db, err := OpenWithBackup(ctx, dbPath)
	elapsed := time.Since(start)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded despite cancelled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("retry wait took %v after cancellation, want prompt abort (<300ms)", elapsed)
	}
}

func TestOpenWithBackupMultiStepPendingBacksUpPreVersion(t *testing.T) {
	ctx := context.Background()
	db, dbPath := openV1FixtureWithData(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 fixture: %v", err)
	}
	backupDir := makeBackupDir(t, dbPath)
	fixture := fixtureMigrationsWith002And003(t, goodMigration002, goodMigration003)

	opened, err := openWithBackupFS(ctx, dbPath, fixture)
	if err != nil {
		t.Fatalf("openWithBackupFS: %v", err)
	}
	t.Cleanup(func() { _ = opened.Close() })

	// One pre-migration snapshot at v1, then the whole pending batch (002 and
	// 003) committed atomically.
	if n := queryInt(t, opened, `SELECT COUNT(*) FROM schema_migrations`); n != 3 {
		t.Fatalf("schema_migrations rows = %d, want 3", n)
	}
	if v := queryInt(t, opened, `SELECT MAX(version) FROM schema_migrations`); v != 3 {
		t.Fatalf("schema version = %d, want 3", v)
	}
	entries := readDirNames(t, backupDir)
	if len(entries) != 1 || !regexp.MustCompile(`^musiclib-v1-\d{8}T\d{6}Z\.db$`).MatchString(entries[0]) {
		t.Fatalf("backup dir entries = %v, want one musiclib-v1-<UTC>.db", entries)
	}
	snapshot := openSnapshotForTest(t, filepath.Join(backupDir, entries[0]))
	if v := queryInt(t, snapshot, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`); v != 1 {
		t.Fatalf("backup schema version = %d, want 1", v)
	}
	if n := queryInt(t, snapshot, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('migration_probe', 'third_step')`); n != 0 {
		t.Fatalf("backup should not contain pending-migration tables, count = %d", n)
	}
}

func TestOpenWithBackupBackupFailureNotRetriedAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	makeBackupDir(t, dbPath)

	// Inject a verification failure (not ErrBackupTargetExists): OpenWithBackup
	// must not retry (single attempt) and must leave the database unmigrated.
	calls := 0
	verifyBackupAgainstSourceFunc = func(context.Context, *sql.DB, string) (int, error) {
		calls++
		return 0, errors.New("injected verification failure")
	}
	t.Cleanup(func() { verifyBackupAgainstSourceFunc = verifyBackupAgainstSource })

	db, err := OpenWithBackup(ctx, dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded despite verification failure")
	}
	if !errors.Is(err, ErrBackupVerificationFailed) {
		t.Fatalf("error = %v, want ErrBackupVerificationFailed", err)
	}
	if calls != 1 {
		t.Fatalf("verification attempts = %d, want 1 (no retry for non-collision errors)", calls)
	}
	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer raw.Close()
	if got := tableNames(t, raw); len(got) != 0 {
		t.Fatalf("tables after failed OpenWithBackup = %v, want none", got)
	}
}

func TestOpenWithBackupCleanupResidueFailsClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupDir := makeBackupDir(t, dbPath)

	// Backup succeeds but its temporary cleanup fails (CleanupError): the
	// wiring must fail closed, report "no migrations were applied", and leave
	// the database unmigrated. The verified backup itself stays in backups/.
	backupRemoveFile = func(string) error { return errors.New("injected cleanup failure") }
	t.Cleanup(func() { backupRemoveFile = os.Remove })

	db, err := OpenWithBackup(ctx, dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("OpenWithBackup succeeded despite backup cleanup residue")
	}
	for _, want := range []string{"no migrations were applied", "could not be cleaned up", "injected cleanup failure"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q should contain %q", err.Error(), want)
		}
	}
	raw, err := openRaw(ctx, dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer raw.Close()
	if got := tableNames(t, raw); len(got) != 0 {
		t.Fatalf("tables after failed OpenWithBackup = %v, want none", got)
	}
	// The verified v0 backup remains in the default directory.
	found := false
	for _, name := range readDirNames(t, backupDir) {
		if strings.HasPrefix(name, "musiclib-v0-") && strings.HasSuffix(name, ".db") {
			found = true
		}
	}
	if !found {
		t.Fatalf("verified v0 backup missing from %s: %v", backupDir, readDirNames(t, backupDir))
	}
}
