package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func execCLI(t *testing.T, fn func([]string, *bytes.Buffer, *bytes.Buffer) int, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := fn(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// TestCoreV1Acceptance20RecordsCLI fulfills docs/ROADMAP.md §3 acceptance:
// initialize an empty ledger DB, register 20 records across fresh CLI calls
// (duplicates, separate digital purchase, pending vs confirmed releases,
// display preference), verify persistence, cursor pagination, update immutability,
// stats, and backup/restore round-trip.
func TestCoreV1Acceptance20RecordsCLI(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "musiclib.db")
	backupsDir := storage.DefaultBackupDir(dbPath)
	if err := os.Mkdir(backupsDir, 0o755); err != nil {
		t.Fatalf("mkdir backups: %v", err)
	}

	// 1. Initialize fresh DB with --with-backup.
	code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunInit(a, o, e) },
		"--db", dbPath, "--with-backup", "--json")
	if code != ExitOK {
		t.Fatalf("init exit=%d stderr=%s", code, errOut)
	}
	var initRes struct {
		Created       bool `json:"created"`
		SchemaVersion int  `json:"schema_version"`
	}
	if err := json.Unmarshal([]byte(out), &initRes); err != nil || !initRes.Created || initRes.SchemaVersion != storage.LatestSchemaVersion {
		t.Fatalf("init json=%s err=%v", out, err)
	}

	// 2. Create artist + alias + display preference.
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunArtist(a, o, e) },
		"add", "--db", dbPath, "--name", "David Tao", "--idempotency-key", "artist-dt", "--json")
	if code != ExitOK {
		t.Fatalf("artist add exit=%d stderr=%s", code, errOut)
	}
	var artistRes struct {
		Artist core.Artist `json:"artist"`
	}
	if err := json.Unmarshal([]byte(out), &artistRes); err != nil {
		t.Fatalf("parse artist: %v", err)
	}
	artistID := artistRes.Artist.ID
	if err := core.ValidateUUIDv4(artistID); err != nil {
		t.Fatalf("artist ID not UUID v4: %v", err)
	}
	// Replay same idempotency key returns same ID.
	code, out, _ = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunArtist(a, o, e) },
		"add", "--db", dbPath, "--name", "David Tao", "--idempotency-key", "artist-dt", "--json")
	var artistReplay struct {
		Artist   core.Artist `json:"artist"`
		Replayed bool        `json:"replayed"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &artistReplay) != nil || !artistReplay.Replayed || artistReplay.Artist.ID != artistID {
		t.Fatalf("artist replay code=%d out=%s", code, out)
	}
	// Conflicting idempotency key rejected with exit 4.
	if code, _, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunArtist(a, o, e) },
		"add", "--db", dbPath, "--name", "Someone Else", "--idempotency-key", "artist-dt", "--json"); code != ExitValidation {
		t.Fatalf("artist conflict exit=%d, want 4", code)
	}

	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunArtist(a, o, e) },
		"alias", "--db", dbPath, "--artist", artistID, "--alias", "陶喆", "--json"); code != ExitOK {
		t.Fatalf("artist alias exit=%d stderr=%s", code, errOut)
	}
	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunArtist(a, o, e) },
		"display-name", "--db", dbPath, "--artist", artistID, "--value", "陶喆", "--reason", "personal preference", "--json"); code != ExitOK {
		t.Fatalf("artist display-name exit=%d stderr=%s", code, errOut)
	}

	// 3. Create 18 releases: confirm first 12, leave last 6 as pending_confirmation.
	releaseIDs := make([]string, 18)
	for i := 0; i < 18; i++ {
		code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunRelease(a, o, e) },
			"add", "--db", dbPath,
			"--title", fmt.Sprintf("Album %02d", i+1),
			"--artist", artistID,
			"--year", fmt.Sprintf("%d", 2000+i),
			"--json")
		if code != ExitOK {
			t.Fatalf("release add %d exit=%d stderr=%s", i, code, errOut)
		}
		var rr struct {
			Release core.Release `json:"release"`
		}
		if err := json.Unmarshal([]byte(out), &rr); err != nil || rr.Release.Status != core.ReleasePendingConfirmation {
			t.Fatalf("release %d out=%s err=%v", i, out, err)
		}
		releaseIDs[i] = rr.Release.ID
	}
	for i := 0; i < 12; i++ {
		code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunRelease(a, o, e) },
			"confirm", "--db", dbPath,
			"--release", releaseIDs[i],
			"--reason", "checked catalog number",
			"--evidence", fmt.Sprintf(`{"cat":"CAT-%02d"}`, i+1),
			"--json")
		if code != ExitOK {
			t.Fatalf("release confirm %d exit=%d stderr=%s", i, code, errOut)
		}
	}

	// 4. Add 20 collection items:
	//    - 18 initial physical copies (one per release: 12 confirmed + 6 pending)
	//    - 1 duplicate physical copy of release[0] (must fail without --another-copy)
	//    - 1 independent digital purchase of release[0]
	var firstItemID string
	for i, rid := range releaseIDs {
		code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
			"add", "--db", dbPath, "--release", rid, "--kind", "physical", "--shelf-location", "Box-1", "--json")
		if code != ExitOK {
			t.Fatalf("collection add %d exit=%d stderr=%s", i, code, errOut)
		}
		if i == 0 {
			var res storage.AddItemResult
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("parse item 0: %v", err)
			}
			firstItemID = res.Item.ID
		}
	}

	// Duplicate physical copy without --another-copy rejected with exit 3.
	if code, _, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"add", "--db", dbPath, "--release", releaseIDs[0], "--kind", "physical", "--json"); code != ExitNeedsReview {
		t.Fatalf("implicit duplicate exit=%d, want 3", code)
	}
	// With --another-copy succeeds.
	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"add", "--db", dbPath, "--release", releaseIDs[0], "--kind", "physical", "--another-copy", "--reason", "sealed backup CD", "--json"); code != ExitOK {
		t.Fatalf("explicit duplicate exit=%d stderr=%s", code, errOut)
	}
	// Separate digital purchase of release[0].
	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"add", "--db", dbPath, "--release", releaseIDs[0], "--kind", "digital", "--reason", "bought FLAC edition", "--json"); code != ExitOK {
		t.Fatalf("digital add exit=%d stderr=%s", code, errOut)
	}

	// 5. Update non-identity field; verify kind remains physical and version increments.
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"update", "--db", dbPath, "--id", firstItemID, "--shelf-location", "Shelf-A", "--notes", "mint", "--json")
	if code != ExitOK {
		t.Fatalf("collection update exit=%d stderr=%s", code, errOut)
	}
	var updRes struct {
		Item core.CollectionItem `json:"item"`
	}
	if err := json.Unmarshal([]byte(out), &updRes); err != nil || updRes.Item.ShelfLocation != "Shelf-A" || updRes.Item.Kind != core.KindPhysical || updRes.Item.Version != 2 {
		t.Fatalf("update result=%s err=%v", out, err)
	}

	// 6. Paginate through all 20 items across fresh CLI calls.
	collected := 0
	cursor := ""
	for {
		args := []string{"list", "--db", dbPath, "--limit", "7", "--json"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) }, args...)
		if code != ExitOK {
			t.Fatalf("collection list exit=%d stderr=%s", code, errOut)
		}
		var page storage.ItemPage
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatalf("parse page: %v", err)
		}
		collected += len(page.Items)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if collected != 20 {
		t.Fatalf("paginated count = %d, want 20", collected)
	}

	// 7. Verify show includes claim audit decision.
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"show", "--db", dbPath, "--id", firstItemID, "--json")
	if code != ExitOK {
		t.Fatalf("collection show exit=%d stderr=%s", code, errOut)
	}
	var detail storage.ItemDetail
	if err := json.Unmarshal([]byte(out), &detail); err != nil || detail.ClaimDecision == nil {
		t.Fatalf("show detail=%s err=%v", out, err)
	}

	// 8. Verify stats exact counts.
	wantStats := core.CollectionStats{
		TotalItems:                  20,
		PhysicalItems:               19,
		DigitalItems:                1,
		TotalDistinctReleases:       18,
		ConfirmedReleases:           12,
		PendingConfirmationReleases: 6,
	}
	checkStats := func(targetDB string) {
		t.Helper()
		code, out, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunStats(a, o, e) },
			"--db", targetDB, "--json")
		if code != ExitOK {
			t.Fatalf("stats(%s) exit=%d stderr=%s", targetDB, code, errOut)
		}
		var got core.CollectionStats
		if err := json.Unmarshal([]byte(out), &got); err != nil || got != wantStats {
			t.Fatalf("stats(%s) = %+v (err=%v), want %+v", targetDB, got, err, wantStats)
		}
	}
	checkStats(dbPath)

	// 9. Backup and restore to a brand-new DB, then verify identical stats.
	backupPath := filepath.Join(dir, "manual-backup.db")
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunBackup(a, o, e) },
		"--db", dbPath, "--out", backupPath, "--json")
	if code != ExitOK {
		t.Fatalf("backup exit=%d stderr=%s", code, errOut)
	}
	// Refusing overwrite on existing backup path.
	if code, _, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunBackup(a, o, e) },
		"--db", dbPath, "--out", backupPath, "--json"); code != ExitValidation {
		t.Fatalf("overwrite backup exit=%d, want 4", code)
	}
	restoredPath := filepath.Join(dir, "restored.db")
	code, out, errOut = execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunRestore(a, o, e) },
		"--backup", backupPath, "--out", restoredPath, "--json")
	if code != ExitOK {
		t.Fatalf("restore exit=%d stderr=%s", code, errOut)
	}
	checkStats(restoredPath)
}

func TestCLIErrorPathsAndBackupDefaults(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "ledger.db")

	// Missing DB returns non-zero with helpful hint (never auto-creates).
	if code, _, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunStats(a, o, e) },
		"--db", dbPath, "--json"); code != ExitRuntime {
		t.Fatalf("stats missing db exit=%d, want 5", code)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("stats unexpectedly created db: %v", err)
	}

	// Init succeeds, default backup fails closed when backups/ does not exist.
	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunInit(a, o, e) },
		"--db", dbPath); code != ExitOK {
		t.Fatalf("init exit=%d stderr=%s", code, errOut)
	}
	if code, _, _ := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunBackup(a, o, e) },
		"--db", dbPath); code != ExitRuntime {
		t.Fatalf("backup without backups/ exit=%d, want 5", code)
	}
	if err := os.Mkdir(storage.DefaultBackupDir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir backups: %v", err)
	}
	if code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunBackup(a, o, e) },
		"--db", dbPath); code != ExitOK {
		t.Fatalf("default backup exit=%d stderr=%s", code, errOut)
	}
}

func TestCLIStatsRefusesV1WithoutMigrating(t *testing.T) {
	ctx := context.Background()
	v1Path := filepath.Join(t.TempDir(), "v1.db")
	content, err := fs.ReadFile(storage.EmbeddedMigrations(), "001_initial.sql")
	if err != nil {
		t.Fatalf("read 001_initial.sql: %v", err)
	}
	v1FS := fstest.MapFS{"001_initial.sql": &fstest.MapFile{Data: content}}

	dsn, err := storage.DSN(v1Path)
	if err != nil {
		t.Fatalf("DSN: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open v1 db: %v", err)
	}
	if err := storage.Migrate(ctx, db, v1FS); err != nil {
		_ = db.Close()
		t.Fatalf("migrate v1: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 db: %v", err)
	}

	assertUpgradeRequired := func(label string, code int, errOut string) {
		t.Helper()
		if code != ExitValidation {
			t.Fatalf("%s exit=%d, want %d; stderr=%s", label, code, ExitValidation, errOut)
		}
		var payload struct {
			Error CLIError `json:"error"`
		}
		if err := json.Unmarshal([]byte(errOut), &payload); err != nil {
			t.Fatalf("%s invalid stderr json %q: %v", label, errOut, err)
		}
		if payload.Error.Code != "SCHEMA_UPGRADE_REQUIRED" {
			t.Fatalf("%s error code=%q, want SCHEMA_UPGRADE_REQUIRED", label, payload.Error.Code)
		}
		if !strings.Contains(payload.Error.Hint, "musiclib init --db") || !strings.Contains(payload.Error.Hint, "--with-backup") {
			t.Fatalf("%s hint=%q missing init --db / --with-backup guidance", label, payload.Error.Hint)
		}
	}

	code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunStats(a, o, e) },
		"--db", v1Path, "--json")
	assertUpgradeRequired("stats", code, errOut)

	code2, _, errOut2 := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunCollection(a, o, e) },
		"list", "--db", v1Path, "--json")
	assertUpgradeRequired("collection list", code2, errOut2)

	checkDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("reopen v1 db: %v", err)
	}
	defer checkDB.Close()
	if ver, err := storage.SchemaVersion(ctx, checkDB); err != nil || ver != 1 {
		t.Fatalf("schema_version after CLI calls = (%d, %v), want 1", ver, err)
	}
}
