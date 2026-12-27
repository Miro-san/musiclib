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

	// modernc.org/sqlite is the approved pure-Go SQLite driver (no CGo).
	_ "modernc.org/sqlite"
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

// OpenVerifiedCurrent opens an EXISTING SQLite database for R-003b claim
// writes without applying any migration. The database must already be at the
// schema version supported by the embedded migrations (all applied, checksums
// valid); otherwise ErrMigrationRequired (or the migration validation error)
// is returned and nothing is written. Missing paths are never created.
func OpenVerifiedCurrent(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("storage: database path is empty")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("storage: inspect database %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("storage: database %q is not a regular file", path)
	}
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
		_ = db.Close()
		return nil, fmt.Errorf("%w: database %q has %d pending migration(s); run migration before R-003b claim writes", ErrMigrationRequired, path, len(plan.pending))
	}
	return db, nil
}

// ErrMigrationRequired is returned by OpenVerifiedCurrent when the database
// still has pending embedded migrations. Claim apply never migrates
// implicitly; it fails closed instead.
var ErrMigrationRequired = errors.New("storage: database requires migration")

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
	db.SetMaxOpenConns(0) // unlimited; per-connection PRAGMAs come from the DSN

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
