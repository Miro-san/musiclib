package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

const (
	maxCoverFileBytes  = 64 << 20 // 64 MiB
	maxLyricsFileBytes = 4 << 20  // 4 MiB
	envDiscogsToken    = "MUSICLIB_DISCOGS_TOKEN"
)

// galleryCLIDeps allows tests to inject mock HTTP endpoints, clients, and clocks
// without exposing internal flags on the CLI surface.
type galleryCLIDeps struct {
	mbBaseURL        string
	discogsBaseURL   string
	appleBaseURL     string
	lrclibBaseURL    string
	translateBaseURL string
	translateAPIKey  string
	translateModel   string
	minInterval      time.Duration
	retryBase        time.Duration
	httpClient       *http.Client
	coverFetcher     *lookup.CoverFetcher
	prober           core.TagProber
	now              func() time.Time
}

// RunGallery dispatches `musiclib gallery <cover-register|cover-calibrate|lyrics-import|enrich|enrich-batch|sync|status|search-reindex|artist-profile>`.
func RunGallery(args []string, stdout, stderr io.Writer) int {
	return runGalleryWithDeps(args, stdout, stderr, galleryCLIDeps{})
}

func runGalleryWithDeps(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing gallery subcommand",
			"用法: musiclib gallery <cover-register|cover-calibrate|lyrics-import|enrich|enrich-batch|sync|status|search-reindex|artist-profile> ...", ExitUsage)
	}
	switch args[0] {
	case "cover-register":
		return runGalleryCoverRegister(args[1:], stdout, stderr, deps)
	case "cover-calibrate":
		return runGalleryCoverCalibrate(args[1:], stdout, stderr, deps)
	case "lyrics-import":
		return runGalleryLyricsImport(args[1:], stdout, stderr, deps)
	case "enrich":
		return runGalleryEnrich(args[1:], stdout, stderr, deps)
	case "enrich-batch":
		return runGalleryEnrichBatch(args[1:], stdout, stderr, deps)
	case "sync":
		return runGallerySync(args[1:], stdout, stderr, deps)
	case "status":
		return runGalleryStatus(args[1:], stdout, stderr)
	case "search-reindex":
		return runGallerySearchReindex(args[1:], stdout, stderr)
	case "artist-profile":
		return runGalleryArtistProfile(args[1:], stdout, stderr, deps)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown gallery subcommand %q", args[0]),
			"可用子命令: cover-register, cover-calibrate, lyrics-import, enrich, enrich-batch, sync, status, search-reindex, artist-profile", ExitUsage)
	}
}

// resolveCoverRegisterPath validates that filePath resolves to a regular file
// strictly inside coverDir both lexically and after symlink resolution, and
// returns the real path plus its POSIX path relative to coverDir.
func resolveCoverRegisterPath(coverDir, filePath string) (realTarget, relPOSIX string, err error) {
	if strings.TrimSpace(coverDir) == "" || strings.TrimSpace(filePath) == "" {
		return "", "", fmt.Errorf("%w: cover-dir and file are required", core.ErrInvalidInput)
	}
	if strings.ContainsRune(coverDir, 0) || strings.ContainsRune(filePath, 0) {
		return "", "", fmt.Errorf("%w: invalid path containing NUL byte", core.ErrInvalidInput)
	}

	dirInfo, err := os.Stat(coverDir)
	if err != nil || !dirInfo.IsDir() {
		return "", "", fmt.Errorf("cover directory %q does not exist or is not a directory", coverDir)
	}
	realRoot, err := filepath.EvalSymlinks(coverDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve cover directory %q: %w", coverDir, err)
	}
	realRoot = filepath.Clean(realRoot)

	var candidate string
	if filepath.IsAbs(filePath) {
		candidate = filepath.Clean(filePath)
	} else {
		cleanedSlash := strings.ReplaceAll(filePath, "\\", "/")
		for _, seg := range strings.Split(cleanedSlash, "/") {
			if seg == ".." {
				return "", "", fmt.Errorf("cover file path %q escapes cover directory", filePath)
			}
		}
		candidate = filepath.Join(realRoot, filepath.Clean(filepath.FromSlash(cleanedSlash)))
	}

	realTarget, err = filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%w: cover file %q not found", core.ErrNotFound, filePath)
		}
		return "", "", fmt.Errorf("cover file path %q cannot be resolved safely: %w", filePath, err)
	}
	realTarget = filepath.Clean(realTarget)

	relCheck, err := filepath.Rel(realRoot, realTarget)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("cover file path %q escapes cover directory %q", filePath, coverDir)
	}
	info, err := os.Lstat(realTarget)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("cover file %q is not a regular file", filePath)
	}

	relPOSIX = filepath.ToSlash(relCheck)
	if _, status, msg := resolveSafeCoverPath(coverDir, relPOSIX); status != 0 {
		return "", "", fmt.Errorf("cover file path rejected: %s", msg)
	}
	return realTarget, relPOSIX, nil
}

func readFileWithLimit(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %q exceeds maximum allowed size (%d bytes)", path, maxBytes)
	}
	return data, nil
}

func runGalleryCoverRegister(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery cover-register", stderr)
	var dataDir, dbPath, coverDir, releaseID, workID, filePath string
	var asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "root directory containing gallery cover images")
	fsFlags.StringVar(&releaseID, "release", "", "target release ID (mutually exclusive with --work)")
	fsFlags.StringVar(&workID, "work", "", "target gallery_work ID (mutually exclusive with --release)")
	fsFlags.StringVar(&filePath, "file", "", "cover image path (relative to --cover-dir or absolute path inside it)")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery cover-register [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] (--release <id> | --work <id>) --file <path> [--json]"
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
	dbPath = resolvedDB
	coverDir = resolvedCover
	releaseID = strings.TrimSpace(releaseID)
	workID = strings.TrimSpace(workID)
	filePath = strings.TrimSpace(filePath)
	if dbPath == "" || coverDir == "" || filePath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db, --cover-dir (or --data-dir), and --file are required", usage, ExitUsage)
	}
	if (releaseID == "") == (workID == "") {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "exactly one of --release or --work must be specified", usage, ExitUsage)
	}

	realTarget, relPOSIX, err := resolveCoverRegisterPath(coverDir, filePath)
	if err != nil {
		code := "FORBIDDEN"
		if errors.Is(err, core.ErrNotFound) {
			code = "NOT_FOUND"
		} else if errors.Is(err, core.ErrInvalidInput) {
			code = "INVALID_INPUT"
		}
		return writeCLIError(stderr, asJSON, code, err.Error(), "确保封面文件位于 --cover-dir 目录内且不含符号链接逃逸", ExitValidation)
	}

	data, err := readFileWithLimit(realTarget, maxCoverFileBytes)
	if err != nil {
		return writeCLIError(stderr, asJSON, "READ_FAILED", err.Error(), "", ExitRuntime)
	}
	meta, err := gallery.AnalyzeCoverImage(data)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_IMAGE", err.Error(), "仅支持有效的 JPEG 或 PNG 图片", ExitValidation)
	}

	ctx := context.Background()
	db, err := storage.OpenGalleryWriter(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	gStore := storage.NewGalleryStore(db)
	if deps.now != nil {
		gStore.SetClock(deps.now)
	}

	// Read-only existence verification.
	if releaseID != "" {
		if _, err := NewLedgerService(db).GetRelease(ctx, releaseID); err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
	} else {
		if _, err := gStore.GetWork(ctx, workID); err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
	}

	w, h := meta.Width, meta.Height
	saved, created, err := gStore.UpsertCoverByTargetAndSHA256(ctx, storage.GalleryCoverRow{
		WorkID:      workID,
		ReleaseID:   releaseID,
		RelPath:     relPOSIX,
		MimeType:    meta.MimeType,
		Width:       &w,
		Height:      &h,
		DominantRGB: meta.DominantRGB,
		SHA256:      meta.SHA256,
	})
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	if asJSON {
		_ = writeJSON(stdout, map[string]any{
			"cover":   saved,
			"created": created,
		})
		return ExitOK
	}
	action := "已更新"
	if created {
		action = "已注册"
	}
	fmt.Fprintf(stdout, "%s封面: %s（path=%s，%dx%d，dominant_rgb=%s，sha256=%s）\n",
		action, saved.ID, saved.RelPath, meta.Width, meta.Height, saved.DominantRGB, saved.SHA256)
	return ExitOK
}

func runGalleryCoverCalibrate(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery cover-calibrate", stderr)
	var dataDir, dbPath, coverDir, cacheDir, releaseID, releaseAlias, country string
	var force, dryRun, offline, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "root directory containing gallery cover images")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.StringVar(&releaseID, "release-id", "", "target release ID")
	fsFlags.StringVar(&releaseAlias, "release", "", "alias for --release-id")
	fsFlags.StringVar(&country, "country", "", "optional iTunes storefront(s), comma-separated (default: us,de,jp,gb)")
	fsFlags.BoolVar(&force, "force", false, "re-calibrate even when current cover already passes quality checks")
	fsFlags.BoolVar(&dryRun, "dry-run", false, "lookup and verify match without downloading or writing DB/files")
	fsFlags.BoolVar(&offline, "offline", false, "only use cached lookup responses (skip external network calls)")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery cover-calibrate [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] [--cache-dir <dir>] --release-id <id> [--country <de|us,de>] [--force] [--dry-run] [--offline] [--json]"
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
	resolvedCache, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	coverDir = resolvedCover
	cacheDir = resolvedCache
	targetID := strings.TrimSpace(releaseID)
	if targetID == "" {
		targetID = strings.TrimSpace(releaseAlias)
	}
	if dbPath == "" || targetID == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --release-id are required", usage, ExitUsage)
	}
	if !dryRun && coverDir == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--cover-dir (or --data-dir) is required unless --dry-run is set", usage, ExitUsage)
	}

	ctx := context.Background()
	var (
		readDB  *sql.DB
		writeDB *sql.DB
		gWrite  *storage.GalleryStore
	)
	if dryRun {
		readDB, err = storage.OpenQueryOnly(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer readDB.Close()
	} else {
		writeDB, err = storage.OpenGalleryWriter(ctx, dbPath)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		defer writeDB.Close()
		readDB = writeDB
		gWrite = storage.NewGalleryStore(writeDB)
		if deps.now != nil {
			gWrite.SetClock(deps.now)
		}
	}
	gRead := storage.NewGalleryStore(readDB)
	if deps.now != nil {
		gRead.SetClock(deps.now)
	}

	var countries []string
	if strings.TrimSpace(country) != "" {
		countries = []string{country}
	}
	res, err := CalibrateReleaseCover(ctx, NewLedgerService(readDB), gRead, gWrite, CoverCalibrateOptions{
		ReleaseID:    targetID,
		CoverDir:     coverDir,
		Countries:    countries,
		Force:        force,
		DryRun:       dryRun,
		Offline:      offline,
		CacheDir:     cacheDir,
		AppleBaseURL: deps.appleBaseURL,
		HTTPClient:   deps.httpClient,
		CoverFetcher: deps.coverFetcher,
		MinInterval:  deps.minInterval,
		RetryBase:    deps.retryBase,
		Now:          deps.now,
	})
	if err != nil {
		if errors.Is(err, lookup.ErrOfflineOrUnavailable) {
			return writeCLIError(stderr, asJSON, "LOOKUP_OFFLINE", err.Error(), "检查网络连接或稍后重试", ExitRuntime)
		}
		return mapLedgerError(stderr, asJSON, err)
	}

	if asJSON {
		_ = writeJSON(stdout, res)
		return ExitOK
	}
	switch res.Status {
	case "calibrated":
		fmt.Fprintf(stdout, "已校准封面: %s - %s (storefront=%s, %s -> %s, dominant_rgb=%s -> %s, cover_id=%s)\n",
			res.Artist, res.Title, res.Storefront, res.OldDimensions, res.NewDimensions, res.OldDominantRGB, res.NewDominantRGB, res.NewCoverID)
	case "would_calibrate":
		fmt.Fprintf(stdout, "[dry-run] 可校准封面: %s - %s (storefront=%s, matched=%s - %s, url=%s)\n",
			res.Artist, res.Title, res.Storefront, res.MatchedArtist, res.MatchedAlbum, res.ArtworkURL)
	case "not_found":
		fmt.Fprintf(stdout, "未命中严格匹配的 iTunes 封面: %s - %s（已保留原封面）\n", res.Artist, res.Title)
	default:
		fmt.Fprintf(stdout, "跳过封面校准: %s - %s（reason=%s）\n", res.Artist, res.Title, res.Reason)
	}
	return ExitOK
}

type lyricsCandidate struct {
	absPath string
	relPath string
	ext     string
	disc    int
	track   int
	title   string
}

type lyricsSkippedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func runGalleryLyricsImport(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery lyrics-import", stderr)
	var dataDir, dbPath, releaseID, dirPath, filePath string
	var disc, track int
	var asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&releaseID, "release", "", "target release ID")
	fsFlags.StringVar(&dirPath, "dir", "", "album directory to scan read-only for .lrc/.txt files")
	fsFlags.StringVar(&filePath, "file", "", "single .lrc/.txt file to import")
	fsFlags.IntVar(&disc, "disc", 1, "disc number (used with --file)")
	fsFlags.IntVar(&track, "track", 0, "track number (required with --file)")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery lyrics-import [--data-dir <dir>] [--db <db>] --release <id> (--dir <album-dir> | --file <path> --disc <n> --track <n>) [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	setFlags := make(map[string]bool)
	fsFlags.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	resolvedDB, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	releaseID = strings.TrimSpace(releaseID)
	dirPath = strings.TrimSpace(dirPath)
	filePath = strings.TrimSpace(filePath)
	if dbPath == "" || releaseID == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --release are required", usage, ExitUsage)
	}
	if (dirPath == "") == (filePath == "") {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "exactly one of --dir or --file must be specified", usage, ExitUsage)
	}

	skippedFiles := make([]lyricsSkippedFile, 0)
	candidates := make([]lyricsCandidate, 0)
	skippedInvalid := 0

	if filePath != "" {
		if disc < 1 || track < 1 {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--disc and --track must be >= 1 when using --file", usage, ExitUsage)
		}
		info, err := os.Lstat(filePath)
		if err != nil {
			return writeCLIError(stderr, asJSON, "NOT_FOUND", err.Error(), "确认歌词文件存在", ExitValidation)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", fmt.Sprintf("lyrics file %q must be a regular file (not a symlink)", filePath), "", ExitValidation)
		}
		ext := strings.ToLower(filepath.Ext(filePath))
		if ext != ".lrc" && ext != ".txt" {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", fmt.Sprintf("unsupported lyrics extension %q (only .lrc and .txt are supported)", ext), "", ExitUsage)
		}
		stem := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
		title := ""
		if ref, ok := gallery.ParseLyricsFilename(filepath.Base(filePath)); ok {
			title = ref.TrackTitle
		} else {
			title = strings.TrimSpace(stem)
		}
		candidates = append(candidates, lyricsCandidate{
			absPath: filePath,
			relPath: filepath.Base(filePath),
			ext:     ext,
			disc:    disc,
			track:   track,
			title:   title,
		})
	} else {
		if setFlags["disc"] || setFlags["track"] {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--disc and --track cannot be used with --dir", usage, ExitUsage)
		}
		dirInfo, err := os.Lstat(dirPath)
		if err != nil {
			return writeCLIError(stderr, asJSON, "NOT_FOUND", err.Error(), "确认专辑目录存在", ExitValidation)
		}
		if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", fmt.Sprintf("target %q must be a real directory (not a symlink)", dirPath), "", ExitValidation)
		}
		err = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".lrc" && ext != ".txt" {
				return nil
			}
			rel, relErr := filepath.Rel(dirPath, p)
			if relErr != nil {
				return relErr
			}
			relPOSIX := filepath.ToSlash(rel)
			if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
				skippedInvalid++
				skippedFiles = append(skippedFiles, lyricsSkippedFile{Path: relPOSIX, Reason: "symlink_or_non_regular"})
				return nil
			}
			ref, ok := gallery.ParseLyricsFilename(relPOSIX)
			if !ok {
				skippedInvalid++
				skippedFiles = append(skippedFiles, lyricsSkippedFile{Path: relPOSIX, Reason: "unparsed_filename"})
				return nil
			}
			candidates = append(candidates, lyricsCandidate{
				absPath: p,
				relPath: relPOSIX,
				ext:     ext,
				disc:    ref.DiscNumber,
				track:   ref.TrackNumber,
				title:   ref.TrackTitle,
			})
			return nil
		})
		if err != nil {
			return writeCLIError(stderr, asJSON, "SCAN_FAILED", err.Error(), "", ExitValidation)
		}
		sort.Slice(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			if a.disc != b.disc {
				return a.disc < b.disc
			}
			if a.track != b.track {
				return a.track < b.track
			}
			// Prefer .lrc over .txt when both exist for the same (disc, track).
			if a.ext != b.ext {
				return a.ext == ".lrc"
			}
			return a.relPath < b.relPath
		})
	}

	ctx := context.Background()
	db, err := storage.OpenGalleryWriter(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	// Read-only verify release exists.
	if _, err := NewLedgerService(db).GetRelease(ctx, releaseID); err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	gStore := storage.NewGalleryStore(db)
	if deps.now != nil {
		gStore.SetClock(deps.now)
	}

	type trackKey struct{ disc, track int }
	importedKeys := make(map[trackKey]bool)
	imported := 0
	skippedManual := 0

	for _, c := range candidates {
		tk := trackKey{c.disc, c.track}
		if importedKeys[tk] {
			continue
		}
		data, err := readFileWithLimit(c.absPath, maxLyricsFileBytes)
		if err != nil {
			skippedInvalid++
			skippedFiles = append(skippedFiles, lyricsSkippedFile{Path: c.relPath, Reason: "read_failed"})
			continue
		}
		parsed, ok := gallery.ParseLyricsContent(c.ext, string(data))
		if !ok {
			skippedInvalid++
			skippedFiles = append(skippedFiles, lyricsSkippedFile{Path: c.relPath, Reason: "empty_or_invalid"})
			continue
		}
		id, err := core.NewUUIDv4()
		if err != nil {
			return writeCLIError(stderr, asJSON, "RUNTIME_ERROR", err.Error(), "", ExitRuntime)
		}
		saved, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
			ID:          id,
			ReleaseID:   releaseID,
			DiscNumber:  c.disc,
			TrackNumber: c.track,
			TrackTitle:  c.title,
			PlainText:   parsed.PlainText,
			SyncedLRC:   parsed.SyncedLRC,
			Source:      string(gallery.LyricsSourceLocalFile),
		})
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		importedKeys[tk] = true
		if saved.Source == string(gallery.LyricsSourceManual) {
			skippedManual++
			skippedFiles = append(skippedFiles, lyricsSkippedFile{Path: c.relPath, Reason: "protected_manual"})
			continue
		}
		imported++
	}

	if asJSON {
		_ = writeJSON(stdout, map[string]any{
			"release_id":      releaseID,
			"imported":        imported,
			"skipped_manual":  skippedManual,
			"skipped_invalid": skippedInvalid,
			"skipped_files":   skippedFiles,
		})
		return ExitOK
	}
	fmt.Fprintf(stdout, "歌词导入完成（release=%s）: imported=%d，skipped_manual=%d，skipped_invalid=%d\n",
		releaseID, imported, skippedManual, skippedInvalid)
	for _, sf := range skippedFiles {
		fmt.Fprintf(stdout, "  跳过: %s (%s)\n", sf.Path, sf.Reason)
	}
	return ExitOK
}

func runGalleryEnrich(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery enrich", stderr)
	var dataDir, dbPath, releaseID, mbid, discogsToken, repertoire, cacheDir string
	var discogsID int64
	var linkWork, offline, dryRun, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&releaseID, "release", "", "target release ID")
	fsFlags.StringVar(&mbid, "mbid", "", "MusicBrainz release MBID")
	fsFlags.Int64Var(&discogsID, "discogs-id", 0, "Discogs release ID")
	fsFlags.StringVar(&discogsToken, "discogs-token", "", "optional Discogs personal token (defaults to MUSICLIB_DISCOGS_TOKEN)")
	fsFlags.StringVar(&repertoire, "repertoire", "", "optional repertoire override: pop|classical|other")
	fsFlags.BoolVar(&linkWork, "link-work", false, "create/reuse album gallery_works row and bind release if unlinked")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&offline, "offline", false, "read cache only; fail closed on cache miss")
	fsFlags.BoolVar(&dryRun, "dry-run", false, "preview enriched JSON without writing to database")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery enrich [--data-dir <dir>] [--db <db>] --release <id> [--mbid <release-mbid>] [--discogs-id <id>] [--discogs-token <tok>] [--repertoire pop|classical|other] [--link-work] [--cache-dir <dir>] [--offline] [--dry-run] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	setFlags := make(map[string]bool)
	fsFlags.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	resolvedDB, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	cacheDir = resolvedCacheDir
	releaseID = strings.TrimSpace(releaseID)
	mbid = strings.TrimSpace(mbid)
	repertoire = strings.TrimSpace(repertoire)
	discogsToken = strings.TrimSpace(discogsToken)
	if discogsToken == "" {
		discogsToken = strings.TrimSpace(os.Getenv(envDiscogsToken))
	}

	if dbPath == "" || releaseID == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --release are required", usage, ExitUsage)
	}
	hasMBID := mbid != ""
	hasDiscogs := setFlags["discogs-id"]
	if hasMBID == hasDiscogs {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "exactly one of --mbid or --discogs-id must be specified", usage, ExitUsage)
	}
	if hasDiscogs && discogsID <= 0 {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--discogs-id must be a positive integer", usage, ExitUsage)
	}
	if setFlags["repertoire"] && !gallery.ValidRepertoire(gallery.Repertoire(repertoire)) {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", fmt.Sprintf("invalid --repertoire %q", repertoire), "可选值: pop, classical, other", ExitUsage)
	}

	ctx := context.Background()
	var db *sql.DB
	if dryRun {
		db, err = storage.OpenQueryOnly(ctx, dbPath)
	} else {
		db, err = storage.OpenGalleryWriter(ctx, dbPath)
	}
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	// Read-only verify release exists.
	rel, err := NewLedgerService(db).GetRelease(ctx, releaseID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	lookupOpts := lookup.Options{
		CacheDir:   strings.TrimSpace(cacheDir),
		Offline:    offline,
		HTTPClient: deps.httpClient,
		Now:        deps.now,
	}

	var (
		enriched  gallery.EnrichedArchive
		fromCache bool
	)
	if hasMBID {
		lookupOpts.BaseURL = deps.mbBaseURL
		client, cerr := lookup.NewMusicBrainzClient(lookupOpts)
		if cerr != nil {
			return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", cerr.Error(), "", ExitValidation)
		}
		graph, gerr := client.GetReleaseGraph(ctx, mbid)
		if gerr != nil {
			code := "LOOKUP_FAILED"
			if errors.Is(gerr, lookup.ErrOfflineOrUnavailable) {
				code = "LOOKUP_OFFLINE"
			}
			return writeCLIError(stderr, asJSON, code, gerr.Error(), "检查网络或缓存后重试；--offline 仅使用未过期本地缓存", ExitRuntime)
		}
		fromCache = graph.Evidence.FromCache
		enriched, err = gallery.EnrichFromMusicBrainzGraph(graph)
		if err != nil {
			return writeCLIError(stderr, asJSON, "ENRICH_FAILED", err.Error(), "", ExitValidation)
		}
	} else {
		lookupOpts.BaseURL = deps.discogsBaseURL
		client, cerr := lookup.NewDiscogsClient(lookupOpts, discogsToken)
		if cerr != nil {
			return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", cerr.Error(), "", ExitValidation)
		}
		drel, derr := client.GetRelease(ctx, discogsID)
		if derr != nil {
			code := "LOOKUP_FAILED"
			if errors.Is(derr, lookup.ErrOfflineOrUnavailable) {
				code = "LOOKUP_OFFLINE"
			}
			return writeCLIError(stderr, asJSON, code, derr.Error(), "检查网络、Token 或缓存后重试；--offline 仅使用未过期本地缓存", ExitRuntime)
		}
		fromCache = drel.Evidence.FromCache
		enriched, err = gallery.EnrichFromDiscogsRelease(drel)
		if err != nil {
			return writeCLIError(stderr, asJSON, "ENRICH_FAILED", err.Error(), "", ExitValidation)
		}
	}

	if dryRun {
		preview := map[string]any{
			"dry_run":        true,
			"release_id":     releaseID,
			"archive_source": enriched.ArchiveSource,
			"from_cache":     fromCache,
			"tracks":         enriched.Tracks,
			"credits":        enriched.Credits,
			"tracklist_json": enriched.TracklistJSON,
			"credits_json":   enriched.CreditsJSON,
			"link_work":      linkWork,
		}
		if setFlags["repertoire"] {
			preview["repertoire"] = repertoire
		}
		_ = writeJSON(stdout, preview)
		return ExitOK
	}

	gStore := storage.NewGalleryStore(db)
	if deps.now != nil {
		gStore.SetClock(deps.now)
	}

	src := enriched.ArchiveSource
	patch := storage.GalleryReleaseArchiveCachePatch{
		ReleaseID:     releaseID,
		ArchiveSource: &src,
	}
	if enriched.TracklistJSON != "" {
		tl := enriched.TracklistJSON
		patch.TracklistJSON = &tl
	}
	if enriched.CreditsJSON != "" {
		cr := enriched.CreditsJSON
		patch.CreditsJSON = &cr
	}

	profile, err := gStore.UpsertReleaseArchiveCache(ctx, patch)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if setFlags["repertoire"] {
		profile, err = gStore.SetReleaseRepertoire(ctx, releaseID, repertoire)
		if err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
	}

	var linked *storage.LinkReleaseAlbumWorkResult
	if linkWork {
		res, lerr := gStore.LinkReleaseToAlbumWork(ctx, storage.LinkReleaseAlbumWorkParams{
			ReleaseID:        releaseID,
			Title:            rel.Title,
			PrimaryArtistID:  primaryArtistIDFromRelease(rel),
			FirstReleaseYear: rel.ReleaseYear,
			FirstReleaseDate: rel.ReleaseDateText,
		})
		if lerr != nil {
			return mapLedgerError(stderr, asJSON, lerr)
		}
		linked = &res
	}

	if asJSON {
		out := map[string]any{
			"dry_run":        false,
			"release_id":     releaseID,
			"archive_source": enriched.ArchiveSource,
			"from_cache":     fromCache,
			"track_count":    len(enriched.Tracks),
			"credit_count":   len(enriched.Credits),
			"profile":        profile,
		}
		if linked != nil {
			out["linked_work"] = linked
		}
		_ = writeJSON(stdout, out)
		return ExitOK
	}
	fmt.Fprintf(stdout, "已补全展厅档案（release=%s，source=%s，repertoire=%s）: tracks=%d，credits=%d，from_cache=%v\n",
		releaseID, enriched.ArchiveSource, profile.Repertoire, len(enriched.Tracks), len(enriched.Credits), fromCache)
	if linked != nil {
		state := "复用"
		if linked.AlreadyLinked {
			state = "已绑定（跳过）"
		} else if linked.WorkCreated {
			state = "新建并绑定"
		} else {
			state = "复用并绑定"
		}
		fmt.Fprintf(stdout, "  关联作品: %s（work_id=%s，recording_id=%s）\n", state, linked.Work.ID, linked.Recording.ID)
	}
	return ExitOK
}

func primaryArtistIDFromRelease(rel core.Release) string {
	bestMainPos := int(^uint(0) >> 1)
	bestMain := ""
	bestAnyPos := int(^uint(0) >> 1)
	bestAny := ""
	for _, ra := range rel.Artists {
		id := strings.TrimSpace(ra.ArtistID)
		if id == "" {
			continue
		}
		if ra.Position < bestAnyPos {
			bestAnyPos = ra.Position
			bestAny = id
		}
		if ra.Role == core.RoleMain && ra.Position < bestMainPos {
			bestMainPos = ra.Position
			bestMain = id
		}
	}
	if bestMain != "" {
		return bestMain
	}
	return bestAny
}

func runGalleryStatus(args []string, stdout, stderr io.Writer) int {
	fsFlags := newFlagSet("gallery status", stderr)
	var dataDir, dbPath string
	var asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path (opened read-only)")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery status [--data-dir <dir>] [--db <db>] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db or --data-dir is required", usage, ExitUsage)
	}

	ctx := context.Background()
	db, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	st, err := storage.NewGalleryStore(db).GetGalleryIngestStatus(ctx)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, st)
		return ExitOK
	}
	fmt.Fprintf(stdout, "展厅喂数状态（活跃发行 %d）:\n", st.ActiveReleases)
	fmt.Fprintf(stdout, "  已关联 gallery_works: %d\n", st.LinkedWorkReleases)
	fmt.Fprintf(stdout, "  已注册封面: %d（含主色 dominant_rgb: %d）\n", st.ReleasesWithCover, st.ReleasesWithDominantRGB)
	fmt.Fprintf(stdout, "  已有曲目表: %d，已有 Credits: %d\n", st.ReleasesWithTracklist, st.ReleasesWithCredits)
	fmt.Fprintf(stdout, "  已有歌词发行: %d（曲目数: %d，已翻译曲目数: %d）\n", st.ReleasesWithLyrics, st.LyricTracks, st.TranslatedLyricTracks)
	return ExitOK
}

func runGallerySearchReindex(args []string, stdout, stderr io.Writer) int {
	fsFlags := newFlagSet("gallery search-reindex", stderr)
	var dataDir, dbPath string
	var asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery search-reindex [--data-dir <dir>] [--db <db>] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}
	dbPath, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db or --data-dir is required", usage, ExitUsage)
	}

	ctx := context.Background()
	db, err := storage.OpenGalleryWriter(ctx, dbPath)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	stats, err := storage.NewGalleryStore(db).RebuildSearchIndex(ctx)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if asJSON {
		_ = writeJSON(stdout, stats)
		return ExitOK
	}
	fmt.Fprintf(stdout, "FTS5 搜索索引已重建（总计 %d）: works=%d albums=%d people=%d catalogs=%d\n",
		stats.Total, stats.Works, stats.Albums, stats.People, stats.Catalogs)
	return ExitOK
}
