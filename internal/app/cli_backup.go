package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func openLedgerDBForBackup(ctx context.Context, dbPath string) (*sql.DB, error) {
	p := strings.TrimSpace(dbPath)
	if p == "" {
		return nil, fmt.Errorf("%w: --db is required", core.ErrInvalidInput)
	}
	info, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("database %q does not exist; run `musiclib init --db %s` first", p, p)
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: --db %q is a directory", core.ErrInvalidInput, p)
	}
	return storage.OpenForBackup(ctx, p)
}

// RunBackup implements `musiclib backup [--data-dir <dir>] [--db <path>] [--out <backup.db>] [--json]`.
// When --out is omitted it writes to <data-dir>/backups/musiclib-v<ver>-<UTC>.db
// (when data-dir is configured) or <db dir>/backups/musiclib-v<ver>-<UTC>.db
// (failing closed if backups/ does not exist; never overwrites).
func RunBackup(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("backup", stderr)
	var dataDir, dbPath, outPath string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "existing ledger SQLite database path (defaults to <data-dir>/ledger.db)")
	fs.StringVar(&outPath, "out", "", "new backup file path (defaults to <data-dir>/backups/ or <db dir>/backups/)")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib backup [--data-dir <dir>] [--db <库>] [--out <新备份.db>] [--json]", ExitUsage)
	}
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	dbPath = resolvedDB
	ctx := context.Background()
	db, err := openLedgerDBForBackup(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	dest := strings.TrimSpace(outPath)
	if dest == "" {
		ver, err := storage.SchemaVersion(ctx, db)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		backupDir := storage.DefaultBackupDir(dbPath)
		if hasDataDir {
			backupDir = layout.Backups
		}
		info, err := os.Stat(backupDir)
		if err != nil || !info.IsDir() {
			return writeCLIError(stderr, asJSON, "BACKUP_DIR_MISSING",
				fmt.Sprintf("默认备份目录不存在或不是目录: %s", backupDir),
				"请先创建该目录，或显式传入 --out <新路径>", ExitRuntime)
		}
		dest = filepath.Join(backupDir, storage.BackupFileName(ver, time.Now()))
	}

	info, err := storage.Backup(ctx, db, dest)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		cleanupErr := ""
		if info.CleanupError != nil {
			cleanupErr = info.CleanupError.Error()
		}
		_ = writeJSON(stdout, struct {
			Path          string `json:"path"`
			SchemaVersion int    `json:"schema_version"`
			SHA256        string `json:"sha256"`
			SizeBytes     int64  `json:"size_bytes"`
			CleanupError  string `json:"cleanup_error,omitempty"`
		}{
			Path:          info.Path,
			SchemaVersion: info.SchemaVersion,
			SHA256:        info.SHA256,
			SizeBytes:     info.SizeBytes,
			CleanupError:  cleanupErr,
		})
		return ExitOK
	}
	fmt.Fprintf(stdout, "备份完成并校验通过: %s\n  schema_version=%d ｜ 大小=%d 字节 ｜ SHA-256=%s\n",
		info.Path, info.SchemaVersion, info.SizeBytes, info.SHA256)
	if info.CleanupError != nil {
		fmt.Fprintf(stderr, "警告: 备份本身有效，但临时目录清理失败: %v\n", info.CleanupError)
	}
	return ExitOK
}

// RunRestore implements `musiclib restore [--data-dir <dir>] --backup <backup.db> [--out <new-db>] [--json]`.
// Always restores to a brand-new path and verifies integrity, schema and contents.
func RunRestore(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	fs := newFlagSet("restore", stderr)
	var dataDir, backupPath, outPath string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&backupPath, "backup", "", "existing backup SQLite file")
	fs.StringVar(&outPath, "out", "", "new destination database path (defaults to <data-dir>/ledger.db; never overwrites)")
	fs.BoolVar(&asJSON, "json", false, "output JSON to stdout")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "用法: musiclib restore [--data-dir <dir>] --backup <备份.db> [--out <新库.db>] [--json]", ExitUsage)
	}
	resolvedOut, _, hasDataDir, err := resolveDBPath(outPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	backupPath = strings.TrimSpace(backupPath)
	outPath = strings.TrimSpace(outPath)
	if outPath == "" && hasDataDir {
		outPath = resolvedOut
	}
	if backupPath == "" || outPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--backup and --out (or --data-dir) are required", "用法: musiclib restore [--data-dir <dir>] --backup <备份.db> [--out <新库.db>] [--json]", ExitUsage)
	}

	info, err := storage.Restore(context.Background(), backupPath, outPath, storage.SchemaVersionRange{
		Min: 1,
		Max: storage.LatestSchemaVersion,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		cleanupErr := ""
		if info.CleanupError != nil {
			cleanupErr = info.CleanupError.Error()
		}
		_ = writeJSON(stdout, struct {
			Path          string `json:"path"`
			SchemaVersion int    `json:"schema_version"`
			SHA256        string `json:"sha256"`
			SizeBytes     int64  `json:"size_bytes"`
			CleanupError  string `json:"cleanup_error,omitempty"`
		}{
			Path:          info.Path,
			SchemaVersion: info.SchemaVersion,
			SHA256:        info.SHA256,
			SizeBytes:     info.SizeBytes,
			CleanupError:  cleanupErr,
		})
		return ExitOK
	}
	fmt.Fprintf(stdout, "恢复完成并校验通过: %s\n  schema_version=%d ｜ 大小=%d 字节 ｜ SHA-256=%s\n",
		info.Path, info.SchemaVersion, info.SizeBytes, info.SHA256)
	if info.CleanupError != nil {
		fmt.Fprintf(stderr, "警告: 恢复本身有效，但临时目录清理失败: %v\n", info.CleanupError)
	}
	return ExitOK
}
