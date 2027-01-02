package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/adapters/tagger"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
	"github.com/Miro-san/musiclib/internal/storage"
)

// RunTidy dispatches `musiclib tidy <plan|apply|resume>`.
func RunTidy(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing tidy subcommand",
			"用法: musiclib tidy <plan|apply|resume> ...", ExitUsage)
	}
	switch args[0] {
	case "plan":
		return runTidyPlan(args[1:], stdout, stderr)
	case "apply":
		return runTidyApply(args[1:], stdout, stderr)
	case "resume":
		return runTidyResume(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown tidy subcommand %q", args[0]),
			"可用子命令: plan, apply, resume", ExitUsage)
	}
}

func loadProcessedRecords(path string) (map[string][]tidy.ProcessedRecord, error) {
	out := map[string][]tidy.ProcessedRecord{}
	p := strings.TrimSpace(path)
	if p == "" {
		return out, nil
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec tidy.ProcessedRecord
		if err := json.Unmarshal([]byte(line), &rec); err == nil && rec.AlbumFingerprint != "" {
			out[rec.AlbumFingerprint] = append(out[rec.AlbumFingerprint], rec)
		}
	}
	return out, sc.Err()
}

func loadProcessedFingerprints(path string) (map[string]bool, error) {
	recs, err := loadProcessedRecords(path)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(recs))
	for fp := range recs {
		out[fp] = true
	}
	return out, nil
}

func existingProcessedTargetDirs(archiveRoot string, recs map[string][]tidy.ProcessedRecord) map[string]bool {
	out := map[string]bool{}
	for _, list := range recs {
		for _, rec := range list {
			if rec.TargetRelDir == "" {
				continue
			}
			dir := filepath.Join(archiveRoot, filepath.FromSlash(rec.TargetRelDir))
			if st, err := os.Lstat(filepath.Join(dir, "tidy-manifest.json")); err == nil && st.Mode().IsRegular() {
				out[localfs.CanonicalTargetPath(localfs.NormalizeNFC(rec.TargetRelDir))] = true
			}
		}
	}
	return out
}

func verifyRegularFileSHA256(absPath, label, wantSHA string) error {
	li, lerr := os.Lstat(absPath)
	if lerr != nil || li.Mode()&os.ModeSymlink != 0 || !li.Mode().IsRegular() {
		return fmt.Errorf("源文件异常或为符号链接: %s (%s)", absPath, label)
	}
	if strings.TrimSpace(wantSHA) == "" {
		return fmt.Errorf("提案缺少文件校验哈希: %s", label)
	}
	h, herr := localfs.HashFile(absPath)
	if herr != nil || !strings.EqualFold(h, wantSHA) {
		return fmt.Errorf("源文件 %s 内容已变化（提案 %s，实际 %s）", label, wantSHA, h)
	}
	return nil
}

func appendProcessedFingerprint(path string, rec tidy.ProcessedRecord) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return localfs.AppendLineSynced(path, b)
}

func appendWAL(walPath string, entry tidy.WALEntry) error {
	if strings.TrimSpace(walPath) == "" {
		return nil
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if err := localfs.AppendLineSynced(walPath, b); err != nil {
		return err
	}
	return localfs.SyncDir(filepath.Dir(walPath))
}

func runTidyPlan(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy plan", stderr)
	var dataDir, dbPath, dir, rootID, archiveRoot, archiveRootID, stagingRoot, processedIdx, lookupCacheDir, outPath, reportOut string
	var year int
	var yearUnknown, acceptLookup, doLookup, stripPrivacy, embedCover, splitCUE, claim, asJSON, skipQuality bool
	var albumArtist, albumTitle, orphanPolicy, allowWarnCSV, kind, attachItem, repertoire, reason, decidedBy string

	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&dbPath, "db", "", "optional read-only SQLite ledger database path for pending-rip matching (defaults to <data-dir>/ledger.db when present)")
	fs.StringVar(&dir, "dir", "", "source album or inbox directory (read-only)")
	fs.StringVar(&rootID, "root-id", "inbox", "logical source root identifier")
	fs.StringVar(&archiveRoot, "archive-root", "", "existing target archive root directory (never auto-created)")
	fs.StringVar(&archiveRootID, "archive-root-id", "library", "logical target archive root identifier")
	fs.StringVar(&stagingRoot, "staging-root", "", "optional staging root (must be same volume and disjoint from archive-root)")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path (defaults to <data-dir>/state/processed-fingerprints.jsonl)")
	fs.BoolVar(&doLookup, "lookup", false, "query Apple Music/iTunes (+ MusicBrainz fallback) read-only (fails closed if offline)")
	fs.StringVar(&lookupCacheDir, "lookup-cache-dir", "", "standalone lookup cache directory")
	fs.StringVar(&reportOut, "report-out", "", "optional diagnostic_report/v1 JSON path (defaults to <data-dir>/reports/tidy-plan-<ts>.json)")
	fs.IntVar(&year, "year", 0, "explicit release year override")
	fs.BoolVar(&yearUnknown, "year-unknown", false, "explicitly omit unknown year from directory name")
	fs.StringVar(&albumArtist, "album-artist", "", "explicit album artist override")
	fs.StringVar(&albumTitle, "album", "", "explicit album title override")
	fs.BoolVar(&acceptLookup, "accept-lookup", false, "apply unique lookup suggestions to missing fields")
	fs.BoolVar(&stripPrivacy, "strip-privacy", false, "remove MP4 buyer-PII atoms (apID, ownr, purd, xid ) from staged copies (H-109)")
	fs.BoolVar(&embedCover, "embed-cover", true, "embed normalized external cover.jpg (<=800px Baseline JPEG) into tracks without embedded artwork")
	fs.BoolVar(&splitCUE, "split-cue", false, "losslessly split whole-disc CUE image (FLAC/APE/WAV + CUE) into per-track FLACs in staging")
	fs.StringVar(&orphanPolicy, "orphan-policy", "", "how to handle orphan .lrc/unknown files: booklet|skip")
	fs.StringVar(&allowWarnCSV, "allow-warn", "", "comma-separated warning rule IDs explicitly exempted (e.g. H-108)")
	fs.BoolVar(&claim, "claim", false, "explicitly create new CollectionItem on apply (K1)")
	fs.StringVar(&kind, "kind", "", "collection item kind when --claim is set: physical|digital")
	fs.StringVar(&attachItem, "attach-item", "", "attach cleaned digital copy to an existing collection_item ID (K2)")
	fs.StringVar(&repertoire, "repertoire", "pop", "target gallery repertoire when claiming/attaching: pop|classical")
	fs.StringVar(&reason, "reason", "", "optional audit reason for --claim")
	fs.StringVar(&decidedBy, "decided-by", "owner", "decision actor recorded when --claim is set")
	fs.StringVar(&outPath, "out", "", "optional path to write tidy_plan/v1 JSON")
	fs.BoolVar(&skipQuality, "skip-quality", false, "skip lossless authenticity / spectral cutoff check")
	fs.BoolVar(&asJSON, "json", false, "emit tidy_plan/v1 JSON only to stdout")

	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	dbPath = resolvedDB
	if strings.TrimSpace(processedIdx) == "" && hasDataDir {
		processedIdx = layout.ProcessedIndex
	}
	resolvedLookupCache, err := resolveLookupCacheDir(lookupCacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	lookupCacheDir = resolvedLookupCache
	reportPath, reportEnsureDir, err := resolveReportOutPath(reportOut, layout, hasDataDir, true, "tidy-plan", time.Now())
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(archiveRoot) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--dir and --archive-root are required", "", ExitUsage)
	}
	if year > 0 && yearUnknown {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--year and --year-unknown are mutually exclusive", "", ExitUsage)
	}
	if claim && strings.TrimSpace(attachItem) != "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--claim and --attach-item are mutually exclusive", "", ExitUsage)
	}
	if claim && kind != "physical" && kind != "digital" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--kind physical|digital is required when --claim is set", "", ExitUsage)
	}
	if orphanPolicy != "" && orphanPolicy != "booklet" && orphanPolicy != "skip" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--orphan-policy must be booklet or skip", "", ExitUsage)
	}
	repertoire = strings.ToLower(strings.TrimSpace(repertoire))
	if repertoire == "" {
		repertoire = string(gallery.RepertoirePop)
	}
	if repertoire != string(gallery.RepertoirePop) && repertoire != string(gallery.RepertoireClassical) {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--repertoire must be pop or classical", "", ExitUsage)
	}
	if repertoire == string(gallery.RepertoireClassical) && !claim && strings.TrimSpace(attachItem) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--repertoire classical requires --claim or --attach-item", "", ExitUsage)
	}
	intentRepertoire := ""
	if repertoire == string(gallery.RepertoireClassical) {
		intentRepertoire = string(gallery.RepertoireClassical)
	}

	if st, err := os.Stat(archiveRoot); err != nil || !st.IsDir() {
		return writeCLIError(stderr, asJSON, "ARCHIVE_ROOT_MISSING",
			fmt.Sprintf("归档根目录不存在或不是目录: %s", archiveRoot),
			"MusicLib 不会自动创建归档根目录，请先手工创建", ExitValidation)
	}
	if strings.TrimSpace(stagingRoot) != "" {
		if err := localfs.CheckSameVolumeAndDisjoint(stagingRoot, archiveRoot); err != nil {
			return writeCLIError(stderr, asJSON, "INVALID_STAGING_ROOT", err.Error(),
				"暂存根必须与归档根位于同一卷且互不为子目录", ExitValidation)
		}
	}

	ctx := context.Background()
	prober, err := ffprobe.NewDefault()
	if err != nil {
		return writeCLIError(stderr, asJSON, "FFPROBE_UNAVAILABLE", err.Error(), "", ExitRuntime)
	}
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		return writeCLIError(stderr, asJSON, "FFMPEG_UNAVAILABLE", err.Error(), "", ExitRuntime)
	}
	toolVersions := ffmpeg.Preflight(ctx, prober.Binary(), runner.Binary())

	docOpts := DoctorOptions{Dir: dir, RootID: rootID, SkipQuality: skipQuality, Lookup: doLookup, LookupCacheDir: lookupCacheDir}
	rootJunk, rootErrors, albumInputs, albumQueries, err := scanDoctorTarget(ctx, docOpts, prober, runner)
	if err != nil {
		return writeCLIError(stderr, asJSON, "SCAN_FAILED", err.Error(), "", ExitRuntime)
	}
	if len(rootErrors) > 0 {
		return writeCLIError(stderr, asJSON, "SYMLINK_REJECTED", rootErrors[0].MessageUser, "", ExitValidation)
	}
	if doLookup {
		lkClient, lerr := newLookupClient(lookupCacheDir)
		if lerr != nil {
			return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", lerr.Error(), "", ExitRuntime)
		}
		for i := range albumInputs {
			res, qerr := lkClient.LookupAlbum(ctx, albumQueries[i])
			if qerr != nil {
				if errors.Is(qerr, lookup.ErrOfflineOrUnavailable) {
					return writeCLIError(stderr, asJSON, "LOOKUP_OFFLINE",
						"外部查库不可用（网络离线或超时），已拦住不降级: "+qerr.Error(),
						"请检查网络连接后重试；仅做纯本地整理请去掉 --lookup", ExitRuntime)
				}
				return writeCLIError(stderr, asJSON, "LOOKUP_FAILED", qerr.Error(), "", ExitRuntime)
			}
			sug := &hygiene.LookupSuggestion{
				Provider:       res.Provider,
				Status:         res.Status,
				FromCache:      res.FromCache,
				CandidateCount: len(res.Candidates),
				EvidenceJSON:   res.EvidenceJSON,
			}
			if res.Best != nil {
				sug.ArtistName = res.Best.ArtistName
				sug.AlbumName = res.Best.CollectionName
				sug.ReleaseYear = res.Best.ReleaseYear
				sug.TrackCount = res.Best.TrackCount
				sug.CollectionID = res.Best.CollectionID
				sug.MBID = res.Best.MBID
				sug.Country = res.Best.Country
			}
			albumInputs[i].Lookup = sug
		}
	}

	cfg := hygiene.DefaultConfig()
	cfg.SanitizeFileName = archive.SanitizeFileName
	rep := hygiene.Evaluate(hygiene.LogicalRef{RootID: rootID}, rootJunk, rootErrors, albumInputs, cfg, toolVersions, time.Now().UTC().Format(time.RFC3339))

	// Map each evaluated album back to its physical source directory.
	absDirByRel := map[string]string{}
	baseClean := filepath.Clean(dir)
	for _, ai := range albumInputs {
		if len(albumInputs) == 1 && ai.AlbumRef.RelPath == filepath.Base(baseClean) {
			if abs, aerr := filepath.Abs(baseClean); aerr == nil {
				absDirByRel[ai.AlbumRef.RelPath] = abs
				continue
			}
		}
		if abs, aerr := filepath.Abs(filepath.Join(baseClean, filepath.FromSlash(ai.AlbumRef.RelPath))); aerr == nil {
			absDirByRel[ai.AlbumRef.RelPath] = abs
		}
	}
	repByRel := make(map[string]hygiene.AlbumReport, len(rep.Albums))
	for _, ar := range rep.Albums {
		repByRel[ar.AlbumRef.RelPath] = ar
	}
	sources := make([]tidy.AlbumSource, 0, len(albumInputs))
	for i := range albumInputs {
		rel := albumInputs[i].AlbumRef.RelPath
		absDir := absDirByRel[rel]
		src := tidy.AlbumSource{
			AbsDir: absDir,
			Input:  albumInputs[i],
			Report: repByRel[rel],
		}
		if splitCUE && albumHasRule(repByRel[rel], hygiene.RuleSingleFileImage) {
			src.CueSplit = prepareCueSplitSource(ctx, absDir, albumInputs[i], prober, runner)
		}
		if orphanPolicy == "booklet" {
			subFiles, subSyms := scanBookletSubdirs(absDir)
			src.SubdirFiles = subFiles
			src.SubdirSymlinks = subSyms
		}
		sources = append(sources, src)
	}

	if strings.TrimSpace(attachItem) != "" && len(sources) != 1 {
		return writeCLIError(stderr, asJSON, "MULTI_ALBUM_ATTACH", "--attach-item 必须逐专辑确认，请分别生成提案", "", ExitNeedsReview)
	}
	processedRecs, err := loadProcessedRecords(processedIdx)
	if err != nil {
		return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_ERROR", err.Error(), "", ExitRuntime)
	}

	var allowWarn []string
	if strings.TrimSpace(allowWarnCSV) != "" {
		for _, tok := range strings.Split(allowWarnCSV, ",") {
			if s := strings.TrimSpace(tok); s != "" {
				allowWarn = append(allowWarn, s)
			}
		}
	}

	absArch, _ := filepath.Abs(archiveRoot)
	absStage := ""
	if strings.TrimSpace(stagingRoot) != "" {
		absStage, _ = filepath.Abs(stagingRoot)
	}
	if claim && strings.TrimSpace(reason) == "" {
		reason = "cli: owner explicit tidy claim"
	}

	existingTargets := existingProcessedTargetDirs(absArch, processedRecs)

	plan, err := tidy.BuildPlan(sources, tidy.BuildOptions{
		ArchiveRootID:  archiveRootID,
		ArchiveRootDir: absArch,
		StagingRootDir: absStage,
		Config:         cfg,
		ToolVersions:   toolVersions,
		Overrides: tidy.DecisionOverrides{
			Year:         year,
			YearUnknown:  yearUnknown,
			AlbumArtist:  albumArtist,
			Album:        albumTitle,
			AcceptLookup: acceptLookup,
			StripPrivacy: stripPrivacy,
			NoEmbedCover: !embedCover,
			SplitCUE:     splitCUE,
			OrphanPolicy: orphanPolicy,
			AllowWarn:    allowWarn,
		},
		CollectionIntent: tidy.CollectionIntent{
			Claim:        claim,
			Kind:         kind,
			AttachItemID: strings.TrimSpace(attachItem),
			Repertoire:   intentRepertoire,
			Reason:       strings.TrimSpace(reason),
			DecidedBy:    strings.TrimSpace(decidedBy),
		},
		ProcessedRecords:   processedRecs,
		ExistingTargetDirs: existingTargets,
		GeneratedAt:        time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return writeCLIError(stderr, asJSON, "PLAN_BUILD_FAILED", err.Error(), "", ExitRuntime)
	}

	if !claim && strings.TrimSpace(attachItem) == "" && strings.TrimSpace(dbPath) != "" {
		attachPendingRipHints(ctx, dbPath, &plan)
	}

	if strings.TrimSpace(outPath) != "" {
		b, err := json.MarshalIndent(plan, "", "  ")
		if err != nil {
			return writeCLIError(stderr, asJSON, "JSON_ENCODE_ERROR", err.Error(), "", ExitRuntime)
		}
		if err := localfs.WriteFileAtomic(outPath, append(b, '\n')); err != nil {
			return writeCLIError(stderr, asJSON, "WRITE_PLAN_FAILED", err.Error(), "", ExitRuntime)
		}
	}

	var diagReport *DiagnosticReport
	if reportPath != "" {
		dr := buildTidyPlanDiagnosticReport(plan, time.Now())
		if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
			return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
		}
		diagReport = &dr
	}

	if asJSON {
		_ = writeJSON(stdout, plan)
	} else {
		fmt.Fprint(stdout, RenderTidyPlanSummaryFor(plan, outPath))
		if diagReport != nil {
			fmt.Fprintf(stdout, "诊断报告: %s（异常 %d 条）\n", reportPath, diagReport.Summary.IssueCount)
		}
	}
	if plan.Status == tidy.PlanStatusBlocked {
		return ExitNeedsReview
	}
	return ExitOK
}

func buildTidyPlanDiagnosticReport(plan tidy.TidyPlan, now time.Time) DiagnosticReport {
	issues := make([]DiagnosticIssue, 0)
	for _, ap := range plan.Albums {
		src := ap.SourceAbsDir
		if src == "" {
			src = ap.SourceRelPath
		}
		if ap.Cover.Action == "none" {
			issues = append(issues, DiagnosticIssue{
				Category:         DiagMissingCover,
				Severity:         "warn",
				SourcePath:       src,
				Artist:           ap.AlbumArtist,
				Title:            ap.AlbumTitle,
				AlbumFingerprint: ap.AlbumFingerprint,
				Code:             "MISSING_COVER",
				Message:          "未找到可用外置或内嵌封面",
			})
		}
		if len(ap.Tracks) == 0 {
			issues = append(issues, DiagnosticIssue{
				Category:         DiagNoTracks,
				Severity:         "warn",
				SourcePath:       src,
				Artist:           ap.AlbumArtist,
				Title:            ap.AlbumTitle,
				AlbumFingerprint: ap.AlbumFingerprint,
				Code:             "NO_TRACKS",
				Message:          "提案未包含任何音频曲目",
			})
		}
		if ap.Status == tidy.AlbumStatusAlreadyProcessed {
			issues = append(issues, DiagnosticIssue{
				Category:         DiagDuplicateConflict,
				Severity:         "warn",
				SourcePath:       src,
				Artist:           ap.AlbumArtist,
				Title:            ap.AlbumTitle,
				AlbumFingerprint: ap.AlbumFingerprint,
				Code:             "ALREADY_PROCESSED",
				Message:          "该专辑指纹已记录处理过，避免重复入库/归档",
			})
		}
		for _, pd := range ap.PendingDecisions {
			issues = append(issues, DiagnosticIssue{
				Category:         DiagLowConfidenceMetadata,
				Severity:         "warn",
				SourcePath:       src,
				Artist:           ap.AlbumArtist,
				Title:            ap.AlbumTitle,
				AlbumFingerprint: ap.AlbumFingerprint,
				Code:             "PENDING_DECISION",
				Message:          pd,
				RetryHint:        fmt.Sprintf("核对后定向重跑: musiclib tidy plan --dir %s", ShellQuote(src)),
			})
		}
		for _, bl := range ap.Blockers {
			cat := DiagProcessingFailure
			if strings.Contains(bl, "已存在") || strings.Contains(bl, "冲突") {
				cat = DiagDuplicateConflict
			}
			issues = append(issues, DiagnosticIssue{
				Category:         cat,
				Severity:         "error",
				SourcePath:       src,
				Artist:           ap.AlbumArtist,
				Title:            ap.AlbumTitle,
				AlbumFingerprint: ap.AlbumFingerprint,
				Code:             "PLAN_BLOCKED",
				Message:          bl,
				RetryHint:        fmt.Sprintf("修复阻断项后重跑: musiclib tidy plan --dir %s", ShellQuote(src)),
			})
		}
	}
	return newDiagnosticReport("tidy plan", true, len(plan.Albums), issues, now)
}

func runTidyApply(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy apply", stderr)
	var dataDir, planPath, confirmHash, stagingRoot, dbPath, walPath, processedIdx, reportOut string
	var approve, reject, cancel, asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&planPath, "plan", "", "tidy_plan/v1 JSON file")
	fs.BoolVar(&approve, "approve", false, "execute the approved plan (requires --confirm-hash)")
	fs.StringVar(&confirmHash, "confirm-hash", "", "request_hash reviewed by owner")
	fs.BoolVar(&reject, "reject", false, "reject the plan (zero writes)")
	fs.BoolVar(&cancel, "cancel", false, "cancel the plan (zero writes)")
	fs.StringVar(&stagingRoot, "staging-root", "", "staging directory override (same volume as archive-root)")
	fs.StringVar(&dbPath, "db", "", "optional SQLite ledger database for claim/asset registration")
	fs.StringVar(&walPath, "wal", "", "optional two-phase WAL JSONL path (defaults to <data-dir>/state/tidy-wal-<short>.jsonl when data-dir is set)")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path (defaults to <data-dir>/state/processed-fingerprints.jsonl)")
	fs.StringVar(&reportOut, "report-out", "", "optional diagnostic_report/v1 JSON path (defaults to <data-dir>/reports/tidy-apply-<ts>.json when --approve)")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	if strings.TrimSpace(planPath) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--plan is required", "", ExitUsage)
	}
	actions := 0
	for _, b := range []bool{approve, reject, cancel} {
		if b {
			actions++
		}
	}
	if actions > 1 {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--approve, --reject and --cancel are mutually exclusive", "", ExitUsage)
	}
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	dbPath = resolvedDB
	processedFromDataDir := false
	if strings.TrimSpace(processedIdx) == "" && hasDataDir {
		processedIdx = layout.ProcessedIndex
		processedFromDataDir = true
	}
	reportPath, reportEnsureDir, err := resolveReportOutPath(reportOut, layout, hasDataDir, approve, "tidy-apply", time.Now())
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}

	raw, err := os.ReadFile(planPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "READ_PLAN_FAILED", err.Error(), "", ExitRuntime)
	}
	var plan tidy.TidyPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_PLAN_JSON", err.Error(), "", ExitValidation)
	}
	if err := tidy.VerifyPlanHash(plan); err != nil {
		return writeCLIError(stderr, asJSON, "PLAN_HASH_INVALID", err.Error(), "提案已被篡改或版本不受支持，请重新运行 tidy plan", ExitValidation)
	}

	if reject || cancel {
		if strings.TrimSpace(reportOut) != "" && reportPath != "" {
			_ = writeDiagnosticReportAtomic(reportPath, reportEnsureDir, newDiagnosticReport("tidy apply", true, len(plan.Albums), nil, time.Now()))
		}
		msg := "已拒绝提案，未执行任何写入。"
		if cancel {
			msg = "已取消执行，未执行任何写入。"
		}
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"status": "aborted", "request_hash": plan.RequestHash})
			return ExitOK
		}
		fmt.Fprintln(stdout, msg)
		return ExitOK
	}

	if !approve {
		if strings.TrimSpace(reportOut) != "" && reportPath != "" {
			dr := buildTidyPlanDiagnosticReport(plan, time.Now())
			dr.Command = "tidy apply"
			if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
				return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
			}
		}
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"status": "dry_run", "plan": plan})
			return ExitOK
		}
		fmt.Fprint(stdout, RenderTidyPlanSummaryFor(plan, planPath))
		fmt.Fprintln(stdout, "（当前为 dry-run 预览，未执行任何写入）")
		if strings.TrimSpace(reportOut) != "" && reportPath != "" {
			fmt.Fprintf(stdout, "诊断报告: %s\n", reportPath)
		}
		return ExitOK
	}

	if strings.TrimSpace(confirmHash) == "" || !strings.EqualFold(strings.TrimSpace(confirmHash), plan.RequestHash) {
		return writeCLIError(stderr, asJSON, "CONFIRM_HASH_MISMATCH",
			"缺少或未匹配 --confirm-hash，拒绝执行",
			"请核对提案 request_hash 后重试", ExitNeedsReview)
	}
	tidy.MarkTargetConflicts(&plan)
	if plan.Status == tidy.PlanStatusBlocked {
		return writeCLIError(stderr, asJSON, "PLAN_NOT_READY", "提案仍包含阻断项或待拍板项，拒绝执行", "", ExitNeedsReview)
	}
	if plan.Status == tidy.PlanStatusNoOp {
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"status": "no_op", "request_hash": plan.RequestHash})
			return ExitOK
		}
		fmt.Fprintln(stdout, "全部专辑均已处理过，无需写入。")
		return ExitOK
	}
	if (plan.CollectionIntent.Claim || plan.CollectionIntent.AttachItemID != "") && strings.TrimSpace(dbPath) == "" {
		return writeCLIError(stderr, asJSON, "DB_REQUIRED_FOR_INTENT",
			"该提案包含入账/资产登记意图，必须传入 --db <账本路径>",
			"避免误以为已入账而静默跳过；如只需整理文件请去掉 --claim/--attach-item 重新生成提案", ExitUsage)
	}

	if plan.CollectionIntent.AttachItemID != "" && len(plan.Albums) != 1 {
		return writeCLIError(stderr, asJSON, "MULTI_ALBUM_ATTACH", "--attach-item 必须逐专辑确认，请分别生成提案", "", ExitNeedsReview)
	}
	needStaging := false
	for _, ap := range plan.Albums {
		if ap.Status == tidy.AlbumStatusReady && !ap.RegisterOnly {
			needStaging = true
			break
		}
	}
	effStage := strings.TrimSpace(stagingRoot)
	if effStage == "" {
		effStage = plan.StagingRootDir
	}
	if needStaging {
		if effStage == "" {
			return writeCLIError(stderr, asJSON, "STAGING_ROOT_REQUIRED",
				"执行写入必须指定 --staging-root（须与归档根同一卷且位于归档根之外）", "", ExitUsage)
		}
		if err := localfs.CheckSameVolumeAndDisjoint(effStage, plan.ArchiveRootDir); err != nil {
			return writeCLIError(stderr, asJSON, "INVALID_STAGING_ROOT", err.Error(), "", ExitValidation)
		}
	}

	ctx := context.Background()
	var prober *ffprobe.Prober
	var runner *ffmpeg.Runner
	if needStaging {
		prober, err = ffprobe.NewDefault()
		if err != nil {
			return writeCLIError(stderr, asJSON, "FFPROBE_UNAVAILABLE", err.Error(), "", ExitRuntime)
		}
		runner, err = ffmpeg.NewDefault()
		if err != nil {
			return writeCLIError(stderr, asJSON, "FFMPEG_UNAVAILABLE", err.Error(), "", ExitRuntime)
		}
		curTools := ffmpeg.Preflight(ctx, prober.Binary(), runner.Binary())
		for k, wantV := range plan.ToolVersions {
			if curTools[k] != wantV {
				return writeCLIError(stderr, asJSON, "TOOL_VERSION_CHANGED",
					fmt.Sprintf("工具 %s 版本发生变化（提案 %s，当前 %s），请重新生成提案", k, wantV, curTools[k]), "", ExitValidation)
			}
		}
	}

	// Pre-flight check: verify every source file (tracks, covers, sidecars) exists,
	// is not a symlink, matches approved SHA-256, and target directory does not collide.
	var targetChecks []string
	registerManifests := map[int]tidy.TidyManifest{}
	for _, ap := range plan.Albums {
		if ap.Status != tidy.AlbumStatusReady {
			continue
		}
		if ap.RegisterOnly {
			targetDir := filepath.Join(plan.ArchiveRootDir, filepath.FromSlash(ap.TargetAlbumRelDir))
			m, merr := verifyExistingArchivedAlbum(targetDir, plan.ArchiveRootID, ap.TargetAlbumRelDir, ap.AlbumFingerprint)
			if merr != nil {
				return writeCLIError(stderr, asJSON, "REGISTER_ONLY_VERIFY_FAILED", merr.Error(),
					"已归档目录核验失败，拒绝仅补登记账本", ExitValidation)
			}
			m.CollectionIntent = plan.CollectionIntent
			registerManifests[ap.Index] = m
			continue
		}
		targetChecks = append(targetChecks, ap.TargetAlbumRelDir)
		verifiedSrcs := map[string]bool{}
		for _, tr := range ap.Tracks {
			if verifiedSrcs[tr.SourceRelPath] {
				continue
			}
			verifiedSrcs[tr.SourceRelPath] = true
			p := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(tr.SourceRelPath))
			if verr := verifyRegularFileSHA256(p, tr.SourceRelPath, tr.SourceSHA256); verr != nil {
				code := "SOURCE_HASH_MISMATCH"
				if strings.Contains(verr.Error(), "符号链接") || strings.Contains(verr.Error(), "异常") {
					code = "SOURCE_VERIFY_FAILED"
				}
				return writeCLIError(stderr, asJSON, code, verr.Error(), "", ExitValidation)
			}
		}
		if ap.CueSplit != nil {
			cp := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(ap.CueSplit.CueRelPath))
			if verr := verifyRegularFileSHA256(cp, ap.CueSplit.CueRelPath, ap.CueSplit.CueSHA256); verr != nil {
				return writeCLIError(stderr, asJSON, "SOURCE_HASH_MISMATCH", verr.Error(), "提案生成后 CUE 文件发生变化，请重新生成提案", ExitValidation)
			}
			for _, sf := range ap.CueSplit.SourceFiles {
				if verifiedSrcs[sf.RelPath] {
					continue
				}
				verifiedSrcs[sf.RelPath] = true
				sp := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(sf.RelPath))
				if verr := verifyRegularFileSHA256(sp, sf.RelPath, sf.SHA256); verr != nil {
					return writeCLIError(stderr, asJSON, "SOURCE_HASH_MISMATCH", verr.Error(), "提案生成后整轨音频发生变化，请重新生成提案", ExitValidation)
				}
			}
		}
		if ap.Cover.Action == "copy_best" {
			covRel := ap.Cover.SourceRelPath
			if covRel == "" {
				covRel = ap.Cover.SourceFileName
			}
			p := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(covRel))
			if verr := verifyRegularFileSHA256(p, covRel, ap.Cover.SourceSHA256); verr != nil {
				return writeCLIError(stderr, asJSON, "SOURCE_HASH_MISMATCH", verr.Error(), "提案生成后封面文件发生变化，请重新生成提案", ExitValidation)
			}
		}
		for _, sc := range ap.Sidecars {
			if sc.Action != "same_dir_lrc" && sc.Action != "booklet" {
				continue
			}
			p := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(sc.SourceRelPath))
			if verr := verifyRegularFileSHA256(p, sc.SourceRelPath, sc.SourceSHA256); verr != nil {
				return writeCLIError(stderr, asJSON, "SOURCE_HASH_MISMATCH", verr.Error(), "提案生成后伴随文件发生变化，请重新生成提案", ExitValidation)
			}
		}
	}
	if len(targetChecks) > 0 {
		conflicts, err := localfs.CheckArchiveTargets(plan.ArchiveRootDir, targetChecks)
		if err != nil {
			return writeCLIError(stderr, asJSON, "ARCHIVE_CHECK_FAILED", err.Error(), "", ExitValidation)
		}
		if len(conflicts) > 0 {
			return writeCLIError(stderr, asJSON, "TARGET_EXISTS",
				"目标归档目录已存在，拒绝覆盖: "+strings.Join(conflicts, ", "), "", ExitValidation)
		}
	}

	walFromDataDir := false
	if strings.TrimSpace(walPath) == "" {
		walPath, walFromDataDir = defaultTidyWALPath(layout, hasDataDir, plan.RequestHash, effStage, dbPath)
	}
	if walFromDataDir && walPath != "" {
		if err := os.MkdirAll(filepath.Dir(walPath), 0o755); err != nil {
			return writeCLIError(stderr, asJSON, "WAL_DIR_CREATE_FAILED", err.Error(),
				fmt.Sprintf("WAL 路径: %s", walPath), ExitRuntime)
		}
	}
	if processedFromDataDir && strings.TrimSpace(processedIdx) != "" {
		if err := os.MkdirAll(filepath.Dir(processedIdx), 0o755); err != nil {
			return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_DIR_CREATE_FAILED", err.Error(), "", ExitRuntime)
		}
	}

	applyIssues := make([]DiagnosticIssue, 0)
	emitApplyReport := func(failedAlbum *tidy.AlbumPlan, code, msg string) {
		if failedAlbum != nil {
			src := failedAlbum.SourceAbsDir
			if src == "" {
				src = failedAlbum.SourceRelPath
			}
			hint := ""
			if walPath != "" {
				hint = fmt.Sprintf("musiclib tidy resume --wal %s", ShellQuote(walPath))
				if strings.TrimSpace(dbPath) != "" {
					hint += fmt.Sprintf(" --db %s", ShellQuote(dbPath))
				}
			}
			applyIssues = append(applyIssues, DiagnosticIssue{
				Category:         DiagProcessingFailure,
				Severity:         "error",
				SourcePath:       src,
				Artist:           failedAlbum.AlbumArtist,
				Title:            failedAlbum.AlbumTitle,
				AlbumFingerprint: failedAlbum.AlbumFingerprint,
				Code:             code,
				Message:          msg,
				RetryHint:        hint,
			})
		}
		if reportPath != "" {
			dr := newDiagnosticReport("tidy apply", false, len(plan.Albums), applyIssues, time.Now())
			if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil && !asJSON {
				fmt.Fprintf(stderr, "警告: 诊断报告写入失败 (%s): %v\n", reportPath, werr)
			}
		}
	}
	failWithWAL := func(ap *tidy.AlbumPlan, code, msg, hint string, exitCode int) int {
		emitApplyReport(ap, code, msg)
		if walPath != "" && !strings.Contains(hint, walPath) {
			if hint != "" {
				hint += "；"
			}
			hint += fmt.Sprintf("WAL 路径: %s（可执行 `musiclib tidy resume --wal %s` 核对/续跑）", walPath, ShellQuote(walPath))
		}
		return writeCLIError(stderr, asJSON, code, msg, hint, exitCode)
	}

	var completedDirs []string
	for _, ap := range plan.Albums {
		if ap.Status != tidy.AlbumStatusReady {
			continue
		}
		apCopy := ap
		targetAlbumDir := filepath.Join(plan.ArchiveRootDir, filepath.FromSlash(ap.TargetAlbumRelDir))
		if ap.RegisterOnly {
			manifest := registerManifests[ap.Index]
			if err := appendWAL(walPath, tidy.WALEntry{
				RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "intent",
				TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir, ArchiveRootID: plan.ArchiveRootID,
				AlbumFingerprint: ap.AlbumFingerprint, CollectionIntent: plan.CollectionIntent,
			}); err != nil {
				return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
			if err := applyTidyLedgerAndAsset(ctx, dbPath, plan.RequestHash, ap.Index, targetAlbumDir, manifest); err != nil {
				_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "failed", Detail: err.Error()})
				return failWithWAL(&apCopy, "LEDGER_REGISTER_FAILED", err.Error(), "", ExitRuntime)
			}
			if err := appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "done"}); err != nil {
				return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
			if strings.TrimSpace(processedIdx) != "" {
				if err := appendProcessedFingerprint(processedIdx, tidy.ProcessedRecord{
					AlbumFingerprint: ap.AlbumFingerprint,
					RequestHash:      plan.RequestHash,
					SourceRootID:     ap.SourceRootID,
					SourceRelPath:    ap.SourceRelPath,
					ArchiveRootID:    plan.ArchiveRootID,
					ArchiveRootDir:   plan.ArchiveRootDir,
					TargetRelDir:     ap.TargetAlbumRelDir,
					LedgerCompleted:  true,
					CollectionIntent: plan.CollectionIntent,
					CompletedAt:      time.Now().UTC().Format(time.RFC3339),
				}); err != nil {
					return failWithWAL(&apCopy, "PROCESSED_INDEX_WRITE_FAILED", err.Error(), "", ExitRuntime)
				}
			}
			completedDirs = append(completedDirs, targetAlbumDir)
			continue
		}
		stageAlbumDir, err := os.MkdirTemp(effStage, fmt.Sprintf(".stage-alb-%d-*", ap.Index))
		if err != nil {
			return failWithWAL(&apCopy, "STAGE_CREATE_FAILED", err.Error(), "", ExitRuntime)
		}

		// Step 1: stage_and_clean
		if err := appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "intent",
			StageDir: stageAlbumDir, TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
		}); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}
		srcSnaps, err := stageAndCleanAlbum(ctx, plan, ap, stageAlbumDir, prober, runner)
		if err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "STAGE_CLEAN_FAILED", err.Error(), "", ExitRuntime)
		}
		if err := appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "done", StageDir: stageAlbumDir}); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}

		// Step 2: verify (5 hard gates + write tidy-manifest.json)
		if err := appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "intent", StageDir: stageAlbumDir}); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}
		artifacts, err := verifyStagedAlbum(ctx, plan, ap, stageAlbumDir, srcSnaps, prober, runner)
		if err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "VERIFY_FAILED", err.Error(), "未向归档库写入任何文件，暂存区已清理", ExitValidation)
		}
		manifest := tidy.TidyManifest{
			SchemaVersion:    tidy.ManifestSchemaVersion,
			RequestHash:      plan.RequestHash,
			ConfigHash:       plan.ConfigHash,
			ToolVersions:     plan.ToolVersions,
			CompletedAt:      time.Now().UTC().Format(time.RFC3339),
			AlbumFingerprint: ap.AlbumFingerprint,
			ArchiveRootID:    plan.ArchiveRootID,
			TargetRelDir:     ap.TargetAlbumRelDir,
			AlbumArtist:      ap.AlbumArtist,
			AlbumTitle:       ap.AlbumTitle,
			Year:             ap.Year,
			YearUnknown:      ap.YearUnknown,
			CoverRelPath:     ap.Cover.TargetRelPath,
			DroppedCovers:    ap.Cover.DroppedCovers,
			ApprovedWarnings: ap.ApprovedWarnings,
			CollectionIntent: plan.CollectionIntent,
			Artifacts:        artifacts,
		}
		mb, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "MANIFEST_ENCODE_FAILED", err.Error(), "", ExitRuntime)
		}
		if err := localfs.WriteFileAtomic(filepath.Join(stageAlbumDir, "tidy-manifest.json"), append(mb, '\n')); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "MANIFEST_WRITE_FAILED", err.Error(), "", ExitRuntime)
		}
		if err := appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "done", StageDir: stageAlbumDir}); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}

		manifestDigest := fmt.Sprintf("%x", sha256.Sum256(append(mb, '\n')))
		// Step 3: atomic_commit (whole-album no-replace rename)
		parentDir := filepath.Dir(targetAlbumDir)
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "MKDIR_FAILED", err.Error(), "", ExitRuntime)
		}
		if err := appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "intent", ManifestSHA256: manifestDigest,
			StageDir: stageAlbumDir, TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
			CollectionIntent: plan.CollectionIntent, AlbumArtist: ap.AlbumArtist, AlbumTitle: ap.AlbumTitle,
			Year: ap.Year, YearUnknown: ap.YearUnknown,
		}); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}
		if err := localfs.AtomicMoveNoReplace(stageAlbumDir, targetAlbumDir); err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return failWithWAL(&apCopy, "ATOMIC_MOVE_FAILED", err.Error(), "目标已存在或平台不支持原子不覆盖移动", ExitValidation)
		}
		if err := localfs.SyncDir(parentDir); err != nil {
			return failWithWAL(&apCopy, "ARCHIVE_SYNC_FAILED", err.Error(), "目录已移动，检查存储后用 tidy resume 核对", ExitRuntime)
		}
		if err := appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "done", ManifestSHA256: manifestDigest,
			TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
			CollectionIntent: plan.CollectionIntent, AlbumArtist: ap.AlbumArtist, AlbumTitle: ap.AlbumTitle,
			Year: ap.Year, YearUnknown: ap.YearUnknown,
		}); err != nil {
			return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
		}

		// Step 4: optional ledger & B2 asset registration
		if strings.TrimSpace(dbPath) != "" && (plan.CollectionIntent.Claim || plan.CollectionIntent.AttachItemID != "") {
			if err := appendWAL(walPath, tidy.WALEntry{
				RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "intent",
				TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir, ArchiveRootID: plan.ArchiveRootID,
			}); err != nil {
				return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
			}
			if err := applyTidyLedgerAndAsset(ctx, dbPath, plan.RequestHash, ap.Index, targetAlbumDir, manifest); err != nil {
				_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "failed", Detail: err.Error()})
				return failWithWAL(&apCopy, "LEDGER_REGISTER_FAILED", err.Error(),
					fmt.Sprintf("文件已原子落位；可执行 `musiclib tidy resume --wal %s --db %s` 幂等补写账本", walPath, dbPath), ExitRuntime)
			}
			if err := appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "done"}); err != nil {
				return failWithWAL(&apCopy, "WAL_WRITE_FAILED", err.Error(), "请检查日志路径与磁盘空间，核对落位状态后再恢复", ExitRuntime)
			}
		}

		// Step 5: processed fingerprint record (K9: never moves source files).
		if strings.TrimSpace(processedIdx) != "" {
			if err := appendProcessedFingerprint(processedIdx, tidy.ProcessedRecord{
				AlbumFingerprint: ap.AlbumFingerprint,
				RequestHash:      plan.RequestHash,
				SourceRootID:     ap.SourceRootID,
				SourceRelPath:    ap.SourceRelPath,
				ArchiveRootID:    plan.ArchiveRootID,
				ArchiveRootDir:   plan.ArchiveRootDir,
				TargetRelDir:     ap.TargetAlbumRelDir,
				LedgerCompleted:  strings.TrimSpace(dbPath) != "" && (plan.CollectionIntent.Claim || plan.CollectionIntent.AttachItemID != ""),
				CollectionIntent: plan.CollectionIntent,
				CompletedAt:      time.Now().UTC().Format(time.RFC3339),
			}); err != nil {
				return failWithWAL(&apCopy, "PROCESSED_INDEX_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
		}
		completedDirs = append(completedDirs, targetAlbumDir)
	}

	if reportPath != "" {
		dr := newDiagnosticReport("tidy apply", false, len(plan.Albums), applyIssues, time.Now())
		if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
			return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
		}
	}

	if asJSON {
		_ = writeJSON(stdout, map[string]any{
			"status":         "completed",
			"request_hash":   plan.RequestHash,
			"wal_path":       walPath,
			"completed_dirs": completedDirs,
		})
		return ExitOK
	}
	fmt.Fprintf(stdout, "整理完成并通过五道校验（原始文件未改动）:\n")
	for _, d := range completedDirs {
		fmt.Fprintf(stdout, "  ✓ %s\n", CleanText(d))
	}
	fmt.Fprintf(stdout, "WAL 日志: %s\n", CleanText(walPath))
	if reportPath != "" {
		fmt.Fprintf(stdout, "诊断报告: %s（异常 %d 条）\n", reportPath, len(applyIssues))
	}
	return ExitOK
}

func stageAndCleanAlbum(
	ctx context.Context,
	plan tidy.TidyPlan,
	ap tidy.AlbumPlan,
	stageAlbumDir string,
	prober *ffprobe.Prober,
	runner *ffmpeg.Runner,
) (map[string]sourceTrackSnapshot, error) {
	snaps := make(map[string]sourceTrackSnapshot, len(ap.Tracks))
	var normalizedExtCover []byte
	for _, tr := range ap.Tracks {
		if !tr.EmbedExternalCover {
			continue
		}
		if ap.Cover.Action != "copy_best" {
			return nil, fmt.Errorf("embed_external_cover requires copy_best cover plan: %s", tr.SourceRelPath)
		}
		covRel := ap.Cover.SourceRelPath
		if covRel == "" {
			covRel = ap.Cover.SourceFileName
		}
		srcCov := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(covRel))
		data, err := os.ReadFile(srcCov)
		if err != nil {
			return nil, fmt.Errorf("read external cover for embedding %q: %w", covRel, err)
		}
		if ap.Cover.SourceSHA256 != "" {
			got := fmt.Sprintf("%x", sha256.Sum256(data))
			if !strings.EqualFold(got, ap.Cover.SourceSHA256) {
				return nil, fmt.Errorf("source cover changed during staging: %s", covRel)
			}
		}
		// Use returned jpegBytes even when changed == false (already <=maxPx Baseline JPEG).
		extJPEG, _, err := tagger.NormalizeEmbeddedCover(data, plan.MaxEmbedCoverPx)
		if err != nil {
			return nil, fmt.Errorf("normalize external cover for embedding %q: %w", covRel, err)
		}
		normalizedExtCover = extJPEG
		break
	}
	cueSrcByRel := map[string]tidy.CueSourceAudio{}
	if ap.CueSplit != nil {
		for _, sf := range ap.CueSplit.SourceFiles {
			cueSrcByRel[sf.RelPath] = sf
		}
	}
	for _, tr := range ap.Tracks {
		srcPath := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(tr.SourceRelPath))
		dstPath := filepath.Join(stageAlbumDir, filepath.FromSlash(tr.TargetRelPath))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return nil, err
		}

		if ap.CueSplit != nil {
			sf, ok := cueSrcByRel[tr.SourceRelPath]
			if !ok {
				return nil, fmt.Errorf("missing cue source audio metadata for %q", tr.SourceRelPath)
			}
			if err := runner.SplitToFLAC(ctx, srcPath, dstPath, tr.StartSample, tr.EndSample, sf.BitsPerSample); err != nil {
				return nil, fmt.Errorf("split cue track %q: %w", tr.TargetRelPath, err)
			}
			patch := tagger.TagPatch{
				Title:       tr.TagPatch.Title,
				Artist:      tr.TagPatch.Artist,
				AlbumArtist: tr.TagPatch.AlbumArtist,
				Album:       tr.TagPatch.Album,
				Date:        tr.TagPatch.Date,
				TrackNumber: tr.TagPatch.TrackNumber,
				TrackTotal:  tr.TagPatch.TrackTotal,
				DiscNumber:  tr.TagPatch.DiscNumber,
				DiscTotal:   tr.TagPatch.DiscTotal,
				Compilation: tr.TagPatch.Compilation,
			}
			var normCover []byte
			var before *rawmeta.Artwork
			var digest [32]byte
			if tr.EmbedExternalCover {
				normCover = normalizedExtCover
				var berr error
				before, berr = rawmeta.ReadArtwork(dstPath)
				if berr != nil {
					return nil, berr
				}
				digest, berr = before.AudioDigest(dstPath)
				if berr != nil {
					return nil, berr
				}
			}
			if err := tagger.WriteFLAC(ctx, dstPath, patch, normCover, tagger.Options{}); err != nil {
				return nil, err
			}
			if before != nil {
				after, aerr := rawmeta.ReadArtwork(dstPath)
				if aerr != nil {
					return nil, aerr
				}
				if verr := before.Verify(after, normCover); verr != nil {
					return nil, verr
				}
				got, derr := after.AudioDigest(dstPath)
				if derr != nil {
					return nil, derr
				}
				if got != digest || !bytes.Equal(before.StreamInfo, after.StreamInfo) || !slices.Equal(before.Special, after.Special) {
					return nil, fmt.Errorf("split track audio changed during tag/cover write: %s", tr.TargetRelPath)
				}
			}
			continue
		}

		origPCM, err := runner.PCMHash(ctx, srcPath)
		if err != nil {
			return nil, fmt.Errorf("source PCM hash %q: %w", tr.SourceRelPath, err)
		}
		origRM, err := rawmeta.ReadFile(srcPath)
		if err != nil {
			return nil, fmt.Errorf("source rawmeta %q: %w", tr.SourceRelPath, err)
		}
		var origTags core.Tags
		if pr, perr := prober.Probe(ctx, srcPath); perr == nil {
			origTags = core.NormalizeTags(pr.RawTags)
		}
		snaps[tr.SourceRelPath] = sourceTrackSnapshot{pcmHash: origPCM, raw: origRM, tags: origTags}

		ext := strings.ToLower(filepath.Ext(dstPath))
		if tr.StripFLACTrailing {
			if ext != ".flac" || tr.SourceSHA256 == "" {
				return nil, fmt.Errorf("invalid H-010 plan")
			}
			if err := tagger.StageCleanFLAC(ctx, srcPath, dstPath, tr.SourceSHA256); err != nil {
				return nil, err
			}
		} else if _, digest, err := localfs.CopyFileExclusive(srcPath, dstPath); err != nil {
			return nil, err
		} else if !strings.EqualFold(digest, tr.SourceSHA256) {
			return nil, fmt.Errorf("source changed during staging: %s", tr.SourceRelPath)
		}
		var normCover []byte
		if tr.ResizeEmbedCover {
			rawCov, err := rawmeta.ExtractPrimaryCover(dstPath)
			if err != nil {
				return nil, err
			}
			resized, changed, err := tagger.NormalizeEmbeddedCover(rawCov, plan.MaxEmbedCoverPx)
			if err != nil {
				return nil, err
			}
			if !changed {
				return nil, fmt.Errorf("selected cover no longer needs resizing: %s", tr.SourceRelPath)
			}
			normCover = resized
		} else if tr.EmbedExternalCover {
			if len(origRM.EmbeddedCovers) > 0 {
				return nil, fmt.Errorf("track already has embedded cover; refusing to overwrite: %s", tr.SourceRelPath)
			}
			normCover = normalizedExtCover
		}
		patch := tagger.TagPatch{
			Title:              tr.TagPatch.Title,
			Artist:             tr.TagPatch.Artist,
			AlbumArtist:        tr.TagPatch.AlbumArtist,
			Album:              tr.TagPatch.Album,
			Date:               tr.TagPatch.Date,
			TrackNumber:        tr.TagPatch.TrackNumber,
			TrackTotal:         tr.TagPatch.TrackTotal,
			DiscNumber:         tr.TagPatch.DiscNumber,
			DiscTotal:          tr.TagPatch.DiscTotal,
			Compilation:        tr.TagPatch.Compilation,
			DeleteKeys:         tr.TagPatch.DeleteKeys,
			DeletePrivacyAtoms: tr.TagPatch.DeletePrivacyAtoms,
		}
		var before *rawmeta.Artwork
		var digest [32]byte
		if tr.ResizeEmbedCover || tr.EmbedExternalCover || tr.StripFLACTrailing || len(origRM.EmbeddedCovers) > 1 {
			before, err = rawmeta.ReadArtwork(srcPath)
			if err != nil {
				return nil, err
			}
			if tr.StripFLACTrailing {
				end, err := before.FLACEnd(srcPath)
				if err != nil {
					return nil, err
				}
				before.AudioEnd = end
			}
			digest, err = before.AudioDigest(srcPath)
			if err != nil {
				return nil, err
			}
		}
		switch ext {
		case ".flac":
			if err := tagger.WriteFLAC(ctx, dstPath, patch, normCover, tagger.Options{}); err != nil {
				return nil, err
			}
		case ".m4a", ".mp4", ".alac":
			if err := tagger.WriteMP4(ctx, dstPath, patch, normCover, tagger.Options{}); err != nil {
				return nil, err
			}
		case ".mp3":
			if err := tagger.WriteMP3(dstPath, patch, normCover); err != nil {
				return nil, err
			}
		}
		if before != nil {
			after, err := rawmeta.ReadArtwork(dstPath)
			if err != nil {
				return nil, err
			}
			if err = before.Verify(after, normCover); err != nil {
				return nil, err
			}
			got, err := after.AudioDigest(dstPath)
			if err != nil {
				return nil, err
			}
			if got != digest || !bytes.Equal(before.StreamInfo, after.StreamInfo) || !slices.Equal(before.Special, after.Special) {
				return nil, fmt.Errorf("audio or protected metadata changed: %s", tr.SourceRelPath)
			}
		}
	}

	// External cover.jpg handling.
	switch ap.Cover.Action {
	case "copy_best":
		covRel := ap.Cover.SourceRelPath
		if covRel == "" {
			covRel = ap.Cover.SourceFileName
		}
		srcCov := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(covRel))
		data, err := os.ReadFile(srcCov)
		if err != nil {
			return nil, err
		}
		if ap.Cover.SourceSHA256 != "" {
			got := fmt.Sprintf("%x", sha256.Sum256(data))
			if !strings.EqualFold(got, ap.Cover.SourceSHA256) {
				return nil, fmt.Errorf("source cover changed during staging: %s", covRel)
			}
		}
		outBytes, err := tagger.PrepareExternalCoverJPEG(data)
		if err != nil {
			return nil, err
		}
		if err := localfs.WriteFileAtomic(filepath.Join(stageAlbumDir, ap.Cover.TargetRelPath), outBytes); err != nil {
			return nil, err
		}
	case "extract_embedded":
		srcTrk := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(ap.Cover.SourceTrackName))
		data, err := rawmeta.ExtractPrimaryCover(srcTrk)
		if err != nil {
			return nil, err
		}
		outBytes, err := tagger.PrepareExternalCoverJPEG(data)
		if err != nil {
			return nil, err
		}
		if err := localfs.WriteFileAtomic(filepath.Join(stageAlbumDir, ap.Cover.TargetRelPath), outBytes); err != nil {
			return nil, err
		}
	}

	// Sidecars (.lrc same dir same stem, Booklet/).
	for _, sc := range ap.Sidecars {
		if sc.Action != "same_dir_lrc" && sc.Action != "booklet" {
			continue
		}
		srcP := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(sc.SourceRelPath))
		dstP := filepath.Join(stageAlbumDir, filepath.FromSlash(sc.TargetRelPath))
		if err := os.MkdirAll(filepath.Dir(dstP), 0o755); err != nil {
			return nil, err
		}
		if _, digest, err := localfs.CopyFileExclusive(srcP, dstP); err != nil {
			return nil, err
		} else if sc.SourceSHA256 != "" && !strings.EqualFold(digest, sc.SourceSHA256) {
			return nil, fmt.Errorf("source sidecar changed during staging: %s", sc.SourceRelPath)
		}
	}
	return snaps, nil
}

func albumHasRule(ar hygiene.AlbumReport, ruleID string) bool {
	for _, f := range ar.Findings {
		if f.RuleID == ruleID {
			return true
		}
	}
	return false
}

func prepareCueSplitSource(
	ctx context.Context,
	albumDir string,
	in hygiene.AlbumInput,
	prober *ffprobe.Prober,
	runner *ffmpeg.Runner,
) *tidy.CueSplitSource {
	var cueEntry *hygiene.EntryInput
	for i := range in.Entries {
		e := &in.Entries[i]
		if e.IsDir || e.IsSymlink {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.FileName), ".cue") {
			cueEntry = e
			break
		}
	}
	if cueEntry == nil {
		return &tidy.CueSplitSource{ParseError: "未找到 .cue 文件"}
	}
	cueRel := cueEntry.RelPath
	if cueRel == "" {
		cueRel = cueEntry.FileName
	}
	cueAbs := filepath.Join(albumDir, filepath.FromSlash(cueRel))
	rawCue, err := os.ReadFile(cueAbs)
	if err != nil {
		return &tidy.CueSplitSource{CueRelPath: cueRel, ParseError: fmt.Sprintf("读取 CUE 失败: %v", err)}
	}
	cueSHA := fmt.Sprintf("%x", sha256.Sum256(rawCue))
	sheet, err := tidy.ParseCUE(rawCue)
	if err != nil {
		return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: err.Error()}
	}

	avail := make([]string, 0, len(in.Tracks))
	trackByRel := make(map[string]hygiene.TrackInput, len(in.Tracks))
	for _, tr := range in.Tracks {
		r := tr.RelPath
		if r == "" {
			r = tr.FileName
		}
		avail = append(avail, r)
		trackByRel[r] = tr
	}

	resolvedFiles := make(map[string]tidy.CueSourceAudio, len(sheet.Files))
	sourceFiles := make([]tidy.CueSourceAudio, 0, len(sheet.Files))
	seenRel := map[string]bool{}
	totalByFile := make(map[string]int64, len(sheet.Files))
	srByFile := make(map[string]int, len(sheet.Files))

	for _, cf := range sheet.Files {
		matchedRel, rerr := tidy.ResolveCUEAudioFileName(cf.FileName, avail)
		if rerr != nil {
			return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: rerr.Error()}
		}
		tr := trackByRel[matchedRel]
		absAudio := filepath.Join(albumDir, filepath.FromSlash(matchedRel))
		li, lerr := os.Lstat(absAudio)
		if lerr != nil || li.Mode()&os.ModeSymlink != 0 || !li.Mode().IsRegular() {
			return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: fmt.Sprintf("整轨源文件不可用或为符号链接: %s", matchedRel)}
		}
		sInfo, serr := prober.ProbeAudioStream(ctx, absAudio)
		if serr != nil {
			return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: fmt.Sprintf("探测整轨流信息失败 (%s): %v", matchedRel, serr)}
		}
		if sInfo.SampleRate <= 0 || sInfo.Channels <= 0 || sInfo.BitsPerSample <= 0 {
			return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: fmt.Sprintf("整轨采样率/位深/声道缺失: %s", matchedRel)}
		}
		totalSamples := sInfo.DurationSamples
		if totalSamples <= 0 {
			_, tot, _, herr := runner.RawPCMHashAndSamples(ctx, []string{absAudio}, sInfo.BitsPerSample, sInfo.Channels)
			if herr != nil {
				return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: fmt.Sprintf("计算整轨总采样数失败 (%s): %v", matchedRel, herr)}
			}
			totalSamples = tot
		}
		sa := tidy.CueSourceAudio{
			RelPath:       matchedRel,
			SizeBytes:     tr.SizeBytes,
			SHA256:        tr.SHA256,
			SampleRate:    sInfo.SampleRate,
			Channels:      sInfo.Channels,
			BitsPerSample: sInfo.BitsPerSample,
			TotalSamples:  totalSamples,
		}
		resolvedFiles[cf.FileName] = sa
		totalByFile[cf.FileName] = totalSamples
		srByFile[cf.FileName] = sInfo.SampleRate
		if !seenRel[matchedRel] {
			seenRel[matchedRel] = true
			sourceFiles = append(sourceFiles, sa)
		}
	}

	slices, err := tidy.ComputeTrackSampleRanges(sheet, totalByFile, srByFile)
	if err != nil {
		return &tidy.CueSplitSource{CueRelPath: cueRel, CueSHA256: cueSHA, ParseError: err.Error()}
	}
	return &tidy.CueSplitSource{
		CueRelPath:    cueRel,
		CueSHA256:     cueSHA,
		Sheet:         sheet,
		SourceFiles:   sourceFiles,
		ResolvedFiles: resolvedFiles,
		Slices:        slices,
	}
}

func scanBookletSubdirs(albumDir string) (files []hygiene.EntryInput, symlinks []string) {
	entries, err := os.ReadDir(albumDir)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		name := e.Name()
		if strings.EqualFold(name, "Booklet") || discSubdirPattern.MatchString(name) {
			continue
		}
		full := filepath.Join(albumDir, name)
		li, lerr := os.Lstat(full)
		if lerr != nil || li.Mode()&os.ModeSymlink != 0 || !li.IsDir() {
			continue
		}
		_ = filepath.WalkDir(full, func(p string, d os.DirEntry, werr error) error {
			if werr != nil {
				symlinks = append(symlinks, p)
				return nil
			}
			rel, rerr := filepath.Rel(albumDir, p)
			if rerr != nil {
				symlinks = append(symlinks, p)
				return nil
			}
			relPOSIX := filepath.ToSlash(rel)
			if d.Type()&os.ModeSymlink != 0 {
				symlinks = append(symlinks, relPOSIX)
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			info, ierr := os.Lstat(p)
			if ierr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
				symlinks = append(symlinks, relPOSIX)
				return nil
			}
			if hygiene.IsSystemJunk(d.Name()) {
				return nil
			}
			sha, herr := localfs.HashFile(p)
			if herr != nil {
				symlinks = append(symlinks, relPOSIX)
				return nil
			}
			files = append(files, hygiene.EntryInput{
				FileName:  d.Name(),
				RelPath:   relPOSIX,
				IsRegular: true,
				SizeBytes: info.Size(),
				SHA256:    sha,
			})
			return nil
		})
	}
	return files, symlinks
}

func applyTidyLedgerAndAsset(ctx context.Context, dbPath, requestHash string, albumIdx int, targetAlbumDir string, m tidy.TidyManifest) error {
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	ledger := NewLedgerService(db)
	assetSvc := NewAssetService(db)

	var itemID, releaseID string
	switch {
	case m.CollectionIntent.Claim:
		var artistID string
		if candidates, ferr := ledger.FindArtists(ctx, m.AlbumArtist); ferr == nil {
			var exact []core.Artist
			for _, a := range candidates {
				if strings.EqualFold(strings.TrimSpace(a.CanonicalName), strings.TrimSpace(m.AlbumArtist)) ||
					(a.DisplayName != "" && strings.EqualFold(strings.TrimSpace(a.DisplayName), strings.TrimSpace(m.AlbumArtist))) {
					exact = append(exact, a)
				}
			}
			// Reuse only when there is a single unambiguous exact match (K5: never auto-merge homonyms).
			if len(exact) == 1 {
				artistID = exact[0].ID
			}
		}
		if artistID == "" {
			artRes, err := ledger.CreateArtist(ctx, CreateArtistRequest{
				IdempotencyKey: tidy.IdempotencyKeyFor(requestHash, albumIdx, "create_artist"),
				CanonicalName:  m.AlbumArtist,
			})
			if err != nil {
				return err
			}
			artistID = artRes.Value.ID
		}
		var yearPtr *int
		yearPrec := core.YearUnknown
		if m.Year > 0 {
			y := m.Year
			yearPtr = &y
			yearPrec = core.YearExact
		}
		relRes, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
			IdempotencyKey: tidy.IdempotencyKeyFor(requestHash, albumIdx, "create_release"),
			Input: core.CreateReleaseInput{
				Title:         m.AlbumTitle,
				ReleaseYear:   yearPtr,
				YearPrecision: yearPrec,
				Artists: []core.CreateReleaseArtistInput{{
					ArtistID:     artistID,
					Position:     1,
					Role:         core.RoleMain,
					CreditedName: m.AlbumArtist,
				}},
			},
		})
		if err != nil {
			return err
		}
		reason := m.CollectionIntent.Reason
		if reason == "" {
			reason = "cli: owner explicit tidy claim"
		}
		decidedBy := m.CollectionIntent.DecidedBy
		if decidedBy == "" {
			decidedBy = "owner"
		}
		itRes, err := ledger.AddItem(ctx, AddItemRequest{
			IdempotencyKey: tidy.IdempotencyKeyFor(requestHash, albumIdx, "add_item"),
			Input: core.AddItemInput{
				ReleaseID: relRes.Value.ID,
				Kind:      core.CollectionKind(m.CollectionIntent.Kind),
				Reason:    reason,
				DecidedBy: decidedBy,
			},
		})
		if err != nil {
			return err
		}
		itemID = itRes.Value.Item.ID
		releaseID = relRes.Value.ID
	case m.CollectionIntent.AttachItemID != "":
		detail, err := ledger.GetItem(ctx, m.CollectionIntent.AttachItemID)
		if err != nil {
			return err
		}
		if detail.Item.Status == core.ItemRevoked {
			return core.ErrItemAlreadyRevoked
		}
		itemID = detail.Item.ID
		releaseID = detail.Item.ReleaseID
	default:
		return nil
	}

	if _, err := assetSvc.EnsureLocation(ctx, m.ArchiveRootID, m.ArchiveRootID, asset.LocationPrimaryLibrary,
		tidy.IdempotencyKeyFor(requestHash, albumIdx, "ensure_location")); err != nil {
		return err
	}

	manifestPath := filepath.Join(targetAlbumDir, "tidy-manifest.json")
	manifestSHA, _ := localfs.HashFile(manifestPath)
	files := make([]asset.AssetFile, 0, len(m.Artifacts)+1)
	for _, a := range m.Artifacts {
		files = append(files, asset.AssetFile{
			RelPath:       a.RelPath,
			FileRole:      asset.FileRole(a.Role),
			SizeBytes:     a.SizeBytes,
			SHA256:        a.SHA256,
			PCMSHA256:     a.PCMSHA256,
			StreamInfoMD5: a.StreamInfoMD5,
			DiscNumber:    a.DiscNumber,
			TrackNumber:   a.TrackNumber,
			TrackTitle:    a.TrackTitle,
		})
	}
	if st, serr := os.Stat(manifestPath); serr == nil && manifestSHA != "" {
		files = append(files, asset.AssetFile{
			RelPath:   "tidy-manifest.json",
			FileRole:  asset.FileRoleManifest,
			SizeBytes: st.Size(),
			SHA256:    manifestSHA,
		})
	}
	physJSON, _ := marshalDirPhysicalIdentity(targetAlbumDir)
	_, err = assetSvc.RegisterCopy(ctx, RegisterCopyRequest{
		IdempotencyKey:   tidy.IdempotencyKeyFor(requestHash, albumIdx, "register_asset"),
		CollectionItemID: itemID,
		Provenance:       asset.ProvenanceTidyArchive,
		AlbumFingerprint: m.AlbumFingerprint,
		CoverRelPath:     m.CoverRelPath,
		RootID:           m.ArchiveRootID,
		RelDir:           m.TargetRelDir,
		Role:             asset.RolePrimary,
		ManifestSHA256:   manifestSHA,
		VerifyStatus:     asset.VerifyVerified,
		VerifyDetail:     "verified by tidy 5 hard gates",
		PhysicalIdentity: physJSON,
		Files:            files,
		VerifyLogDetail:  map[string]any{"source": "tidy_apply", "request_hash": requestHash},
	})
	if err != nil {
		return err
	}
	if m.CollectionIntent.Repertoire == string(gallery.RepertoireClassical) && releaseID != "" {
		gStore := storage.NewGalleryStore(db)
		if _, rerr := gStore.SetReleaseRepertoire(ctx, releaseID, string(gallery.RepertoireClassical)); rerr != nil {
			return rerr
		}
	}
	return nil
}

func runTidyResume(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy resume", stderr)
	var dataDir, walPath, dbPath, processedIdx string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fs.StringVar(&walPath, "wal", "", "two-phase WAL JSONL file to resume")
	fs.StringVar(&dbPath, "db", "", "optional SQLite ledger database to complete pending registrations")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path (defaults to <data-dir>/state/processed-fingerprints.jsonl)")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
	}
	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "", ExitUsage)
	}
	dbPath = resolvedDB
	processedFromDataDir := false
	if strings.TrimSpace(processedIdx) == "" && hasDataDir {
		processedIdx = layout.ProcessedIndex
		processedFromDataDir = true
	}
	if strings.TrimSpace(walPath) == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--wal is required", "", ExitUsage)
	}
	f, err := os.Open(walPath)
	if err != nil {
		return writeCLIError(stderr, asJSON, "WAL_OPEN_FAILED", err.Error(), "", ExitRuntime)
	}
	defer f.Close()

	type albumWAL struct {
		commit     tidy.WALEntry
		ledgerDone bool
		stageDir   string
	}
	states := map[string]*albumWAL{}
	var ordered []*albumWAL
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var e tidy.WALEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil || e.RequestHash == "" || e.AlbumIndex < 0 {
			return writeCLIError(stderr, asJSON, "WAL_INVALID", "日志记录不完整，停止自动恢复", "请核对日志后重试", ExitValidation)
		}
		key := fmt.Sprintf("%s:%d", e.RequestHash, e.AlbumIndex)
		st := states[key]
		if st == nil {
			st = &albumWAL{}
			states[key] = st
			ordered = append(ordered, st)
		}
		if e.StageDir != "" {
			st.stageDir = e.StageDir
		}
		switch e.Step {
		case "atomic_commit":
			st.commit = e
		case "ledger_and_asset":
			if e.Phase == "done" {
				st.ledgerDone = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		return writeCLIError(stderr, asJSON, "WAL_READ_FAILED", err.Error(), "", ExitRuntime)
	}
	recorded, err := loadProcessedFingerprints(processedIdx)
	if err != nil {
		return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_READ_FAILED", err.Error(), "", ExitRuntime)
	}
	ctx := context.Background()
	resumed := 0
	for _, st := range ordered {
		ev := st.commit
		if ev.Phase != "intent" && ev.Phase != "done" {
			// A path in a journal alone is not sufficient evidence to delete a directory.
			if st.stageDir != "" {
				if _, err := os.Lstat(st.stageDir); !errors.Is(err, os.ErrNotExist) {
					return writeCLIError(stderr, asJSON, "STAGE_REVIEW_REQUIRED", "检测到未完成的暂存目录，已保留供人工核对", st.stageDir, ExitNeedsReview)
				}
			}
			continue
		}
		needIndex := strings.TrimSpace(processedIdx) != "" && !recorded[ev.AlbumFingerprint]
		if st.ledgerDone && !needIndex {
			continue
		}
		m, err := verifyPublishedAlbum(ev)
		if err != nil {
			return writeCLIError(stderr, asJSON, "RESUME_VERIFY_FAILED", err.Error(), "请核实归档目录和日志，未对本张专辑补记入账", ExitNeedsReview)
		}
		if ev.Phase == "intent" {
			if err := localfs.SyncDir(filepath.Dir(ev.TargetDir)); err != nil {
				return writeCLIError(stderr, asJSON, "ARCHIVE_SYNC_FAILED", err.Error(), "", ExitRuntime)
			}
			ev.Phase = "done"
			ev.Timestamp = ""
			if err := appendWAL(walPath, ev); err != nil {
				return writeCLIError(stderr, asJSON, "WAL_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
		}
		if !st.ledgerDone && (m.CollectionIntent.Claim || m.CollectionIntent.AttachItemID != "") {
			if strings.TrimSpace(dbPath) == "" {
				return writeCLIError(stderr, asJSON, "DB_REQUIRED_FOR_INTENT", "恢复入账需要 --db", "", ExitUsage)
			}
			if err := applyTidyLedgerAndAsset(ctx, dbPath, ev.RequestHash, ev.AlbumIndex, ev.TargetDir, m); err != nil {
				return writeCLIError(stderr, asJSON, "RESUME_LEDGER_FAILED", err.Error(), "", ExitRuntime)
			}
			if err := appendWAL(walPath, tidy.WALEntry{RequestHash: ev.RequestHash, AlbumIndex: ev.AlbumIndex, Step: "ledger_and_asset", Phase: "done"}); err != nil {
				return writeCLIError(stderr, asJSON, "WAL_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
			resumed++
		}
		if needIndex && !recorded[m.AlbumFingerprint] {
			if processedFromDataDir {
				if err := os.MkdirAll(filepath.Dir(processedIdx), 0o755); err != nil {
					return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_DIR_CREATE_FAILED", err.Error(), "", ExitRuntime)
				}
			}
			archiveRootDir := ""
			if ev.TargetDir != "" && m.TargetRelDir != "" {
				relOS := filepath.Clean(filepath.FromSlash(m.TargetRelDir))
				suffix := string(filepath.Separator) + relOS
				cleanTarget := filepath.Clean(ev.TargetDir)
				if strings.HasSuffix(cleanTarget, suffix) {
					archiveRootDir = strings.TrimSuffix(cleanTarget, suffix)
				}
			}
			if err := appendProcessedFingerprint(processedIdx, tidy.ProcessedRecord{
				AlbumFingerprint: m.AlbumFingerprint,
				RequestHash:      ev.RequestHash,
				ArchiveRootID:    m.ArchiveRootID,
				ArchiveRootDir:   archiveRootDir,
				TargetRelDir:     m.TargetRelDir,
				LedgerCompleted:  st.ledgerDone || ((m.CollectionIntent.Claim || m.CollectionIntent.AttachItemID != "") && strings.TrimSpace(dbPath) != ""),
				CollectionIntent: m.CollectionIntent,
				CompletedAt:      time.Now().UTC().Format(time.RFC3339),
			}); err != nil {
				return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
			recorded[m.AlbumFingerprint] = true
		}
	}
	if asJSON {
		_ = writeJSON(stdout, map[string]any{"status": "resumed", "resumed_albums": resumed, "cleaned_staging_dirs": 0})
		return ExitOK
	}
	fmt.Fprintf(stdout, "恢复完成，补写账本/资产 %d 张专辑。\n", resumed)
	return ExitOK
}

// verifyExistingArchivedAlbum validates an already-archived target directory
// (manifest identity + every artifact's size and SHA-256) before register-only
// ledger/asset registration.
func verifyExistingArchivedAlbum(targetDir, archiveRootID, targetRelDir, albumFingerprint string) (tidy.TidyManifest, error) {
	var m tidy.TidyManifest
	if targetDir == "" || targetRelDir == "" || archiveRootID == "" || albumFingerprint == "" {
		return m, errors.New("incomplete archived album identity")
	}
	data, err := os.ReadFile(filepath.Join(targetDir, "tidy-manifest.json"))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.SchemaVersion != tidy.ManifestSchemaVersion ||
		m.ArchiveRootID != archiveRootID || m.TargetRelDir != targetRelDir ||
		m.AlbumFingerprint != albumFingerprint {
		return m, errors.New("archived manifest does not match target identity")
	}
	if err := verifyManifestArtifactsOnDisk(targetDir, m); err != nil {
		return m, err
	}
	return m, nil
}

// A rename may have finished even when its completion event was never flushed.
// Reconcile the publication with the original intent before any ledger write.
func verifyPublishedAlbum(ev tidy.WALEntry) (tidy.TidyManifest, error) {
	var m tidy.TidyManifest
	if ev.TargetDir == "" || ev.TargetRelDir == "" || ev.ArchiveRootID == "" {
		return m, errors.New("incomplete publication identity")
	}
	data, err := os.ReadFile(filepath.Join(ev.TargetDir, "tidy-manifest.json"))
	if err != nil {
		return m, err
	}
	if ev.ManifestSHA256 != "" && ev.ManifestSHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return m, errors.New("published manifest changed")
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.SchemaVersion != tidy.ManifestSchemaVersion || m.RequestHash != ev.RequestHash ||
		m.ArchiveRootID != ev.ArchiveRootID || m.TargetRelDir != ev.TargetRelDir ||
		m.AlbumFingerprint == "" || m.AlbumFingerprint != ev.AlbumFingerprint || m.CollectionIntent != ev.CollectionIntent {
		return m, errors.New("manifest does not match publication intent")
	}
	if err := verifyManifestArtifactsOnDisk(ev.TargetDir, m); err != nil {
		return m, err
	}
	return m, nil
}

func verifyManifestArtifactsOnDisk(targetDir string, m tidy.TidyManifest) error {
	files, err := scanAssetDirectoryReadOnly(targetDir)
	if err != nil {
		return err
	}
	byPath := make(map[string]asset.AssetFile, len(files))
	for _, f := range files {
		byPath[f.RelPath] = f
	}
	audio := false
	for _, a := range m.Artifacts {
		f, ok := byPath[a.RelPath]
		if !ok || a.SizeBytes != f.SizeBytes || !strings.EqualFold(a.SHA256, f.SHA256) {
			return fmt.Errorf("missing or changed artifact: %s", a.RelPath)
		}
		delete(byPath, a.RelPath)
		if a.Role == "audio" && f.FileRole == asset.FileRoleAudio {
			audio = true
		}
	}
	if !audio {
		return errors.New("manifest contains no verified audio")
	}
	return nil
}
