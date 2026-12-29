package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var (
	// ErrRestoreTargetExists is returned when the restore destination already
	// exists. Restores never overwrite an existing path.
	ErrRestoreTargetExists = errors.New("storage: restore target already exists")

	// ErrRestoreVerificationFailed is returned when a restored copy fails any
	// verification step (open, integrity_check, foreign_key_check, version
	// compatibility, migration history/checksums, required tables, schema
	// match, or data match). A failed target is never published or reported
	// as usable.
	ErrRestoreVerificationFailed = errors.New("storage: restore verification failed")

	// ErrSchemaTooOld is returned when a database's schema version is below
	// the application's supported minimum.
	ErrSchemaTooOld = errors.New("storage: database schema is older than this application supports")
)

// SchemaVersionRange is the inclusive schema_version interval an application
// supports. The caller supplies it explicitly; this package does not hardcode
// a version policy.
type SchemaVersionRange struct {
	Min int
	Max int
}

// RestoreInfo describes a restore that passed full verification.
type RestoreInfo struct {
	// Path is the new database path created by the restore.
	Path string
	// SchemaVersion is the schema version recorded in the restored database.
	SchemaVersion int
	// SHA256 is the lowercase hex SHA-256 of the restored file bytes.
	SHA256 string
	// SizeBytes is the size of the restored file in bytes.
	SizeBytes int64
	// CleanupError is non-nil only when the restored database at Path is
	// published and valid but the private temporary artifacts created for it
	// could not be fully removed.
	CleanupError error
}

// restorePublishHook is a test-only seam invoked after the staged copy has
// been verified and before it is linked to destPath. Production leaves it nil.
// Tests that set it must not run in parallel.
var restorePublishHook func(tempPath, destPath string) error

// Restore restores a consistent backup to a NEW path (destPath) using
// staged-then-publish and verifies the staged copy before publishing.
//
//  1. A private 0700 temp directory is created inside filepath.Dir(destPath),
//     and backupPath is copied byte-for-byte to restored.db inside it.
//  2. The staged copy is reopened read-only and verified for: successful open,
//     PRAGMA integrity_check=ok, PRAGMA foreign_key_check empty, schema
//     version within supported, strict contiguous schema_migrations prefix
//     with matching names and SHA-256 checksums, presence of all required
//     tables for the declared schema version, identical schema definitions,
//     and identical per-table row counts and full row contents compared with
//     the backup.
//  3. os.Link publishes the verified staged file to destPath without
//     overwriting any existing path. EEXIST is reported as
//     ErrRestoreTargetExists.
//
// Any failure before publication removes only the private temp directory
// created by this call; destPath is never created, occupied, overwritten, or
// deleted.
func Restore(ctx context.Context, backupPath, destPath string, supported SchemaVersionRange) (RestoreInfo, error) {
	if backupPath == "" {
		return RestoreInfo{}, errors.New("storage: backup path is empty")
	}
	if destPath == "" {
		return RestoreInfo{}, errors.New("storage: restore destination path is empty")
	}
	if supported.Min < 0 || supported.Max < supported.Min {
		return RestoreInfo{}, fmt.Errorf("storage: invalid supported schema version range [%d, %d]", supported.Min, supported.Max)
	}

	info, err := os.Stat(backupPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RestoreInfo{}, fmt.Errorf("%w: %s", ErrBackupFileMissing, backupPath)
		}
		return RestoreInfo{}, fmt.Errorf("storage: inspect backup %q: %w", backupPath, err)
	}
	if !info.Mode().IsRegular() {
		return RestoreInfo{}, fmt.Errorf("storage: backup %q is not a regular file", backupPath)
	}

	if err := ensureTargetAbsent(destPath, ErrRestoreTargetExists); err != nil {
		return RestoreInfo{}, err
	}
	if err := requireParentDir(destPath); err != nil {
		return RestoreInfo{}, err
	}

	tempDir, err := os.MkdirTemp(filepath.Dir(destPath), ".musiclib-restore-*")
	if err != nil {
		return RestoreInfo{}, fmt.Errorf("storage: create private restore temp directory: %w", err)
	}
	tempPath := filepath.Join(tempDir, "restored.db")
	cleanup := func() error { return removeTempDir(tempPath, tempDir, os.Remove) }
	fail := func(cause error) (RestoreInfo, error) {
		if cleanupErr := cleanup(); cleanupErr != nil {
			return RestoreInfo{}, errors.Join(cause, fmt.Errorf("storage: clean restore temp directory %q: %w", tempDir, cleanupErr))
		}
		return RestoreInfo{}, cause
	}

	if err := copyFileExclusive(backupPath, tempPath); err != nil {
		return fail(err)
	}

	version, err := verifyRestoredCopy(ctx, backupPath, tempPath, supported)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrRestoreVerificationFailed, err))
	}

	sum, size, err := fileSHA256(tempPath)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrRestoreVerificationFailed, err))
	}

	if restorePublishHook != nil {
		if err := restorePublishHook(tempPath, destPath); err != nil {
			return fail(fmt.Errorf("storage: publish restore %q: %w", destPath, err))
		}
	}

	if err := os.Link(tempPath, destPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fail(fmt.Errorf("%w: %s", ErrRestoreTargetExists, destPath))
		}
		return fail(fmt.Errorf("storage: publish restore %q: %w", destPath, err))
	}

	var cleanupErr error
	if err := cleanup(); err != nil {
		cleanupErr = fmt.Errorf("storage: clean restore temp directory %q: %w", tempDir, err)
	}
	return RestoreInfo{
		Path:          destPath,
		SchemaVersion: version,
		SHA256:        sum,
		SizeBytes:     size,
		CleanupError:  cleanupErr,
	}, nil
}

// copyFileExclusive copies srcPath to a brand-new dstPath using O_EXCL so it
// can never overwrite an existing file.
func copyFileExclusive(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("storage: open backup %q: %w", srcPath, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return err
		}
		return fmt.Errorf("storage: create restore target %q: %w", dstPath, err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return fmt.Errorf("storage: copy backup to %q: %w", dstPath, err)
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		return fmt.Errorf("storage: sync restore target %q: %w", dstPath, err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("storage: close restore target %q: %w", dstPath, err)
	}
	return nil
}

func verifyRestoredCopy(ctx context.Context, backupPath, restoredPath string, supported SchemaVersionRange) (int, error) {
	backupDB, err := openReadOnly(ctx, backupPath)
	if err != nil {
		return 0, fmt.Errorf("open backup read-only: %w", err)
	}
	defer backupDB.Close()

	restoredDB, err := openReadOnly(ctx, restoredPath)
	if err != nil {
		return 0, fmt.Errorf("open restored target read-only: %w", err)
	}
	defer restoredDB.Close()

	if err := checkIntegrity(ctx, restoredDB); err != nil {
		return 0, fmt.Errorf("restored target integrity_check: %w", err)
	}
	if err := checkIntegrity(ctx, backupDB); err != nil {
		return 0, fmt.Errorf("backup integrity_check: %w", err)
	}
	if err := checkForeignKeys(ctx, restoredDB); err != nil {
		return 0, fmt.Errorf("restored target foreign_key_check: %w", err)
	}
	if err := checkForeignKeys(ctx, backupDB); err != nil {
		return 0, fmt.Errorf("backup foreign_key_check: %w", err)
	}

	version, err := readSchemaVersion(ctx, restoredDB)
	if err != nil {
		return 0, fmt.Errorf("restored target schema version: %w", err)
	}
	if version > supported.Max {
		return 0, fmt.Errorf("restored schema version %d is newer than supported maximum %d: %w",
			version, supported.Max, ErrSchemaTooNew)
	}
	if version < supported.Min {
		return 0, fmt.Errorf("restored schema version %d is older than supported minimum %d: %w",
			version, supported.Min, ErrSchemaTooOld)
	}
	if err := validateEmbeddedSchema(ctx, restoredDB, version); err != nil {
		return 0, fmt.Errorf("restored target schema validation: %w", err)
	}

	backupState, err := captureDatabaseState(ctx, backupDB)
	if err != nil {
		return 0, fmt.Errorf("capture backup state: %w", err)
	}
	restoredState, err := captureDatabaseState(ctx, restoredDB)
	if err != nil {
		return 0, fmt.Errorf("capture restored target state: %w", err)
	}
	if err := compareDatabaseStates(backupState, "backup", restoredState, "restored target"); err != nil {
		return 0, err
	}
	return version, nil
}
