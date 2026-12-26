package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// ReadOnlyDSN returns the SQLite URI for path opened read-only and immutable.
// It never enables WAL or changes database-level settings. Callers must use
// OpenReadOnly, which verifies that no WAL/shm companion files exist first.
func ReadOnlyDSN(path string) (string, error) {
	if path == "" {
		return "", errors.New("storage: database path is empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("storage: resolve database path: %w", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absPath)}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Set("immutable", "1")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMillis))
	q.Add("_pragma", "temp_store(MEMORY)")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// OpenReadOnly opens an EXISTING, cleanly closed SQLite catalog database
// without creating, migrating, checkpointing or otherwise modifying any file.
//
// Zero-side-effect contract: SQLite in WAL mode creates "-wal"/"-shm"
// companions as soon as a read-only connection opens a clean database, and
// can rewrite an existing -shm. To guarantee plan/apply never write anything,
// this function refuses (with an actionable error) any database that has a
// -wal or -shm companion file, and opens the single-file database with
// immutable=1. A normally closed MusicLib catalog has no companion files;
// close any writer normally and retry. A missing path is never created.
//
// Symlinks: the database path is resolved first (filepath.EvalSymlinks) and
// WAL/SHM companions are checked next to the REAL database file (and next to
// the given path as well, fail-closed), then the real path is opened with
// immutable=1. This prevents a symlinked --db path from hiding a real WAL
// located at the target and reading stale data. Unresolvable paths, broken
// links, non-regular targets and unreadable companion checks all fail closed.
func OpenReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("storage: database path is empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("storage: resolve database path %q: %w", path, err)
	}
	absPath = filepath.Clean(absPath)
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("storage: database %q does not exist (it is never created automatically); check --db or omit it to use an empty catalog", path)
		default:
			return nil, fmt.Errorf("storage: resolve database %q: %w (refusing unresolved symlink/alias path)", path, err)
		}
	}
	realPath = filepath.Clean(realPath)
	info, err := os.Lstat(realPath)
	switch {
	case err != nil:
		return nil, fmt.Errorf("storage: inspect real database path %q: %w", realPath, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("storage: database %q (real path %q) is not a regular file", path, realPath)
	}

	// Fail closed: check WAL/SHM companions next to the real database and
	// next to the original path (any entry, including a symlink or dangling
	// link, is refused; an unreadable check is also refused).
	bases := []string{realPath}
	if absPath != realPath {
		bases = append(bases, absPath)
	}
	seen := map[string]bool{}
	for _, base := range bases {
		for _, suffix := range []string{"-wal", "-shm"} {
			companion := base + suffix
			if seen[companion] {
				continue
			}
			seen[companion] = true
			if fi, statErr := os.Lstat(companion); statErr == nil {
				return nil, fmt.Errorf("storage: database %q (real path %q) has WAL companion %q (%d bytes): close all writers normally (a clean close checkpoints and removes WAL files) and retry read-only; read-only mode refuses to create or modify these files", path, realPath, companion, fi.Size())
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return nil, fmt.Errorf("storage: inspect WAL companion %q: %w (refusing uncertain state)", companion, statErr)
			}
		}
	}
	dsn, err := ReadOnlyDSN(realPath)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open read-only database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("storage: open read-only database %q (real path %q): %w", path, realPath, err)
	}
	return db, nil
}
