package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// Checklist 1: migration lifecycle.
func TestMigrationLifecycle(t *testing.T) {
	ctx := context.Background()

	t.Run("fresh database applies 001 with 12 tables and checksum row", func(t *testing.T) {
		db, _ := openFixtureDB(t)

		gotTables := tableNames(t, db)
		if !reflect.DeepEqual(gotTables, expectedTables) {
			t.Fatalf("tables = %v, want %v", gotTables, expectedTables)
		}

		triggerCount := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger'`)
		if triggerCount != 25 {
			t.Fatalf("trigger count = %d, want 25", triggerCount)
		}
		indexCount := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name NOT LIKE 'sqlite_%'`)
		if indexCount != 34 {
			t.Fatalf("index count = %d, want 34", indexCount)
		}

		content, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
		if err != nil {
			t.Fatalf("read embedded 001_initial.sql: %v", err)
		}
		sum := sha256.Sum256(content)
		wantChecksum := hex.EncodeToString(sum[:])

		var version int
		var name, checksum, appliedAt string
		if err := db.QueryRow(
			`SELECT version, name, checksum, applied_at FROM schema_migrations WHERE version = 1`).
			Scan(&version, &name, &checksum, &appliedAt); err != nil {
			t.Fatalf("query schema_migrations: %v", err)
		}
		if version != 1 || name != "initial" {
			t.Fatalf("migration row = (version=%d, name=%q), want (1, \"initial\")", version, name)
		}
		if checksum != wantChecksum {
			t.Fatalf("checksum = %q, want SHA-256 %q", checksum, wantChecksum)
		}
		if appliedAt == "" {
			t.Fatal("applied_at is empty")
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
			t.Fatalf("schema_migrations rows = %d, want %d", n, LatestSchemaVersion)
		}
	})

	t.Run("reopen is idempotent and does not reapply", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reopen.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("first Open: %v", err)
		}
		appliedAt := queryString(t, db, `SELECT applied_at FROM schema_migrations WHERE version = 1`)
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		db2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("second Open: %v", err)
		}
		defer db2.Close()
		if n := queryInt(t, db2, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
			t.Fatalf("schema_migrations rows after reopen = %d, want %d", n, LatestSchemaVersion)
		}
		if got := queryString(t, db2, `SELECT applied_at FROM schema_migrations WHERE version = 1`); got != appliedAt {
			t.Fatalf("applied_at changed on reopen: got %q, want %q", got, appliedAt)
		}
		if got := tableNames(t, db2); !reflect.DeepEqual(got, expectedTables) {
			t.Fatalf("tables after reopen = %v, want %v", got, expectedTables)
		}
		// Calling Migrate again on the same database is also a no-op.
		if err := Migrate(ctx, db2, EmbeddedMigrations()); err != nil {
			t.Fatalf("Migrate on up-to-date db: %v", err)
		}
		if n := queryInt(t, db2, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
			t.Fatalf("schema_migrations rows after extra Migrate = %d, want %d", n, LatestSchemaVersion)
		}
	})

	t.Run("tampered checksum refuses to start", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tampered.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("initial Open: %v", err)
		}
		mustExec(t, db, `UPDATE schema_migrations SET checksum = '0000000000000000000000000000000000000000000000000000000000000000' WHERE version = 1`)
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		db2, err := Open(ctx, path)
		if err == nil {
			db2.Close()
			t.Fatal("Open succeeded with tampered checksum, want refusal")
		}
		if !errors.Is(err, ErrMigrationChecksumMismatch) {
			t.Fatalf("error = %v, want ErrMigrationChecksumMismatch", err)
		}
		if !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("error message %q should mention checksum", err.Error())
		}
	})

	t.Run("gapped migration history is rejected as corrupt not pending upgrade", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "gap.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("initial Open: %v", err)
		}
		mustExec(t, db, `DELETE FROM schema_migrations WHERE version = 4`)
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		for _, tc := range []struct {
			name string
			open func(context.Context, string) (*sql.DB, error)
		}{
			{"Open", Open},
			{"OpenNoMigrate", OpenNoMigrate},
			{"OpenForInit", OpenForInit},
			{"OpenForBackup", OpenForBackup},
		} {
			gotDB, err := tc.open(ctx, path)
			if err == nil {
				gotDB.Close()
				t.Fatalf("%s succeeded with missing migration 004, want ErrMigrationHistoryCorrupt", tc.name)
			}
			if !errors.Is(err, ErrMigrationHistoryCorrupt) {
				t.Fatalf("%s error = %v, want ErrMigrationHistoryCorrupt", tc.name, err)
			}
			if errors.Is(err, ErrSchemaUpgradeRequired) {
				t.Fatalf("%s error = %v must not be ErrSchemaUpgradeRequired", tc.name, err)
			}
		}
	})

	t.Run("failing first migration rolls back completely with no schema_migrations table", func(t *testing.T) {
		db, _ := openRawFixtureDB(t)
		bad := fstest.MapFS{
			"001_broken.sql": &fstest.MapFile{Data: []byte(`
CREATE TABLE schema_migrations (
    version    INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    checksum   TEXT NOT NULL,
    applied_at TEXT NOT NULL
);
CREATE TABLE half_created (id TEXT PRIMARY KEY);
INSERT INTO half_created (id) VALUES ('x');
INSERT INTO table_that_does_not_exist (id) VALUES ('boom');
`)},
		}
		err := Migrate(ctx, db, bad)
		if err == nil {
			t.Fatal("Migrate succeeded with failing fixture, want error")
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`); n != 0 {
			t.Fatalf("schema_migrations table count = %d after rollback, want 0", n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`); n != 0 {
			t.Fatalf("non-sqlite table count = %d after rollback, want 0", n)
		}
	})

	t.Run("failing later migration rolls back the whole pending batch", func(t *testing.T) {
		initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
		if err != nil {
			t.Fatalf("read embedded 001: %v", err)
		}
		fixture := fstest.MapFS{
			"001_initial.sql": &fstest.MapFile{Data: initial},
			"002_failing.sql": &fstest.MapFile{Data: []byte(`
CREATE TABLE should_rollback (id TEXT PRIMARY KEY);
INSERT INTO should_rollback (id) VALUES ('x');
INSERT INTO missing_table_for_failure (id) VALUES ('boom');
`)},
		}
		db, _ := openRawFixtureDB(t)
		if err := Migrate(ctx, db, fixture); err == nil {
			t.Fatal("Migrate succeeded with failing 002, want error")
		}
		// Batch atomicity: pending 001 and 002 are one transaction, so the
		// failure of 002 also rolls back 001 - no schema_migrations table and
		// no user tables remain.
		if got := tableNames(t, db); len(got) != 0 {
			t.Fatalf("tables after failed batch = %v, want none", got)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`); n != 0 {
			t.Fatalf("schema_migrations table survived batch rollback: %d", n)
		}
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check after batch rollback = %q, want ok", got)
		}
	})

	t.Run("multiple pending migrations roll back as one batch on later failure", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
		if err != nil {
			t.Fatalf("read embedded 001: %v", err)
		}
		fixture := fstest.MapFS{
			"001_initial.sql": &fstest.MapFile{Data: initial},
			"002_probe.sql":   &fstest.MapFile{Data: []byte(goodMigration002)},
			"003_broken.sql": &fstest.MapFile{Data: []byte(`
CREATE TABLE third_step (id TEXT PRIMARY KEY);
INSERT INTO third_step (id) VALUES ('x');
INSERT INTO missing_table_for_failure (id) VALUES ('boom');
`)},
		}
		if err := Migrate(ctx, db, fixture); err == nil {
			t.Fatal("Migrate succeeded with failing 003, want error")
		}
		// 002 succeeded inside the transaction but must not be visible: the
		// database stays exactly at v1.
		assertV1DataUnchanged(t, db)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'third_step'`); n != 0 {
			t.Fatalf("third_step table survived rollback: count = %d", n)
		}
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check after failed batch = %q, want ok", got)
		}
	})

	t.Run("database newer than application refuses to start", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "future.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("initial Open: %v", err)
		}
		mustExec(t, db,
			`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (999, 'future', 'deadbeef', ?)`,
			fixtureTimestamp)
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		db2, err := Open(ctx, path)
		if err == nil {
			db2.Close()
			t.Fatal("Open succeeded on newer schema, want refusal")
		}
		if !errors.Is(err, ErrSchemaTooNew) {
			t.Fatalf("error = %v, want ErrSchemaTooNew", err)
		}
		for _, want := range []string{"999", "newer", "upgrade"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q should mention %q", err.Error(), want)
			}
		}
	})
}

func TestMigrateConcurrentAppliesOnce(t *testing.T) {
	ctx := context.Background()
	db, _ := openRawFixtureDB(t)
	const callers = 4

	start := make(chan struct{})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- Migrate(ctx, db, EmbeddedMigrations())
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Migrate: %v", err)
		}
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 1`); n != 1 {
		t.Fatalf("schema_migrations version 1 rows = %d, want 1", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
		t.Fatalf("schema_migrations rows = %d, want %d", n, LatestSchemaVersion)
	}
	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables after concurrent Migrate = %v, want %v", got, expectedTables)
	}
	if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity_check after concurrent Migrate = %q, want ok", got)
	}
}

// TestMigrationRollbackFailureDiscardsConnection proves that when ROLLBACK
// itself fails after a failed migration, the error carries both causes and
// states that the connection was discarded; the underlying connection is
// closed by the pool (SQLite then rolls back the uncommitted transaction) and
// the same *sql.DB keeps working for a corrected migration.
func TestMigrationRollbackFailureDiscardsConnection(t *testing.T) {
	ctx := context.Background()
	db, _ := openRawFixtureDB(t)
	initial, err := fs.ReadFile(EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read embedded 001: %v", err)
	}
	fixture := fstest.MapFS{
		"001_initial.sql": &fstest.MapFile{Data: initial},
		"002_failing.sql": &fstest.MapFile{Data: []byte(`
CREATE TABLE should_rollback (id TEXT PRIMARY KEY);
INSERT INTO should_rollback (id) VALUES ('x');
INSERT INTO missing_table_for_failure (id) VALUES ('boom');
`)},
	}
	migrationRollbackHook = func(*sql.Conn) error {
		return errors.New("injected rollback failure")
	}
	t.Cleanup(func() { migrationRollbackHook = nil })

	err = Migrate(ctx, db, fixture)
	if err == nil {
		t.Fatal("Migrate succeeded despite failing migration and rollback, want error")
	}
	if errors.Is(err, ErrMigrationOutcomeUnknown) {
		t.Fatalf("pre-COMMIT rollback failure must not be reported as ErrMigrationOutcomeUnknown: %v", err)
	}
	for _, want := range []string{
		"rollback migration transaction failed; connection discarded",
		"injected rollback failure",
		"apply migration 2 (failing)",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q should contain %q", err.Error(), want)
		}
	}

	// The connection was dropped and SQLite rolled back on close: no tables
	// remain from the failed batch, and the pool still serves queries.
	if got := tableNames(t, db); len(got) != 0 {
		t.Fatalf("tables after discarded-connection rollback = %v, want none", got)
	}

	// The same pool succeeds with a clean migration afterwards.
	if err := Migrate(ctx, db, EmbeddedMigrations()); err != nil {
		t.Fatalf("Migrate after discarded connection: %v", err)
	}
	if got := tableNames(t, db); !reflect.DeepEqual(got, expectedTables) {
		t.Fatalf("tables after clean migration = %v, want %v", got, expectedTables)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != LatestSchemaVersion {
		t.Fatalf("schema_migrations rows = %d, want %d", n, LatestSchemaVersion)
	}
}

// TestMigrationCommitFailureOutcome proves that a COMMIT error is never
// assumed to mean "rolled back": the outcome is verified by re-reading the
// applied set and reported accordingly.
func TestMigrationCommitFailureOutcome(t *testing.T) {
	ctx := context.Background()

	t.Run("commit error with verified pre-migration state", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		fixture := fixtureMigrationsWith002(t, goodMigration002)
		commitSentinel := errors.New("injected commit failure")
		migrationCommitHook = func(*sql.Conn) error {
			return commitSentinel
		}
		t.Cleanup(func() { migrationCommitHook = nil })

		err := Migrate(ctx, db, fixture)
		if err == nil {
			t.Fatal("Migrate succeeded despite commit error, want error")
		}
		if errors.Is(err, ErrMigrationOutcomeUnknown) {
			t.Fatalf("verified pre-migration state must not be reported as unknown: %v", err)
		}
		if !errors.Is(err, commitSentinel) {
			t.Fatalf("error %v does not wrap the commit error (errors.Is failed)", err)
		}
		for _, want := range []string{
			"verified database remains at its pre-migration state",
			"injected commit failure",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q should contain %q", err.Error(), want)
			}
		}
		assertV1DataUnchanged(t, db)
		if got := queryString(t, db, `PRAGMA integrity_check`); got != "ok" {
			t.Fatalf("integrity_check after failed commit = %q, want ok", got)
		}

		// With the fault cleared the same pool applies the batch normally.
		migrationCommitHook = nil
		if err := Migrate(ctx, db, fixture); err != nil {
			t.Fatalf("Migrate retry after commit error: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); n != 1 {
			t.Fatalf("schema_migrations version 2 rows = %d, want 1", n)
		}
	})

	t.Run("cancelled caller context does not hide the commit outcome", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		fixture := fixtureMigrationsWith002(t, goodMigration002)
		callCtx, cancel := context.WithCancel(context.Background())
		migrationCommitHook = func(*sql.Conn) error {
			cancel()
			return context.Canceled
		}
		t.Cleanup(func() {
			migrationCommitHook = nil
			cancel()
		})

		err := Migrate(callCtx, db, fixture)
		if err == nil {
			t.Fatal("Migrate succeeded although the caller context was cancelled at commit")
		}
		if errors.Is(err, ErrMigrationOutcomeUnknown) {
			t.Fatalf("outcome should be verified despite cancelled caller context: %v", err)
		}
		if !strings.Contains(err.Error(), "verified database remains at its pre-migration state") {
			t.Fatalf("error %q should report the verified pre-migration state", err.Error())
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error %v should preserve context.Canceled through wrapping", err)
		}
		assertV1DataUnchanged(t, db)
	})

	t.Run("commit applied but reported as error is verified as applied", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		fixture := fixtureMigrationsWith002(t, goodMigration002)
		migrationCommitHook = func(conn *sql.Conn) error {
			if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
				return err
			}
			return errors.New("injected post-commit error")
		}
		t.Cleanup(func() { migrationCommitHook = nil })

		if err := Migrate(ctx, db, fixture); err != nil {
			t.Fatalf("Migrate returned %v, want nil after verifying the committed target state", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = 2`); n != 1 {
			t.Fatalf("schema_migrations version 2 rows = %d, want 1", n)
		}
		if got := queryString(t, db, `SELECT note FROM migration_probe WHERE id = 'probe-1'`); got != "applied-by-002" {
			t.Fatalf("migration_probe note = %q, want applied-by-002", got)
		}

		migrationCommitHook = nil
		if err := Migrate(ctx, db, fixture); err != nil {
			t.Fatalf("no-op Migrate after verified commit: %v", err)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != 2 {
			t.Fatalf("schema_migrations rows after no-op = %d, want 2", n)
		}
	})

	t.Run("post-commit verification failure yields ErrMigrationOutcomeUnknown", func(t *testing.T) {
		db, _ := openV1FixtureWithData(t)
		fixture := fixtureMigrationsWith002(t, goodMigration002)
		migrationCommitHook = func(*sql.Conn) error {
			_ = db.Close()
			return errors.New("injected commit failure")
		}
		t.Cleanup(func() { migrationCommitHook = nil })

		err := Migrate(ctx, db, fixture)
		if err == nil {
			t.Fatal("Migrate succeeded although post-commit verification was impossible")
		}
		if !errors.Is(err, ErrMigrationOutcomeUnknown) {
			t.Fatalf("error = %v, want ErrMigrationOutcomeUnknown", err)
		}
		if !strings.Contains(err.Error(), "post-commit verification failed") {
			t.Fatalf("error %q should report post-commit verification failure", err.Error())
		}
	})
}

func TestListMigrationsDeterministicOrder(t *testing.T) {
	t.Run("sorts by numeric version", func(t *testing.T) {
		fsys := fstest.MapFS{
			"010_ten.sql":    &fstest.MapFile{Data: []byte("-- ten")},
			"002_two.sql":    &fstest.MapFile{Data: []byte("-- two")},
			"001_one.sql":    &fstest.MapFile{Data: []byte("-- one")},
			"0003_three.sql": &fstest.MapFile{Data: []byte("-- three")},
		}
		migs, err := listMigrations(fsys)
		if err != nil {
			t.Fatalf("listMigrations: %v", err)
		}
		var gotVersions []int
		var gotNames []string
		for _, m := range migs {
			gotVersions = append(gotVersions, m.version)
			gotNames = append(gotNames, m.name)
			sum := sha256.Sum256([]byte("-- " + m.name))
			if m.checksum != hex.EncodeToString(sum[:]) {
				t.Fatalf("migration %d checksum = %q, want %q", m.version, m.checksum, hex.EncodeToString(sum[:]))
			}
		}
		if want := []int{1, 2, 3, 10}; !reflect.DeepEqual(gotVersions, want) {
			t.Fatalf("versions = %v, want %v", gotVersions, want)
		}
		if want := []string{"one", "two", "three", "ten"}; !reflect.DeepEqual(gotNames, want) {
			t.Fatalf("names = %v, want %v", gotNames, want)
		}
	})

	t.Run("rejects malformed or duplicate filenames", func(t *testing.T) {
		cases := map[string]fstest.MapFS{
			"too few digits": {
				"1_one.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			"uppercase name": {
				"001_Initial.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			"missing name": {
				"001_.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			"wrong extension": {
				"001_initial.txt": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			"duplicate version": {
				"001_one.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
				"001_two.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			"empty directory": {},
		}
		for name, fsys := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := listMigrations(fsys)
				if err == nil {
					t.Fatal("listMigrations succeeded, want error")
				}
				if !errors.Is(err, ErrInvalidMigration) {
					t.Fatalf("error = %v, want ErrInvalidMigration", err)
				}
			})
		}
	})
}
