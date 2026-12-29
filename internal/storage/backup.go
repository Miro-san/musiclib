package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrBackupTargetExists is returned when the requested backup destination
	// already exists. Backups never overwrite an existing path.
	ErrBackupTargetExists = errors.New("storage: backup target already exists")

	// ErrBackupVerificationFailed is returned when a newly created backup
	// cannot be opened, fails integrity_check, or does not match the source
	// database's schema, schema version, and table contents.
	ErrBackupVerificationFailed = errors.New("storage: backup verification failed")

	// ErrBackupFileMissing is returned when a restore source does not exist.
	ErrBackupFileMissing = errors.New("storage: backup file does not exist")
)

// BackupInfo describes a verified consistency backup.
type BackupInfo struct {
	// Path is the caller-supplied destination path.
	Path string
	// SchemaVersion is the database schema version recorded in the backup.
	SchemaVersion int
	// SHA256 is the lowercase hex SHA-256 of the backup file bytes.
	SHA256 string
	// SizeBytes is the size of the backup file in bytes.
	SizeBytes int64
	// CleanupError is non-nil only when the backup at Path is published and
	// valid but the temporary artifacts created for it could not be fully
	// removed. The residue is confined to the private temporary directory
	// named in the error and needs manual disposal; the backup itself must
	// not be treated as invalid because of it.
	CleanupError error
}

// BackupFileName returns the approved backup base name including the schema
// version and a UTC timestamp, e.g. "musiclib-v1-20261226T105200Z.db".
//
// It only names the file; choosing a backup directory is left to the caller
// (and the backup directory policy is still awaiting Owner approval).
func BackupFileName(schemaVersion int, at time.Time) string {
	return fmt.Sprintf("musiclib-v%d-%s.db", schemaVersion, at.UTC().Format("20060102T150405Z"))
}

// backupPublishHook is a test-only seam invoked after the temporary snapshot
// has been verified and before it is published to the final path. Production
// code leaves it nil. Tests use it to prove that a failed publish leaves no
// artifact behind at either path. Tests that set it must not run in parallel.
var backupPublishHook func(tempPath, destPath string) error

// verifyBackupAgainstSourceFunc is the verification step used by Backup. It is
// a package variable only so tests can inject a verification failure and
// prove the temporary snapshot is cleaned up; production never replaces it.
var verifyBackupAgainstSourceFunc = verifyBackupAgainstSource

// backupRemoveFile is os.Remove used when cleaning up a backup's own temporary
// artifacts. It is a variable only so tests can inject a cleanup failure;
// production leaves it as os.Remove. Tests that replace it must not run in
// parallel.
var backupRemoveFile = os.Remove

// Backup writes a consistent online snapshot of db to destPath using
// VACUUM INTO and verifies the resulting file before reporting success.
//
// The destination is caller-supplied and must not already exist; an existing
// path is never overwritten. The parent directory must already exist and is
// never created implicitly.
//
// Temporary ownership is atomic, not probabilistic: Backup creates a private
// directory with os.MkdirTemp in the destination's parent directory (mkdir
// fails atomically if a name is taken, so the created 0700 directory belongs
// to this call alone). The snapshot is written only inside that directory,
// so cleanup can never touch a file created by anyone else.
//
// Exclusive, race-free publication works in three steps:
//
//  1. VACUUM INTO writes the snapshot to snapshot.db inside the private
//     temporary directory (destPath itself is not touched by SQLite).
//  2. The temporary snapshot is reopened read-only and checked for integrity,
//     matching schema definitions, matching schema version, and matching
//     per-table row counts and full row contents.
//  3. os.Link publishes the verified temporary file at destPath. link(2)
//     fails atomically with EEXIST when destPath already exists (regular file,
//     0-byte file, symlink, or directory), so a pre-existing path is never
//     overwritten and concurrent backups racing for the same destPath have
//     exactly one winner. EEXIST is reported as ErrBackupTargetExists; any
//     other link error (for example EPERM on a filesystem without hard link
//     support) is returned as a publish error and never falls back to copy or
//     overwrite.
//
// The pre-flight Lstat check remains only as a fast fail; correctness comes
// from the atomic link. On any failure after VACUUM INTO starts (verification
// failure, publish failure, or link collision) the snapshot, its SQLite
// sidecar files (-journal, -wal, -shm) and the private directory are removed;
// a cleanup failure there is joined into the returned error. After a
// successful publish the same cleanup runs and any failure is reported in
// BackupInfo.CleanupError instead of failing or hiding it: destPath already
// holds the verified backup.
func Backup(ctx context.Context, db *sql.DB, destPath string) (BackupInfo, error) {
	if db == nil {
		return BackupInfo{}, errors.New("storage: backup: nil database")
	}
	if destPath == "" {
		return BackupInfo{}, errors.New("storage: backup destination path is empty")
	}
	if err := ensureTargetAbsent(destPath, ErrBackupTargetExists); err != nil {
		return BackupInfo{}, err
	}
	if err := requireParentDir(destPath); err != nil {
		return BackupInfo{}, err
	}

	tempDir, err := os.MkdirTemp(filepath.Dir(destPath), ".musiclib-backup-*")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("storage: create private backup temp directory: %w", err)
	}
	tempPath := filepath.Join(tempDir, "snapshot.db")
	cleanup := func() error { return removeBackupTempDir(tempPath, tempDir) }
	fail := func(cause error) (BackupInfo, error) {
		if cleanupErr := cleanup(); cleanupErr != nil {
			return BackupInfo{}, errors.Join(cause, fmt.Errorf("storage: clean backup temp directory %q: %w", tempDir, cleanupErr))
		}
		return BackupInfo{}, cause
	}

	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tempPath); err != nil {
		return fail(fmt.Errorf("storage: backup VACUUM INTO %q: %w", tempPath, err))
	}

	version, err := verifyBackupAgainstSourceFunc(ctx, db, tempPath)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrBackupVerificationFailed, err))
	}
	sum, size, err := fileSHA256(tempPath)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrBackupVerificationFailed, err))
	}

	if backupPublishHook != nil {
		if err := backupPublishHook(tempPath, destPath); err != nil {
			return fail(fmt.Errorf("storage: publish backup %q: %w", destPath, err))
		}
	}

	if err := os.Link(tempPath, destPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fail(fmt.Errorf("%w: %s", ErrBackupTargetExists, destPath))
		}
		return fail(fmt.Errorf("storage: publish backup %q: %w", destPath, err))
	}

	// The verified bytes now live at destPath under the same inode. Dropping
	// the temporary name and directory cannot invalidate the backup; a
	// cleanup failure is surfaced through CleanupError for the caller.
	var cleanupErr error
	if err := cleanup(); err != nil {
		cleanupErr = fmt.Errorf("storage: clean backup temp directory %q: %w", tempDir, err)
	}

	return BackupInfo{
		Path:          destPath,
		SchemaVersion: version,
		SHA256:        sum,
		SizeBytes:     size,
		CleanupError:  cleanupErr,
	}, nil
}

// removeBackupTempDir removes the snapshot and any SQLite sidecar files
// inside the private temporary directory, then removes the directory itself.
// Every path it touches was created by this Backup call inside tempDir.
func removeBackupTempDir(tempPath, tempDir string) error {
	return removeTempDir(tempPath, tempDir, backupRemoveFile)
}

// removeTempDir removes tempPath, any SQLite sidecar files (-journal, -wal,
// -shm) inside tempDir, and then tempDir itself.
func removeTempDir(tempPath, tempDir string, removeFn func(string) error) error {
	var errs []error
	for _, p := range []string{tempPath, tempPath + "-journal", tempPath + "-wal", tempPath + "-shm"} {
		if err := removeFn(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := os.Remove(tempDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("remove temp dir: %w", err))
	}
	return errors.Join(errs...)
}

// verifyBackupAgainstSource reopens backupPath read-only and checks that it is
// intact, satisfies foreign key constraints, matches source in schema version,
// schema objects, and table data, and (for versions within [1, LatestSchemaVersion])
// satisfies embedded migration history and required-table checks.
func verifyBackupAgainstSource(ctx context.Context, source *sql.DB, backupPath string) (int, error) {
	backupDB, err := openReadOnly(ctx, backupPath)
	if err != nil {
		return 0, fmt.Errorf("open backup read-only: %w", err)
	}
	defer backupDB.Close()

	if err := checkIntegrity(ctx, backupDB); err != nil {
		return 0, fmt.Errorf("backup integrity_check: %w", err)
	}
	if err := checkForeignKeys(ctx, backupDB); err != nil {
		return 0, fmt.Errorf("backup foreign_key_check: %w", err)
	}

	sourceState, err := captureDatabaseState(ctx, source)
	if err != nil {
		return 0, fmt.Errorf("capture source state: %w", err)
	}
	backupState, err := captureDatabaseState(ctx, backupDB)
	if err != nil {
		return 0, fmt.Errorf("capture backup state: %w", err)
	}
	if err := compareDatabaseStates(sourceState, "source", backupState, "backup"); err != nil {
		return 0, err
	}
	if backupState.SchemaVersion >= 1 && backupState.SchemaVersion <= LatestSchemaVersion {
		if err := validateEmbeddedSchema(ctx, backupDB, backupState.SchemaVersion); err != nil {
			return 0, fmt.Errorf("backup schema validation: %w", err)
		}
	}
	return backupState.SchemaVersion, nil
}

func ensureTargetAbsent(path string, existsErr error) error {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return fmt.Errorf("%w: %s", existsErr, path)
	case errors.Is(err, os.ErrNotExist):
		return nil
	default:
		return fmt.Errorf("storage: inspect target path %q: %w", path, err)
	}
}

func requireParentDir(path string) error {
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("storage: target directory %q is not accessible: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("storage: target parent %q is not a directory", dir)
	}
	return nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("open %q for hashing: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("hash %q: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// openReadOnly opens path with SQLite in read-only mode and per-connection
// busy_timeout. It never writes to the file (so verification leaves backup and
// restored artifacts byte-identical).
func openReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path %q: %w", path, err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absPath)}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMillis))
	u.RawQuery = q.Encode()

	db, err := sql.Open(sqliteDriverName, u.String())
	if err != nil {
		return nil, fmt.Errorf("open read-only database %q: %w", path, err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open read-only database %q: %w", path, err)
	}
	return db, nil
}

// checkIntegrity runs PRAGMA integrity_check and requires the single "ok"
// result. Any error result rows or query failure are reported.
func checkIntegrity(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("PRAGMA integrity_check: %w", err)
	}
	defer rows.Close()

	var results []string
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("scan PRAGMA integrity_check: %w", err)
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate PRAGMA integrity_check: %w", err)
	}
	if len(results) == 1 && results[0] == "ok" {
		return nil
	}
	if len(results) == 0 {
		return errors.New("PRAGMA integrity_check returned no rows")
	}
	return fmt.Errorf("PRAGMA integrity_check reported problems: %s", strings.Join(results, "; "))
}

// checkForeignKeys runs PRAGMA foreign_key_check and fails if any row violates
// a declared foreign key constraint (for example, orphan rows in gallery_activity).
func checkForeignKeys(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("PRAGMA foreign_key_check: %w", err)
	}
	defer rows.Close()

	const maxDetails = 10
	var details []string
	total := 0
	for rows.Next() {
		var tbl, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := rows.Scan(&tbl, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("scan PRAGMA foreign_key_check: %w", err)
		}
		total++
		if len(details) < maxDetails {
			rowStr := "NULL"
			if rowid.Valid {
				rowStr = strconv.FormatInt(rowid.Int64, 10)
			}
			details = append(details, fmt.Sprintf("table=%q rowid=%s parent=%q fkid=%d", tbl, rowStr, parent, fkid))
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate PRAGMA foreign_key_check: %w", err)
	}
	if total == 0 {
		return nil
	}
	suffix := ""
	if total > len(details) {
		suffix = fmt.Sprintf("; ... (%d more)", total-len(details))
	}
	return fmt.Errorf("PRAGMA foreign_key_check reported %d violation(s): %s%s", total, strings.Join(details, "; "), suffix)
}

// schemaObject is one non-internal entry in sqlite_master.
type schemaObject struct {
	Type      string
	Name      string
	TableName string
	SQL       string
}

// tableDigest is a content fingerprint of one table: row count plus a SHA-256
// over the sorted canonical encodings of every full row.
type tableDigest struct {
	Name     string
	RowCount int
	Digest   string
}

// databaseState captures the parts of a database used to compare a backup or
// restored copy against a source: schema version, schema definitions, and
// full table contents.
type databaseState struct {
	SchemaVersion int
	Schema        []schemaObject
	Tables        []tableDigest
}

func captureDatabaseState(ctx context.Context, db *sql.DB) (databaseState, error) {
	version, err := readSchemaVersion(ctx, db)
	if err != nil {
		return databaseState{}, err
	}
	schema, err := readSchemaObjects(ctx, db)
	if err != nil {
		return databaseState{}, err
	}
	tables, err := digestTables(ctx, db, schema)
	if err != nil {
		return databaseState{}, err
	}
	return databaseState{SchemaVersion: version, Schema: schema, Tables: tables}, nil
}

// readSchemaVersion returns the maximum applied migration version, or 0 when
// the database has no schema_migrations table (a fresh pre-migration database).
func readSchemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	var tables int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).
		Scan(&tables); err != nil {
		return 0, fmt.Errorf("inspect schema_migrations: %w", err)
	}
	if tables == 0 {
		return 0, nil
	}
	var version int
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// readSchemaObjects returns all user-visible tables, indexes, triggers, and
// views with their stored SQL definitions in deterministic order.
func readSchemaObjects(ctx context.Context, db *sql.DB) ([]schemaObject, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT type, name, tbl_name, COALESCE(sql, '')
		   FROM sqlite_master
		  WHERE name NOT LIKE 'sqlite_%'
		  ORDER BY type, name, tbl_name`)
	if err != nil {
		return nil, fmt.Errorf("read sqlite_master: %w", err)
	}
	defer rows.Close()

	var objects []schemaObject
	for rows.Next() {
		var obj schemaObject
		if err := rows.Scan(&obj.Type, &obj.Name, &obj.TableName, &obj.SQL); err != nil {
			return nil, fmt.Errorf("scan sqlite_master: %w", err)
		}
		objects = append(objects, obj)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sqlite_master: %w", err)
	}
	return objects, nil
}

func digestTables(ctx context.Context, db *sql.DB, schema []schemaObject) ([]tableDigest, error) {
	var digests []tableDigest
	for _, obj := range schema {
		if obj.Type != "table" {
			continue
		}
		d, err := digestTable(ctx, db, obj.Name)
		if err != nil {
			return nil, err
		}
		digests = append(digests, d)
	}
	return digests, nil
}

// digestTable reads every row of table and hashes a sorted list of canonical
// row encodings. Sorting makes the digest independent of row/storage order
// while preserving duplicate rows.
func digestTable(ctx context.Context, db *sql.DB, table string) (tableDigest, error) {
	rows, err := db.QueryContext(ctx, `SELECT * FROM `+quoteIdentifier(table))
	if err != nil {
		return tableDigest{}, fmt.Errorf("read table %q: %w", table, err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return tableDigest{}, fmt.Errorf("columns of table %q: %w", table, err)
	}
	values := make([]any, len(columns))
	pointers := make([]any, len(columns))
	for i := range values {
		pointers[i] = &values[i]
	}

	var encodedRows [][]byte
	for rows.Next() {
		for i := range values {
			values[i] = nil
		}
		if err := rows.Scan(pointers...); err != nil {
			return tableDigest{}, fmt.Errorf("scan table %q: %w", table, err)
		}
		var buf bytes.Buffer
		for i, value := range values {
			if err := encodeCanonicalValue(&buf, value); err != nil {
				return tableDigest{}, fmt.Errorf("table %q column %q: %w", table, columns[i], err)
			}
		}
		row := make([]byte, buf.Len())
		copy(row, buf.Bytes())
		encodedRows = append(encodedRows, row)
	}
	if err := rows.Err(); err != nil {
		return tableDigest{}, fmt.Errorf("iterate table %q: %w", table, err)
	}

	sort.Slice(encodedRows, func(i, j int) bool {
		return bytes.Compare(encodedRows[i], encodedRows[j]) < 0
	})

	h := sha256.New()
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(encodedRows)))
	h.Write(lenBuf[:])
	for _, row := range encodedRows {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(row)))
		h.Write(lenBuf[:])
		h.Write(row)
	}
	return tableDigest{
		Name:     table,
		RowCount: len(encodedRows),
		Digest:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func encodeCanonicalValue(buf *bytes.Buffer, value any) error {
	var tag byte
	var data []byte
	switch v := value.(type) {
	case nil:
		tag = 'N'
	case int64:
		tag = 'I'
		data = strconv.AppendInt(nil, v, 10)
	case float64:
		tag = 'F'
		data = []byte(strconv.FormatFloat(v, 'g', -1, 64))
	case bool:
		tag = 'B'
		if v {
			data = []byte("1")
		} else {
			data = []byte("0")
		}
	case string:
		tag = 'S'
		data = []byte(v)
	case []byte:
		tag = 'X'
		data = v
	case time.Time:
		tag = 'T'
		data = []byte(v.UTC().Format(time.RFC3339Nano))
	default:
		return fmt.Errorf("unsupported value type %T", value)
	}
	buf.WriteByte(tag)
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(data)))
	buf.Write(lenBuf[:])
	buf.Write(data)
	return nil
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func compareDatabaseStates(a databaseState, aLabel string, b databaseState, bLabel string) error {
	if a.SchemaVersion != b.SchemaVersion {
		return fmt.Errorf("schema version mismatch: %s has %d, %s has %d",
			aLabel, a.SchemaVersion, bLabel, b.SchemaVersion)
	}
	if len(a.Schema) != len(b.Schema) {
		return fmt.Errorf("schema object count mismatch: %s has %d, %s has %d",
			aLabel, len(a.Schema), bLabel, len(b.Schema))
	}
	for i := range a.Schema {
		if a.Schema[i] != b.Schema[i] {
			return fmt.Errorf("schema definition mismatch at index %d: %s has %+v, %s has %+v",
				i, aLabel, a.Schema[i], bLabel, b.Schema[i])
		}
	}
	if len(a.Tables) != len(b.Tables) {
		return fmt.Errorf("table count mismatch: %s has %d, %s has %d",
			aLabel, len(a.Tables), bLabel, len(b.Tables))
	}
	for i := range a.Tables {
		at, bt := a.Tables[i], b.Tables[i]
		if at.Name != bt.Name {
			return fmt.Errorf("table list mismatch at index %d: %s has %q, %s has %q",
				i, aLabel, at.Name, bLabel, bt.Name)
		}
		if at.RowCount != bt.RowCount {
			return fmt.Errorf("table %q row count mismatch: %s has %d, %s has %d",
				at.Name, aLabel, at.RowCount, bLabel, bt.RowCount)
		}
		if at.Digest != bt.Digest {
			return fmt.Errorf("table %q content mismatch: %s digest %s, %s digest %s",
				at.Name, aLabel, at.Digest, bLabel, bt.Digest)
		}
	}
	return nil
}
