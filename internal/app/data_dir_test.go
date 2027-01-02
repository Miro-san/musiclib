package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestDataDirPrecedenceAndLookupCache(t *testing.T) {
	t.Setenv(EnvDataDir, "/env-data")
	t.Setenv(lookup.EnvCacheDir, "/env-lookup-cache")

	// Unset explicit flags -> env wins for DB & cover; MUSICLIB_LOOKUP_CACHE_DIR beats MUSICLIB_DATA_DIR for cache.
	dbPath, layout, has, err := resolveDBPath("", "")
	if err != nil || !has || dbPath != filepath.Join("/env-data", "ledger.db") || layout.Covers != filepath.Join("/env-data", "covers") {
		t.Fatalf("resolveDBPath env = (%q, %+v, %v, %v)", dbPath, layout, has, err)
	}
	cacheDir, err := resolveLookupCacheDir("", "")
	if err != nil || cacheDir != filepath.Clean("/env-lookup-cache") {
		t.Fatalf("resolveLookupCacheDir env = (%q, %v), want /env-lookup-cache", cacheDir, err)
	}

	// Explicit --data-dir beats both MUSICLIB_DATA_DIR and MUSICLIB_LOOKUP_CACHE_DIR.
	dbPath, _, has, err = resolveDBPath("", "/flag-data")
	if err != nil || !has || dbPath != filepath.Join("/flag-data", "ledger.db") {
		t.Fatalf("resolveDBPath flag = (%q, %v, %v)", dbPath, has, err)
	}
	cacheDir, err = resolveLookupCacheDir("", "/flag-data")
	if err != nil || cacheDir != filepath.Join("/flag-data", "cache") {
		t.Fatalf("resolveLookupCacheDir flag = (%q, %v), want /flag-data/cache", cacheDir, err)
	}

	// Explicit --db / --cover-dir / --cache-dir beat --data-dir.
	dbPath, _, _, err = resolveDBPath("/explicit/custom.db", "/flag-data")
	if err != nil || dbPath != "/explicit/custom.db" {
		t.Fatalf("resolveDBPath explicit = (%q, %v)", dbPath, err)
	}
	covDir, fromDD, _, _, err := resolveCoverDir("/explicit/covers", "/flag-data")
	if err != nil || fromDD || covDir != "/explicit/covers" {
		t.Fatalf("resolveCoverDir explicit = (%q, fromDD=%v, %v)", covDir, fromDD, err)
	}
	cacheDir, err = resolveLookupCacheDir("/explicit/cache", "/flag-data")
	if err != nil || cacheDir != "/explicit/cache" {
		t.Fatalf("resolveLookupCacheDir explicit = (%q, %v)", cacheDir, err)
	}

	// When MUSICLIB_LOOKUP_CACHE_DIR is unset, MUSICLIB_DATA_DIR supplies cache dir.
	t.Setenv(lookup.EnvCacheDir, "")
	cacheDir, err = resolveLookupCacheDir("", "")
	if err != nil || cacheDir != filepath.Join("/env-data", "cache") {
		t.Fatalf("resolveLookupCacheDir fallback to MUSICLIB_DATA_DIR = (%q, %v)", cacheDir, err)
	}

	// When neither is set, ok=false and cacheDir="".
	t.Setenv(EnvDataDir, "")
	_, _, has, err = resolveDBPath("", "")
	if err != nil || has {
		t.Fatalf("resolveDBPath empty = (has=%v, err=%v)", has, err)
	}
	cacheDir, err = resolveLookupCacheDir("", "")
	if err != nil || cacheDir != "" {
		t.Fatalf("resolveLookupCacheDir empty = (%q, %v)", cacheDir, err)
	}
}

func TestDataDirInitScaffoldBackupRestoreExportAndLegacyFailClosed(t *testing.T) {
	t.Setenv(EnvDataDir, "")

	// 1. Without --data-dir, init strictly remains fail-closed when parent dir is missing.
	missingDB := filepath.Join(t.TempDir(), "missing-parent", "ledger.db")
	code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunInit(a, o, e) },
		"--db", missingDB, "--json")
	if code != ExitRuntime || !strings.Contains(errOut, "PARENT_DIR_MISSING") {
		t.Fatalf("legacy init missing parent: code=%d stderr=%s", code, errOut)
	}

	// 2. With --data-dir, init auto-creates <data-dir> and all 6 subdirs and supports --with-backup.
	dataDir := filepath.Join(t.TempDir(), "isolated-data")
	code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunInit(a, o, e) },
		"--data-dir", dataDir, "--with-backup", "--json")
	if code != ExitOK {
		t.Fatalf("init --data-dir failed: code=%d stderr=%s", code, errOut)
	}
	for _, sub := range []string{"covers", "cache", "backups", "logs", "reports", "state"} {
		info, serr := os.Stat(filepath.Join(dataDir, sub))
		if serr != nil || !info.IsDir() {
			t.Fatalf("expected subdir %q to exist: %v", sub, serr)
		}
	}
	if !strings.Contains(out, filepath.Join(dataDir, "ledger.db")) {
		t.Fatalf("init json missing ledger.db path: %s", out)
	}

	// 3. backup --data-dir writes to <data-dir>/backups/ without --out.
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunBackup(a, o, e) },
		"--data-dir", dataDir, "--json")
	if code != ExitOK {
		t.Fatalf("backup --data-dir failed: code=%d stderr=%s", code, errOut)
	}
	var bk struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(out), &bk); err != nil {
		t.Fatalf("decode backup json: %v (%s)", err, out)
	}
	if filepath.Dir(bk.Path) != filepath.Join(dataDir, "backups") {
		t.Fatalf("backup path = %q, want under %s", bk.Path, filepath.Join(dataDir, "backups"))
	}

	// 4. restore --data-dir defaults --out to <data-dir>/ledger.db (refuses overwrite).
	code, _, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunRestore(a, o, e) },
		"--data-dir", dataDir, "--backup", bk.Path, "--json")
	if code != ExitValidation || !strings.Contains(errOut, "TARGET_EXISTS") {
		t.Fatalf("restore overwrite should fail with TARGET_EXISTS: code=%d stderr=%s", code, errOut)
	}
	freshDir := filepath.Join(t.TempDir(), "restored-data")
	if err := os.MkdirAll(freshDir, 0o755); err != nil {
		t.Fatalf("mkdir freshDir: %v", err)
	}
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunRestore(a, o, e) },
		"--data-dir", freshDir, "--backup", bk.Path, "--json")
	if code != ExitOK || !strings.Contains(out, filepath.Join(freshDir, "ledger.db")) {
		t.Fatalf("restore into fresh data-dir failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// 5. export-catalog --data-dir still emits snapshot to stdout (never hijacked to a file).
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunExportCatalog(a, o, e) },
		"--data-dir", dataDir)
	if code != ExitOK || !strings.Contains(out, `"schema_version": "catalog_snapshot/v1"`) {
		t.Fatalf("export-catalog --data-dir failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// 6. stats works via MUSICLIB_DATA_DIR env var.
	t.Setenv(EnvDataDir, dataDir)
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunStats(a, o, e) },
		"--json")
	if code != ExitOK || !strings.Contains(out, `"total_items": 0`) {
		t.Fatalf("stats via MUSICLIB_DATA_DIR failed: code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestDataDirServeLogFailFastAndImplicitCoverTolerance(t *testing.T) {
	t.Setenv(EnvDataDir, "")

	dataDir := filepath.Join(t.TempDir(), "srv-data")
	if err := scaffoldDataDir(buildDataDirLayout(dataDir)); err != nil {
		t.Fatalf("scaffold: %v", err)
	}
	db, err := storage.OpenForInit(context.Background(), filepath.Join(dataDir, "ledger.db"))
	if err != nil {
		t.Fatalf("OpenForInit: %v", err)
	}
	_ = db.Close()

	// Explicit missing --cover-dir still fails fast with ExitUsage.
	code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunServe(a, o, e) },
		"--data-dir", dataDir, "--cover-dir", filepath.Join(dataDir, "does-not-exist"), "--log-file", "off")
	if code != ExitUsage || !strings.Contains(errOut, "does not exist") {
		t.Fatalf("explicit missing cover-dir: code=%d stderr=%s", code, errOut)
	}

	// Unwritable --log-file fails fast with hint mentioning --log-file off.
	logAsDir := filepath.Join(dataDir, "logs")
	code, _, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunServe(a, o, e) },
		"--data-dir", dataDir, "--log-file", logAsDir)
	if code != ExitRuntime || !strings.Contains(errOut, "LOG_FILE_ERROR") || !strings.Contains(errOut, "--log-file off") {
		t.Fatalf("log-file pointing to dir should fail fast with --log-file off hint: code=%d stderr=%s", code, errOut)
	}

	if runtime.GOOS != "windows" {
		roDir := filepath.Join(t.TempDir(), "ro-logs")
		if err := os.MkdirAll(roDir, 0o555); err != nil {
			t.Fatalf("mkdir roDir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		code, _, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunServe(a, o, e) },
			"--data-dir", dataDir, "--log-file", filepath.Join(roDir, "server.log"))
		if code != ExitRuntime || !strings.Contains(errOut, "--log-file off") {
			t.Fatalf("unwritable log dir should fail fast: code=%d stderr=%s", code, errOut)
		}
	}

	// Verify resolveServerLogFile honors "off".
	layout := buildDataDirLayout(dataDir)
	if got := resolveServerLogFile("off", layout, true); got != "" {
		t.Fatalf("resolveServerLogFile(off) = %q, want empty", got)
	}
	if got := resolveServerLogFile("OFF", layout, true); got != "" {
		t.Fatalf("resolveServerLogFile(OFF) = %q, want empty", got)
	}
	if got := resolveServerLogFile("", layout, true); got != layout.ServerLog {
		t.Fatalf("resolveServerLogFile(default) = %q, want %q", got, layout.ServerLog)
	}
	if got := resolveServerLogFile("", layout, false); got != "" {
		t.Fatalf("resolveServerLogFile(no data-dir) = %q, want empty", got)
	}
}

func TestDefaultTidyWALPath(t *testing.T) {
	layout := buildDataDirLayout("/tmp/ml-data")
	hash := "sha256:0123456789abcdef9999"

	wal, fromDD := defaultTidyWALPath(layout, true, hash, "/tmp/staging", "/tmp/other/ledger.db")
	if !fromDD || wal != filepath.Join("/tmp/ml-data", "state", "tidy-wal-0123456789ab.jsonl") {
		t.Fatalf("data-dir WAL = (%q, %v)", wal, fromDD)
	}

	wal, fromDD = defaultTidyWALPath(DataDirLayout{}, false, hash, "/tmp/staging", "/tmp/other/ledger.db")
	if fromDD || wal != filepath.Join("/tmp/staging", ".musiclib-wal-0123456789ab.jsonl") {
		t.Fatalf("legacy staging WAL = (%q, %v)", wal, fromDD)
	}

	wal, fromDD = defaultTidyWALPath(DataDirLayout{}, false, hash, "", "/tmp/other/ledger.db")
	if fromDD || wal != filepath.Join("/tmp/other", ".musiclib-wal-0123456789ab.jsonl") {
		t.Fatalf("legacy db WAL = (%q, %v)", wal, fromDD)
	}
}
