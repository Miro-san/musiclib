package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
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
	if info.SchemaVersion != LatestSchemaVersion {
		t.Fatalf("BackupInfo.SchemaVersion = %d, want %d", info.SchemaVersion, LatestSchemaVersion)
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

	// A 0-byte existing file is a pre-existing target too: SQLite's own
	// VACUUM INTO check is not relied upon for exclusivity.
	emptyTarget := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(emptyTarget, []byte{}, 0o600); err != nil {
		t.Fatalf("write empty target: %v", err)
	}
	if _, err := Backup(ctx, db, emptyTarget); !errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("empty file target error = %v, want ErrBackupTargetExists", err)
	}
	if data, readErr := os.ReadFile(emptyTarget); readErr != nil || len(data) != 0 {
		t.Fatalf("empty target changed: len=%d err=%v, want 0 bytes", len(data), readErr)
	}

	// A dangling symlink at the target path must not be replaced or followed.
	linkDir := t.TempDir()
	danglingLink := filepath.Join(linkDir, "dangling.db")
	if err := os.Symlink(filepath.Join(linkDir, "does-not-exist.db"), danglingLink); err != nil {
		t.Fatalf("create dangling symlink: %v", err)
	}
	if _, err := Backup(ctx, db, danglingLink); !errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("dangling symlink target error = %v, want ErrBackupTargetExists", err)
	}
	if fi, lstatErr := os.Lstat(danglingLink); lstatErr != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("dangling symlink was modified: lstat=%v err=%v", fi, lstatErr)
	}
	if _, statErr := os.Stat(filepath.Join(linkDir, "does-not-exist.db")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("symlink destination was created: stat err = %v", statErr)
	}

	// A symlink pointing at an existing file must leave both the link and its
	// target untouched.
	victimDir := t.TempDir()
	victim := filepath.Join(victimDir, "victim.bin")
	victimBytes := []byte("symlink-victim-must-not-change")
	if err := os.WriteFile(victim, victimBytes, 0o600); err != nil {
		t.Fatalf("write victim: %v", err)
	}
	liveLink := filepath.Join(victimDir, "live-link.db")
	if err := os.Symlink(victim, liveLink); err != nil {
		t.Fatalf("create live symlink: %v", err)
	}
	if _, err := Backup(ctx, db, liveLink); !errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("live symlink target error = %v, want ErrBackupTargetExists", err)
	}
	if fi, lstatErr := os.Lstat(liveLink); lstatErr != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("live symlink was replaced: lstat=%v err=%v", fi, lstatErr)
	}
	if got, readErr := os.ReadFile(victim); readErr != nil || !bytes.Equal(got, victimBytes) {
		t.Fatalf("symlink victim modified: %q (err=%v), want %q", got, readErr, victimBytes)
	}

	// No temporary snapshot, private temp directory or sidecar may be left next
	// to any of the targets.
	for _, dir := range []string{filepath.Dir(dest), filepath.Dir(dirTarget), filepath.Dir(emptyTarget), linkDir, victimDir} {
		for _, entry := range readDirNames(t, dir) {
			if strings.Contains(entry, ".musiclib-backup-") {
				t.Fatalf("temporary backup directory left behind in %s: %s", dir, entry)
			}
		}
	}
}

// readDirNames returns the sorted entry names of dir.
func readDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %q: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// TestBackupConcurrentSameTarget proves the atomic publish: many concurrent
// backups racing for one destination produce exactly one winner, all other
// callers get ErrBackupTargetExists, the final file is the winner's verified
// bytes, and no temporary snapshot is left behind.
func TestBackupConcurrentSameTarget(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	dir := t.TempDir()
	dest := filepath.Join(dir, "raced-backup.db")
	const callers = 8

	type outcome struct {
		info BackupInfo
		err  error
	}
	start := make(chan struct{})
	results := make(chan outcome, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			info, err := Backup(ctx, db, dest)
			results <- outcome{info: info, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var winners []BackupInfo
	var existsErrs []error
	var otherErrs []error
	for r := range results {
		switch {
		case r.err == nil:
			winners = append(winners, r.info)
		case errors.Is(r.err, ErrBackupTargetExists):
			existsErrs = append(existsErrs, r.err)
		default:
			otherErrs = append(otherErrs, r.err)
		}
	}
	if len(otherErrs) != 0 {
		t.Fatalf("unexpected backup errors from concurrent callers: %v", otherErrs)
	}
	if len(winners) != 1 {
		t.Fatalf("concurrent backup winners = %d, want exactly 1", len(winners))
	}
	if len(existsErrs) != callers-1 {
		t.Fatalf("ErrBackupTargetExists count = %d, want %d", len(existsErrs), callers-1)
	}

	win := winners[0]
	sha, size := fileDigestForTest(t, dest)
	if sha != win.SHA256 || size != win.SizeBytes {
		t.Fatalf("published file (sha=%s size=%d) does not match winner info (sha=%s size=%d)", sha, size, win.SHA256, win.SizeBytes)
	}
	snapshot := openSnapshotForTest(t, dest)
	assertSnapshotMatchesSource(t, snapshot, db)

	names := readDirNames(t, dir)
	if len(names) != 1 || names[0] != filepath.Base(dest) {
		t.Fatalf("backup directory entries = %v, want only %q", names, filepath.Base(dest))
	}
}

// TestBackupPublishFailureCleansUp proves that a failure between verification
// and publication leaves neither the final path nor any temporary artifact,
// and that the source database remains usable.
func TestBackupPublishFailureCleansUp(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	dir := t.TempDir()
	dest := filepath.Join(dir, "publish-fails.db")

	backupPublishHook = func(tempPath, destPath string) error {
		if _, err := os.Stat(tempPath); err != nil {
			t.Errorf("publish hook: verified temp snapshot %q missing: %v", tempPath, err)
		}
		if destPath != dest {
			t.Errorf("publish hook: destPath = %q, want %q", destPath, dest)
		}
		if _, err := os.Lstat(destPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("publish hook: final path %q already exists before publish (err=%v)", destPath, err)
		}
		return errors.New("injected publish failure")
	}
	t.Cleanup(func() { backupPublishHook = nil })

	_, err := Backup(ctx, db, dest)
	if err == nil {
		t.Fatal("Backup succeeded despite injected publish failure")
	}
	if !strings.Contains(err.Error(), "injected publish failure") {
		t.Fatalf("Backup error = %v, want injected publish failure", err)
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("final path %q exists after failed publish, lstat err = %v", dest, statErr)
	}
	if names := readDirNames(t, dir); len(names) != 0 {
		t.Fatalf("leftover artifacts after failed publish: %v", names)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("source integrity_check after failed publish = %q, want ok", got)
	}

	// With the injector removed the same destination succeeds normally.
	backupPublishHook = nil
	info, err := Backup(ctx, db, dest)
	if err != nil {
		t.Fatalf("Backup after clearing publish hook: %v", err)
	}
	sha, _ := fileDigestForTest(t, dest)
	if info.SHA256 != sha {
		t.Fatalf("BackupInfo.SHA256 = %s, file sha = %s", info.SHA256, sha)
	}
	if names := readDirNames(t, dir); len(names) != 1 {
		t.Fatalf("backup directory entries after retry = %v, want only the backup", names)
	}
}

// TestBackupVerificationFailureCleansUp proves that a verification failure on
// the temporary snapshot removes the temp artifacts and never publishes at the
// final path, and that the source database stays usable.
func TestBackupVerificationFailureCleansUp(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	dir := t.TempDir()
	dest := filepath.Join(dir, "verification-fails.db")

	verifyBackupAgainstSourceFunc = func(context.Context, *sql.DB, string) (int, error) {
		return 0, errors.New("injected verification failure")
	}
	t.Cleanup(func() { verifyBackupAgainstSourceFunc = verifyBackupAgainstSource })

	_, err := Backup(ctx, db, dest)
	if !errors.Is(err, ErrBackupVerificationFailed) {
		t.Fatalf("Backup error = %v, want ErrBackupVerificationFailed", err)
	}
	if !strings.Contains(err.Error(), "injected verification failure") {
		t.Fatalf("Backup error = %v, want injected verification failure", err)
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("final path %q exists after verification failure, lstat err = %v", dest, statErr)
	}
	if names := readDirNames(t, dir); len(names) != 0 {
		t.Fatalf("leftover artifacts after verification failure: %v", names)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("source integrity_check after verification failure = %q, want ok", got)
	}

	verifyBackupAgainstSourceFunc = verifyBackupAgainstSource
	if _, err := Backup(ctx, db, dest); err != nil {
		t.Fatalf("Backup after restoring verification step: %v", err)
	}
}

// TestBackupPrivateTempDirOwnership proves that temporary cleanup can only
// touch artifacts inside the private directory this call created atomically
// with os.MkdirTemp: pre-existing sibling files with temp-like names survive a
// failing backup, and during publishing the snapshot lives inside a 0700
// directory created in the destination's parent directory.
func TestBackupPrivateTempDirOwnership(t *testing.T) {
	ctx := context.Background()

	dir := t.TempDir()
	// Sibling entries that deliberately look like leftovers from the previous
	// naming scheme or from MkdirTemp. They were not created by this call and
	// must never be removed or modified.
	keepFile := filepath.Join(dir, "keep.tmp-0123456789abcdef")
	keepDir := filepath.Join(dir, ".musiclib-backup-keep")
	keepInner := filepath.Join(keepDir, "inner.bin")
	if err := os.WriteFile(keepFile, []byte("keep-file"), 0o600); err != nil {
		t.Fatalf("write keep file: %v", err)
	}
	if err := os.Mkdir(keepDir, 0o700); err != nil {
		t.Fatalf("mkdir keep dir: %v", err)
	}
	if err := os.WriteFile(keepInner, []byte("keep-inner"), 0o600); err != nil {
		t.Fatalf("write keep inner: %v", err)
	}
	dest := filepath.Join(dir, "backup.db")

	// Force VACUUM INTO to fail (closed database) so the cleanup path runs.
	failingDB, _ := openFixtureDB(t)
	if err := failingDB.Close(); err != nil {
		t.Fatalf("close fixture db: %v", err)
	}
	if _, err := Backup(ctx, failingDB, dest); err == nil {
		t.Fatal("Backup succeeded on a closed database, want failure")
	}
	if got, err := os.ReadFile(keepFile); err != nil || string(got) != "keep-file" {
		t.Fatalf("pre-existing sibling temp-like file changed: %q (err=%v)", got, err)
	}
	if got, err := os.ReadFile(keepInner); err != nil || string(got) != "keep-inner" {
		t.Fatalf("pre-existing sibling temp-like directory changed: inner=%q (err=%v)", got, err)
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("dest unexpectedly exists after failed backup, lstat err=%v", statErr)
	}

	// During publication the snapshot must sit inside a private 0700 directory
	// created in dest's parent directory; stopping there exercises cleanup of
	// that private directory.
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)
	var observedDir, observedPath string
	backupPublishHook = func(tempPath, destPath string) error {
		observedPath = tempPath
		observedDir = filepath.Dir(tempPath)
		fi, statErr := os.Stat(observedDir)
		if statErr != nil {
			t.Errorf("stat temp dir: %v", statErr)
		} else if !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("temp dir %q mode = %v, want 0700 directory", observedDir, fi.Mode().Perm())
		}
		if !strings.HasPrefix(filepath.Base(observedDir), ".musiclib-backup-") {
			t.Errorf("temp dir name = %q, want .musiclib-backup-* prefix", filepath.Base(observedDir))
		}
		if filepath.Dir(observedDir) != dir {
			t.Errorf("temp dir parent = %q, want %q", filepath.Dir(observedDir), dir)
		}
		if _, statErr := os.Stat(tempPath); statErr != nil {
			t.Errorf("snapshot missing inside private temp dir: %v", statErr)
		}
		return errors.New("stop before publish")
	}
	t.Cleanup(func() { backupPublishHook = nil })

	if _, err := Backup(ctx, db, dest); err == nil {
		t.Fatal("Backup succeeded despite publish hook stopping it")
	}
	if observedPath == "" {
		t.Fatal("publish hook was not invoked")
	}
	if _, statErr := os.Lstat(observedDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("private temp dir %q survived failed backup, lstat err=%v", observedDir, statErr)
	}

	// The kept siblings and the destination listing are unchanged.
	got := readDirNames(t, dir)
	want := map[string]bool{
		filepath.Base(keepFile): true,
		filepath.Base(keepDir):  true,
	}
	if len(got) != len(want) {
		t.Fatalf("directory entries = %v, want only %v", got, want)
	}
	for _, name := range got {
		if !want[name] {
			t.Fatalf("unexpected entry %q after failed backups (entries=%v)", name, got)
		}
	}
}

// TestBackupCleanupFailureIsReported proves the post-publish cleanup failure
// semantics: Backup reports the published backup as valid (nil error, correct
// SHA-256) and surfaces the residue through BackupInfo.CleanupError instead of
// silently ignoring it or misreporting the backup as invalid.
func TestBackupCleanupFailureIsReported(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	dir := t.TempDir()
	dest := filepath.Join(dir, "cleanup-fails.db")

	backupRemoveFile = func(path string) error {
		return errors.New("injected cleanup failure")
	}
	t.Cleanup(func() { backupRemoveFile = os.Remove })

	info, err := Backup(ctx, db, dest)
	if err != nil {
		t.Fatalf("Backup returned error %v, want nil with CleanupError reported", err)
	}
	if info.CleanupError == nil {
		t.Fatal("BackupInfo.CleanupError = nil, want injected cleanup failure")
	}
	if !strings.Contains(info.CleanupError.Error(), "injected cleanup failure") {
		t.Fatalf("CleanupError = %v, want injected cleanup failure", info.CleanupError)
	}

	// The published backup is valid despite the cleanup failure.
	sha, size := fileDigestForTest(t, dest)
	if sha != info.SHA256 || size != info.SizeBytes {
		t.Fatalf("published backup (sha=%s size=%d) does not match BackupInfo (sha=%s size=%d)", sha, size, info.SHA256, info.SizeBytes)
	}
	snapshot := openSnapshotForTest(t, dest)
	assertSnapshotMatchesSource(t, snapshot, db)

	// The residue is confined to the private temp dir next to dest.
	var residues []string
	for _, entry := range readDirNames(t, dir) {
		if entry == filepath.Base(dest) {
			continue
		}
		if !strings.HasPrefix(entry, ".musiclib-backup-") {
			t.Fatalf("unexpected entry %q in backup dir", entry)
		}
		residues = append(residues, entry)
	}
	if len(residues) != 1 {
		t.Fatalf("temp residue directories = %v, want exactly 1", residues)
	}
	if _, statErr := os.Stat(filepath.Join(dir, residues[0], "snapshot.db")); statErr != nil {
		t.Fatalf("expected snapshot residue inside %q: %v", residues[0], statErr)
	}

	// Restoring the remover lets a fresh backup succeed cleanly at another path.
	backupRemoveFile = os.Remove
	if _, err := Backup(ctx, db, filepath.Join(t.TempDir(), "clean.db")); err != nil {
		t.Fatalf("Backup with restored remover: %v", err)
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
	info, err := Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min: 1, Max: LatestSchemaVersion})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if info.Path != restorePath {
		t.Fatalf("RestoreInfo.Path = %q, want %q", info.Path, restorePath)
	}
	if info.SchemaVersion != LatestSchemaVersion {
		t.Fatalf("RestoreInfo.SchemaVersion = %d, want %d", info.SchemaVersion, LatestSchemaVersion)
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
	if got := queryInt(t, restored, `SELECT COUNT(*) FROM schema_migrations`); got != LatestSchemaVersion {
		t.Fatalf("restored schema_migrations rows = %d, want %d", got, LatestSchemaVersion)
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
		assertTargetAndTempAbsent(t, dest)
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
		assertTargetAndTempAbsent(t, dest)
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
		assertTargetAndTempAbsent(t, dest)
	})

	t.Run("too old", func(t *testing.T) {
		db, _ := openFixtureDB(t)
		seedDesignStatsFixture(t, db)
		backupPath := filepath.Join(t.TempDir(), "current-backup.db")
		if _, err := Backup(ctx, db, backupPath); err != nil {
			t.Fatalf("Backup: %v", err)
		}
		dest := filepath.Join(t.TempDir(), "restored.db")
		minVer := LatestSchemaVersion + 1
		info, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: minVer, Max: minVer})
		if err == nil {
			t.Fatalf("Restore accepted schema version %d for supported [%d,%d], want error", LatestSchemaVersion, minVer, minVer)
		}
		if !errors.Is(err, ErrRestoreVerificationFailed) || !errors.Is(err, ErrSchemaTooOld) {
			t.Fatalf("error = %v, want ErrRestoreVerificationFailed and ErrSchemaTooOld", err)
		}
		for _, want := range []string{fmt.Sprintf("%d", LatestSchemaVersion), fmt.Sprintf("supported minimum %d", minVer)} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q should mention %q", err.Error(), want)
			}
		}
		if info != (RestoreInfo{}) {
			t.Fatalf("failed restore returned info %+v, want zero RestoreInfo", info)
		}
		assertTargetAndTempAbsent(t, dest)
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
			if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
				t.Fatalf("iteration %d: schema_migrations rows = %d, want %d", i, n, LatestSchemaVersion)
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
			info, err := Restore(ctx, backupPath, dest, SchemaVersionRange{Min: 1, Max: LatestSchemaVersion})
			if err != nil {
				t.Fatalf("good restore %d: %v", i, err)
			}
			if info.SHA256 != backupInfo.SHA256 || info.SizeBytes != backupInfo.SizeBytes || info.SchemaVersion != LatestSchemaVersion {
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
			assertTargetAndTempAbsent(t, dest)
		}
	})
}

func assertTargetAndTempAbsent(t *testing.T, dest string) {
	t.Helper()
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected destination %q to remain absent after failure, lstat err = %v", dest, statErr)
	}
	for _, entry := range readDirNames(t, filepath.Dir(dest)) {
		if strings.HasPrefix(entry, ".musiclib-restore-") || strings.HasPrefix(entry, ".musiclib-backup-") {
			t.Fatalf("unexpected temp residue %q left in %q", entry, filepath.Dir(dest))
		}
	}
}

func copyFileBytesForTest(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %q: %v", src, err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatalf("write %q: %v", dst, err)
	}
}

func mutateSQLiteForTest(t *testing.T, path string, stmts ...string) {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("abs %q: %v", path, err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(0)")
	u.RawQuery = q.Encode()

	db, err := sql.Open(sqliteDriverName, u.String())
	if err != nil {
		t.Fatalf("open mutate db %q: %v", path, err)
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			t.Fatalf("mutate exec %q: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close mutate db %q: %v", path, err)
	}
}

func TestRestoreRejectsFourCorruptionClasses(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)
	store := NewGalleryStore(db)
	if _, err := store.UpsertWork(ctx, GalleryWorkRow{
		ID: "w-restore-1", Kind: "album", Title: "Restore Album", PrimaryArtistID: fixtureArtistID, ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("UpsertWork: %v", err)
	}
	if _, err := store.TouchWorkView(ctx, "w-restore-1"); err != nil {
		t.Fatalf("TouchWorkView: %v", err)
	}
	if _, err := store.CreateWishlistItem(ctx, GalleryWishlistRow{
		ID: "wl-restore-1", ArtistID: fixtureArtistID, WorkTitle: "Wishlist Album",
	}); err != nil {
		t.Fatalf("CreateWishlistItem: %v", err)
	}

	baseBackup := filepath.Join(t.TempDir(), "base-v5.db")
	if _, err := Backup(ctx, db, baseBackup); err != nil {
		t.Fatalf("Backup base v5: %v", err)
	}
	supported := SchemaVersionRange{Min: 1, Max: LatestSchemaVersion}

	cases := []struct {
		name       string
		mutate     []string
		wantErr    error
		notErr     error
		wantSubstr []string
	}{
		{
			name: "orphan foreign key in gallery_activity",
			mutate: []string{
				`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at) VALUES ('missing-work-id', '2026-12-29T00:00:00Z', 1, '2026-12-29T00:00:00Z')`,
			},
			wantErr:    ErrRestoreVerificationFailed,
			wantSubstr: []string{"foreign_key_check", "gallery_activity"},
		},
		{
			name: "missing gallery_wishlist table at schema v5",
			mutate: []string{
				`DROP TABLE gallery_wishlist`,
			},
			wantErr:    ErrRestoreVerificationFailed,
			wantSubstr: []string{"gallery_wishlist"},
		},
		{
			name: "corrupted 005 checksum",
			mutate: []string{
				`UPDATE schema_migrations SET checksum = '0000000000000000000000000000000000000000000000000000000000000000' WHERE version = 5`,
			},
			wantErr:    ErrMigrationChecksumMismatch,
			wantSubstr: []string{"checksum"},
		},
		{
			name: "missing 004 migration gap",
			mutate: []string{
				`DELETE FROM schema_migrations WHERE version = 4`,
			},
			wantErr:    ErrMigrationHistoryCorrupt,
			notErr:     ErrSchemaUpgradeRequired,
			wantSubstr: []string{"contiguous prefix", "expected version 4"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			badBackup := filepath.Join(t.TempDir(), "corrupt-backup.db")
			copyFileBytesForTest(t, baseBackup, badBackup)
			mutateSQLiteForTest(t, badBackup, tc.mutate...)

			dest := filepath.Join(t.TempDir(), "restored.db")
			info, err := Restore(ctx, badBackup, dest, supported)
			if err == nil {
				t.Fatalf("Restore succeeded for %s, want error", tc.name)
			}
			if !errors.Is(err, ErrRestoreVerificationFailed) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want ErrRestoreVerificationFailed and %v", err, tc.wantErr)
			}
			if tc.notErr != nil && errors.Is(err, tc.notErr) {
				t.Fatalf("error = %v must not match %v", err, tc.notErr)
			}
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q should contain %q", err.Error(), sub)
				}
			}
			if info != (RestoreInfo{}) {
				t.Fatalf("failed restore returned non-zero info: %+v", info)
			}
			assertTargetAndTempAbsent(t, dest)
		})
	}

	t.Run("corrupt backup never modifies existing target", func(t *testing.T) {
		badBackup := filepath.Join(t.TempDir(), "bad.db")
		copyFileBytesForTest(t, baseBackup, badBackup)
		mutateSQLiteForTest(t, badBackup, `DROP TABLE gallery_wishlist`)

		dest := filepath.Join(t.TempDir(), "existing.db")
		sentinel := []byte("preserve-me")
		if err := os.WriteFile(dest, sentinel, 0o600); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		if _, err := Restore(ctx, badBackup, dest, supported); !errors.Is(err, ErrRestoreTargetExists) {
			t.Fatalf("error = %v, want ErrRestoreTargetExists", err)
		}
		got, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(got, sentinel) {
			t.Fatalf("existing target altered: got=%q err=%v", got, err)
		}
	})

	t.Run("publish collision preserves racing target and cleans temp dir", func(t *testing.T) {
		destDir := t.TempDir()
		dest := filepath.Join(destDir, "race.db")
		sentinel := []byte("racing-winner")
		restorePublishHook = func(tempPath, destPath string) error {
			return os.WriteFile(destPath, sentinel, 0o600)
		}
		t.Cleanup(func() { restorePublishHook = nil })

		_, err := Restore(ctx, baseBackup, dest, supported)
		if !errors.Is(err, ErrRestoreTargetExists) {
			t.Fatalf("error = %v, want ErrRestoreTargetExists", err)
		}
		got, readErr := os.ReadFile(dest)
		if readErr != nil || !bytes.Equal(got, sentinel) {
			t.Fatalf("racing target altered: got=%q err=%v", got, readErr)
		}
		for _, entry := range readDirNames(t, destDir) {
			if strings.HasPrefix(entry, ".musiclib-restore-") {
				t.Fatalf("temp dir %q leaked after publish collision", entry)
			}
		}
	})
}

func TestRestoreValidV4BackupAndUpgradeToV5(t *testing.T) {
	ctx := context.Background()
	v4FS := fstest.MapFS{}
	for _, name := range []string{
		"001_initial.sql",
		"002_ledger_decisions.sql",
		"003_core_k6.sql",
		"004_asset_tables.sql",
	} {
		data, err := fs.ReadFile(EmbeddedMigrations(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		v4FS[name] = &fstest.MapFile{Data: data}
	}

	v4Path := filepath.Join(t.TempDir(), "v4.db")
	raw, err := openRaw(ctx, v4Path)
	if err != nil {
		t.Fatalf("openRaw v4: %v", err)
	}
	if err := Migrate(ctx, raw, v4FS); err != nil {
		_ = raw.Close()
		t.Fatalf("Migrate v4: %v", err)
	}
	insertArtist(t, raw, fixtureArtistID, "David Tao")
	insertRelease(t, raw, fixtureRelease1ID, "David Tao", 1997)
	insertCollectionItem(t, raw, fixtureItem1ID, fixtureRelease1ID, "physical")
	mustExec(t, raw,
		`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at)
		 VALUES ('loc-v4', 'nas', 'NAS', 'primary_library', ?, ?)`, fixtureTimestamp, fixtureTimestamp)

	v4Backup := filepath.Join(t.TempDir(), "musiclib-v4.db")
	bInfo, err := Backup(ctx, raw, v4Backup)
	_ = raw.Close()
	if err != nil {
		t.Fatalf("Backup v4: %v", err)
	}
	if bInfo.SchemaVersion != 4 {
		t.Fatalf("v4 backup SchemaVersion = %d, want 4", bInfo.SchemaVersion)
	}

	restoredDir := t.TempDir()
	restoredPath := filepath.Join(restoredDir, "restored-v4.db")
	rInfo, err := Restore(ctx, v4Backup, restoredPath, SchemaVersionRange{Min: 1, Max: LatestSchemaVersion})
	if err != nil {
		t.Fatalf("Restore valid v4 backup: %v", err)
	}
	if rInfo.SchemaVersion != 4 || rInfo.CleanupError != nil {
		t.Fatalf("unexpected RestoreInfo for v4: %+v", rInfo)
	}

	backupDir := makeBackupDir(t, restoredPath)
	upgraded, err := OpenWithBackup(ctx, restoredPath)
	if err != nil {
		t.Fatalf("OpenWithBackup v4->v5 after restore: %v", err)
	}
	defer upgraded.Close()

	if sv, err := SchemaVersion(ctx, upgraded); err != nil || sv != LatestSchemaVersion {
		t.Fatalf("SchemaVersion after upgrade = (%d, %v), want %d", sv, err, LatestSchemaVersion)
	}
	if got := tableNames(t, upgraded); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables after upgrade = %v, want %v", got, expectedTables)
	}
	if got := queryString(t, upgraded, `SELECT canonical_name FROM artists WHERE id = ?`, fixtureArtistID); got != "David Tao" {
		t.Fatalf("artist lost after v4->v5 upgrade: %q", got)
	}
	if got := queryInt(t, upgraded, `SELECT COUNT(*) FROM asset_storage_locations`); got != 1 {
		t.Fatalf("asset row lost after v4->v5 upgrade: %d", got)
	}
	if entries := readDirNames(t, backupDir); len(entries) != 1 || !strings.HasPrefix(entries[0], "musiclib-v4-") {
		t.Fatalf("expected one pre-migration v4 backup in %q, got %v", backupDir, entries)
	}
}

func TestBackupRejectsCorruptSource(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name       string
		mutate     []string
		wantErr    error
		wantSubstr string
	}{
		{
			name: "orphan foreign key in gallery_activity",
			mutate: []string{
				`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at) VALUES ('orphan-work', '2026-12-29T00:00:00Z', 1, '2026-12-29T00:00:00Z')`,
			},
			wantErr:    ErrBackupVerificationFailed,
			wantSubstr: "foreign_key_check",
		},
		{
			name: "missing gallery_wishlist table at v5",
			mutate: []string{
				`DROP TABLE gallery_wishlist`,
			},
			wantErr:    ErrBackupVerificationFailed,
			wantSubstr: "gallery_wishlist",
		},
		{
			name: "missing 004 migration gap",
			mutate: []string{
				`DELETE FROM schema_migrations WHERE version = 4`,
			},
			wantErr:    ErrMigrationHistoryCorrupt,
			wantSubstr: "contiguous prefix",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, path := openFixtureDB(t)
			if err := db.Close(); err != nil {
				t.Fatalf("close db: %v", err)
			}
			mutateSQLiteForTest(t, path, tc.mutate...)

			raw, err := openRaw(ctx, path)
			if err != nil {
				t.Fatalf("reopen mutated db: %v", err)
			}
			defer raw.Close()

			dest := filepath.Join(t.TempDir(), "should-fail.db")
			_, err = Backup(ctx, raw, dest)
			if err == nil {
				t.Fatalf("Backup succeeded for %s, want error", tc.name)
			}
			if !errors.Is(err, ErrBackupVerificationFailed) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want ErrBackupVerificationFailed and %v", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("error %q should contain %q", err.Error(), tc.wantSubstr)
			}
			assertTargetAndTempAbsent(t, dest)
		})
	}
}
