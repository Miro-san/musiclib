package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/storage"
)

func TestCLIIntakeImportDryRunAndApply(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cli-intake.db")
	coverDir := filepath.Join(tmp, "covers")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}

	pngB64 := base64.StdEncoding.EncodeToString(makeTestPNG(t, 100, 150, 90))
	inFile := filepath.Join(tmp, "items.json")
	payload := `[
		{"idempotency_key":"cli-1","artist":"Lamp","title":"恋人へ","format":"CD","cover_data_base64":"` + pngB64 + `"},
		{"idempotency_key":"cli-2","artist":"Fishmans","title":"Long Season","format":"Vinyl"}
	]`
	if err := os.WriteFile(inFile, []byte(payload), 0o644); err != nil {
		t.Fatalf("write items.json: %v", err)
	}

	// Default dry-run: strictly zero writes.
	var stdout, stderr bytes.Buffer
	code := RunIntake([]string{"import", "--db", dbPath, "--file", inFile, "--offline", "--json"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("dry-run exit=%d stderr=%s", code, stderr.String())
	}
	var dryRep intakeImportReport
	if err := json.Unmarshal(stdout.Bytes(), &dryRep); err != nil {
		t.Fatalf("decode dry-run report: %v", err)
	}
	if dryRep.Applied || dryRep.Total != 2 || dryRep.Ready != 2 {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}

	roDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	stats, err := NewLedgerService(roDB).Stats(ctx)
	_ = roDB.Close()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.TotalItems != 0 {
		t.Fatalf("dry-run must not write items, got %d", stats.TotalItems)
	}

	// --apply commits both items and stores cover.
	stdout.Reset()
	stderr.Reset()
	code = RunIntake([]string{"import", "--db", dbPath, "--file", inFile, "--cover-dir", coverDir, "--apply", "--offline", "--json"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("apply exit=%d stderr=%s", code, stderr.String())
	}
	var applyRep intakeImportReport
	if err := json.Unmarshal(stdout.Bytes(), &applyRep); err != nil {
		t.Fatalf("decode apply report: %v", err)
	}
	if !applyRep.Applied || applyRep.Committed != 2 || applyRep.Failed != 0 || applyRep.Blocked != 0 {
		t.Fatalf("unexpected apply report: %+v", applyRep)
	}

	// Re-run --apply replays idempotently.
	stdout.Reset()
	stderr.Reset()
	code = RunIntake([]string{"import", "--db", dbPath, "--file", inFile, "--cover-dir", coverDir, "--apply", "--offline", "--json"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("replay apply exit=%d stderr=%s", code, stderr.String())
	}
	var replayRep intakeImportReport
	if err := json.Unmarshal(stdout.Bytes(), &replayRep); err != nil {
		t.Fatalf("decode replay report: %v", err)
	}
	if replayRep.Replayed != 2 || replayRep.Committed != 0 {
		t.Fatalf("expected 2 replayed items, got %+v", replayRep)
	}
}
