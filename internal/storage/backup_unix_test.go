//go:build unix

package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBackupLinkFailureDoesNotPublish proves that a non-EEXIST failure of
// os.Link (here EACCES from a read-only destination directory) is reported as
// a publish error, is not mapped to ErrBackupTargetExists, and never results
// in destPath holding unverified content. The cleanup failure caused by the
// read-only directory is joined into the error instead of being swallowed.
func TestBackupLinkFailureDoesNotPublish(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based link failure cannot be provoked when running as root")
	}
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	seedBackupFixture(t, db)

	dir := t.TempDir()
	dest := filepath.Join(dir, "link-fails.db")
	var tempDir string
	backupPublishHook = func(tempPath, destPath string) error {
		tempDir = filepath.Dir(tempPath)
		// Make the destination directory read-only so link(2) fails with
		// EACCES instead of creating destPath.
		return os.Chmod(dir, 0o555)
	}
	t.Cleanup(func() {
		backupPublishHook = nil
		_ = os.Chmod(dir, 0o755)
	})

	_, err := Backup(ctx, db, dest)
	if err == nil {
		t.Fatal("Backup succeeded although os.Link could not create destPath")
	}
	if errors.Is(err, ErrBackupTargetExists) {
		t.Fatalf("link failure was misreported as ErrBackupTargetExists: %v", err)
	}
	if !strings.Contains(err.Error(), "publish backup") {
		t.Fatalf("error %q should identify the publish step", err.Error())
	}
	if !strings.Contains(err.Error(), "clean backup temp directory") {
		t.Fatalf("error %q should surface the cleanup failure of the read-only directory", err.Error())
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destPath %q exists after failed link, lstat err=%v", dest, statErr)
	}

	// Restore permissions; the only leftover allowed is the private temp dir
	// (its removal was blocked), which never contains destPath.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("restore dir permissions: %v", err)
	}
	if tempDir != "" {
		entries, readErr := os.ReadDir(tempDir)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			t.Fatalf("read temp dir: %v", readErr)
		}
		for _, entry := range entries {
			_ = os.Remove(filepath.Join(tempDir, entry.Name()))
		}
		_ = os.Remove(tempDir)
	}
	if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destPath %q exists after cleanup, lstat err=%v", dest, statErr)
	}

	// The same destination still works normally once the directory is writable.
	backupPublishHook = nil
	info, err := Backup(ctx, db, dest)
	if err != nil {
		t.Fatalf("Backup after restoring directory permissions: %v", err)
	}
	if info.CleanupError != nil {
		t.Fatalf("BackupInfo.CleanupError = %v, want nil", info.CleanupError)
	}
	sha, _ := fileDigestForTest(t, dest)
	if info.SHA256 != sha {
		t.Fatalf("BackupInfo.SHA256 = %s, file sha = %s", info.SHA256, sha)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("source integrity_check = %q, want ok", got)
	}
}
