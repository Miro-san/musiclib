package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/adapters/metaedit"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/hygiene"
	"github.com/Miro-san/musiclib/internal/storage"
)

// TidyOptions are the CLI flags for `musiclib tidy`.
// Note: --move-processed is intentionally absent in v1 to preserve K9 strictly
// (original source files are never moved, renamed or deleted).
type TidyOptions struct {
	Dir             string
	LibraryRoot     string
	StagingRoot     string
	DBPath          string
	StateDir        string
	RootID          string
	LibraryRootID   string
	Profile         string
	MaxCoverPx      int
	Lookup          bool
	LookupCacheDir  string
	Plan            bool
	StripPrivacy    bool
	Yes             bool
	ConfirmHash     string
	DefaultClaim    string // digital | pending (for non-interactive mode)
	ConfirmAppleAll bool   // non-interactive opt-in for unique Apple matches
	JSON            bool
	Verbose         bool
}

func parseTidyFlags(args []string, stderr io.Writer) (TidyOptions, error) {
	var o TidyOptions
	fs := flag.NewFlagSet("tidy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.Dir, "dir", "", "source inbox or album directory (read-only, K9)")
	fs.StringVar(&o.LibraryRoot, "library-root", "", "existing archive/library root directory (required)")
	fs.StringVar(&o.StagingRoot, "staging-root", "", "staging directory OUTSIDE library root on the SAME volume (required)")
	fs.StringVar(&o.DBPath, "db", "", "SQLite ledger database path (required for digital/rip/confirm writes)")
	fs.StringVar(&o.StateDir, "state-dir", "", "directory for WAL JSONL and processed-albums.json (defaults to <staging-root>/.state)")
	fs.StringVar(&o.RootID, "root-id", "inbox", "logical storage root ID for source paths")
	fs.StringVar(&o.LibraryRootID, "library-root-id", "library", "logical storage root ID for library paths")
	fs.StringVar(&o.Profile, "profile", "pop", "naming profile (v1: pop; classical reserved)")
	fs.IntVar(&o.MaxCoverPx, "max-cover-px", 800, "embedded cover resize ceiling in pixels")
	fs.BoolVar(&o.Lookup, "lookup", false, "query Apple Music/iTunes read-only (fails closed if offline)")
	fs.StringVar(&o.LookupCacheDir, "lookup-cache-dir", "", "standalone lookup cache directory")
	fs.BoolVar(&o.Plan, "plan", false, "dry-run read-only plan mode: print request_hash and plan without writing")
	fs.BoolVar(&o.StripPrivacy, "strip-privacy", false, "strip H-109 MP4 buyer-PII atoms (apID/ownr/purd/xid ) in staged copies")
	fs.BoolVar(&o.Yes, "yes", false, "non-interactive mode (requires --confirm-hash)")
	fs.StringVar(&o.ConfirmHash, "confirm-hash", "", "explicit request_hash approval required for --yes mode")
	fs.StringVar(&o.DefaultClaim, "claim", "", "default claim mode for --yes: digital | pending")
	fs.BoolVar(&o.ConfirmAppleAll, "confirm-apple", false, "accept unique unambiguous Apple matches for ConfirmRelease in --yes mode")
	fs.BoolVar(&o.JSON, "json", false, "emit structured JSON result")
	fs.BoolVar(&o.Verbose, "verbose", false, "include hashes, rule IDs and technical diagnostics")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 1 {
		return o, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if fs.NArg() == 1 {
		if strings.TrimSpace(o.Dir) != "" {
			return o, errors.New("specify either --dir or a positional directory, not both")
		}
		o.Dir = fs.Arg(0)
	}
	if strings.TrimSpace(o.Dir) == "" {
		return o, errors.New("source directory is required (--dir or positional argument)")
	}
	if strings.TrimSpace(o.LibraryRoot) == "" {
		return o, errors.New("--library-root is required")
	}
	if strings.TrimSpace(o.StagingRoot) == "" {
		return o, errors.New("--staging-root is required (must be outside --library-root on same volume)")
	}
	if strings.TrimSpace(o.Profile) == "" {
		o.Profile = "pop"
	}
	if strings.ToLower(strings.TrimSpace(o.Profile)) != "pop" {
		return o, fmt.Errorf("%w: %q", archive.ErrUnsupportedProfile, o.Profile)
	}
	if o.MaxCoverPx <= 0 {
		o.MaxCoverPx = 800
	}
	if strings.TrimSpace(o.StateDir) == "" {
		o.StateDir = filepath.Join(o.StagingRoot, ".state")
	}
	if o.Yes && !o.Plan && strings.TrimSpace(o.ConfirmHash) == "" {
		return o, errors.New("non-interactive --yes mode requires --confirm-hash {hash}")
	}
	return o, nil
}

type tidyAlbumContext struct {
	albumIdx      int
	sourceDir     string
	albumInput    hygiene.AlbumInput
	albumReport   hygiene.AlbumReport
	query         lookup.Query
	layout        archive.TidyAlbumLayout
	bestCover     string
	droppedCovers []string
	coverAction   string // "copy_best" | "extract_embedded" | "none"
	hasTrailing   bool
	trailingBPS   int
	needResize    bool
	artistName    string
	albumTitle    string
	year          string
	claimStatus   string
	ripOfItemID   string
	confirmApple  bool
	stripPrivacy  bool
	appleEligible bool
	approvedWarns []string
	fileHashes    map[string]string
	skip          bool
	skipReason    string
	sourceTracks  map[string]hygiene.TrackInput
	origTags      map[string]map[string]string
	origAtoms     map[string][]string
}

// RunTidy executes `musiclib tidy` end-to-end:
//  1. Resume check (auto-reconciles interrupted jobs in staging/state);
//  2. Read-only scan + doctor hygiene + optional Apple lookup (fails closed if offline);
//  3. Interactive Chinese preview card (zero hashes / zero UUIDs by default, press p for tree,
//     optional P1-1 bulk Apple release confirmation, batch claim choice);
//  4. Stage copies ONLY (never modifies source files, K9) with format-native tools;
//  5. Five-gate Verify (PCM hash, FLAC STREAMINFO MD5 + flac -t, zero lost tags/atoms,
//     re-run doctor on staged copy allowing only approved warnings, SHA-256 manifest);
//  6. Atomic non-replacing whole-album directory publish (RENAME_NOREPLACE / RENAME_EXCL);
//  7. Idempotent LedgerService writes with two-phase WAL JSONL and processed fingerprint save.
func RunTidy(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	stdout = nonNil(stdout)
	stderr = nonNil(stderr)
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	opts, err := parseTidyFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return writeCLIError(stderr, false, "USAGE_ERROR", err.Error(),
			"用法: musiclib tidy [--dir <目录>] --library-root <曲库根> --staging-root <曲库外同卷暂存根> [--db <账本>] [--lookup] [<目录>]", ExitUsage)
	}

	// Validate staging isolation and same-volume requirement BEFORE doing any work.
	if err := localfs.ValidateStagingRoot(opts.LibraryRoot, opts.StagingRoot); err != nil {
		code := "STAGING_INVALID"
		exit := ExitValidation
		switch {
		case errors.Is(err, localfs.ErrArchiveRootMissing):
			code = "LIBRARY_ROOT_MISSING"
		case errors.Is(err, localfs.ErrStagingInsideLibrary):
			code = "STAGING_INSIDE_LIBRARY"
		case errors.Is(err, localfs.ErrStagingCrossDevice):
			code = "STAGING_CROSS_DEVICE"
		}
		return writeCLIError(stderr, opts.JSON, code, err.Error(), "请将 --staging-root 设在 --library-root 之外且位于同一磁盘/卷", exit)
	}

	ctx := context.Background()
	prober, err := ffprobe.NewDefault()
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "FFPROBE_UNAVAILABLE", err.Error(), "请安装 ffmpeg/ffprobe", ExitRuntime)
	}
	ffRunner, err := ffmpeg.NewDefault()
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "FFMPEG_UNAVAILABLE", err.Error(), "请安装 ffmpeg", ExitRuntime)
	}
	flacBin, _ := exec.LookPath("flac")
	metaflacBin, _ := exec.LookPath("metaflac")
	atomicParsleyBin, _ := exec.LookPath("AtomicParsley")

	toolVersions := ffmpeg.Preflight(ctx, prober.Binary(), ffRunner.Binary())
	walPath := filepath.Join(opts.StateDir, "tidy-audit.jsonl")
	regPath := filepath.Join(opts.StateDir, "processed-albums.json")

	reg, err := loadProcessedRegistry(regPath)
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "STATE_READ_FAILED", err.Error(), "", ExitRuntime)
	}

	// Startup crash-recovery auto-resume (skip during read-only --plan dry-run).
	if !opts.Plan {
		if resumedMsgs, rerr := reconcileInterruptedJob(ctx, opts, walPath, regPath, &reg); rerr != nil {
			return writeCLIError(stderr, opts.JSON, "RESUME_FAILED", rerr.Error(),
				"检查暂存区与状态目录下的 WAL 日志后重试", ExitRuntime)
		} else if !opts.JSON {
			for _, m := range resumedMsgs {
				fmt.Fprintln(stdout, m)
			}
		}
	}

	// Scan source directory read-only (reuses doctor's scanner).
	docOpts := DoctorOptions{
		Dir:         opts.Dir,
		RootID:      opts.RootID,
		SkipDecode:  false,
		SkipQuality: false,
	}
	rootJunk, rootErrors, albumInputs, albumQueries, err := scanDoctorTarget(ctx, docOpts, prober, ffRunner)
	if err != nil {
		return writeCLIError(stderr, opts.JSON, "SCAN_FAILED", err.Error(), "", ExitRuntime)
	}

	// Optional Apple Music / iTunes lookup (fails closed if offline, DECISIONS #20).
	if opts.Lookup {
		lkClient, lerr := newLookupClient(opts.LookupCacheDir)
		if lerr != nil {
			return writeCLIError(stderr, opts.JSON, "LOOKUP_INIT_FAILED", lerr.Error(), "", ExitRuntime)
		}
		for i := range albumInputs {
			res, qerr := lkClient.LookupAlbum(ctx, albumQueries[i])
			if qerr != nil {
				if errors.Is(qerr, lookup.ErrOfflineOrUnavailable) {
					return writeCLIError(stderr, opts.JSON, "LOOKUP_OFFLINE",
						"外部查库不可用（网络离线或超时），已拦住不降级: "+qerr.Error(),
						"请检查网络连接后重试；仅做纯本地整理请去掉 --lookup", ExitRuntime)
				}
				return writeCLIError(stderr, opts.JSON, "LOOKUP_FAILED", qerr.Error(), "", ExitRuntime)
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

	hygCfg := hygiene.DefaultConfig()
	hygCfg.Profile = opts.Profile
	hygCfg.MaxEmbeddedCoverPx = opts.MaxCoverPx
	hygCfg.SanitizeFileName = archive.SanitizeFileName
	rep := hygiene.Evaluate(
		hygiene.LogicalRef{RootID: opts.RootID, RelPath: ""},
		rootJunk,
		rootErrors,
		albumInputs,
		hygCfg,
		toolVersions,
		time.Now().UTC().Format(time.RFC3339),
	)

	// Build per-album context: isolate red-light albums per album (do not block
	// healthy albums in the same batch) and skip already-processed unchanged fingerprints.
	isSingleAlbum := len(albumInputs) == 1 && filepath.Base(filepath.Clean(opts.Dir)) == albumInputs[0].AlbumRef.RelPath
	contexts := make([]tidyAlbumContext, 0, len(albumInputs))
	redLightAlbums := 0
	for i, alb := range albumInputs {
		srcDir := filepath.Join(opts.Dir, filepath.FromSlash(alb.AlbumRef.RelPath))
		if isSingleAlbum {
			srcDir = opts.Dir
		}
		fp := rep.Albums[i].AlbumFingerprint
		tc := tidyAlbumContext{
			albumIdx:     i,
			sourceDir:    srcDir,
			albumInput:   alb,
			albumReport:  rep.Albums[i],
			query:        albumQueries[i],
			fileHashes:   map[string]string{},
			sourceTracks: map[string]hygiene.TrackInput{},
			origTags:     map[string]map[string]string{},
			origAtoms:    map[string][]string{},
		}
		hasRedLight := false
		for _, f := range rep.Albums[i].Findings {
			if f.Severity == hygiene.SeverityError {
				hasRedLight = true
				break
			}
		}
		if hasRedLight {
			redLightAlbums++
			tc.skip = true
			tc.skipReason = "发现红灯问题（已隔离跳过，请先人工处理）"
		} else if prev, ok := reg.ByFingerprint[fp]; ok {
			tc.skip = true
			tc.skipReason = "已整理过（指纹完全一致，自动跳过）-> " + prev.DestRef.RelPath
		}

		// Determine source metadata defaults & original raw tags/atoms for Verify gate #3.
		dateCounts := map[string]int{}
		for _, tr := range alb.Tracks {
			srcKey := trackSourceKey(tr)
			tc.fileHashes[srcKey] = tr.SHA256
			tc.sourceTracks[srcKey] = tr
			if d := strings.TrimSpace(tr.Tags.Date); d != "" {
				dateCounts[core.ExtractYear(d)]++
			}
			full := filepath.Join(srcDir, filepath.FromSlash(srcKey))
			if len(tr.RawTags) > 0 {
				tc.origTags[srcKey] = tr.RawTags
			} else if pr, perr := prober.Probe(ctx, full); perr == nil {
				tc.origTags[srcKey] = pr.RawTags
			}
			if rm, rerr := rawmeta.ReadFile(full); rerr == nil {
				tc.origAtoms[srcKey] = rm.CustomAtoms
				if rm.BitsPerSample > tc.trailingBPS {
					tc.trailingBPS = rm.BitsPerSample
				}
			}
			if tr.FLACTrailingData != "" || tr.FLACLeadingTag != "" {
				tc.hasTrailing = true
			}
			for _, cov := range tr.EmbeddedCovers {
				if cov.Width > opts.MaxCoverPx || cov.Height > opts.MaxCoverPx || cov.Progressive {
					tc.needResize = true
				}
			}
		}

		tc.albumTitle = albumQueries[i].Album
		tc.artistName = albumQueries[i].Artist
		tc.year = topCountKey(dateCounts)

		// Cover decision (H-004 / H-005).
		if len(alb.Covers) > 0 {
			best := pickBestCoverFile(alb.Covers)
			tc.bestCover = best.FileName
			tc.coverAction = "copy_best"
			for _, c := range alb.Covers {
				if c.FileName != best.FileName {
					tc.droppedCovers = append(tc.droppedCovers, c.FileName)
				}
			}
			sort.Strings(tc.droppedCovers)
		} else if anyEmbeddedCover(alb.Tracks) {
			tc.coverAction = "extract_embedded"
		} else {
			tc.coverAction = "none"
		}

		// Unique unambiguous external match eligibility for P1-1 bulk release confirmation.
		if alb.Lookup != nil && alb.Lookup.Status == lookup.StatusUnique && alb.Lookup.TrackCount == len(alb.Tracks) {
			tc.appleEligible = true
		}
		// Collect warnings that the user acknowledges during preview.
		seenWarn := map[string]bool{}
		for _, f := range rep.Albums[i].Findings {
			if f.Severity == hygiene.SeverityWarn && !f.AutoFix {
				if !seenWarn[f.RuleID] {
					seenWarn[f.RuleID] = true
					tc.approvedWarns = append(tc.approvedWarns, f.RuleID)
				}
			}
		}
		sort.Strings(tc.approvedWarns)
		contexts = append(contexts, tc)
	}

	activeCount := 0
	for _, tc := range contexts {
		if !tc.skip {
			activeCount++
		}
	}
	if activeCount == 0 {
		if redLightAlbums > 0 {
			if !opts.JSON {
				fmt.Fprint(stdout, RenderDoctorReport(rep, opts.Verbose))
			}
			return writeCLIError(stderr, opts.JSON, "RED_LIGHT_BLOCKED",
				fmt.Sprintf("发现 %d 张专辑存在红灯问题，已阻断 tidy 整理", redLightAlbums),
				"请先处理红灯文件后重试", ExitValidation)
		}
		if !opts.JSON {
			fmt.Fprintln(stdout, "所有专辑均已整理过且内容未变化，无需重复处理。")
		}
		return ExitOK
	}

	// Interactive review card (or non-interactive --plan / --yes --confirm-hash check).
	reader := bufio.NewReader(stdin)
	abortEOF := func() int {
		fmt.Fprintln(stdout, "\n输入已结束，已安全取消，未做任何写入。")
		return ExitOK
	}
	if !opts.Yes && !opts.Plan {
		if !opts.JSON {
			fmt.Fprintln(stdout, "━━━ tidy 整理预览卡 ━━━━━━━━━━━━━━━━━━━━━━━━━━")
			fmt.Fprintf(stdout, "准备整理 %d 张专辑（跳过 %d 张已处理），原件全程只读：\n", activeCount, len(contexts)-activeCount)
		}
		for i := range contexts {
			tc := &contexts[i]
			if tc.skip {
				if !opts.JSON {
					fmt.Fprintf(stdout, "  · 跳过 %s（%s）\n", CleanText(tc.albumInput.AlbumRef.RelPath), tc.skipReason)
				}
				continue
			}
			// Show concise 1-line summary of auto-clean actions (H-010 / H-011).
			if !opts.JSON {
				var autoNotes []string
				for _, f := range tc.albumReport.Findings {
					if f.RuleID == hygiene.RuleFLACTrailingData {
						autoNotes = append(autoNotes, "清理非标准容器附加数据")
					}
					if f.RuleID == hygiene.RuleMetadataJunk {
						autoNotes = append(autoNotes, "清理平台/抓取垃圾标签（写入审计清单）")
					}
				}
				if len(autoNotes) > 0 {
					fmt.Fprintf(stdout, "  ↻ [%s] 将自动：%s\n", CleanText(tc.albumInput.AlbumRef.RelPath), strings.Join(autoNotes, "；"))
				}
			}
			// Prompt user only when album-level year or album_artist is missing (H-103).
			if tc.year == "" || tc.artistName == "" {
				sugArt, sugYear, pLabel := "", "", "Apple"
				if tc.albumInput.Lookup != nil && tc.albumInput.Lookup.Status == lookup.StatusUnique {
					pLabel = providerDisplayName(tc.albumInput.Lookup.Provider)
					sugArt = tc.albumInput.Lookup.ArtistName
					if tc.albumInput.Lookup.ReleaseYear > 0 {
						sugYear = strconv.Itoa(tc.albumInput.Lookup.ReleaseYear)
					}
				}
				if sugArt != "" || sugYear != "" {
					fmt.Fprintf(stdout, "\n  [%s] 缺专辑信息，建议值：专辑艺人=%s  年份=%s（来源：%s，待确认版次）\n",
						CleanText(tc.albumInput.AlbumRef.RelPath), orDash(sugArt), orDash(sugYear), pLabel)
					fmt.Fprint(stdout, "  → 采纳建议值？[回车=是 / s=留空跳过] ")
					ans, eof := readLineTrim(reader)
					if eof {
						return abortEOF()
					}
					if ans == "" || strings.EqualFold(ans, "y") {
						if tc.artistName == "" {
							tc.artistName = sugArt
						}
						if tc.year == "" {
							tc.year = sugYear
						}
					}
				} else {
					fmt.Fprintf(stdout, "\n  [%s] 缺专辑信息（无匹配结果），可手动补填：\n",
						CleanText(tc.albumInput.AlbumRef.RelPath))
					if tc.artistName == "" {
						fmt.Fprint(stdout, "  → 专辑艺人 [回车跳过] ")
						v, eof := readLineTrim(reader)
						if eof {
							return abortEOF()
						}
						if v != "" {
							tc.artistName = v
						}
					}
					if tc.year == "" {
						fmt.Fprint(stdout, "  → 发行年份 [回车留空] ")
						v, eof := readLineTrim(reader)
						if eof {
							return abortEOF()
						}
						if v != "" {
							tc.year = v
						}
					}
				}
			}
		}

		// Optional batch opt-in to strip H-109 buyer privacy PII atoms.
		var privacyIdxs []int
		for i, tc := range contexts {
			if tc.skip {
				continue
			}
			for _, f := range tc.albumReport.Findings {
				if f.RuleID == hygiene.RulePrivacyMetadata {
					privacyIdxs = append(privacyIdxs, i)
					break
				}
			}
		}
		if len(privacyIdxs) > 0 {
			fmt.Fprint(stdout, "\n检测到购买账号隐私标签（如 apID/ownr，未展示内容），是否在副本中一并清理？[回车=清理 / n=保留] ")
			ans, eof := readLineTrim(reader)
			if eof {
				return abortEOF()
			}
			if ans == "" || strings.EqualFold(ans, "y") {
				for _, idx := range privacyIdxs {
					contexts[idx].stripPrivacy = true
					contexts[idx].approvedWarns = removeString(contexts[idx].approvedWarns, hygiene.RulePrivacyMetadata)
				}
			}
		}

		// Batch claim option (zero UUIDs).
		fmt.Fprintln(stdout, "\n本批收藏归属：")
		fmt.Fprintln(stdout, "  [1] 独立数字购买（记入账本）")
		fmt.Fprintln(stdout, "  [2] 实体 CD / 黑胶抓轨（按名关联已有 CD，不增收藏件数）")
		fmt.Fprintln(stdout, "  [3] 仅整理，归属待定（适用于借阅、试听或稍后认领）")
		fmt.Fprint(stdout, "选择 [1/2/3，默认 3] ")
		choice, eof := readLineTrim(reader)
		if eof {
			return abortEOF()
		}
		claimMode := ClaimPending
		switch choice {
		case "1":
			claimMode = ClaimCollectedDigital
		case "2":
			claimMode = ClaimRipOf
		default:
			claimMode = ClaimPending
		}

		var ledgerSvc *LedgerService
		var ledgerDBClose func()
		if opts.DBPath != "" && (claimMode != ClaimPending) {
			svc, closeFn, serr := openTidyLedgerService(ctx, opts.DBPath)
			if serr != nil {
				return writeCLIError(stderr, opts.JSON, "DB_OPEN_FAILED", serr.Error(), "先用 musiclib init --db <库> 初始化账本", ExitRuntime)
			}
			ledgerSvc = svc
			ledgerDBClose = closeFn
		}
		defer func() {
			if ledgerDBClose != nil {
				ledgerDBClose()
			}
		}()

		for i := range contexts {
			tc := &contexts[i]
			if tc.skip {
				continue
			}
			tc.claimStatus = claimMode
			if claimMode == ClaimRipOf && ledgerSvc != nil {
				ripID, reof := promptMatchPhysicalCD(ctx, ledgerSvc, reader, stdout, tc)
				if reof {
					return abortEOF()
				}
				tc.ripOfItemID = ripID
				if tc.ripOfItemID == "" {
					tc.claimStatus = ClaimPending
				}
			}
		}

		// P1-1: optional bulk release confirmation ONLY for unique unambiguous matches.
		var eligibleIdxs []int
		providerSet := map[string]bool{}
		for i, tc := range contexts {
			if !tc.skip && tc.appleEligible && tc.claimStatus == ClaimCollectedDigital {
				eligibleIdxs = append(eligibleIdxs, i)
				p := "Apple"
				if tc.albumInput.Lookup != nil {
					p = providerDisplayName(tc.albumInput.Lookup.Provider)
				}
				providerSet[p] = true
			}
		}
		if len(eligibleIdxs) > 0 {
			var pNames []string
			for p := range providerSet {
				pNames = append(pNames, p)
			}
			sort.Strings(pNames)
			fmt.Fprintf(stdout, "\n版次确认（可选）：这 %d 张的版次信息采用 %s 的匹配结果作为确认依据？\n", len(eligibleIdxs), strings.Join(pNames, " / "))
			fmt.Fprint(stdout, "  [回车=确认 / n=先不确认] ")
			ans, eof := readLineTrim(reader)
			if eof {
				return abortEOF()
			}
			if ans == "" || strings.EqualFold(ans, "y") {
				for _, idx := range eligibleIdxs {
					contexts[idx].confirmApple = true
				}
			}
		}

		// Build layouts before final preview so 'p' can render the exact final tree.
		if err := buildAllTidyLayouts(opts.Profile, contexts); err != nil {
			return writeCLIError(stderr, opts.JSON, "LAYOUT_ERROR", err.Error(), "", ExitValidation)
		}

		// Final confirmation loop with 'p' directory tree preview.
		for {
			fmt.Fprintf(stdout, "\n确认开始整理 %d 张专辑？（整张专辑原子落位、五道无损验真）\n", activeCount)
			fmt.Fprint(stdout, "  [回车=开始 / p=预览最终目录树 / q=取消] ")
			ans, eof := readLineTrim(reader)
			if eof {
				return abortEOF()
			}
			if strings.EqualFold(ans, "p") {
				printFinalTreePreview(stdout, opts.LibraryRootID, contexts)
				continue
			}
			if strings.EqualFold(ans, "q") {
				fmt.Fprintln(stdout, "已取消，未做任何写入。")
				return ExitOK
			}
			if ans == "" || strings.EqualFold(ans, "y") {
				break
			}
		}
	} else {
		// Non-interactive mode (--plan or --yes): apply explicit flags.
		claimMode := ClaimPending
		if strings.EqualFold(opts.DefaultClaim, "digital") {
			claimMode = ClaimCollectedDigital
		}
		for i := range contexts {
			if contexts[i].skip {
				continue
			}
			contexts[i].claimStatus = claimMode
			if opts.ConfirmAppleAll && contexts[i].appleEligible && claimMode == ClaimCollectedDigital {
				contexts[i].confirmApple = true
			}
			if opts.StripPrivacy {
				contexts[i].stripPrivacy = true
				contexts[i].approvedWarns = removeString(contexts[i].approvedWarns, hygiene.RulePrivacyMetadata)
			}
		}
		if err := buildAllTidyLayouts(opts.Profile, contexts); err != nil {
			return writeCLIError(stderr, opts.JSON, "LAYOUT_ERROR", err.Error(), "", ExitValidation)
		}
	}

	// Build immutable job plan and compute request_hash binding config_hash + tool_versions.
	plan := buildTidyJobPlan(opts, hygCfg, toolVersions, contexts)
	if opts.Plan {
		if opts.JSON {
			b, err := json.MarshalIndent(plan, "", "  ")
			if err != nil {
				return writeCLIError(stderr, true, "JSON_ENCODE_ERROR", err.Error(), "", ExitRuntime)
			}
			_, _ = stdout.Write(append(b, '\n'))
		} else {
			fmt.Fprintln(stdout, "━━━ tidy 演练计划（只读，未写入任何文件或账本）━━━")
			fmt.Fprintf(stdout, "job_id: %s\nrequest_hash: %s\nconfig_hash: %s\n", plan.JobID, plan.RequestHash, plan.ConfigHash)
			for _, ap := range plan.Albums {
				fmt.Fprintf(stdout, "  · %s -> %s（%d 首，claim=%s）\n", CleanText(ap.SourceRef.RelPath), CleanText(ap.DestDirRel), ap.TrackCount, ap.ClaimStatus)
			}
			fmt.Fprintf(stdout, "若要非交互执行，请使用: --yes --confirm-hash %s\n", plan.RequestHash)
		}
		return ExitOK
	}
	if opts.Yes && opts.ConfirmHash != plan.RequestHash {
		return writeCLIError(stderr, opts.JSON, "CONFIRM_HASH_MISMATCH",
			"非交互模式 --confirm-hash 与当前计划不一致（拒绝执行）",
			fmt.Sprintf("请核对最新 request_hash: %s", plan.RequestHash), ExitNeedsReview)
	}

	// Open SQLite ledger service if any album requires ledger writes.
	needsDB := false
	for _, tc := range contexts {
		if !tc.skip && tc.claimStatus == ClaimCollectedDigital {
			needsDB = true
			break
		}
	}
	var ledgerSvc *LedgerService
	if needsDB && opts.DBPath != "" {
		svc, closeFn, serr := openTidyLedgerService(ctx, opts.DBPath)
		if serr != nil {
			return writeCLIError(stderr, opts.JSON, "DB_OPEN_FAILED", serr.Error(), "", ExitRuntime)
		}
		defer closeFn()
		ledgerSvc = svc
	}

	jobStageDir := filepath.Join(opts.StagingRoot, plan.JobID)
	if err := os.MkdirAll(jobStageDir, 0o700); err != nil {
		return writeCLIError(stderr, opts.JSON, "STAGE_MKDIR_FAILED", err.Error(), "", ExitRuntime)
	}
	planBytes, _ := json.MarshalIndent(plan, "", "  ")
	_ = writeFileAtomicReplace(filepath.Join(opts.StateDir, "last-plan.json"), append(planBytes, '\n'))

	// Execute each active album through the WAL state machine.
	planByIdx := make(map[int]TidyAlbumPlan, len(plan.Albums))
	for _, ap := range plan.Albums {
		planByIdx[ap.Index] = ap
	}
	type albumSummary struct {
		DestRel     string `json:"dest_rel"`
		ClaimStatus string `json:"claim_status"`
		Confirmed   bool   `json:"confirmed"`
	}
	var summaries []albumSummary
	for i := range contexts {
		tc := &contexts[i]
		if tc.skip {
			continue
		}
		ap := planByIdx[tc.albumIdx]
		stageAlbumDir := filepath.Join(jobStageDir, fmt.Sprintf("album-%03d", tc.albumIdx))
		destAlbumDir := filepath.Join(opts.LibraryRoot, filepath.FromSlash(tc.layout.AlbumDirRel))

		if err := appendWALEvent(walPath, TidyWALEvent{
			JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
			Step: "stage", Phase: "intent", State: TidyStateStaging,
			SourceRef: &ap.SourceRef, DestRef: &ap.DestRef,
		}); err != nil {
			return writeCLIError(stderr, opts.JSON, "WAL_WRITE_FAILED", err.Error(), "", ExitRuntime)
		}

		manifest, serr := stageAndVerifyAlbum(ctx, opts, plan, ap, tc, stageAlbumDir, prober, ffRunner, flacBin, metaflacBin, atomicParsleyBin)
		if serr != nil {
			_ = appendWALEvent(walPath, TidyWALEvent{
				JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
				Step: "stage", Phase: "failed", State: TidyStateFailed, Error: serr.Error(),
			})
			_ = os.RemoveAll(stageAlbumDir)
			return writeCLIError(stderr, opts.JSON, "STAGE_VERIFY_FAILED", serr.Error(), "原件未改动，暂存目录已清理", ExitValidation)
		}
		_ = appendWALEvent(walPath, TidyWALEvent{
			JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
			Step: "stage", Phase: "done", State: TidyStateVerified,
			Detail: fmt.Sprintf("files=%d cleaned_tags=%d", len(manifest.Files), len(manifest.CleanedTags)),
		})

		// FILE_COMMITTING: whole-album atomic non-replacing rename.
		_ = appendWALEvent(walPath, TidyWALEvent{
			JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
			Step: "rename_dir", Phase: "intent", State: TidyStateFileCommitting,
			SourceRef: &ap.SourceRef, DestRef: &ap.DestRef,
		})
		if perr := localfs.PublishAlbumDir(stageAlbumDir, destAlbumDir); perr != nil {
			_ = appendWALEvent(walPath, TidyWALEvent{
				JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
				Step: "rename_dir", Phase: "failed", State: TidyStateFailed, Error: perr.Error(),
			})
			return writeCLIError(stderr, opts.JSON, "ATOMIC_PUBLISH_FAILED", perr.Error(),
				"绝不覆盖已有目录或降级为逐文件搬运；请检查目标路径或文件系统支持", ExitValidation)
		}
		_ = appendWALEvent(walPath, TidyWALEvent{
			JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
			Step: "rename_dir", Phase: "done", State: TidyStateFileCommitted, DestRef: &ap.DestRef,
		})

		// LEDGER_COMMITTING: idempotent LedgerService writes (never re-publishes files).
		confirmed := false
		if tc.claimStatus == ClaimCollectedDigital && ledgerSvc != nil {
			_ = appendWALEvent(walPath, TidyWALEvent{
				JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
				Step: "ledger", Phase: "intent", State: TidyStateLedgerCommitting,
				IdempotencyKey: tidyIdemKey(plan.RequestHash, tc.albumIdx, "item"),
			})
			conf, lerr := commitTidyAlbumToLedger(ctx, ledgerSvc, plan.RequestHash, ap)
			if lerr != nil {
				_ = appendWALEvent(walPath, TidyWALEvent{
					JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
					Step: "ledger", Phase: "failed", State: TidyStateFailed, Error: lerr.Error(),
				})
				return writeCLIError(stderr, opts.JSON, "LEDGER_COMMIT_FAILED", lerr.Error(),
					"文件已安全落位，修复数据库问题后重跑可用固定幂等键补写账本", ExitRuntime)
			}
			confirmed = conf
		}

		// Record COMPLETED fingerprint in processed-albums.json (K9: never moves source).
		reg.ByFingerprint[ap.AlbumFingerprint] = ProcessedRecord{
			AlbumFingerprint: ap.AlbumFingerprint,
			SourceRef:        ap.SourceRef,
			DestRef:          ap.DestRef,
			JobID:            plan.JobID,
			ClaimStatus:      tc.claimStatus,
			CompletedAt:      time.Now().UTC().Format(time.RFC3339),
		}
		if serr := saveProcessedRegistry(regPath, reg); serr != nil {
			return writeCLIError(stderr, opts.JSON, "STATE_WRITE_FAILED", serr.Error(), "", ExitRuntime)
		}
		_ = appendWALEvent(walPath, TidyWALEvent{
			JobID: plan.JobID, RequestHash: plan.RequestHash, AlbumIdx: tc.albumIdx,
			Step: "complete", Phase: "done", State: TidyStateCompleted, DestRef: &ap.DestRef,
		})
		summaries = append(summaries, albumSummary{DestRel: tc.layout.AlbumDirRel, ClaimStatus: tc.claimStatus, Confirmed: confirmed})
	}
	_ = os.Remove(jobStageDir)

	if opts.JSON {
		out := struct {
			JobID       string         `json:"job_id"`
			RequestHash string         `json:"request_hash"`
			Albums      []albumSummary `json:"albums"`
		}{JobID: plan.JobID, RequestHash: plan.RequestHash, Albums: summaries}
		b, _ := json.MarshalIndent(out, "", "  ")
		_, _ = stdout.Write(append(b, '\n'))
		return ExitOK
	}

	fmt.Fprintln(stdout, "\n━━━ 整理完成 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	for _, s := range summaries {
		label := "已整理（归属待定）"
		switch s.ClaimStatus {
		case ClaimCollectedDigital:
			if s.Confirmed {
				label = "已入库（数字收藏，已采纳 Apple 确认版次）"
			} else {
				label = "已入库（数字收藏，版次待确认）"
			}
		case ClaimRipOf:
			label = "已整理（已关联实体 CD 抓轨）"
		}
		fmt.Fprintf(stdout, "  ✓ %s  — %s\n", CleanText(s.DestRel), label)
	}
	fmt.Fprintf(stdout, "已完成 %d 张专辑的整理与五道无损验真（原件全程只读未动）。\n", len(summaries))
	return ExitOK
}

func stageAndVerifyAlbum(
	ctx context.Context,
	opts TidyOptions,
	plan TidyJobPlan,
	ap TidyAlbumPlan,
	tc *tidyAlbumContext,
	stageAlbumDir string,
	prober *ffprobe.Prober,
	ffRunner *ffmpeg.Runner,
	flacBin, metaflacBin, atomicParsleyBin string,
) (TidyManifest, error) {
	if err := os.MkdirAll(stageAlbumDir, 0o755); err != nil {
		return TidyManifest{}, err
	}

	// Build a clean root prefix relative to album dir so stageAlbumDir represents the album folder.
	albumRootPrefix := tc.layout.AlbumDirRel + "/"
	stageDest := func(destRel string) string {
		rel := strings.TrimPrefix(destRel, albumRootPrefix)
		return filepath.Join(stageAlbumDir, filepath.FromSlash(rel))
	}

	// Precompute album-level disc total if contiguous.
	maxDisc := 1
	for _, tr := range tc.albumInput.Tracks {
		if tr.RawDiscNum > maxDisc {
			maxDisc = tr.RawDiscNum
		}
	}

	// Prepare optional resized embedded cover once per album.
	resizedCoverPath := ""
	if tc.needResize {
		var covSrc string
		if tc.bestCover != "" {
			covSrc = filepath.Join(tc.sourceDir, tc.bestCover)
		} else if len(tc.albumInput.Tracks) > 0 {
			covSrc = filepath.Join(tc.sourceDir, tc.albumInput.Tracks[0].FileName)
		}
		if covSrc != "" {
			tmpCov := filepath.Join(stageAlbumDir, ".embed-cover-800.jpg")
			if err := metaedit.ResizeCoverBaselineJPEG(ctx, ffRunner.Binary(), covSrc, tmpCov, opts.MaxCoverPx); err == nil {
				resizedCoverPath = tmpCov
				defer os.Remove(tmpCov)
			}
		}
	}

	var manifestFiles []TidyManifestFile
	var cleanedTags []TidyCleanedTag
	for _, fp := range tc.layout.Files {
		dst := stageDest(fp.DestRel)
		switch fp.Kind {
		case "cover":
			switch tc.coverAction {
			case "copy_best":
				src := filepath.Join(tc.sourceDir, tc.bestCover)
				if err := metaedit.CopyFileExclusive(src, dst); err != nil {
					return TidyManifest{}, err
				}
			case "extract_embedded":
				for _, tr := range tc.albumInput.Tracks {
					if len(tr.EmbeddedCovers) > 0 {
						src := filepath.Join(tc.sourceDir, filepath.FromSlash(trackSourceKey(tr)))
						if err := metaedit.ExtractCoverToJPEG(ctx, ffRunner.Binary(), src, dst); err != nil {
							return TidyManifest{}, err
						}
						break
					}
				}
			}
		case "lrc", "booklet":
			src := filepath.Join(tc.sourceDir, filepath.FromSlash(fp.SourceName))
			if err := metaedit.CopyFileExclusive(src, dst); err != nil {
				return TidyManifest{}, err
			}
		case "audio":
			src := filepath.Join(tc.sourceDir, filepath.FromSlash(fp.SourceName))
			tr := tc.sourceTracks[fp.SourceName]
			ext := strings.ToLower(tr.Ext)

			// Gate 1 & 2 pre-values from untouched source.
			pcmBefore, err := ffRunner.PCMHash(ctx, src)
			if err != nil {
				return TidyManifest{}, fmt.Errorf("verify pcm before %s: %w", fp.SourceName, err)
			}
			rmBefore, _ := rawmeta.ReadFile(src)

			// Compute planned Tier-2 metadata junk deletions (H-011) deterministically.
			origRaw := tc.origTags[fp.SourceName]
			junkMatches := hygiene.ClassifyJunkTags(origRaw)
			var plannedDeleteKeys []string
			plannedDelLower := map[string]bool{}
			for _, jm := range junkMatches {
				lk := strings.ToLower(strings.TrimSpace(jm.RawKey))
				if lk == "" || plannedDelLower[lk] {
					continue
				}
				plannedDelLower[lk] = true
				plannedDeleteKeys = append(plannedDeleteKeys, jm.RawKey)
				cleanedTags = append(cleanedTags, TidyCleanedTag{
					File:          fp.SourceName,
					Key:           jm.RawKey,
					Category:      jm.Category,
					OriginalValue: origRaw[jm.RawKey],
				})
			}

			// Clean non-standard FLAC leading/trailing container data (H-010) + H-011 junk tags together.
			cleanedContainer := false
			if ext == ".flac" && (tr.FLACLeadingTag != "" || tr.FLACTrailingData != "") && flacBin != "" && metaflacBin != "" {
				bps := metaedit.ParseBitsOrDefault(rmBefore.BitsPerSample)
				if err := metaedit.CleanFLACContainer(ctx, ffRunner.Binary(), flacBin, metaflacBin, src, dst, bps, plannedDeleteKeys); err != nil {
					return TidyManifest{}, err
				}
				cleanedContainer = true
			} else {
				if err := metaedit.CopyFileExclusive(src, dst); err != nil {
					return TidyManifest{}, err
				}
			}

			// Compute minimal tag edits (only fill missing totals / approved album-level fields / planned H-011 deletions / opted-in H-109 PII).
			edits := metaedit.TagEdits{}
			if !cleanedContainer && len(plannedDeleteKeys) > 0 {
				edits.DeleteTags = plannedDeleteKeys
			}
			if tc.stripPrivacy && len(tr.PrivacyAtoms) > 0 {
				edits.DeletePrivacyAtoms = tr.PrivacyAtoms
				for _, atom := range tr.PrivacyAtoms {
					cleanedTags = append(cleanedTags, TidyCleanedTag{
						File:          fp.SourceName,
						Key:           atom,
						Category:      "privacy_pii",
						OriginalValue: "[redacted]",
					})
				}
			}
			if tr.Tags.AlbumArtist == "" && tc.artistName != "" {
				edits.AlbumArtist = tc.artistName
			}
			if tr.Tags.Date == "" && tc.year != "" {
				edits.Year = tc.year
			}
			if tc.layout.Compilation && !tr.Compilation {
				edits.Compilation = true
			}
			for _, f := range tc.albumReport.Findings {
				if f.RuleID == hygiene.RuleFillTotals && f.FileRelPath == fp.SourceName {
					if v := f.SuggestedFix["tracktotal"]; v != "" {
						edits.TrackTotal = v
						if tr.RawTrackNum > 0 {
							edits.Track = strconv.Itoa(tr.RawTrackNum)
						} else if tr.Tags.Track != "" {
							edits.Track = tr.Tags.Track
						}
					}
					if v := f.SuggestedFix["disctotal"]; v != "" {
						edits.DiscTotal = v
						if tr.RawDiscNum > 0 {
							edits.Disc = strconv.Itoa(tr.RawDiscNum)
						} else {
							edits.Disc = strconv.Itoa(maxDisc)
						}
					}
				}
			}

			covToEmbed := ""
			if resizedCoverPath != "" {
				for _, c := range tr.EmbeddedCovers {
					if c.Width > opts.MaxCoverPx || c.Height > opts.MaxCoverPx || c.Progressive {
						covToEmbed = resizedCoverPath
						break
					}
				}
			}

			if edits.HasAny() || covToEmbed != "" {
				switch ext {
				case ".flac":
					if metaflacBin == "" {
						return TidyManifest{}, errors.New("metaflac not installed; required to edit staged FLAC copies")
					}
					if err := metaedit.ApplyFLACEdits(ctx, metaflacBin, dst, edits, covToEmbed); err != nil {
						return TidyManifest{}, err
					}
				case ".m4a", ".alac", ".mp4":
					if atomicParsleyBin == "" {
						return TidyManifest{}, errors.New("AtomicParsley not installed; required to edit staged M4A copies")
					}
					if err := metaedit.ApplyM4AEdits(ctx, atomicParsleyBin, dst, edits, covToEmbed); err != nil {
						return TidyManifest{}, err
					}
				}
			}

			// Verify Gate 1: decoded PCM SHA-256 100% identical.
			pcmAfter, err := ffRunner.PCMHash(ctx, dst)
			if err != nil {
				return TidyManifest{}, fmt.Errorf("verify pcm after %s: %w", fp.SourceName, err)
			}
			if pcmAfter != pcmBefore {
				return TidyManifest{}, fmt.Errorf("verify Gate 1 FAILED: PCM hash mismatch for %s", fp.SourceName)
			}

			// Verify Gate 2: FLAC STREAMINFO MD5 unchanged + flac -t.
			flacMD5 := ""
			var rmAfter rawmeta.Info
			if ext == ".flac" {
				var rerr error
				rmAfter, rerr = rawmeta.ReadFile(dst)
				if rerr != nil {
					return TidyManifest{}, fmt.Errorf("verify Gate 2 readback failed for %s: %w", fp.SourceName, rerr)
				}
				if rmBefore.StreamInfoMD5 != "" && rmBefore.StreamInfoMD5 != "00000000000000000000000000000000" && rmAfter.StreamInfoMD5 != rmBefore.StreamInfoMD5 {
					return TidyManifest{}, fmt.Errorf("verify Gate 2 FAILED: FLAC STREAMINFO MD5 changed for %s", fp.SourceName)
				}
				flacMD5 = rmAfter.StreamInfoMD5
				if err := ffmpeg.CheckFLAC(ctx, dst); err != nil && !errors.Is(err, ffmpeg.ErrFLACUnavailable) {
					return TidyManifest{}, fmt.Errorf("verify Gate 2 FAILED: flac -t failed for %s: %w", fp.SourceName, err)
				}
			}

			// Verify Gate 3 (bidirectional): planned H-011 deletions WERE removed
			// AND zero unplanned original tags or custom MP4 ---- atoms were lost.
			if len(origRaw) > 0 || len(plannedDelLower) > 0 {
				afterProbe, perr := prober.Probe(ctx, dst)
				if perr != nil {
					return TidyManifest{}, fmt.Errorf("verify Gate 3 probe failed for %s: %w", fp.SourceName, perr)
				}
				afterLower := map[string]bool{}
				for k := range afterProbe.RawTags {
					afterLower[strings.ToLower(strings.TrimSpace(k))] = true
				}
				if ext == ".flac" {
					for k := range rmAfter.VorbisComments {
						afterLower[strings.ToLower(strings.TrimSpace(k))] = true
					}
				}
				for delKey := range plannedDelLower {
					if afterLower[delKey] {
						return TidyManifest{}, fmt.Errorf("verify Gate 3 FAILED: planned junk tag %q still present in %s", delKey, fp.SourceName)
					}
				}
				for k := range origRaw {
					lk := strings.ToLower(strings.TrimSpace(k))
					if plannedDelLower[lk] {
						continue
					}
					if !afterLower[lk] {
						return TidyManifest{}, fmt.Errorf("verify Gate 3 FAILED: unplanned loss of tag %q in %s", k, fp.SourceName)
					}
				}
			}
			if origAtoms := tc.origAtoms[fp.SourceName]; len(origAtoms) > 0 {
				rmAtomAfter, rerr := rawmeta.ReadFile(dst)
				if rerr != nil {
					return TidyManifest{}, err
				}
				afterSet := map[string]bool{}
				for _, a := range rmAtomAfter.CustomAtoms {
					afterSet[a] = true
				}
				for _, a := range origAtoms {
					if plannedDelLower[strings.ToLower(a)] {
						continue
					}
					if !afterSet[a] {
						return TidyManifest{}, fmt.Errorf("verify Gate 3 FAILED: lost custom atom %q in %s", a, fp.SourceName)
					}
				}
			}

			sha, herr := localfs.HashFile(dst)
			if herr != nil {
				return TidyManifest{}, herr
			}
			fi, _ := os.Stat(dst)
			manifestFiles = append(manifestFiles, TidyManifestFile{
				Kind:    "audio",
				Ref:     hygiene.LogicalRef{RootID: opts.LibraryRootID, RelPath: fp.DestRel},
				Size:    fi.Size(),
				SHA256:  sha,
				PCM:     pcmAfter,
				FLACMD5: flacMD5,
			})
			continue
		}

		// Hash non-audio artifacts for manifest Gate 5.
		sha, herr := localfs.HashFile(dst)
		if herr != nil {
			return TidyManifest{}, herr
		}
		fi, _ := os.Stat(dst)
		manifestFiles = append(manifestFiles, TidyManifestFile{
			Kind:   fp.Kind,
			Ref:    hygiene.LogicalRef{RootID: opts.LibraryRootID, RelPath: fp.DestRel},
			Size:   fi.Size(),
			SHA256: sha,
		})
	}

	// Verify Gate 4: re-run doctor on staged copy (zero errors, only approved warnings allowed).
	if err := verifyStagedCopyWithDoctor(ctx, stageAlbumDir, opts.MaxCoverPx, tc.approvedWarns, prober, ffRunner); err != nil {
		return TidyManifest{}, err
	}

	// Verify Gate 5: write tidy-manifest.json with all file hashes.
	yrInt, _ := strconv.Atoi(tc.year)
	appleEv := ""
	if tc.confirmApple && tc.albumInput.Lookup != nil {
		appleEv = tc.albumInput.Lookup.EvidenceJSON
	}
	manifest := TidyManifest{
		SchemaVersion:    TidyManifestSchema,
		JobID:            plan.JobID,
		RequestHash:      plan.RequestHash,
		ConfigHash:       plan.ConfigHash,
		ToolVersions:     plan.ToolVersions,
		SourceRef:        ap.SourceRef,
		DestRef:          ap.DestRef,
		AlbumFingerprint: ap.AlbumFingerprint,
		ClaimStatus:      tc.claimStatus,
		RipOfItemID:      tc.ripOfItemID,
		YearUnknown:      tc.layout.YearUnknown,
		ApprovedWarnings: tc.approvedWarns,
		DroppedCovers:    tc.droppedCovers,
		CleanedTags:      cleanedTags,
		ConfirmApple:     tc.confirmApple,
		Provider:         ap.Provider,
		AppleEvidence:    appleEv,
		ArtistName:       tc.layout.AlbumArtist,
		AlbumTitle:       tc.albumTitle,
		Year:             yrInt,
		Files:            manifestFiles,
		CreatedAt:        time.Now().UTC().Format(time.RFC3339),
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return TidyManifest{}, err
	}
	if err := writeFileAtomicReplace(filepath.Join(stageAlbumDir, "tidy-manifest.json"), append(mb, '\n')); err != nil {
		return TidyManifest{}, err
	}
	return manifest, nil
}

func verifyStagedCopyWithDoctor(ctx context.Context, stageAlbumDir string, maxCoverPx int, approvedWarns []string, prober *ffprobe.Prober, ffRunner *ffmpeg.Runner) error {
	// Collect staged album folders (handles both flat album and multi-disc Disc 01/ layout).
	var tracks []hygiene.TrackInput
	var covers []hygiene.CoverFileInput
	err := filepath.WalkDir(stageAlbumDir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if name == "tidy-manifest.json" || strings.HasPrefix(name, ".") {
			return nil
		}
		rel, _ := filepath.Rel(stageAlbumDir, p)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "Booklet/") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if doctorCoverNames[strings.ToLower(name)] {
			cov, _ := rawmeta.InspectImageFile(p)
			fi, _ := d.Info()
			covers = append(covers, hygiene.CoverFileInput{
				FileName: name, RelPath: rel,
				Info: hygiene.CoverInfo{MIMEType: cov.MIMEType, Width: cov.Width, Height: cov.Height, SizeBytes: fi.Size(), Progressive: cov.Progressive, PixelFormat: cov.PixelFormat},
			})
			return nil
		}
		if !doctorAudioExts[ext] {
			return nil
		}
		fi, _ := d.Info()
		sha, _ := localfs.HashFile(p)
		tr := hygiene.TrackInput{FileName: name, RelPath: rel, Ext: ext, SizeBytes: fi.Size(), SHA256: sha}
		if pr, perr := prober.Probe(ctx, p); perr != nil {
			tr.ProbeError = perr.Error()
		} else {
			tr.Tags = core.NormalizeTags(pr.RawTags)
			tr.RawTags = mergeRawTags(pr.RawTags, nil)
		}
		var rm rawmeta.Info
		if r, rerr := rawmeta.ReadFile(p); rerr == nil {
			rm = r
			tr.HasRawTrack = rm.HasTrackAtom
			tr.RawTrackNum = rm.TrackNumber
			tr.RawTrackTotal = rm.TrackTotal
			tr.HasRawDisc = rm.HasDiscAtom
			tr.RawDiscNum = rm.DiscNumber
			tr.RawDiscTotal = rm.DiscTotal
			tr.Compilation = rm.Compilation
			tr.StreamInfoMD5 = rm.StreamInfoMD5
			tr.PrivacyAtoms = rm.PrivacyAtoms
			if len(rm.VorbisComments) > 0 {
				tr.RawTags = mergeRawTags(tr.RawTags, rm.VorbisComments)
			}
			for _, c := range rm.EmbeddedCovers {
				tr.EmbeddedCovers = append(tr.EmbeddedCovers, hygiene.CoverInfo{
					MIMEType: c.MIMEType, Width: c.Width, Height: c.Height, SizeBytes: c.SizeBytes, Progressive: c.Progressive, PixelFormat: c.PixelFormat,
				})
			}
		}
		if derr := ffRunner.DecodeCheck(ctx, p); derr != nil {
			if marker, ok := verifyFLACBitPerfect(ctx, ffRunner, ext, p, rm); ok {
				tr.FLACLeadingTag = rm.LeadingTag
				tr.FLACTrailingData = marker
				tr.FLACTrailingDetail = derr.Error()
			} else {
				tr.DecodeError = derr.Error()
			}
		}
		if ext == ".flac" && tr.DecodeError == "" && tr.FLACTrailingData == "" {
			if ferr := ffmpeg.CheckFLAC(ctx, p); ferr != nil && !errors.Is(ferr, ffmpeg.ErrFLACUnavailable) {
				if marker, ok := verifyFLACBitPerfect(ctx, ffRunner, ext, p, rm); ok {
					tr.FLACLeadingTag = rm.LeadingTag
					tr.FLACTrailingData = marker
					tr.FLACTrailingDetail = ferr.Error()
				} else {
					tr.FLACCheckError = ferr.Error()
				}
			}
		}
		if ext == ".flac" && rm.LeadingTag != "" && tr.DecodeError == "" && tr.FLACCheckError == "" && tr.FLACLeadingTag == "" {
			if _, ok := verifyFLACBitPerfect(ctx, ffRunner, ext, p, rm); ok {
				tr.FLACLeadingTag = rm.LeadingTag
			}
		}
		tracks = append(tracks, tr)
		return nil
	})
	if err != nil {
		return err
	}

	cfg := hygiene.DefaultConfig()
	cfg.MaxEmbeddedCoverPx = maxCoverPx
	cfg.SanitizeFileName = archive.SanitizeFileName
	rep := hygiene.Evaluate(
		hygiene.LogicalRef{RootID: "staging", RelPath: ""},
		nil, nil,
		[]hygiene.AlbumInput{{AlbumRef: hygiene.LogicalRef{RootID: "staging", RelPath: "staged"}, Tracks: tracks, Covers: covers}},
		cfg, nil, time.Now().UTC().Format(time.RFC3339),
	)
	if rep.Summary.Errors > 0 {
		return fmt.Errorf("verify Gate 4 FAILED: staged doctor found %d error(s)", rep.Summary.Errors)
	}
	approved := map[string]bool{}
	for _, r := range approvedWarns {
		approved[r] = true
	}
	// Resize/extract/totals/trailing should already be fixed; any remaining unapproved warning fails closed.
	for _, f := range rep.Albums[0].Findings {
		if f.Severity == hygiene.SeverityWarn && !approved[f.RuleID] {
			return fmt.Errorf("verify Gate 4 FAILED: unapproved warning [%s] remains on staged copy: %s", f.RuleID, f.MessageUser)
		}
	}
	return nil
}

func commitTidyAlbumToLedger(ctx context.Context, svc *LedgerService, reqHash string, ap TidyAlbumPlan) (confirmed bool, err error) {
	// 1. Find or create artist.
	artists, err := svc.FindArtists(ctx, ap.ArtistName)
	if err != nil {
		return false, err
	}
	var artistID string
	for _, a := range artists {
		if strings.EqualFold(a.CanonicalName, ap.ArtistName) {
			artistID = a.ID
			break
		}
	}
	if artistID == "" {
		res, cerr := svc.CreateArtist(ctx, CreateArtistRequest{
			IdempotencyKey: tidyIdemKey(reqHash, ap.Index, "artist"),
			CanonicalName:  ap.ArtistName,
		})
		if cerr != nil {
			return false, cerr
		}
		artistID = res.Value.ID
	}

	// 2. Find or create release (always starts pending_confirmation, K3).
	var yrPtr *int
	yr := 0
	if y, err := strconv.Atoi(strings.TrimSpace(ap.Year)); err == nil && y > 0 {
		yr = y
		yrPtr = &yr
	}
	relCands, err := svc.FindReleaseCandidates(ctx, storage.ReleaseFilter{Title: ap.AlbumTitle, ArtistID: artistID})
	if err != nil {
		return false, err
	}
	var releaseID string
	var releaseStatus core.ReleaseStatus
	for _, rc := range relCands {
		rcYear := 0
		if rc.ReleaseYear != nil {
			rcYear = *rc.ReleaseYear
		}
		if strings.EqualFold(rc.Title, ap.AlbumTitle) && (yr == 0 || rcYear == yr) {
			releaseID = rc.ID
			releaseStatus = rc.Status
			break
		}
	}
	if releaseID == "" {
		res, cerr := svc.CreateRelease(ctx, CreateReleaseRequest{
			IdempotencyKey: tidyIdemKey(reqHash, ap.Index, "release"),
			Input: core.CreateReleaseInput{
				Title:       ap.AlbumTitle,
				ReleaseYear: yrPtr,
				Artists: []core.CreateReleaseArtistInput{
					{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: ap.ArtistName},
				},
			},
		})
		if cerr != nil {
			return false, cerr
		}
		releaseID = res.Value.ID
		releaseStatus = res.Value.Status
	}

	// 3. Record external lookup evidence if present.
	provider := strings.TrimSpace(ap.Provider)
	if provider == "" {
		provider = lookup.ProviderApple
	}
	evID := ""
	if ap.AppleEvidence != "" {
		evRes, eerr := svc.RecordEvidence(ctx, RecordEvidenceRequest{
			IdempotencyKey: tidyIdemKey(reqHash, ap.Index, "evidence:"+provider),
			EntityType:     "release",
			EntityID:       releaseID,
			Provider:       provider,
			PayloadJSON:    ap.AppleEvidence,
		})
		if eerr != nil {
			return false, eerr
		}
		evID = evRes.Value.ID
	}

	// 4. P1-1 explicit owner confirmation using accepted external lookup evidence.
	if ap.ConfirmApple && ap.AppleEvidence != "" && releaseStatus == core.ReleasePendingConfirmation {
		if _, cerr := svc.ConfirmRelease(ctx, ConfirmReleaseRequest{
			IdempotencyKey:   tidyIdemKey(reqHash, ap.Index, "release_confirm"),
			ReleaseID:        releaseID,
			Reason:           "tidy: owner accepted " + provider + " match",
			EvidenceJSON:     ap.AppleEvidence,
			DecidedBy:        "owner",
			SourceMetadataID: evID,
		}); cerr != nil {
			return false, cerr
		}
		confirmed = true
	}

	// 5. Add digital collection item (K1: explicit owner confirmation already collected).
	if ap.ClaimStatus == ClaimCollectedDigital {
		if _, ierr := svc.AddItem(ctx, AddItemRequest{
			IdempotencyKey: tidyIdemKey(reqHash, ap.Index, "item"),
			Input: core.AddItemInput{
				ReleaseID:        releaseID,
				Kind:             core.KindDigital,
				Reason:           "tidy: owner explicit add",
				DecidedBy:        "owner",
				SourceMetadataID: evID,
			},
		}); ierr != nil && !errors.Is(ierr, core.ErrAdditionalCopyRequired) {
			return confirmed, ierr
		}
	}
	return confirmed, nil
}

func buildAllTidyLayouts(profile string, contexts []tidyAlbumContext) error {
	for i := range contexts {
		tc := &contexts[i]
		if tc.skip {
			continue
		}
		var tracks []archive.TidyTrackInput
		trackStems := map[string]bool{}
		for _, tr := range tc.albumInput.Tracks {
			tnum := tr.RawTrackNum
			if tnum == 0 {
				tnum, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.Track))
			}
			dnum := tr.RawDiscNum
			if dnum == 0 {
				dnum, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.Disc))
			}
			if dnum == 0 {
				dnum = 1
			}
			srcKey := trackSourceKey(tr)
			tracks = append(tracks, archive.TidyTrackInput{
				SourceName: srcKey,
				Ext:        tr.Ext,
				Title:      tr.Tags.Title,
				Artist:     tr.Tags.Artist,
				TrackNum:   tnum,
				DiscNum:    dnum,
			})
			trackStems[strings.ToLower(stemName(srcKey))] = true
		}
		var lrcs, booklets []string
		for _, e := range tc.albumInput.Entries {
			if e.IsDir || e.IsSymlink || hygiene.IsSystemJunk(e.FileName) {
				continue
			}
			entryKey := e.RelPath
			if entryKey == "" {
				entryKey = e.FileName
			}
			ext := strings.ToLower(path.Ext(entryKey))
			switch ext {
			case ".lrc":
				if trackStems[strings.ToLower(stemName(entryKey))] {
					lrcs = append(lrcs, entryKey)
				}
			case ".pdf", ".log", ".zip", ".jpg", ".jpeg", ".png", ".webp", ".tiff", ".bmp", ".cue":
				booklets = append(booklets, entryKey)
			}
		}
		meta := archive.TidyAlbumMeta{
			AlbumArtist: tc.artistName,
			Album:       tc.albumTitle,
			Year:        tc.year,
		}
		layout, err := archive.BuildTidyAlbumLayout(profile, meta, tracks, lrcs, booklets, tc.coverAction != "none")
		if err != nil {
			return err
		}
		tc.layout = layout
	}
	return nil
}

func buildTidyJobPlan(opts TidyOptions, cfg hygiene.Config, toolVersions map[string]string, contexts []tidyAlbumContext) TidyJobPlan {
	plan := TidyJobPlan{
		SchemaVersion: "tidy-plan/v1",
		ConfigHash:    hygiene.ConfigHash(cfg),
		ToolVersions:  toolVersions,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		Albums:        make([]TidyAlbumPlan, 0, len(contexts)),
	}
	for _, tc := range contexts {
		if tc.skip {
			continue
		}
		appleEv := ""
		provider := ""
		if tc.confirmApple && tc.albumInput.Lookup != nil {
			appleEv = tc.albumInput.Lookup.EvidenceJSON
			provider = tc.albumInput.Lookup.Provider
		}
		plan.Albums = append(plan.Albums, TidyAlbumPlan{
			Index:            tc.albumIdx,
			SourceDir:        tc.sourceDir,
			SourceRef:        tc.albumInput.AlbumRef,
			DestDirRel:       tc.layout.AlbumDirRel,
			DestRef:          hygiene.LogicalRef{RootID: opts.LibraryRootID, RelPath: tc.layout.AlbumDirRel},
			AlbumFingerprint: tc.albumReport.AlbumFingerprint,
			ArtistName:       tc.layout.AlbumArtist,
			AlbumTitle:       tc.albumTitle,
			Year:             tc.year,
			YearUnknown:      tc.layout.YearUnknown,
			Compilation:      tc.layout.Compilation,
			ClaimStatus:      tc.claimStatus,
			RipOfItemID:      tc.ripOfItemID,
			ConfirmApple:     tc.confirmApple,
			StripPrivacy:     tc.stripPrivacy,
			Provider:         provider,
			AppleEvidence:    appleEv,
			ApprovedWarnings: tc.approvedWarns,
			TrackCount:       len(tc.albumInput.Tracks),
			FileHashes:       tc.fileHashes,
		})
	}
	plan.RequestHash = ComputeTidyRequestHash(plan)
	plan.JobID = "job-" + plan.RequestHash[:12]
	return plan
}

func printFinalTreePreview(w io.Writer, libRootID string, contexts []tidyAlbumContext) {
	fmt.Fprintf(w, "\n[%s]\n", libRootID)
	for _, tc := range contexts {
		if tc.skip {
			continue
		}
		fmt.Fprintf(w, "├── %s/\n", CleanText(tc.layout.AlbumDirRel))
		prefix := tc.layout.AlbumDirRel + "/"
		for _, f := range tc.layout.Files {
			rel := strings.TrimPrefix(f.DestRel, prefix)
			fmt.Fprintf(w, "│   ├── %s\n", CleanText(rel))
		}
	}
}

func promptMatchPhysicalCD(ctx context.Context, svc *LedgerService, reader *bufio.Reader, stdout io.Writer, tc *tidyAlbumContext) (string, bool) {
	res, err := svc.ListItems(ctx, storage.ItemFilter{Query: tc.albumTitle, Limit: 5})
	if err != nil {
		return "", false
	}
	var physical []core.CollectionItem
	for _, it := range res.Items {
		if it.Kind == core.KindPhysical {
			physical = append(physical, it)
		}
	}
	if len(physical) > 0 {
		fmt.Fprintf(stdout, "\n  找到匹配的实体唱片（%s）：\n", CleanText(tc.albumTitle))
		for idx, it := range physical {
			title := tc.albumTitle
			if rel, rerr := svc.GetRelease(ctx, it.ReleaseID); rerr == nil && rel.Title != "" {
				title = rel.Title
			}
			shelf := ""
			if it.ShelfLocation != "" {
				shelf = "，架位 " + CleanText(it.ShelfLocation)
			}
			fmt.Fprintf(stdout, "    [%d] %s（实体%s）\n", idx+1, CleanText(title), shelf)
		}
		fmt.Fprint(stdout, "  选择编号 [默认跳过记为归属待定] ")
		ans, eof := readLineTrim(reader)
		if eof {
			return "", true
		}
		if n, err := strconv.Atoi(ans); err == nil && n >= 1 && n <= len(physical) {
			return physical[n-1].ID, false
		}
	}
	return "", false
}

func openTidyLedgerService(ctx context.Context, dbPath string) (*LedgerService, func(), error) {
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, err
	}
	return NewLedgerService(db), func() { _ = db.Close() }, nil
}

func pickBestCoverFile(covers []hygiene.CoverFileInput) hygiene.CoverFileInput {
	best := covers[0]
	for _, c := range covers[1:] {
		bPx := best.Info.Width * best.Info.Height
		cPx := c.Info.Width * c.Info.Height
		if cPx > bPx || (cPx == bPx && c.Info.SizeBytes > best.Info.SizeBytes) {
			best = c
		}
	}
	return best
}

func anyEmbeddedCover(tracks []hygiene.TrackInput) bool {
	for _, tr := range tracks {
		if len(tr.EmbeddedCovers) > 0 {
			return true
		}
	}
	return false
}

func readLineTrim(r *bufio.Reader) (string, bool) {
	line, err := r.ReadString('\n')
	if line == "" && errors.Is(err, io.EOF) {
		return "", true
	}
	return strings.TrimSpace(line), false
}

func trackSourceKey(tr hygiene.TrackInput) string {
	if tr.RelPath != "" {
		return tr.RelPath
	}
	return tr.FileName
}

func removeString(slice []string, target string) []string {
	out := make([]string, 0, len(slice))
	for _, s := range slice {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（空）"
	}
	return CleanText(s)
}

func stemName(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name
	}
	return name[:dot]
}

// reconcileInterruptedJob replays the WAL and last-plan.json to recover
// albums left in STAGING / VERIFIED / FILE_COMMITTING / FILE_COMMITTED /
// LEDGER_COMMITTING after a crash or power loss.
func reconcileInterruptedJob(ctx context.Context, opts TidyOptions, walPath, regPath string, reg *processedRegistry) ([]string, error) {
	planPath := filepath.Join(opts.StateDir, "last-plan.json")
	b, err := os.ReadFile(planPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var lastPlan TidyJobPlan
	if err := json.Unmarshal(b, &lastPlan); err != nil || lastPlan.JobID == "" {
		return nil, nil
	}
	states, err := loadWALAlbumStates(walPath)
	if err != nil {
		return nil, err
	}
	var messages []string
	var ledgerSvc *LedgerService
	var closeDB func()
	defer func() {
		if closeDB != nil {
			closeDB()
		}
	}()

	for _, ap := range lastPlan.Albums {
		st := states[ap.Index]
		switch st {
		case "", TidyStateCompleted, TidyStateAborted, TidyStateFailed:
			continue
		case TidyStateStaging, TidyStateVerified:
			stageDir := filepath.Join(opts.StagingRoot, lastPlan.JobID, fmt.Sprintf("album-%03d", ap.Index))
			_ = os.RemoveAll(stageDir)
			_ = appendWALEvent(walPath, TidyWALEvent{
				JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
				Step: "recover", Phase: "done", State: TidyStateAborted,
				Detail: "cleaned incomplete staging directory from " + st,
			})
			continue
		case TidyStateFileCommitting:
			destManifestPath := filepath.Join(opts.LibraryRoot, filepath.FromSlash(ap.DestDirRel), "tidy-manifest.json")
			mb, merr := os.ReadFile(destManifestPath)
			var m TidyManifest
			if merr == nil && json.Unmarshal(mb, &m) == nil && m.JobID == lastPlan.JobID && m.RequestHash == lastPlan.RequestHash {
				_ = appendWALEvent(walPath, TidyWALEvent{
					JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
					Step: "recover", Phase: "done", State: TidyStateFileCommitted, DestRef: &ap.DestRef,
					Detail: "confirmed atomic publish completed via tidy-manifest.json",
				})
				// Fall through to ledger commit and processed registry update.
			} else {
				stageDir := filepath.Join(opts.StagingRoot, lastPlan.JobID, fmt.Sprintf("album-%03d", ap.Index))
				_ = os.RemoveAll(stageDir)
				_ = appendWALEvent(walPath, TidyWALEvent{
					JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
					Step: "recover", Phase: "done", State: TidyStateAborted,
					Detail: "file publish did not complete; aborted cleanly",
				})
				continue
			}
		case TidyStateFileCommitted, TidyStateLedgerCommitting:
			// Never re-publish files; proceed directly to idempotent ledger finish.
		default:
			continue
		}

		// Complete idempotent ledger commit if needed.
		if ap.ClaimStatus == ClaimCollectedDigital && opts.DBPath != "" {
			if ledgerSvc == nil {
				svc, cfn, serr := openTidyLedgerService(ctx, opts.DBPath)
				if serr != nil {
					return messages, fmt.Errorf("resume open db: %w", serr)
				}
				ledgerSvc = svc
				closeDB = cfn
			}
			_ = appendWALEvent(walPath, TidyWALEvent{
				JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
				Step: "ledger", Phase: "intent", State: TidyStateLedgerCommitting,
				IdempotencyKey: tidyIdemKey(lastPlan.RequestHash, ap.Index, "item"),
			})
			if _, lerr := commitTidyAlbumToLedger(ctx, ledgerSvc, lastPlan.RequestHash, ap); lerr != nil {
				_ = appendWALEvent(walPath, TidyWALEvent{
					JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
					Step: "ledger", Phase: "failed", State: TidyStateFailed, Error: lerr.Error(),
				})
				return messages, fmt.Errorf("resume ledger commit for %s: %w", ap.DestDirRel, lerr)
			}
		}

		reg.ByFingerprint[ap.AlbumFingerprint] = ProcessedRecord{
			AlbumFingerprint: ap.AlbumFingerprint,
			SourceRef:        ap.SourceRef,
			DestRef:          ap.DestRef,
			JobID:            lastPlan.JobID,
			ClaimStatus:      ap.ClaimStatus,
			CompletedAt:      time.Now().UTC().Format(time.RFC3339),
		}
		if serr := saveProcessedRegistry(regPath, *reg); serr != nil {
			return messages, serr
		}
		_ = appendWALEvent(walPath, TidyWALEvent{
			JobID: lastPlan.JobID, RequestHash: lastPlan.RequestHash, AlbumIdx: ap.Index,
			Step: "complete", Phase: "done", State: TidyStateCompleted, DestRef: &ap.DestRef,
			Detail: "auto-resumed from WAL",
		})
		messages = append(messages, "↻ 已自动续跑并补完上次中断的任务："+CleanText(ap.DestDirRel))
	}
	return messages, nil
}
