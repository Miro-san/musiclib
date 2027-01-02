package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestDiagnosticReportBuildersAndNoOverwrite(t *testing.T) {
	now := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	outPath := filepath.Join(dir, "report.json")

	// 1. Tidy plan report categorizes missing_cover, no_tracks, duplicate_conflict, low_confidence_metadata, processing_failure.
	plan := tidy.TidyPlan{
		Albums: []tidy.AlbumPlan{
			{
				SourceAbsDir:     "/inbox/alb-1",
				AlbumArtist:      "Artist A",
				AlbumTitle:       "Album 1",
				AlbumFingerprint: "fp-1",
				Status:           tidy.AlbumStatusNeedsDecision,
				Cover:            tidy.CoverPlan{Action: "none"},
				Tracks:           nil,
				PendingDecisions: []string{"年份缺失"},
				Blockers:         []string{"目标目录已存在"},
			},
			{
				SourceAbsDir:     "/inbox/alb-2",
				AlbumArtist:      "Artist B",
				AlbumTitle:       "Album 2",
				AlbumFingerprint: "fp-2",
				Status:           tidy.AlbumStatusAlreadyProcessed,
				Cover:            tidy.CoverPlan{Action: "copy_best"},
				Tracks:           []tidy.TrackPlan{{SourceFileName: "01.flac"}},
			},
		},
	}
	dr := buildTidyPlanDiagnosticReport(plan, now)
	if dr.SchemaVersion != DiagnosticReportSchemaVersion {
		t.Fatalf("schema = %q", dr.SchemaVersion)
	}
	for _, cat := range []string{DiagMissingCover, DiagNoTracks, DiagLowConfidenceMetadata, DiagDuplicateConflict} {
		if dr.Summary.ByCategory[cat] == 0 {
			t.Fatalf("expected category %q in %+v", cat, dr.Summary.ByCategory)
		}
	}
	if len(dr.Summary.RetrySourcePaths) != 2 {
		t.Fatalf("retry_source_paths = %+v", dr.Summary.RetrySourcePaths)
	}

	// 2. Atomic write + no overwrite + companion path rejection.
	if err := writeDiagnosticReportAtomic(outPath, false, dr); err != nil {
		t.Fatalf("writeDiagnosticReportAtomic: %v", err)
	}
	if err := writeDiagnosticReportAtomic(outPath, false, dr); err == nil {
		t.Fatalf("expected overwrite refusal")
	}
	if _, _, err := resolveReportOutPath(filepath.Join(dir, "ledger.db-wal"), DataDirLayout{}, false, false, "test", now); err == nil {
		t.Fatalf("expected WAL companion rejection")
	}

	// 3. Gallery sync report keeps release_id and source_path.
	syncRep := buildGallerySyncDiagnosticReport(syncSummaryReport{
		TotalReleases: 2,
		Releases: []syncReleaseReport{
			{ReleaseID: "r1", Title: "T1", RootID: "nas", RelDir: "A/1", Status: "synced", CoverAction: "none", TrackCount: 0},
			{ReleaseID: "r2", Title: "T2", RootID: "nas", RelDir: "A/2", Status: "error", Error: "missing dir"},
		},
	}, now)
	if syncRep.Summary.ByCategory[DiagMissingCover] != 1 || syncRep.Summary.ByCategory[DiagNoTracks] != 1 || syncRep.Summary.ByCategory[DiagProcessingFailure] != 1 {
		t.Fatalf("unexpected sync report categories: %+v", syncRep.Summary.ByCategory)
	}
	if len(syncRep.Summary.RetryReleaseIDs) != 2 {
		t.Fatalf("sync retry_release_ids = %+v", syncRep.Summary.RetryReleaseIDs)
	}

	// 4. Gallery enrich-batch report covers unmatched_identifier, low_confidence_metadata, processing_failure.
	enrichRep := buildGalleryEnrichBatchDiagnosticReport(enrichBatchSummaryReport{
		ProcessedReleases: 3,
		Releases: []enrichBatchReleaseReport{
			{ReleaseID: "e1", ArchiveAction: "skipped_no_external_id"},
			{ReleaseID: "e2", ArchiveAction: "needs_review", LyricWarnings: []gallery.LRCLIBValidationWarning{{Code: "DURATION_OVERFLOW"}}},
			{ReleaseID: "e3", ArchiveAction: "error", Error: "timeout", LyricsErrors: 1},
		},
	}, now)
	if enrichRep.Summary.ByCategory[DiagUnmatchedIdentifier] != 1 ||
		enrichRep.Summary.ByCategory[DiagLowConfidenceMetadata] != 2 ||
		enrichRep.Summary.ByCategory[DiagProcessingFailure] != 2 {
		t.Fatalf("unexpected enrich report categories: %+v", enrichRep.Summary.ByCategory)
	}

	// 5. Intake report covers unmatched_identifier, duplicate_conflict, missing_cover, no_tracks, processing_failure.
	intakeRep := buildIntakeDiagnosticReport(intakeImportReport{
		Applied: true,
		File:    "/tmp/items.json",
		Total:   3,
		Items: []intakeImportItemReport{
			{Index: 0, Artist: "A", Title: "T0", Status: "committed", Result: &IntakeCommitResult{ReleaseID: "ir-0"}},
			{Index: 1, Artist: "B", Title: "T1", Status: "blocked", Error: &CLIError{Code: "DUPLICATE", Message: "dup"}},
			{Index: 2, Artist: "C", Title: "T2", Status: "error", Error: &CLIError{Code: "BAD", Message: "fail"}},
		},
	}, []intake.IntakeItem{
		{Artist: "A", Title: "T0"},
		{Artist: "B", Title: "T1", Barcode: "123456"},
		{Artist: "C", Title: "T2", CatalogNo: "CAT-1"},
	}, true, now)
	if intakeRep.Summary.ByCategory[DiagMissingCover] != 1 ||
		intakeRep.Summary.ByCategory[DiagNoTracks] != 1 ||
		intakeRep.Summary.ByCategory[DiagUnmatchedIdentifier] != 1 ||
		intakeRep.Summary.ByCategory[DiagDuplicateConflict] != 1 ||
		intakeRep.Summary.ByCategory[DiagProcessingFailure] != 1 {
		t.Fatalf("unexpected intake report categories: %+v", intakeRep.Summary.ByCategory)
	}
}

func TestDryRunStaysZeroWriteAndIntakeAutoWritesReport(t *testing.T) {
	t.Setenv(EnvDataDir, "")
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "ops-data")
	if err := scaffoldDataDir(buildDataDirLayout(dataDir)); err != nil {
		t.Fatalf("scaffold: %v", err)
	}
	dbPath := filepath.Join(dataDir, "ledger.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ledger := NewLedgerService(db)
	art, _ := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Miles Davis"})
	rel, _ := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "Kind of Blue",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Miles Davis"}},
		},
	})
	_, _ = ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "test", DecidedBy: "owner"},
	})
	_ = db.Close()

	musicRoot := filepath.Join(t.TempDir(), "music")
	if err := os.MkdirAll(musicRoot, 0o755); err != nil {
		t.Fatalf("mkdir musicRoot: %v", err)
	}

	// gallery sync --dry-run with --data-dir MUST write zero automatic reports.
	var out, errOut bytes.Buffer
	code := RunGallery([]string{"sync", "--data-dir", dataDir, "--root", "nas=" + musicRoot, "--dry-run", "--json"}, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("gallery sync --dry-run failed: code=%d stderr=%s", code, errOut.String())
	}
	entries, _ := os.ReadDir(filepath.Join(dataDir, "reports"))
	if len(entries) != 0 {
		t.Fatalf("expected 0 reports on gallery sync --dry-run, got %d", len(entries))
	}

	// gallery enrich-batch --dry-run with --data-dir MUST write zero automatic reports.
	out.Reset()
	errOut.Reset()
	code = RunGallery([]string{"enrich-batch", "--data-dir", dataDir, "--offline", "--dry-run", "--json"}, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("gallery enrich-batch --dry-run failed: code=%d stderr=%s", code, errOut.String())
	}
	entries, _ = os.ReadDir(filepath.Join(dataDir, "reports"))
	if len(entries) != 0 {
		t.Fatalf("expected 0 reports on gallery enrich-batch --dry-run, got %d", len(entries))
	}

	// gallery enrich-batch --dry-run WITH explicit --report-out DOES write report.
	explicitRep := filepath.Join(t.TempDir(), "explicit-enrich.json")
	out.Reset()
	errOut.Reset()
	code = RunGallery([]string{"enrich-batch", "--data-dir", dataDir, "--offline", "--dry-run", "--report-out", explicitRep, "--json"}, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("gallery enrich-batch --dry-run --report-out failed: code=%d stderr=%s", code, errOut.String())
	}
	rawRep, err := os.ReadFile(explicitRep)
	if err != nil {
		t.Fatalf("read explicit report: %v", err)
	}
	var parsed DiagnosticReport
	if err := json.Unmarshal(rawRep, &parsed); err != nil || parsed.SchemaVersion != DiagnosticReportSchemaVersion {
		t.Fatalf("invalid explicit report: %v (%s)", err, string(rawRep))
	}
	// JSON stdout must remain pure single JSON (no report notice line).
	if strings.Contains(out.String(), "诊断报告:") {
		t.Fatalf("JSON stdout polluted with report notice: %s", out.String())
	}

	// intake import with --data-dir auto-writes report into <data-dir>/reports/.
	itemsFile := filepath.Join(t.TempDir(), "items.json")
	if err := os.WriteFile(itemsFile, []byte(`[{"artist":"Lamp","title":"恋人へ"}]`), 0o644); err != nil {
		t.Fatalf("write items: %v", err)
	}
	out.Reset()
	errOut.Reset()
	code = RunIntake([]string{"import", "--data-dir", dataDir, "--file", itemsFile, "--offline", "--json"}, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("intake import preview failed: code=%d stderr=%s", code, errOut.String())
	}
	entries, _ = os.ReadDir(filepath.Join(dataDir, "reports"))
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "intake-import-") {
		t.Fatalf("expected 1 intake-import report, got %v", entries)
	}
}
