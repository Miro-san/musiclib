package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

// EnvDataDir is the environment variable that selects the standalone MusicLib
// runtime data directory (kept outside the Git repository and separate from
// library/ and staging/).
const EnvDataDir = "MUSICLIB_DATA_DIR"

// getenvDataDir is a test seam for reading environment variables without
// mutating global process state when desired.
var getenvDataDir = os.Getenv

// DataDirLayout describes the fixed directory layout under --data-dir /
// MUSICLIB_DATA_DIR.
type DataDirLayout struct {
	Root           string
	DB             string
	Covers         string
	Cache          string
	Backups        string
	Logs           string
	Reports        string
	State          string
	ServerLog      string
	ProcessedIndex string
}

func buildDataDirLayout(root string) DataDirLayout {
	clean := filepath.Clean(root)
	return DataDirLayout{
		Root:           clean,
		DB:             filepath.Join(clean, "ledger.db"),
		Covers:         filepath.Join(clean, "covers"),
		Cache:          filepath.Join(clean, "cache"),
		Backups:        filepath.Join(clean, "backups"),
		Logs:           filepath.Join(clean, "logs"),
		Reports:        filepath.Join(clean, "reports"),
		State:          filepath.Join(clean, "state"),
		ServerLog:      filepath.Join(clean, "logs", "server.log"),
		ProcessedIndex: filepath.Join(clean, "state", "processed-fingerprints.jsonl"),
	}
}

// resolveDataDir resolves --data-dir > MUSICLIB_DATA_DIR. When neither is set,
// ok is false and callers preserve legacy behavior unchanged.
func resolveDataDir(flagVal string) (layout DataDirLayout, ok bool, err error) {
	raw := strings.TrimSpace(flagVal)
	if raw == "" {
		raw = strings.TrimSpace(getenvDataDir(EnvDataDir))
	}
	if raw == "" {
		return DataDirLayout{}, false, nil
	}
	if strings.ContainsRune(raw, 0) {
		return DataDirLayout{}, false, fmt.Errorf("invalid data-dir containing NUL byte")
	}
	return buildDataDirLayout(raw), true, nil
}

// scaffoldDataDir creates the data root and all 6 standard subdirectories.
// Called only by `musiclib init --data-dir <dir>` (or when MUSICLIB_DATA_DIR is set on init).
func scaffoldDataDir(layout DataDirLayout) error {
	dirs := []string{
		layout.Root,
		layout.Covers,
		layout.Cache,
		layout.Backups,
		layout.Logs,
		layout.Reports,
		layout.State,
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create data directory %q: %w", d, err)
		}
		info, err := os.Stat(d)
		if err != nil {
			return fmt.Errorf("inspect data directory %q: %w", d, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("data directory path %q exists and is not a directory", d)
		}
	}
	return nil
}

// resolveDBPath resolves explicit --db > --data-dir/ledger.db > $MUSICLIB_DATA_DIR/ledger.db.
func resolveDBPath(explicitDB, dataDirFlag string) (dbPath string, layout DataDirLayout, hasDataDir bool, err error) {
	layout, hasDataDir, err = resolveDataDir(dataDirFlag)
	if err != nil {
		return "", DataDirLayout{}, false, err
	}
	dbPath = strings.TrimSpace(explicitDB)
	if dbPath == "" && hasDataDir {
		dbPath = layout.DB
	}
	return dbPath, layout, hasDataDir, nil
}

// resolveCoverDir resolves explicit --cover-dir > --data-dir/covers > $MUSICLIB_DATA_DIR/covers.
func resolveCoverDir(explicitCover, dataDirFlag string) (coverDir string, fromDataDir bool, layout DataDirLayout, hasDataDir bool, err error) {
	layout, hasDataDir, err = resolveDataDir(dataDirFlag)
	if err != nil {
		return "", false, DataDirLayout{}, false, err
	}
	coverDir = strings.TrimSpace(explicitCover)
	if coverDir != "" {
		return coverDir, false, layout, hasDataDir, nil
	}
	if hasDataDir {
		return layout.Covers, true, layout, hasDataDir, nil
	}
	return "", false, layout, hasDataDir, nil
}

// resolveLookupCacheDir enforces exact precedence:
//  1. explicit --cache-dir / --lookup-cache-dir
//  2. explicit --data-dir (<data-dir>/cache)
//  3. MUSICLIB_LOOKUP_CACHE_DIR env
//  4. MUSICLIB_DATA_DIR env (<data-dir>/cache)
//  5. "" (lookup package OS default)
func resolveLookupCacheDir(explicitCache, dataDirFlag string) (string, error) {
	if c := strings.TrimSpace(explicitCache); c != "" {
		if strings.ContainsRune(c, 0) {
			return "", fmt.Errorf("invalid cache-dir containing NUL byte")
		}
		return filepath.Clean(c), nil
	}
	if d := strings.TrimSpace(dataDirFlag); d != "" {
		if strings.ContainsRune(d, 0) {
			return "", fmt.Errorf("invalid data-dir containing NUL byte")
		}
		return buildDataDirLayout(d).Cache, nil
	}
	if envCache := strings.TrimSpace(getenvDataDir(lookup.EnvCacheDir)); envCache != "" {
		if strings.ContainsRune(envCache, 0) {
			return "", fmt.Errorf("invalid %s containing NUL byte", lookup.EnvCacheDir)
		}
		return filepath.Clean(envCache), nil
	}
	if envData := strings.TrimSpace(getenvDataDir(EnvDataDir)); envData != "" {
		if strings.ContainsRune(envData, 0) {
			return "", fmt.Errorf("invalid %s containing NUL byte", EnvDataDir)
		}
		return buildDataDirLayout(envData).Cache, nil
	}
	return "", nil
}

// defaultTidyWALPath computes the default two-phase WAL path when --wal is omitted.
// When data-dir is configured, it writes to <data-dir>/state/tidy-wal-<short>.jsonl;
// otherwise it preserves the exact legacy staging-root / db-dir fallback.
func defaultTidyWALPath(layout DataDirLayout, hasDataDir bool, requestHash, effStage, dbPath string) (walPath string, fromDataDir bool) {
	short := strings.TrimPrefix(requestHash, "sha256:")
	if len(short) > 12 {
		short = short[:12]
	}
	if hasDataDir {
		return filepath.Join(layout.State, "tidy-wal-"+short+".jsonl"), true
	}
	if effStage != "" {
		return filepath.Join(effStage, ".musiclib-wal-"+short+".jsonl"), false
	}
	if strings.TrimSpace(dbPath) != "" {
		return filepath.Join(filepath.Dir(dbPath), ".musiclib-wal-"+short+".jsonl"), false
	}
	return "", false
}
