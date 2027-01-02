package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// LatestSchemaVersion is the highest schema migration version embedded in this build.
const LatestSchemaVersion = 9

// SchemaVersion returns the current applied schema version (0 when empty).
func SchemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	return readSchemaVersion(ctx, db)
}

var (
	// ErrSchemaTooNew is returned when the database has a schema version newer
	// than the migrations this application embeds.
	ErrSchemaTooNew = errors.New("storage: database schema is newer than this application supports")

	// ErrSchemaUpgradeRequired is returned by OpenNoMigrate when the database
	// has pending forward migrations that must be applied explicitly with backup.
	ErrSchemaUpgradeRequired = errors.New("storage: database schema upgrade required")

	// ErrMigrationChecksumMismatch is returned when an already-applied
	// migration's file content no longer matches its recorded SHA-256 checksum.
	ErrMigrationChecksumMismatch = errors.New("storage: migration checksum mismatch")

	// ErrMigrationHistoryCorrupt is returned when schema_migrations is not a
	// strict contiguous prefix of the embedded migrations (e.g., version 004
	// is missing while 005 is recorded).
	ErrMigrationHistoryCorrupt = errors.New("storage: migration history is corrupt")

	// ErrInvalidMigration is returned when embedded migration filenames or
	// their versions violate the NNN_name.sql convention.
	ErrInvalidMigration = errors.New("storage: invalid migration")

	// ErrMigrationOutcomeUnknown is returned when COMMIT of a migration batch
	// returned an error and re-reading the database afterwards shows neither
	// the verified pre-migration state nor the verified target state. The
	// database must be reopened and checked (or restored from the
	// pre-migration backup) before continuing.
	ErrMigrationOutcomeUnknown = errors.New("storage: migration transaction outcome unknown")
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

	maxApplied := 0
	for _, a := range applied {
		if a.version > maxApplied {
			maxApplied = a.version
		}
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

	// readApplied returns rows ordered by version; ensure they form a strict
	// contiguous prefix of the sorted migrations list so gaps (e.g., 004
	// missing while 005 is present) are rejected as corrupt history rather
	// than treated as ordinary pending upgrades.
	for i, a := range applied {
		if i >= len(migs) || a.version != migs[i].version {
			expected := migs[i]
			return migrationPlan{}, fmt.Errorf("%w: applied migrations are not a contiguous prefix of embedded migrations (expected version %d (%s), found version %d (%s))",
				ErrMigrationHistoryCorrupt, expected.version, expected.name, a.version, a.name)
		}
	}

	pending := append([]migration(nil), migs[len(applied):]...)
	return migrationPlan{pending: pending}, nil
}

// requiredTablesByVersion lists the tables introduced by each embedded
// migration (cumulative up to LatestSchemaVersion).
var requiredTablesByVersion = map[int][]string{
	1: {
		"schema_migrations",
		"artists",
		"source_metadata",
		"artist_aliases",
		"releases",
		"release_artists",
		"collection_items",
		"external_identities",
		"display_preferences",
		"display_preference_history",
		"idempotency_keys",
		"identity_decisions",
	},
	2: {
		"ledger_decisions",
	},
	3: nil, // 003_core_k6.sql alters collection_items and recreates ledger_decisions.
	4: {
		"asset_storage_locations",
		"asset_digital_copies",
		"asset_file_sets",
		"asset_files",
		"asset_verify_logs",
	},
	5: {
		"gallery_works",
		"gallery_recordings",
		"gallery_release_contents",
		"gallery_release_profiles",
		"gallery_activity",
		"gallery_artist_profiles",
		"gallery_wishlist",
		"gallery_covers",
		"gallery_track_lyrics",
	},
	6: {
		"gallery_track_lyric_translations",
	},
	7: nil, // 007_classical_gallery.sql alters gallery_* tables and adds ix_gallery_works_kind_artist.
	8: {
		"gallery_search_fts",
	},
	9: nil, // 009_gallery_artist_discography.sql alters gallery_artist_profiles.
}

func requiredTablesForVersion(version int) ([]string, error) {
	if version == 0 {
		return nil, nil
	}
	if version < 0 || version > LatestSchemaVersion {
		return nil, fmt.Errorf("storage: unsupported schema version %d for required-table check", version)
	}
	var tables []string
	for v := 1; v <= version; v++ {
		tables = append(tables, requiredTablesByVersion[v]...)
	}
	sort.Strings(tables)
	return tables, nil
}

func checkRequiredTables(ctx context.Context, db DBTX, schemaVersion int) error {
	required, err := requiredTablesForVersion(schemaVersion)
	if err != nil {
		return err
	}
	if len(required) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return fmt.Errorf("storage: list tables for required-table check: %w", err)
	}
	defer rows.Close()

	present := make(map[string]bool, len(required))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("storage: scan table name: %w", err)
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("storage: iterate table names: %w", err)
	}

	var missing []string
	for _, tbl := range required {
		if !present[tbl] {
			missing = append(missing, tbl)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("storage: database declaring schema_version %d is missing required table(s): %s",
			schemaVersion, strings.Join(missing, ", "))
	}
	return nil
}

// validateEmbeddedSchema checks that schema_migrations is a strict contiguous
// prefix of embedded migrations with matching names and SHA-256 checksums, and
// that every table required for declaredVersion is present.
func validateEmbeddedSchema(ctx context.Context, db DBTX, declaredVersion int) error {
	if _, err := planMigrations(ctx, db, EmbeddedMigrations()); err != nil {
		return err
	}
	return checkRequiredTables(ctx, db, declaredVersion)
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
//   - Any error before COMMIT rolls the whole batch back, including DDL, so
//     the database stays at its exact pre-migration state (schema,
//     schema_migrations rows and data). If ROLLBACK itself fails, the
//     dedicated connection is discarded from the pool (SQLite rolls back the
//     uncommitted transaction when the connection closes) and the rollback
//     error is joined into the returned error.
//   - If COMMIT itself returns an error the outcome is not assumed: the
//     connection is discarded and the applied set is re-read (on a detached,
//     bounded context so a cancelled caller context does not hide the
//     outcome). A verified target state is reported as success, a verified
//     pre-migration state is reported as an error wrapping the commit error,
//     and anything else is ErrMigrationOutcomeUnknown (reopen and verify, or
//     restore the pre-migration backup).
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

// migrationCommitHook and migrationRollbackHook are test-only seams that
// replace COMMIT/ROLLBACK inside applyPending so tests can inject failures.
// Production leaves both nil. Tests that set them must not run in parallel.
var (
	migrationCommitHook   func(conn *sql.Conn) error
	migrationRollbackHook func(conn *sql.Conn) error
)

// discardConn removes conn from the database/sql pool instead of returning a
// connection whose transaction state is uncertain. Returning driver.ErrBadConn
// from Conn.Raw makes database/sql close the connection on release.
func discardConn(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}

// sameApplied reports whether two applied-migration sets match by version,
// name and checksum (applied_at is intentionally ignored).
func sameApplied(a, b []appliedMigration) bool {
	if len(a) != len(b) {
		return false
	}
	index := make(map[int]appliedMigration, len(a))
	for _, m := range a {
		index[m.version] = m
	}
	for _, m := range b {
		other, ok := index[m.version]
		if !ok || other.name != m.name || other.checksum != m.checksum {
			return false
		}
	}
	return true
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
// migration succeeded.
//
// Failure semantics: any error before COMMIT rolls the whole batch back,
// including DDL, so the database stays at its exact pre-migration state and
// the connection is returned to the pool. If ROLLBACK itself fails, the
// connection is discarded (never reused) and the rollback error is joined into
// the returned error. If COMMIT returns an error, the outcome is not assumed:
// the connection is discarded, the applied set is re-read on the pool, and
//   - target state verified: the batch is reported as applied (nil error);
//   - pre-migration state verified: an error wrapping the commit error states
//     that the database was verified to remain at its pre-migration version;
//   - neither verified: ErrMigrationOutcomeUnknown is returned and the caller
//     must reopen and inspect the database or restore the pre-migration backup.
func applyPending(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	initialPlan, err := planMigrations(ctx, db, fsys)
	if err != nil {
		return err
	}
	if len(initialPlan.pending) == 0 {
		return nil
	}
	preApplied, err := readApplied(ctx, db)
	if err != nil {
		return err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("storage: acquire connection for migrations: %w", err)
	}
	defer conn.Close()

	doRollback := func() error {
		if migrationRollbackHook != nil {
			return migrationRollbackHook(conn)
		}
		_, err := conn.ExecContext(context.Background(), `ROLLBACK`)
		return err
	}
	doCommit := func() error {
		if migrationCommitHook != nil {
			return migrationCommitHook(conn)
		}
		_, err := conn.ExecContext(ctx, `COMMIT`)
		return err
	}

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("storage: begin migration transaction: %w", err)
	}
	inTx := true
	defer func() {
		if inTx {
			if rbErr := doRollback(); rbErr != nil {
				discardConn(conn)
			}
		}
	}()
	rollback := func(cause error) error {
		if !inTx {
			return cause
		}
		inTx = false
		if rbErr := doRollback(); rbErr != nil {
			discardConn(conn)
			return errors.Join(cause, fmt.Errorf("storage: rollback migration transaction failed; connection discarded: %w", rbErr))
		}
		return cause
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

	appliedAt := formatTimestamp(time.Now())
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

	target := make([]appliedMigration, 0, len(preApplied)+len(plan.pending))
	target = append(target, preApplied...)
	for _, m := range plan.pending {
		target = append(target, appliedMigration{version: m.version, name: m.name, checksum: m.checksum})
	}

	if commitErr := doCommit(); commitErr != nil {
		inTx = false
		// Best-effort rollback: it only succeeds when SQLite still has the
		// transaction open (i.e. COMMIT did not take effect), but its result
		// is not trusted as proof of outcome.
		_ = doRollback()
		discardConn(conn)
		return resolveCommitOutcome(ctx, db, preApplied, target, commitErr)
	}
	inTx = false
	return nil
}

// postCommitVerifyTimeout bounds the outcome re-read after a COMMIT error.
const postCommitVerifyTimeout = 5 * time.Second

// resolveCommitOutcome re-reads the applied set on the pool after a COMMIT
// error and reports what was actually observed instead of assuming the
// database is back at its pre-migration state. The caller's context is
// detached for the verification query (bounded by postCommitVerifyTimeout):
// a COMMIT often fails because the caller's context was cancelled or timed
// out, and the outcome must still be verifiable in that case.
func resolveCommitOutcome(ctx context.Context, db *sql.DB, preApplied, target []appliedMigration, commitErr error) error {
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postCommitVerifyTimeout)
	defer cancel()
	observed, err := readApplied(verifyCtx, db)
	if err != nil {
		return fmt.Errorf("%w: commit error (%w); post-commit verification failed (%v); reopen the database and verify its schema version or restore the pre-migration backup",
			ErrMigrationOutcomeUnknown, commitErr, err)
	}
	if sameApplied(observed, target) {
		// The commit did take effect; the error was reported after durable
		// application. Nothing left to migrate.
		return nil
	}
	if sameApplied(observed, preApplied) {
		return fmt.Errorf("storage: commit migration transaction failed; verified database remains at its pre-migration state: %w", commitErr)
	}
	return fmt.Errorf("%w: commit error (%w); observed applied state matches neither pre-migration nor target; reopen the database and verify its schema version or restore the pre-migration backup",
		ErrMigrationOutcomeUnknown, commitErr)
}
