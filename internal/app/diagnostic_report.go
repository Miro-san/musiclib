package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// DiagnosticReportSchemaVersion identifies the batch diagnostics JSON contract.
const DiagnosticReportSchemaVersion = "diagnostic_report/v1"

// Standard issue categories emitted across tidy, gallery, and intake reports.
const (
	DiagMissingCover          = "missing_cover"
	DiagNoTracks              = "no_tracks"
	DiagUnmatchedIdentifier   = "unmatched_identifier"
	DiagDuplicateConflict     = "duplicate_conflict"
	DiagLowConfidenceMetadata = "low_confidence_metadata"
	DiagProcessingFailure     = "processing_failure"
)

// DiagnosticIssue is one actionable anomaly entry inside a diagnostic report.
type DiagnosticIssue struct {
	Category         string `json:"category"`
	Severity         string `json:"severity"` // warn | error
	ReleaseID        string `json:"release_id,omitempty"`
	SourcePath       string `json:"source_path,omitempty"`
	ItemIndex        *int   `json:"item_index,omitempty"`
	Artist           string `json:"artist,omitempty"`
	Title            string `json:"title,omitempty"`
	Barcode          string `json:"barcode,omitempty"`
	CatalogNumber    string `json:"catalog_number,omitempty"`
	AlbumFingerprint string `json:"album_fingerprint,omitempty"`
	Code             string `json:"code,omitempty"`
	Message          string `json:"message"`
	RetryHint        string `json:"retry_hint,omitempty"`
}

// DiagnosticReportSummary aggregates counts and deduplicated retry targets.
type DiagnosticReportSummary struct {
	TotalItems       int            `json:"total_items"`
	IssueCount       int            `json:"issue_count"`
	ByCategory       map[string]int `json:"by_category"`
	RetryReleaseIDs  []string       `json:"retry_release_ids"`
	RetrySourcePaths []string       `json:"retry_source_paths"`
}

// DiagnosticReport is the unified machine- and human-readable batch report.
type DiagnosticReport struct {
	SchemaVersion string                  `json:"schema_version"`
	Command       string                  `json:"command"`
	GeneratedAt   string                  `json:"generated_at"`
	DryRun        bool                    `json:"dry_run"`
	Summary       DiagnosticReportSummary `json:"summary"`
	Issues        []DiagnosticIssue       `json:"issues"`
}

func newDiagnosticReport(command string, dryRun bool, totalItems int, issues []DiagnosticIssue, now time.Time) DiagnosticReport {
	if issues == nil {
		issues = []DiagnosticIssue{}
	}
	byCat := make(map[string]int)
	relSet := make(map[string]bool)
	srcSet := make(map[string]bool)
	retryRels := []string{}
	retrySrcs := []string{}
	for _, iss := range issues {
		byCat[iss.Category]++
		if rid := strings.TrimSpace(iss.ReleaseID); rid != "" && !relSet[rid] {
			relSet[rid] = true
			retryRels = append(retryRels, rid)
		}
		if sp := strings.TrimSpace(iss.SourcePath); sp != "" && !srcSet[sp] {
			srcSet[sp] = true
			retrySrcs = append(retrySrcs, sp)
		}
	}
	slices.Sort(retryRels)
	slices.Sort(retrySrcs)
	return DiagnosticReport{
		SchemaVersion: DiagnosticReportSchemaVersion,
		Command:       command,
		GeneratedAt:   now.UTC().Format(time.RFC3339),
		DryRun:        dryRun,
		Summary: DiagnosticReportSummary{
			TotalItems:       totalItems,
			IssueCount:       len(issues),
			ByCategory:       byCat,
			RetryReleaseIDs:  retryRels,
			RetrySourcePaths: retrySrcs,
		},
		Issues: issues,
	}
}

// resolveReportOutPath validates explicit --report-out or computes an automatic
// path under <data-dir>/reports/<cmdSlug>-<timestamp>.json when allowed.
// It returns path == "" when no report should be written.
func resolveReportOutPath(explicitOut string, layout DataDirLayout, hasDataDir bool, allowAutoWrite bool, cmdSlug string, now time.Time) (path string, autoCreatedDir bool, err error) {
	trimmed := strings.TrimSpace(explicitOut)
	if trimmed != "" {
		if strings.ContainsRune(trimmed, 0) {
			return "", false, fmt.Errorf("invalid --report-out containing NUL byte")
		}
		lower := strings.ToLower(trimmed)
		for _, suffix := range []string{"-wal", "-shm", "-journal", ".db"} {
			if strings.HasSuffix(lower, suffix) {
				return "", false, fmt.Errorf("--report-out must not target a database or SQLite companion file: %q", trimmed)
			}
		}
		if _, err := os.Lstat(trimmed); err == nil {
			return "", false, fmt.Errorf("report output file already exists (refusing to overwrite): %s", trimmed)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", false, fmt.Errorf("inspect --report-out %q: %w", trimmed, err)
		}
		return trimmed, false, nil
	}
	if !hasDataDir || !allowAutoWrite {
		return "", false, nil
	}
	stamp := now.UTC().Format("20060102T150405.000Z")
	base := filepath.Join(layout.Reports, fmt.Sprintf("%s-%s.json", cmdSlug, stamp))
	candidate := base
	for i := 1; i <= 100; i++ {
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, true, nil
		}
		candidate = filepath.Join(layout.Reports, fmt.Sprintf("%s-%s-%d.json", cmdSlug, stamp, i))
	}
	return "", false, fmt.Errorf("could not allocate unique report filename in %q", layout.Reports)
}

// writeDiagnosticReportAtomic writes report as pretty JSON to path without ever
// overwriting an existing file (temp file + Sync + hard-link publish).
func writeDiagnosticReportAtomic(path string, ensureDir bool, report DiagnosticReport) error {
	dir := filepath.Dir(path)
	if ensureDir {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create report directory %q: %w", dir, err)
		}
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("report directory %q does not exist or is not a directory", dir)
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("report output file already exists (refusing to overwrite): %s", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect report output path %q: %w", path, err)
	}

	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode diagnostic report: %w", err)
	}
	b = append(b, '\n')

	tmp, err := os.CreateTemp(dir, ".musiclib-report-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp report file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp report file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp report file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp report file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp report file: %w", err)
	}
	if err := os.Link(tmpName, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("report output file already exists (refusing to overwrite): %s", path)
		}
		return fmt.Errorf("publish report file %q: %w", path, err)
	}
	cleanup = false
	_ = os.Remove(tmpName)
	return nil
}
