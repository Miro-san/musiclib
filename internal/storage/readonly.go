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
func OpenReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("storage: database path is empty")
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("storage: database %q does not exist (it is never created automatically); check --db or omit it to use an empty catalog", path)
	case err != nil:
		return nil, fmt.Errorf("storage: inspect database %q: %w", path, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("storage: database %q is not a regular file", path)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if fi, statErr := os.Lstat(path + suffix); statErr == nil {
			return nil, fmt.Errorf("storage: database %q has WAL companion %q (%d bytes): close all writers normally (a clean close checkpoints and removes WAL files) and retry read-only; read-only mode refuses to create or modify these files", path, suffix, fi.Size())
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return nil, fmt.Errorf("storage: inspect WAL companion %q: %w", path+suffix, statErr)
		}
	}
	dsn, err := ReadOnlyDSN(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open read-only database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("storage: open read-only database %q: %w", path, err)
	}
	return db, nil
}
