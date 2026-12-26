package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"time"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	// ErrSchemaTooNew is returned when the database has a schema version newer
	// than the migrations this application embeds.
	ErrSchemaTooNew = errors.New("storage: database schema is newer than this application supports")

	// ErrMigrationChecksumMismatch is returned when an already-applied
	// migration's file content no longer matches its recorded SHA-256 checksum.
	ErrMigrationChecksumMismatch = errors.New("storage: migration checksum mismatch")

	// ErrInvalidMigration is returned when embedded migration filenames or
	// their versions violate the NNN_name.sql convention.
	ErrInvalidMigration = errors.New("storage: invalid migration")
)

// migrationFileName matches the approved migration naming convention:
// a zero-padded numeric version (at least 3 digits), an underscore, a
// lowercase identifier made of letters/digits/underscores, and ".sql".
var migrationFileName = regexp.MustCompile(`^([0-9]{3,})_([a-z0-9]+(?:_[a-z0-9]+)*)\.sql$`)

// migration is one embedded forward-only migration file.
type migration struct {
	version  int
	name     string
	checksum string // lowercase hex SHA-256 of the file bytes
	sql      string
}

// EmbeddedMigrations returns the embedded migrations directory rooted so that
// migration files live at the filesystem root.
func EmbeddedMigrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		// The embedded path is a compile-time constant; failing here would be
		// a programming error.
		panic(fmt.Sprintf("storage: embedded migrations: %v", err))
	}
	return sub
}

// listMigrations reads, validates, and deterministically sorts migrations
// from fsys. Versions must be positive and unique.
func listMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("storage: read migrations: %w", err)
	}

	migs := make([]migration, 0, len(entries))
	seen := make(map[int]string, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			return nil, fmt.Errorf("%w: unexpected directory %q", ErrInvalidMigration, name)
		}
		match := migrationFileName.FindStringSubmatch(name)
		if match == nil {
			return nil, fmt.Errorf("%w: filename %q does not match NNN_name.sql", ErrInvalidMigration, name)
		}
		version, err := strconv.Atoi(match[1])
		if err != nil || version < 1 {
			return nil, fmt.Errorf("%w: filename %q has invalid version", ErrInvalidMigration, name)
		}
		if prev, dup := seen[version]; dup {
			return nil, fmt.Errorf("%w: duplicate version %d in %q and %q", ErrInvalidMigration, version, prev, name)
		}
		seen[version] = name

		content, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("storage: read migration %q: %w", name, err)
		}
		sum := sha256.Sum256(content)
		migs = append(migs, migration{
			version:  version,
			name:     match[2],
			checksum: hex.EncodeToString(sum[:]),
			sql:      string(content),
		})
	}
	if len(migs) == 0 {
		return nil, fmt.Errorf("%w: no migration files found", ErrInvalidMigration)
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].version < migs[j].version })
	return migs, nil
}

// appliedMigration is a row from schema_migrations.
type appliedMigration struct {
	version  int
	name     string
	checksum string
}

// migrationPlan is the validated result of comparing the database's applied
// migrations with the migration files available in a filesystem.
type migrationPlan struct {
	pending []migration
}

// planMigrations validates fsys and the database's migration state and
// returns the migrations that still need to be applied, in ascending version
// order. db may be a pool or a dedicated connection inside a transaction.
func planMigrations(ctx context.Context, db DBTX, fsys fs.FS) (migrationPlan, error) {
	migs, err := listMigrations(fsys)
	if err != nil {
		return migrationPlan{}, err
	}
	byVersion := make(map[int]migration, len(migs))
	for _, m := range migs {
		byVersion[m.version] = m
	}
	maxSupported := migs[len(migs)-1].version

	applied, err := readApplied(ctx, db)
	if err != nil {
		return migrationPlan{}, err
	}

	appliedByVersion := make(map[int]appliedMigration, len(applied))
	maxApplied := 0
	for _, a := range applied {
		if a.version > maxApplied {
			maxApplied = a.version
		}
		appliedByVersion[a.version] = a
	}

	if maxApplied > maxSupported {
		return migrationPlan{}, fmt.Errorf("%w: database schema version %d is newer than supported version %d; upgrade the application",
			ErrSchemaTooNew, maxApplied, maxSupported)
	}

	for _, a := range applied {
		m, ok := byVersion[a.version]
		if !ok {
			return migrationPlan{}, fmt.Errorf("%w: applied migration version %d (%s) is missing from embedded migrations",
				ErrMigrationChecksumMismatch, a.version, a.name)
		}
		if a.name != m.name {
			return migrationPlan{}, fmt.Errorf("%w: migration %d name %q does not match recorded name %q",
				ErrMigrationChecksumMismatch, a.version, m.name, a.name)
		}
		if a.checksum != m.checksum {
			return migrationPlan{}, fmt.Errorf("%w: migration %d (%s) stored checksum %s does not match file checksum %s",
				ErrMigrationChecksumMismatch, a.version, m.name, a.checksum, m.checksum)
		}
	}

	pending := make([]migration, 0, len(migs)-len(applied))
	for _, m := range migs {
		if _, done := appliedByVersion[m.version]; done {
			continue
		}
		pending = append(pending, m)
	}
	return migrationPlan{pending: pending}, nil
}

// Migrate reconciles the database with the migrations in fsys.
//
// Behavior:
//   - If the database schema version is newer than the newest migration in
//     fsys, Migrate fails with ErrSchemaTooNew (the application must be
//     upgraded; the database is left untouched).
//   - Every already-applied migration must still exist in fsys with the same
//     name and SHA-256 checksum; otherwise Migrate fails with
//     ErrMigrationChecksumMismatch and refuses to start.
//   - All pending migrations are applied atomically: in ascending version
//     order, inside one BEGIN IMMEDIATE transaction together with their
//     schema_migrations rows, committed once at the end. Any error rolls the
//     whole batch back, so the database stays at its exact pre-migration state
//     (schema, schema_migrations rows and data); a database with pending
//     migrations 002 and 003 never ends up at version 2 when 003 fails.
//   - Migrations are forward-only; there are no down migrations.
func Migrate(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	return applyPending(ctx, db, fsys)
}

// schemaMigrationsExists reports whether the schema_migrations table is
// present. On a fresh database 001_initial.sql creates it inside the first
// migration transaction.
func schemaMigrationsExists(ctx context.Context, db DBTX) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("storage: inspect schema_migrations: %w", err)
	}
	return n > 0, nil
}

func readApplied(ctx context.Context, db DBTX) ([]appliedMigration, error) {
	exists, err := schemaMigrationsExists(ctx, db)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx,
		`SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("storage: read schema_migrations: %w", err)
	}
	defer rows.Close()

	var applied []appliedMigration
	for rows.Next() {
		var a appliedMigration
		if err := rows.Scan(&a.version, &a.name, &a.checksum); err != nil {
			return nil, fmt.Errorf("storage: scan schema_migrations: %w", err)
		}
		applied = append(applied, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: iterate schema_migrations: %w", err)
	}
	return applied, nil
}

// applyPending atomically applies every pending migration in fsys.
//
// First a read-only plan validates fsys and the applied state without taking
// the write lock; when nothing is pending this is a cheap no-op (the common
// case for Open on an up-to-date database). When migrations are pending, a
// dedicated connection runs BEGIN IMMEDIATE (taking SQLite's write lock up
// front) and re-reads the applied migrations inside that lock, so two
// concurrent migrators cannot both act on the same pending set. Each pending
// migration's SQL runs and its schema_migrations row is inserted in the same
// transaction; the transaction is committed only after every pending
// migration succeeded. Any error rolls the whole batch back, including DDL,
// so no partially migrated schema, migration row, or data survives.
func applyPending(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	initialPlan, err := planMigrations(ctx, db, fsys)
	if err != nil {
		return err
	}
	if len(initialPlan.pending) == 0 {
		return nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("storage: acquire connection for migrations: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("storage: begin migration transaction: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	rollback := func(cause error) error {
		if !inTx {
			return cause
		}
		inTx = false
		if _, rbErr := conn.ExecContext(context.Background(), `ROLLBACK`); rbErr != nil {
			return errors.Join(cause, fmt.Errorf("storage: rollback migration transaction: %w", rbErr))
		}
		return cause
	}
	commit := func() error {
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return rollback(fmt.Errorf("storage: commit migration transaction: %w", err))
		}
		inTx = false
		return nil
	}

	plan, err := planMigrations(ctx, conn, fsys)
	if err != nil {
		return rollback(err)
	}
	if len(plan.pending) == 0 {
		// Another migrator applied the pending set between the fast-path
		// plan and acquiring the write lock; nothing left to do.
		return rollback(nil)
	}

	appliedAt := time.Now().UTC().Format(time.RFC3339)
	for _, m := range plan.pending {
		if _, err := conn.ExecContext(ctx, m.sql); err != nil {
			return rollback(fmt.Errorf("storage: apply migration %d (%s): %w", m.version, m.name, err))
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
			m.version, m.name, m.checksum, appliedAt); err != nil {
			return rollback(fmt.Errorf("storage: record migration %d (%s): %w", m.version, m.name, err))
		}
	}
	return commit()
}
