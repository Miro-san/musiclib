// Package storage owns MusicLib's SQLite persistence layer: opening the
// database with the required per-connection PRAGMAs, applying forward-only
// embedded migrations, and exposing the connection pool to callers.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	// modernc.org/sqlite is the approved pure-Go SQLite driver (no CGo).
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	sqliteDriverName = "sqlite"

	// busyTimeoutMillis is the per-connection SQLite lock wait budget (5s).
	busyTimeoutMillis = 5000
)

// DSN returns the SQLite URI for path with the per-connection PRAGMAs that
// modernc.org/sqlite applies whenever the pool opens a new connection:
//
//	foreign_keys=ON, busy_timeout=5000, synchronous=NORMAL, temp_store=MEMORY
func DSN(path string) (string, error) {
	if path == "" {
		return "", errors.New("storage: database path is empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("storage: resolve database path: %w", err)
	}

	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absPath)}
	q := url.Values{}
	// url.Values keeps all values for a repeated key; modernc applies each
	// _pragma value in order on every new connection.
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMillis))
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "temp_store(MEMORY)")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Open opens or creates the SQLite database at path, applies the database
// settings, runs the embedded forward-only migrations (validating checksums
// and schema version compatibility), and returns the ready connection pool.
//
// The parent directory of path must already exist. The caller owns the
// returned *sql.DB and must Close it.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	db, err := openRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// OpenForInit opens a database for `musiclib init` without --with-backup.
// Brand-new databases (no migration history) and already-current databases
// succeed normally. Existing older databases with migration history and pending
// migrations fail closed with ErrSchemaUpgradeRequired so upgrades never run
// without a verified pre-migration backup (Issue #28, DECISIONS #3).
func OpenForInit(ctx context.Context, path string) (*sql.DB, error) {
	db, err := openRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	plan, err := planMigrations(ctx, db, EmbeddedMigrations())
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if len(plan.pending) == 0 {
		return db, nil
	}
	applied, err := readApplied(ctx, db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if len(applied) > 0 {
		curVer, verErr := readSchemaVersion(ctx, db)
		_ = db.Close()
		if verErr != nil {
			return nil, fmt.Errorf("%w: could not read schema_version (%v); requires pre-migration backup before upgrading to %d",
				ErrSchemaUpgradeRequired, verErr, LatestSchemaVersion)
		}
		return nil, fmt.Errorf("%w: database at schema_version %d requires pre-migration backup before upgrading to %d",
			ErrSchemaUpgradeRequired, curVer, LatestSchemaVersion)
	}
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// OpenNoMigrate opens an existing SQLite database at path, applies database
// settings, and validates checksums and schema compatibility without applying
// any pending migrations. If migrations are pending it closes the pool and
// returns ErrSchemaUpgradeRequired so ordinary commands cannot silently
// upgrade a ledger without an explicit backup.
func OpenNoMigrate(ctx context.Context, path string) (*sql.DB, error) {
	db, err := openRaw(ctx, path)
	if err != nil {
		return nil, err
	}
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

// OpenForBackup opens an existing SQLite database for backup without applying
// pending migrations (P3-20). It validates migration checksums and rejects
// uninitialized (schema_version < 1) or newer-than-supported databases, while
// allowing older recognized schemas to be backed up as-is.
func OpenForBackup(ctx context.Context, path string) (*sql.DB, error) {
	db, err := openRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	if _, err := planMigrations(ctx, db, EmbeddedMigrations()); err != nil {
		_ = db.Close()
		return nil, err
	}
	ver, err := readSchemaVersion(ctx, db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if ver < 1 {
		_ = db.Close()
		return nil, fmt.Errorf("%w: database schema_version is %d (uninitialized)", ErrSchemaTooOld, ver)
	}
	return db, nil
}

// OpenGalleryWriter opens an existing, already-migrated SQLite database with
// a single-connection pool dedicated to lightweight gallery_* state writes.
// It never creates a missing database and never applies pending migrations.
func OpenGalleryWriter(ctx context.Context, path string) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("storage: database path is empty")
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("storage: database %q does not exist (it is never created automatically)", path)
		}
		return nil, fmt.Errorf("storage: inspect database %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("storage: database %q is not a regular file", path)
	}
	db, err := OpenNoMigrate(ctx, path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

// IsBusyError reports whether err represents a SQLite busy/locked timeout
// (SQLITE_BUSY / SQLITE_LOCKED) that callers can safely map to HTTP 503.
func IsBusyError(err error) bool {
	if err == nil {
		return false
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked") ||
		strings.Contains(msg, "sqlite_busy")
}

// openRaw opens the database and applies the database-level PRAGMAs without
// running migrations. It exists so tests can exercise Migrate with synthetic
// migration fixtures.
func openRaw(ctx context.Context, path string) (*sql.DB, error) {
	dsn, err := DSN(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open database: %w", err)
	}
	// Unlimited open connections allows concurrent WAL readers without blocking
	// each other; per-connection PRAGMAs (foreign_keys, busy_timeout, etc.) are
	// enforced via the DSN. Concurrent write-heavy servers should open a
	// dedicated single-connection writer pool via OpenGalleryWriter to serialize
	// in-process writes and avoid SQLITE_BUSY contention.
	db.SetMaxOpenConns(0)

	if err := configureDatabase(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// configureDatabase applies the database-wide persistent settings. WAL mode
// is stored in the database header and survives reopening; synchronous and
// temp_store are also applied per connection through the DSN.
func configureDatabase(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fmt.Errorf("storage: enable WAL: %w", err)
	}
	if mode != "wal" {
		return fmt.Errorf("storage: PRAGMA journal_mode=WAL returned %q, want \"wal\"", mode)
	}
	return nil
}
