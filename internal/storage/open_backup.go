package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	// defaultBackupDirName is the approved D1 sub-directory name under the
	// database's directory. It is never created automatically.
	defaultBackupDirName = "backups"

	// maxDefaultBackupNameAttempts bounds same-second backup-name collisions
	// when OpenWithBackup retries with the next second's name.
	maxDefaultBackupNameAttempts = 3
)

// defaultBackupNow is time.Now, replaceable only by tests to drive
// same-second backup-name collisions deterministically. Production leaves it
// as time.Now. Tests that replace it must not run in parallel.
var defaultBackupNow = time.Now

// DefaultBackupDir returns the default backup directory for the database at
// dbPath: <db dir>/backups (D1). The directory must already exist; it is
// never created implicitly.
func DefaultBackupDir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), defaultBackupDirName)
}

// OpenWithBackup opens or creates the SQLite database at dbPath like Open,
// but when embedded migrations are pending it first writes and verifies a
// pre-migration snapshot into the default backup directory
// (<db dir>/backups) and only then applies the pending batch atomically.
//
// Behavior:
//   - No pending migrations: returns the opened pool without creating any
//     backup and without inspecting the backup directory (no-op).
//   - Pending migrations: the default backup directory must already exist as
//     a directory. It is never created automatically: a missing directory (or
//     a non-directory at that path) fails closed with a clear error and no
//     migration is applied.
//   - The backup file name is BackupFileName(preMigrationSchemaVersion, now)
//     inside the default directory. If that name is already taken (for
//     example a concurrent OpenWithBackup in the same second), the call waits
//     for the next UTC second and retries with a fresh name, up to
//     maxDefaultBackupNameAttempts attempts; an existing file is never
//     overwritten and the migration batch is not applied until a verified
//     backup exists.
//   - Backup failure, verification failure or a backup temp-cleanup residue
//     (CleanupError) fail closed: no migration runs and the error is returned.
//
// The migration and backup semantics are exactly those of MigrateWithBackup.
func OpenWithBackup(ctx context.Context, dbPath string) (*sql.DB, error) {
	return openWithBackupFS(ctx, dbPath, EmbeddedMigrations())
}

// openWithBackupFS is OpenWithBackup with an explicit migration filesystem,
// so tests can exercise pending multi-step migrations without adding files to
// the embedded set.
func openWithBackupFS(ctx context.Context, dbPath string, fsys fs.FS) (*sql.DB, error) {
	db, err := openRaw(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	fail := func(cause error) (*sql.DB, error) {
		_ = db.Close()
		return nil, cause
	}

	plan, err := planMigrations(ctx, db, fsys)
	if err != nil {
		return fail(err)
	}
	if len(plan.pending) == 0 {
		return db, nil
	}

	backupDir := DefaultBackupDir(dbPath)
	info, err := os.Stat(backupDir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fail(fmt.Errorf("storage: default backup directory %q does not exist; create it explicitly (it is never created automatically); no migrations were applied", backupDir))
	case err != nil:
		return fail(fmt.Errorf("storage: inspect default backup directory %q: %w", backupDir, err))
	case !info.IsDir():
		return fail(fmt.Errorf("storage: default backup directory %q is not a directory; no migrations were applied", backupDir))
	}

	var lastErr error
	for attempt := 0; attempt < maxDefaultBackupNameAttempts; attempt++ {
		// Re-read the pre-migration version on every attempt: another process
		// may have migrated the database while this call waited, and the
		// backup name must carry the version that is actually captured.
		preVersion, err := readSchemaVersion(ctx, db)
		if err != nil {
			return fail(err)
		}
		now := defaultBackupNow()
		backupPath := filepath.Join(backupDir, BackupFileName(preVersion, now))
		if err := MigrateWithBackup(ctx, db, fsys, backupPath); err == nil {
			return db, nil
		} else if !errors.Is(err, ErrBackupTargetExists) {
			return fail(err)
		} else {
			lastErr = err
		}
		// The generated name is taken (same-second concurrent backup or an
		// existing file). Wait for the next UTC second so the next candidate
		// name differs; nothing was applied by the failed attempt.
		nextSecond := time.Unix(now.Unix()+1, 0)
		if wait := time.Until(nextSecond); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return fail(fmt.Errorf("storage: waiting for the next backup name slot: %w (last error: %v)", ctx.Err(), lastErr))
			case <-timer.C:
			}
		}
	}
	return fail(fmt.Errorf("storage: could not allocate a free backup name in %q after %d attempts; no migrations were applied: %w",
		backupDir, maxDefaultBackupNameAttempts, lastErr))
}
