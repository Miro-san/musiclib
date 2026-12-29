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
	q.Add("_pragma", "query_only(1)")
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

// QueryOnlyDSN returns the SQLite URI for path opened read-only with
// query_only=1 and without immutable=1, so a long-running reader observes
// committed WAL updates written by concurrent CLI processes.
func QueryOnlyDSN(path string) (string, error) {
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
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMillis))
	q.Add("_pragma", "temp_store(MEMORY)")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// QueryMode selects whether a read-only connection may participate in WAL.
type QueryMode int

const (
	LiveQuery QueryMode = iota
	ImmutableSnapshot
)

// OpenQueryOnly validates the schema without migration. Default live readers
// observe committed WAL updates. ImmutableSnapshot also forbids SQLite from
// creating or touching WAL/SHM files and requires a clean, quiescent ledger.
func OpenQueryOnly(ctx context.Context, path string, mode ...QueryMode) (*sql.DB, error) {
	if len(mode) > 1 || len(mode) == 1 && mode[0] != LiveQuery && mode[0] != ImmutableSnapshot {
		return nil, errors.New("invalid query mode")
	}
	var db *sql.DB
	var err error
	if len(mode) == 1 && mode[0] == ImmutableSnapshot {
		db, err = OpenReadOnly(ctx, path)
	} else {
		db, err = openLiveQuery(ctx, path)
	}
	if err != nil {
		return nil, err
	}
	return checkQuerySchema(ctx, db)
}

func openLiveQuery(ctx context.Context, path string) (*sql.DB, error) {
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
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("storage: database %q does not exist (it is never created automatically)", path)
		}
		return nil, fmt.Errorf("storage: resolve database %q: %w", path, err)
	}
	realPath = filepath.Clean(realPath)
	info, err := os.Lstat(realPath)
	switch {
	case err != nil:
		return nil, fmt.Errorf("storage: inspect real database path %q: %w", realPath, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("storage: database %q (real path %q) is not a regular file", path, realPath)
	}

	dsn, err := QueryOnlyDSN(realPath)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open query-only database: %w", err)
	}
	if pingErr := db.PingContext(ctx); pingErr != nil {
		_ = db.Close()
		// Read-only directory without WAL/SHM companions: fall back to immutable read-only.
		roDB, roErr := OpenReadOnly(ctx, path)
		if roErr != nil {
			return nil, fmt.Errorf("storage: open query-only database %q (real path %q): %w (read-only fallback: %v)", path, realPath, pingErr, roErr)
		}
		db = roDB
	}

	return db, nil
}

func checkQuerySchema(ctx context.Context, db *sql.DB) (*sql.DB, error) {
	plan, err := planMigrations(ctx, db, EmbeddedMigrations())
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if len(plan.pending) > 0 {
		curVer, verErr := readSchemaVersion(ctx, db)
		_ = db.Close()
		if verErr != nil {
			return nil, fmt.Errorf("%w: could not read schema_version (%v); requires %d",
				ErrSchemaUpgradeRequired, verErr, LatestSchemaVersion)
		}
		return nil, fmt.Errorf("%w: database schema_version is %d, requires %d",
			ErrSchemaUpgradeRequired, curVer, LatestSchemaVersion)
	}
	return db, nil
}
