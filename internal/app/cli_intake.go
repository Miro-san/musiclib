package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/intakequeue"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/storage"
)

const maxIntakeFileBytes = 64 << 20 // 64 MiB

type intakeCLIDeps struct {
	mbBaseURL      string
	discogsBaseURL string
	httpClient     *http.Client
	coverFetcher   *lookup.CoverFetcher
	queueClient    *intakequeue.Client
	minInterval    time.Duration
	retryBase      time.Duration
	now            func() time.Time
}

// RunIntake dispatches `musiclib intake <import|pull> ...`.
func RunIntake(args []string, stdout, stderr io.Writer) int {
	return runIntakeWithDeps(args, stdout, stderr, intakeCLIDeps{})
}

func runIntakeWithDeps(args []string, stdout, stderr io.Writer, deps intakeCLIDeps) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing intake subcommand",
			"用法: musiclib intake <import|pull> ...", ExitUsage)
	}
	switch args[0] {
	case "import":
		return runIntakeImport(args[1:], stdout, stderr, deps)
	case "pull":
		return runIntakePull(args[1:], stdout, stderr, deps)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown intake subcommand %q", args[0]),
			"可用子命令: import, pull", ExitUsage)
	}
}

type intakeImportItemReport struct {
	Index   int                  `json:"index"`
	Artist  string               `json:"artist,omitempty"`
	Title   string               `json:"title,omitempty"`
	Status  string               `json:"status"` // ready | needs_decision | committed | replayed | blocked | error
	Preview *IntakePreviewResult `json:"preview,omitempty"`
	Result  *IntakeCommitResult  `json:"result,omitempty"`
	Error   *CLIError            `json:"error,omitempty"`
}

type intakeImportReport struct {
	Applied       bool                     `json:"applied"`
	File          string                   `json:"file"`
	Total         int                      `json:"total"`
	Ready         int                      `json:"ready"`
	NeedsDecision int                      `json:"needs_decision"`
	Committed     int                      `json:"committed"`
	Replayed      int                      `json:"replayed"`
	Blocked       int                      `json:"blocked"`
	Failed        int                      `json:"failed"`
	Items         []intakeImportItemReport `json:"items"`
}

func runIntakeImport(args []string, stdout, stderr io.Writer, deps intakeCLIDeps) int {
	fsFlags := newFlagSet("intake import", stderr)
	var dataDir, dbPath, filePath, coverDir, discogsToken, cacheDir, reportOut string
	var applyChanges, enrich, offline, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&filePath, "file", "", "path to intake_item/v1 JSON file (single object, array, envelope, or NDJSON)")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "optional cover cache directory")
	fsFlags.StringVar(&reportOut, "report-out", "", "optional diagnostic_report/v1 JSON path (defaults to <data-dir>/reports/intake-import-<ts>.json)")
	fsFlags.BoolVar(&applyChanges, "apply", false, "commit items to Core ledger and Gallery (default is read-only preview)")
	fsFlags.BoolVar(&enrich, "enrich", false, "fetch tracklist and credits from B4 external sources when external IDs are present")
	fsFlags.BoolVar(&offline, "offline", false, "skip external network requests")
	fsFlags.StringVar(&discogsToken, "discogs-token", "", "optional Discogs personal token (defaults to MUSICLIB_DISCOGS_TOKEN)")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib intake import [--data-dir <dir>] [--db <db>] --file <items.json> [--cover-dir <dir>] [--report-out <path>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	resolvedDB, layout, hasDataDir, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCover, _, _, _, err := resolveCoverDir(coverDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	coverDir = resolvedCover
	cacheDir = resolvedCacheDir
	filePath = strings.TrimSpace(filePath)
	if dbPath == "" || filePath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --file are required", usage, ExitUsage)
	}
	nowFn := time.Now
	if deps.now != nil {
		nowFn = deps.now
	}
	reportPath, reportEnsureDir, err := resolveReportOutPath(reportOut, layout, hasDataDir, true, "intake-import", nowFn())
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}

	raw, err := readFileWithLimit(filePath, maxIntakeFileBytes)
	if err != nil {
		return writeCLIError(stderr, asJSON, "READ_FAILED", err.Error(), "确认输入文件存在且可读", ExitRuntime)
	}
	items, _, err := intake.ParseIntakeItems(raw)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "检查 intake_item/v1 JSON 格式", ExitValidation)
	}

	ctx := context.Background()
	var (
		readDB  *sql.DB
		writeDB *sql.DB
	)
	readDB, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer readDB.Close()

	var postIntakeWorker *PostIntakeWorker
	if applyChanges {
		writeDB, err = storage.OpenGalleryWriter(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer writeDB.Close()

		postIntakeWorker = NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
			Offline:        offline,
			DiscogsToken:   strings.TrimSpace(discogsToken),
			CacheDir:       strings.TrimSpace(cacheDir),
			DiscogsBaseURL: deps.discogsBaseURL,
			MBBaseURL:      deps.mbBaseURL,
			HTTPClient:     deps.httpClient,
			MinInterval:    deps.minInterval,
			RetryBase:      deps.retryBase,
			Now:            deps.now,
		})
		postIntakeWorker.Start(ctx)
		defer postIntakeWorker.Stop()
	}

	var enqueuer PostIntakeEnqueuer
	if postIntakeWorker != nil {
		enqueuer = postIntakeWorker
	}
	svc := NewIntakeServiceWithWriter(readDB, writeDB, IntakeServiceDeps{
		CoverDir:           strings.TrimSpace(coverDir),
		Offline:            offline,
		DiscogsToken:       strings.TrimSpace(discogsToken),
		CacheDir:           strings.TrimSpace(cacheDir),
		DiscogsBaseURL:     deps.discogsBaseURL,
		MBBaseURL:          deps.mbBaseURL,
		HTTPClient:         deps.httpClient,
		CoverFetcher:       deps.coverFetcher,
		PostIntakeEnqueuer: enqueuer,
		MinInterval:        deps.minInterval,
		RetryBase:          deps.retryBase,
		Now:                deps.now,
	})

	report := intakeImportReport{
		Applied: applyChanges,
		File:    filePath,
		Total:   len(items),
		Items:   make([]intakeImportItemReport, 0, len(items)),
	}

	for i, it := range items {
		if enrich {
			it.Enrich = true
		}
		entry := intakeImportItemReport{
			Index:  i,
			Artist: strings.TrimSpace(it.Artist),
			Title:  strings.TrimSpace(it.Title),
		}
		if !applyChanges {
			pv, perr := svc.Preview(ctx, it)
			if perr != nil {
				entry.Status = "error"
				entry.Error = &CLIError{Code: "INVALID_INPUT", Message: perr.Error()}
				report.Failed++
			} else {
				cp := pv
				entry.Preview = &cp
				entry.Status = string(pv.Status)
				if pv.Status == intake.StatusReady {
					report.Ready++
				} else {
					report.NeedsDecision++
				}
			}
			report.Items = append(report.Items, entry)
			continue
		}

		res, cerr := svc.Commit(ctx, it)
		if cerr != nil {
			var blk *IntakeBlockedError
			if errors.As(cerr, &blk) {
				pv := blk.Preview
				entry.Status = "blocked"
				entry.Preview = &pv
				entry.Error = &CLIError{Code: blk.Code, Message: blk.Message}
				report.Blocked++
			} else {
				_, code := intakeHTTPErrorStatus(cerr)
				entry.Status = "error"
				entry.Error = &CLIError{Code: code, Message: cerr.Error()}
				report.Failed++
			}
			report.Items = append(report.Items, entry)
			continue
		}
		cp := res
		entry.Result = &cp
		if res.Replayed {
			entry.Status = "replayed"
			report.Replayed++
		} else {
			entry.Status = "committed"
			report.Committed++
		}
		report.Items = append(report.Items, entry)
	}

	if postIntakeWorker != nil {
		drainCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_ = postIntakeWorker.DrainAndStop(drainCtx)
		cancel()
	}

	exitCode := ExitOK
	if applyChanges {
		switch {
		case report.Failed > 0:
			exitCode = ExitValidation
		case report.Blocked > 0:
			exitCode = ExitNeedsReview
		}
	} else if report.Failed > 0 {
		exitCode = ExitValidation
	}

	var diagReport *DiagnosticReport
	if reportPath != "" {
		dr := buildIntakeDiagnosticReport(report, items, enrich, nowFn())
		if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
			return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
		}
		diagReport = &dr
	}

	if asJSON {
		_ = writeJSON(stdout, report)
		return exitCode
	}

	mode := "预览（只读，未写入数据库）"
	if applyChanges {
		mode = "已提交（--apply）"
	}
	fmt.Fprintf(stdout, "实体入库 %s: total=%d\n", mode, report.Total)
	if applyChanges {
		fmt.Fprintf(stdout, "  committed=%d replayed=%d blocked=%d failed=%d\n",
			report.Committed, report.Replayed, report.Blocked, report.Failed)
	} else {
		fmt.Fprintf(stdout, "  ready=%d needs_decision=%d failed=%d\n",
			report.Ready, report.NeedsDecision, report.Failed)
	}
	for _, entry := range report.Items {
		fmt.Fprintf(stdout, "  [%d] %s - %s => %s\n", entry.Index, entry.Artist, entry.Title, entry.Status)
	}
	if diagReport != nil {
		fmt.Fprintf(stdout, "诊断报告: %s（异常 %d 条）\n", reportPath, diagReport.Summary.IssueCount)
	}
	return exitCode
}

func buildIntakeDiagnosticReport(report intakeImportReport, items []intake.IntakeItem, enrich bool, now time.Time) DiagnosticReport {
	issues := make([]DiagnosticIssue, 0)
	for _, entry := range report.Items {
		idx := entry.Index
		var srcItem intake.IntakeItem
		if entry.Index >= 0 && entry.Index < len(items) {
			srcItem = items[entry.Index]
		}
		barcode := strings.TrimSpace(srcItem.Barcode)
		catNo := strings.TrimSpace(srcItem.CatalogNo)
		relID := ""
		if entry.Result != nil {
			relID = entry.Result.ReleaseID
		} else if entry.Preview != nil {
			relID = entry.Preview.Item.TargetReleaseID
		}
		noExternalID := barcode == "" && catNo == "" && srcItem.DiscogsReleaseID == 0 && strings.TrimSpace(srcItem.MBID) == ""

		switch entry.Status {
		case "error":
			code := "INTAKE_ERROR"
			msg := "入库处理失败"
			if entry.Error != nil {
				code = entry.Error.Code
				msg = entry.Error.Message
			}
			issues = append(issues, DiagnosticIssue{
				Category:      DiagProcessingFailure,
				Severity:      "error",
				ReleaseID:     relID,
				SourcePath:    report.File,
				ItemIndex:     &idx,
				Artist:        entry.Artist,
				Title:         entry.Title,
				Barcode:       barcode,
				CatalogNumber: catNo,
				Code:          code,
				Message:       msg,
				RetryHint:     fmt.Sprintf("修正第 %d 项输入后重跑 intake import --file %s", idx, report.File),
			})
		case "blocked":
			code := "DUPLICATE_CONFLICT"
			msg := "命中重复或冲突阻断，需人工拍板 resolution"
			if entry.Error != nil {
				code = entry.Error.Code
				msg = entry.Error.Message
			}
			issues = append(issues, DiagnosticIssue{
				Category:      DiagDuplicateConflict,
				Severity:      "warn",
				ReleaseID:     relID,
				SourcePath:    report.File,
				ItemIndex:     &idx,
				Artist:        entry.Artist,
				Title:         entry.Title,
				Barcode:       barcode,
				CatalogNumber: catNo,
				Code:          code,
				Message:       msg,
				RetryHint:     "补充 resolution/target_release_id 后重试",
			})
		case "needs_decision":
			cat := DiagLowConfidenceMetadata
			msg := "需要人工决策后方可入库"
			if entry.Preview != nil && entry.Preview.ConflictKind != "" {
				cat = DiagDuplicateConflict
				msg = fmt.Sprintf("检测到 %s 冲突，需人工选择处理方式", entry.Preview.ConflictKind)
			}
			issues = append(issues, DiagnosticIssue{
				Category:      cat,
				Severity:      "warn",
				ReleaseID:     relID,
				SourcePath:    report.File,
				ItemIndex:     &idx,
				Artist:        entry.Artist,
				Title:         entry.Title,
				Barcode:       barcode,
				CatalogNumber: catNo,
				Code:          "NEEDS_DECISION",
				Message:       msg,
			})
		}

		if entry.Status == "committed" && entry.Result != nil {
			if strings.TrimSpace(entry.Result.CoverID) == "" {
				issues = append(issues, DiagnosticIssue{
					Category:      DiagMissingCover,
					Severity:      "warn",
					ReleaseID:     entry.Result.ReleaseID,
					SourcePath:    report.File,
					ItemIndex:     &idx,
					Artist:        entry.Artist,
					Title:         entry.Title,
					Barcode:       barcode,
					CatalogNumber: catNo,
					Code:          "MISSING_COVER",
					Message:       "已入库但未获取到可用封面",
				})
			}
			if (enrich || srcItem.Enrich) && entry.Result.EnrichedTracks == 0 {
				issues = append(issues, DiagnosticIssue{
					Category:      DiagNoTracks,
					Severity:      "warn",
					ReleaseID:     entry.Result.ReleaseID,
					SourcePath:    report.File,
					ItemIndex:     &idx,
					Artist:        entry.Artist,
					Title:         entry.Title,
					Barcode:       barcode,
					CatalogNumber: catNo,
					Code:          "NO_TRACKS",
					Message:       "已请求 enrich 但未获取到曲目列表",
				})
			}
		}
		if entry.Status != "error" && noExternalID {
			issues = append(issues, DiagnosticIssue{
				Category:      DiagUnmatchedIdentifier,
				Severity:      "warn",
				ReleaseID:     relID,
				SourcePath:    report.File,
				ItemIndex:     &idx,
				Artist:        entry.Artist,
				Title:         entry.Title,
				Barcode:       barcode,
				CatalogNumber: catNo,
				Code:          "NO_IDENTIFIER",
				Message:       "条目缺少条码、目录号与外部 ID，无法自动匹配权威版次",
			})
		}
	}
	return newDiagnosticReport("intake import", !report.Applied, report.Total, issues, now)
}

type intakePullReport struct {
	Applied            bool                     `json:"applied"`
	QueueURL           string                   `json:"queue_url"`
	UpdatedAt          string                   `json:"updated_at,omitempty"`
	Total              int                      `json:"total"`
	WillAdd            int                      `json:"will_add,omitempty"`
	Ready              int                      `json:"ready,omitempty"`
	NeedsDecision      int                      `json:"needs_decision,omitempty"`
	LinkedExistingWork int                      `json:"linked_existing_work,omitempty"`
	Committed          int                      `json:"committed"`
	Replayed           int                      `json:"replayed"`
	Blocked            int                      `json:"blocked"`
	Failed             int                      `json:"failed"`
	Acked              int                      `json:"acked"`
	AckWarning         string                   `json:"ack_warning,omitempty"`
	Items              []IntakeBatchPreviewItem `json:"items,omitempty"`
	Results            []IntakeBatchCommitItem  `json:"results,omitempty"`
}

func runIntakePull(args []string, stdout, stderr io.Writer, deps intakeCLIDeps) int {
	fsFlags := newFlagSet("intake pull", stderr)
	var dataDir, dbPath, coverDir, queueURL, queueToken, discogsToken, cacheDir string
	var applyChanges, enrich, offline, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "optional cover cache directory")
	fsFlags.StringVar(&queueURL, "queue-url", "", "cloud intake queue base URL (defaults to MUSICLIB_INTAKE_QUEUE_URL)")
	fsFlags.StringVar(&queueToken, "queue-token", "", "cloud intake queue X-Scout-Token (defaults to MUSICLIB_INTAKE_QUEUE_TOKEN)")
	fsFlags.BoolVar(&applyChanges, "apply", false, "commit queued items to Core ledger and ack committed/replayed keys (default is read-only preview)")
	fsFlags.BoolVar(&enrich, "enrich", false, "fetch tracklist and credits from B4 external sources when external IDs are present")
	fsFlags.BoolVar(&offline, "offline", false, "skip external B4/cover network calls (cloud queue pull itself still runs)")
	fsFlags.StringVar(&discogsToken, "discogs-token", "", "optional Discogs personal token (defaults to MUSICLIB_DISCOGS_TOKEN)")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib intake pull [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] [--queue-url <url>] [--queue-token <tok>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	resolvedDB, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCover, _, _, _, err := resolveCoverDir(coverDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	coverDir = resolvedCover
	cacheDir = resolvedCacheDir
	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) is required", usage, ExitUsage)
	}

	qCfg := resolveIntakeQueueConfig(queueURL, queueToken)
	if qCfg.URL == "" || qCfg.Token == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR",
			"缺少云端队列地址或同步密钥（需同时配置 --queue-url/MUSICLIB_INTAKE_QUEUE_URL 与 --queue-token/MUSICLIB_INTAKE_QUEUE_TOKEN）",
			usage, ExitUsage)
	}

	qClient := deps.queueClient
	if qClient == nil {
		qClient = intakequeue.NewClient(intakequeue.ClientOptions{})
	}

	ctx := context.Background()
	pending, err := qClient.FetchPending(ctx, qCfg.URL, qCfg.Token)
	if err != nil {
		code, exitCode, hint := classifyQueueCLIError(err)
		return writeCLIError(stderr, asJSON, code, err.Error(), hint, exitCode)
	}

	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer readDB.Close()

	var (
		writeDB          *sql.DB
		postIntakeWorker *PostIntakeWorker
	)
	if applyChanges {
		writeDB, err = storage.OpenGalleryWriter(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer writeDB.Close()

		postIntakeWorker = NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
			Offline:        offline,
			DiscogsToken:   strings.TrimSpace(discogsToken),
			CacheDir:       strings.TrimSpace(cacheDir),
			DiscogsBaseURL: deps.discogsBaseURL,
			MBBaseURL:      deps.mbBaseURL,
			HTTPClient:     deps.httpClient,
			MinInterval:    deps.minInterval,
			RetryBase:      deps.retryBase,
			Now:            deps.now,
		})
		postIntakeWorker.Start(ctx)
		defer postIntakeWorker.Stop()
	}

	var enqueuer PostIntakeEnqueuer
	if postIntakeWorker != nil {
		enqueuer = postIntakeWorker
	}
	svc := NewIntakeServiceWithWriter(readDB, writeDB, IntakeServiceDeps{
		CoverDir:           strings.TrimSpace(coverDir),
		Offline:            offline,
		DiscogsToken:       strings.TrimSpace(discogsToken),
		CacheDir:           strings.TrimSpace(cacheDir),
		DiscogsBaseURL:     deps.discogsBaseURL,
		MBBaseURL:          deps.mbBaseURL,
		HTTPClient:         deps.httpClient,
		CoverFetcher:       deps.coverFetcher,
		PostIntakeEnqueuer: enqueuer,
		MinInterval:        deps.minInterval,
		RetryBase:          deps.retryBase,
		Now:                deps.now,
	})

	report := intakePullReport{
		Applied:   applyChanges,
		QueueURL:  qCfg.URL,
		UpdatedAt: pending.UpdatedAt,
		Total:     len(pending.Items),
	}

	exitCode := ExitOK
	if !applyChanges {
		pv := previewPendingRawItems(ctx, svc, pending.Items)
		report.WillAdd = pv.WillAdd
		report.Ready = pv.Ready
		report.NeedsDecision = pv.NeedsDecision
		report.LinkedExistingWork = pv.LinkedExistingWork
		report.Replayed = pv.Replayed
		report.Blocked = pv.Blocked
		report.Failed = pv.Failed
		report.Items = pv.Items
		if report.Failed > 0 {
			exitCode = ExitValidation
		}
	} else {
		cr := commitPendingRawItems(ctx, svc, pending.Items, enrich)
		report.Committed = cr.Committed
		report.Replayed = cr.Replayed
		report.Blocked = cr.Blocked
		report.Failed = cr.Failed
		report.Results = cr.Results

		if postIntakeWorker != nil {
			drainCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			_ = postIntakeWorker.DrainAndStop(drainCtx)
			cancel()
		}

		// Strictly ack ONLY committed / replayed items; never rollback ledger on ack error.
		if len(cr.AckableKeys) > 0 {
			ackRes, aerr := qClient.Ack(ctx, qCfg.URL, qCfg.Token, cr.AckableKeys)
			if aerr != nil {
				report.AckWarning = fmt.Sprintf("云端队列 ack 失败（本地账本已提交，不会回滚；下次拉取将幂等重放后再 ack）: %v", aerr)
			} else {
				report.Acked = ackRes.Acked
			}
		}

		switch {
		case report.Failed > 0:
			exitCode = ExitValidation
		case report.Blocked > 0:
			exitCode = ExitNeedsReview
		}
	}

	if asJSON {
		_ = writeJSON(stdout, report)
		return exitCode
	}

	mode := "预检（只读，未写入账本、未 ack）"
	if applyChanges {
		mode = "已同步（--apply）"
	}
	fmt.Fprintf(stdout, "云端队列拉取 %s: total=%d\n", mode, report.Total)
	if applyChanges {
		fmt.Fprintf(stdout, "  committed=%d replayed=%d blocked=%d failed=%d acked=%d\n",
			report.Committed, report.Replayed, report.Blocked, report.Failed, report.Acked)
		for _, entry := range report.Results {
			fmt.Fprintf(stdout, "  [%d] %s - %s => %s\n", entry.Index, entry.Artist, entry.Title, entry.Status)
		}
		if report.AckWarning != "" {
			fmt.Fprintf(stderr, "警告 [QUEUE_ACK_FAILED]: %s\n", report.AckWarning)
		}
	} else {
		fmt.Fprintf(stdout, "  will_add=%d ready=%d replayed=%d blocked=%d failed=%d\n",
			report.WillAdd, report.Ready, report.Replayed, report.Blocked, report.Failed)
		for _, entry := range report.Items {
			fmt.Fprintf(stdout, "  [%d] %s - %s => %s\n", entry.Index, entry.Artist, entry.Title, entry.Status)
		}
	}
	return exitCode
}

func classifyQueueCLIError(err error) (code string, exitCode int, hint string) {
	switch {
	case errors.Is(err, intakequeue.ErrInvalidConfig):
		return "INVALID_QUEUE_CONFIG", ExitUsage, "检查 --queue-url（须为 https://）与 --queue-token"
	case errors.Is(err, intakequeue.ErrUnauthorized):
		return "QUEUE_AUTH_FAILED", ExitRuntime, "检查 --queue-token / MUSICLIB_INTAKE_QUEUE_TOKEN 是否与 CrateScout 一致"
	case errors.Is(err, intakequeue.ErrUnavailable):
		return "QUEUE_UNAVAILABLE", ExitRuntime, "确认网络连接与 EdgeOne 云端队列服务状态后重试"
	case errors.Is(err, intakequeue.ErrResponseTooLarge):
		return "QUEUE_RESPONSE_TOO_LARGE", ExitRuntime, "云端队列响应超过 15 MiB 上限"
	default:
		return "QUEUE_BAD_RESPONSE", ExitRuntime, "确认 --queue-url 指向正确的 CrateScout 队列服务"
	}
}
