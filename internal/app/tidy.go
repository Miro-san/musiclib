package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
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

func loadProcessedFingerprints(path string) (map[string]bool, error) {
	out := map[string]bool{}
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
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec tidy.ProcessedRecord
		if err := json.Unmarshal([]byte(line), &rec); err == nil && rec.AlbumFingerprint != "" {
			out[rec.AlbumFingerprint] = true
		}
	}
	return out, sc.Err()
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
	return localfs.AppendLineSynced(walPath, b)
}

func runTidyPlan(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy plan", stderr)
	var dir, rootID, archiveRoot, archiveRootID, stagingRoot, processedIdx, lookupCacheDir, outPath string
	var year int
	var yearUnknown, acceptLookup, doLookup, claim, asJSON, skipQuality bool
	var albumArtist, albumTitle, orphanPolicy, allowWarnCSV, kind, attachItem, reason, decidedBy string

	fs.StringVar(&dir, "dir", "", "source album or inbox directory (read-only)")
	fs.StringVar(&rootID, "root-id", "inbox", "logical source root identifier")
	fs.StringVar(&archiveRoot, "archive-root", "", "existing target archive root directory (never auto-created)")
	fs.StringVar(&archiveRootID, "archive-root-id", "library", "logical target archive root identifier")
	fs.StringVar(&stagingRoot, "staging-root", "", "optional staging root (must be same volume and disjoint from archive-root)")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path")
	fs.BoolVar(&doLookup, "lookup", false, "query Apple Music/iTunes read-only (fails closed if offline)")
	fs.StringVar(&lookupCacheDir, "lookup-cache-dir", "", "standalone lookup cache directory")
	fs.IntVar(&year, "year", 0, "explicit release year override")
	fs.BoolVar(&yearUnknown, "year-unknown", false, "explicitly omit unknown year from directory name")
	fs.StringVar(&albumArtist, "album-artist", "", "explicit album artist override")
	fs.StringVar(&albumTitle, "album", "", "explicit album title override")
	fs.BoolVar(&acceptLookup, "accept-lookup", false, "apply unique Apple lookup suggestions to missing fields")
	fs.StringVar(&orphanPolicy, "orphan-policy", "", "how to handle orphan .lrc/unknown files: booklet|skip")
	fs.StringVar(&allowWarnCSV, "allow-warn", "", "comma-separated warning rule IDs explicitly exempted (e.g. H-108)")
	fs.BoolVar(&claim, "claim", false, "explicitly create new CollectionItem on apply (K1)")
	fs.StringVar(&kind, "kind", "", "collection item kind when --claim is set: physical|digital")
	fs.StringVar(&attachItem, "attach-item", "", "attach cleaned digital copy to an existing collection_item ID (K2)")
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
		sources = append(sources, tidy.AlbumSource{
			AbsDir: absDirByRel[rel],
			Input:  albumInputs[i],
			Report: repByRel[rel],
		})
	}

	processed, err := loadProcessedFingerprints(processedIdx)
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
			OrphanPolicy: orphanPolicy,
			AllowWarn:    allowWarn,
		},
		CollectionIntent: tidy.CollectionIntent{
			Claim:        claim,
			Kind:         kind,
			AttachItemID: strings.TrimSpace(attachItem),
			Reason:       strings.TrimSpace(reason),
			DecidedBy:    strings.TrimSpace(decidedBy),
		},
		ProcessedSet: processed,
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return writeCLIError(stderr, asJSON, "PLAN_BUILD_FAILED", err.Error(), "", ExitRuntime)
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

	if asJSON {
		_ = writeJSON(stdout, plan)
	} else {
		fmt.Fprint(stdout, RenderTidyPlanSummary(plan))
	}
	if plan.Status == tidy.PlanStatusBlocked {
		return ExitNeedsReview
	}
	return ExitOK
}

func runTidyApply(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy apply", stderr)
	var planPath, confirmHash, stagingRoot, dbPath, walPath, processedIdx string
	var approve, reject, cancel, asJSON bool
	fs.StringVar(&planPath, "plan", "", "tidy_plan/v1 JSON file")
	fs.BoolVar(&approve, "approve", false, "execute the approved plan (requires --confirm-hash)")
	fs.StringVar(&confirmHash, "confirm-hash", "", "request_hash reviewed by owner")
	fs.BoolVar(&reject, "reject", false, "reject the plan (zero writes)")
	fs.BoolVar(&cancel, "cancel", false, "cancel the plan (zero writes)")
	fs.StringVar(&stagingRoot, "staging-root", "", "staging directory override (same volume as archive-root)")
	fs.StringVar(&dbPath, "db", "", "optional SQLite ledger database for claim/asset registration")
	fs.StringVar(&walPath, "wal", "", "optional two-phase WAL JSONL path")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path")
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
		if asJSON {
			_ = writeJSON(stdout, map[string]any{"status": "dry_run", "plan": plan})
			return ExitOK
		}
		fmt.Fprint(stdout, RenderTidyPlanSummary(plan))
		fmt.Fprintln(stdout, "（当前为 dry-run 预览，未执行任何写入）")
		return ExitOK
	}

	if strings.TrimSpace(confirmHash) == "" || !strings.EqualFold(strings.TrimSpace(confirmHash), plan.RequestHash) {
		return writeCLIError(stderr, asJSON, "CONFIRM_HASH_MISMATCH",
			"缺少或未匹配 --confirm-hash，拒绝执行",
			"请核对提案 request_hash 后重试", ExitNeedsReview)
	}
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

	effStage := strings.TrimSpace(stagingRoot)
	if effStage == "" {
		effStage = plan.StagingRootDir
	}
	if effStage == "" {
		return writeCLIError(stderr, asJSON, "STAGING_ROOT_REQUIRED",
			"执行写入必须指定 --staging-root（须与归档根同一卷且位于归档根之外）", "", ExitUsage)
	}
	if err := localfs.CheckSameVolumeAndDisjoint(effStage, plan.ArchiveRootDir); err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_STAGING_ROOT", err.Error(), "", ExitValidation)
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
	curTools := ffmpeg.Preflight(ctx, prober.Binary(), runner.Binary())
	for k, wantV := range plan.ToolVersions {
		if curTools[k] != wantV {
			return writeCLIError(stderr, asJSON, "TOOL_VERSION_CHANGED",
				fmt.Sprintf("工具 %s 版本发生变化（提案 %s，当前 %s），请重新生成提案", k, wantV, curTools[k]), "", ExitValidation)
		}
	}

	// Pre-flight check: verify every source file exists, is not a symlink, matches SHA-256,
	// and target album directory does not already exist.
	var targetChecks []string
	for _, ap := range plan.Albums {
		if ap.Status != tidy.AlbumStatusReady {
			continue
		}
		targetChecks = append(targetChecks, ap.TargetAlbumRelDir)
		for _, tr := range ap.Tracks {
			p := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(tr.SourceRelPath))
			li, lerr := os.Lstat(p)
			if lerr != nil || li.Mode()&os.ModeSymlink != 0 || !li.Mode().IsRegular() {
				return writeCLIError(stderr, asJSON, "SOURCE_VERIFY_FAILED",
					fmt.Sprintf("源文件异常或为符号链接: %s", p), "", ExitValidation)
			}
			h, herr := localfs.HashFile(p)
			if herr != nil || !strings.EqualFold(h, tr.SourceSHA256) {
				return writeCLIError(stderr, asJSON, "SOURCE_HASH_MISMATCH",
					fmt.Sprintf("源文件 %s 内容已变化（提案 %s，实际 %s）", tr.SourceRelPath, tr.SourceSHA256, h), "", ExitValidation)
			}
		}
	}
	conflicts, err := localfs.CheckArchiveTargets(plan.ArchiveRootDir, targetChecks)
	if err != nil {
		return writeCLIError(stderr, asJSON, "ARCHIVE_CHECK_FAILED", err.Error(), "", ExitValidation)
	}
	if len(conflicts) > 0 {
		return writeCLIError(stderr, asJSON, "TARGET_EXISTS",
			"目标归档目录已存在，拒绝覆盖: "+strings.Join(conflicts, ", "), "", ExitValidation)
	}

	if strings.TrimSpace(walPath) == "" {
		short := strings.TrimPrefix(plan.RequestHash, "sha256:")
		if len(short) > 12 {
			short = short[:12]
		}
		walPath = filepath.Join(effStage, ".musiclib-wal-"+short+".jsonl")
	}

	var completedDirs []string
	for _, ap := range plan.Albums {
		if ap.Status != tidy.AlbumStatusReady {
			continue
		}
		targetAlbumDir := filepath.Join(plan.ArchiveRootDir, filepath.FromSlash(ap.TargetAlbumRelDir))
		stageAlbumDir, err := os.MkdirTemp(effStage, fmt.Sprintf(".stage-alb-%d-*", ap.Index))
		if err != nil {
			return writeCLIError(stderr, asJSON, "STAGE_CREATE_FAILED", err.Error(), "", ExitRuntime)
		}

		// Step 1: stage_and_clean
		_ = appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "intent",
			StageDir: stageAlbumDir, TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
		})
		srcSnaps, err := stageAndCleanAlbum(ctx, plan, ap, stageAlbumDir, prober, runner)
		if err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, asJSON, "STAGE_CLEAN_FAILED", err.Error(), "", ExitRuntime)
		}
		_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "stage_and_clean", Phase: "done", StageDir: stageAlbumDir})

		// Step 2: verify (5 hard gates + write tidy-manifest.json)
		_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "intent", StageDir: stageAlbumDir})
		artifacts, err := verifyStagedAlbum(ctx, plan, ap, stageAlbumDir, srcSnaps, prober, runner)
		if err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, asJSON, "VERIFY_FAILED", err.Error(), "未向归档库写入任何文件，暂存区已清理", ExitValidation)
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
			return writeCLIError(stderr, asJSON, "MANIFEST_ENCODE_FAILED", err.Error(), "", ExitRuntime)
		}
		if err := localfs.WriteFileAtomic(filepath.Join(stageAlbumDir, "tidy-manifest.json"), append(mb, '\n')); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, asJSON, "MANIFEST_WRITE_FAILED", err.Error(), "", ExitRuntime)
		}
		_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "verify", Phase: "done", StageDir: stageAlbumDir})

		// Step 3: atomic_commit (whole-album no-replace rename)
		parentDir := filepath.Dir(targetAlbumDir)
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, asJSON, "MKDIR_FAILED", err.Error(), "", ExitRuntime)
		}
		_ = appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "intent",
			StageDir: stageAlbumDir, TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
			CollectionIntent: plan.CollectionIntent, AlbumArtist: ap.AlbumArtist, AlbumTitle: ap.AlbumTitle,
			Year: ap.Year, YearUnknown: ap.YearUnknown,
		})
		if err := localfs.AtomicMoveNoReplace(stageAlbumDir, targetAlbumDir); err != nil {
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "failed", Detail: err.Error()})
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, asJSON, "ATOMIC_MOVE_FAILED", err.Error(), "目标已存在或平台不支持原子不覆盖移动", ExitValidation)
		}
		_ = localfs.SyncDir(parentDir)
		_ = appendWAL(walPath, tidy.WALEntry{
			RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "atomic_commit", Phase: "done",
			TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir,
			ArchiveRootID: plan.ArchiveRootID, AlbumFingerprint: ap.AlbumFingerprint,
			CollectionIntent: plan.CollectionIntent, AlbumArtist: ap.AlbumArtist, AlbumTitle: ap.AlbumTitle,
			Year: ap.Year, YearUnknown: ap.YearUnknown,
		})

		// Step 4: optional ledger & B2 asset registration
		if strings.TrimSpace(dbPath) != "" && (plan.CollectionIntent.Claim || plan.CollectionIntent.AttachItemID != "") {
			_ = appendWAL(walPath, tidy.WALEntry{
				RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "intent",
				TargetDir: targetAlbumDir, TargetRelDir: ap.TargetAlbumRelDir, ArchiveRootID: plan.ArchiveRootID,
			})
			if err := applyTidyLedgerAndAsset(ctx, dbPath, plan.RequestHash, ap.Index, targetAlbumDir, manifest); err != nil {
				_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "failed", Detail: err.Error()})
				return writeCLIError(stderr, asJSON, "LEDGER_REGISTER_FAILED", err.Error(),
					fmt.Sprintf("文件已原子落位；可执行 `musiclib tidy resume --wal %s --db %s` 幂等补写账本", walPath, dbPath), ExitRuntime)
			}
			_ = appendWAL(walPath, tidy.WALEntry{RequestHash: plan.RequestHash, AlbumIndex: ap.Index, Step: "ledger_and_asset", Phase: "done"})
		}

		// Step 5: processed fingerprint record (K9: never moves source files).
		if strings.TrimSpace(processedIdx) != "" {
			if err := appendProcessedFingerprint(processedIdx, tidy.ProcessedRecord{
				AlbumFingerprint: ap.AlbumFingerprint,
				RequestHash:      plan.RequestHash,
				SourceRootID:     ap.SourceRootID,
				SourceRelPath:    ap.SourceRelPath,
				ArchiveRootID:    plan.ArchiveRootID,
				TargetRelDir:     ap.TargetAlbumRelDir,
				CompletedAt:      time.Now().UTC().Format(time.RFC3339),
			}); err != nil {
				return writeCLIError(stderr, asJSON, "PROCESSED_INDEX_WRITE_FAILED", err.Error(), "", ExitRuntime)
			}
		}
		completedDirs = append(completedDirs, targetAlbumDir)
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
	for _, tr := range ap.Tracks {
		srcPath := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(tr.SourceRelPath))
		dstPath := filepath.Join(stageAlbumDir, filepath.FromSlash(tr.TargetRelPath))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return nil, err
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

		if _, _, err := localfs.CopyFileExclusive(srcPath, dstPath); err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(dstPath))
		if tr.StripFLACTrailing && ext == ".flac" {
			if err := tagger.StripFLACTrailingData(ctx, dstPath, tagger.Options{}); err != nil {
				return nil, err
			}
		}
		var normCover []byte
		if tr.ResizeEmbedCover {
			rawCov, _, cerr := rawmeta.ExtractFirstCover(dstPath)
			if cerr == nil {
				resized, changed, rerr := tagger.NormalizeEmbeddedCover(rawCov, plan.MaxEmbedCoverPx)
				if rerr != nil {
					return nil, rerr
				}
				if changed {
					normCover = resized
				}
			}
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
	}

	// External cover.jpg handling.
	switch ap.Cover.Action {
	case "copy_best":
		srcCov := filepath.Join(ap.SourceAbsDir, ap.Cover.SourceFileName)
		data, err := os.ReadFile(srcCov)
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
	case "extract_embedded":
		srcTrk := filepath.Join(ap.SourceAbsDir, filepath.FromSlash(ap.Cover.SourceTrackName))
		data, _, err := rawmeta.ExtractFirstCover(srcTrk)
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
		if _, _, err := localfs.CopyFileExclusive(srcP, dstP); err != nil {
			return nil, err
		}
	}
	return snaps, nil
}

func applyTidyLedgerAndAsset(ctx context.Context, dbPath, requestHash string, albumIdx int, targetAlbumDir string, m tidy.TidyManifest) error {
	db, err := openExistingLedgerDB(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	ledger := NewLedgerService(db)
	assetSvc := NewAssetService(db)

	var itemID string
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
	case m.CollectionIntent.AttachItemID != "":
		detail, err := ledger.GetItem(ctx, m.CollectionIntent.AttachItemID)
		if err != nil {
			return err
		}
		if detail.Item.Status == core.ItemRevoked {
			return core.ErrItemAlreadyRevoked
		}
		itemID = detail.Item.ID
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
		Files:            files,
		VerifyLogDetail:  map[string]any{"source": "tidy_apply", "request_hash": requestHash},
	})
	return err
}

func runTidyResume(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tidy resume", stderr)
	var walPath, dbPath, processedIdx string
	var asJSON bool
	fs.StringVar(&walPath, "wal", "", "two-phase WAL JSONL file to resume")
	fs.StringVar(&dbPath, "db", "", "optional SQLite ledger database to complete pending registrations")
	fs.StringVar(&processedIdx, "processed-index", "", "optional processed-fingerprints.jsonl path")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if isHelp, err := parseFlags(fs, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), "", ExitUsage)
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
		reqHash       string
		idx           int
		commitDone    bool
		ledgerDone    bool
		stageDir      string
		targetDir     string
		targetRelDir  string
		archiveRootID string
		fingerprint   string
	}
	states := map[string]*albumWAL{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e tidy.WALEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		key := fmt.Sprintf("%s:%d", e.RequestHash, e.AlbumIndex)
		st, ok := states[key]
		if !ok {
			st = &albumWAL{reqHash: e.RequestHash, idx: e.AlbumIndex}
			states[key] = st
		}
		if e.StageDir != "" {
			st.stageDir = e.StageDir
		}
		if e.TargetDir != "" {
			st.targetDir = e.TargetDir
		}
		if e.TargetRelDir != "" {
			st.targetRelDir = e.TargetRelDir
		}
		if e.ArchiveRootID != "" {
			st.archiveRootID = e.ArchiveRootID
		}
		if e.AlbumFingerprint != "" {
			st.fingerprint = e.AlbumFingerprint
		}
		if e.Step == "atomic_commit" && e.Phase == "done" {
			st.commitDone = true
		}
		if e.Step == "ledger_and_asset" && e.Phase == "done" {
			st.ledgerDone = true
		}
	}

	ctx := context.Background()
	resumed := 0
	cleaned := 0
	for _, st := range states {
		if st.commitDone && !st.ledgerDone && strings.TrimSpace(dbPath) != "" {
			mb, err := os.ReadFile(filepath.Join(st.targetDir, "tidy-manifest.json"))
			if err != nil {
				return writeCLIError(stderr, asJSON, "MANIFEST_READ_FAILED", err.Error(), "", ExitRuntime)
			}
			var m tidy.TidyManifest
			if err := json.Unmarshal(mb, &m); err != nil {
				return writeCLIError(stderr, asJSON, "MANIFEST_INVALID", err.Error(), "", ExitValidation)
			}
			if m.CollectionIntent.Claim || m.CollectionIntent.AttachItemID != "" {
				if err := applyTidyLedgerAndAsset(ctx, dbPath, st.reqHash, st.idx, st.targetDir, m); err != nil {
					return writeCLIError(stderr, asJSON, "RESUME_LEDGER_FAILED", err.Error(), "", ExitRuntime)
				}
				_ = appendWAL(walPath, tidy.WALEntry{RequestHash: st.reqHash, AlbumIndex: st.idx, Step: "ledger_and_asset", Phase: "done"})
				resumed++
			}
			if strings.TrimSpace(processedIdx) != "" {
				_ = appendProcessedFingerprint(processedIdx, tidy.ProcessedRecord{
					AlbumFingerprint: m.AlbumFingerprint,
					RequestHash:      st.reqHash,
					ArchiveRootID:    m.ArchiveRootID,
					TargetRelDir:     m.TargetRelDir,
					CompletedAt:      time.Now().UTC().Format(time.RFC3339),
				})
			}
		} else if !st.commitDone && st.stageDir != "" {
			if _, err := os.Stat(st.stageDir); err == nil {
				_ = os.RemoveAll(st.stageDir)
				cleaned++
			}
		}
	}

	if asJSON {
		_ = writeJSON(stdout, map[string]any{"status": "resumed", "resumed_albums": resumed, "cleaned_staging_dirs": cleaned})
		return ExitOK
	}
	fmt.Fprintf(stdout, "恢复完成: 补写账本/资产 %d 张专辑，清理未落位暂存目录 %d 个。\n", resumed, cleaned)
	return ExitOK
}
