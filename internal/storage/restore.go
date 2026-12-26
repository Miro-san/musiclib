package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

var (
	// ErrRestoreTargetExists is returned when the restore destination already
	// exists. Restores never overwrite an existing path.
	ErrRestoreTargetExists = errors.New("storage: restore target already exists")

	// ErrRestoreVerificationFailed is returned when a restored copy fails any
	// verification step (open, integrity_check, version compatibility, schema
	// match, or data match). A failed target is never reported as usable.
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
}

// Restore restores a consistent backup to a NEW path (destPath) and verifies
// the result before claiming success.
//
// The backup file is copied byte-for-byte into a newly created destination
// only; an existing destination is never overwritten and in-place restore
// over a live database is intentionally not implemented. The restored copy is
// then reopened read-only and verified for: successful open,
// PRAGMA integrity_check=ok, schema version within supported, identical schema
// definitions (tables/indexes/triggers), and identical per-table row counts
// and full row contents compared with the backup.
//
// Any verification failure returns an error and a zero RestoreInfo; the
// destination is not claimed usable and is left on disk for inspection rather
// than silently deleted.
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
	if err := copyFileExclusive(backupPath, destPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return RestoreInfo{}, fmt.Errorf("%w: %s", ErrRestoreTargetExists, destPath)
		}
		return RestoreInfo{}, err
	}

	version, err := verifyRestoredCopy(ctx, backupPath, destPath, supported)
	if err != nil {
		return RestoreInfo{}, fmt.Errorf("%w: %w", ErrRestoreVerificationFailed, err)
	}

	sum, size, err := fileSHA256(destPath)
	if err != nil {
		return RestoreInfo{}, fmt.Errorf("%w: %w", ErrRestoreVerificationFailed, err)
	}
	return RestoreInfo{
		Path:          destPath,
		SchemaVersion: version,
		SHA256:        sum,
		SizeBytes:     size,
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
