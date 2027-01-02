package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

type rootMappingFlag struct {
	entries []string
}

func (f *rootMappingFlag) String() string {
	return strings.Join(f.entries, ",")
}

func (f *rootMappingFlag) Set(val string) error {
	f.entries = append(f.entries, val)
	return nil
}

type syncReleaseReport struct {
	ReleaseID            string   `json:"release_id"`
	Title                string   `json:"title"`
	RootID               string   `json:"root_id"`
	RelDir               string   `json:"rel_dir"`
	Status               string   `json:"status"` // synced | skipped_unmapped_root | error
	Error                string   `json:"error,omitempty"`
	CoverAction          string   `json:"cover_action,omitempty"` // registered | updated | none | error
	CoverSource          string   `json:"cover_source,omitempty"` // external:<name> | embedded:<rel>
	CoverID              string   `json:"cover_id,omitempty"`
	CoverRelPath         string   `json:"cover_rel_path,omitempty"`
	CoverCacheAction     string   `json:"cover_cache_action,omitempty"` // written | reused | preview
	DominantRGB          string   `json:"dominant_rgb,omitempty"`
	TrackCount           int      `json:"track_count"`
	TracklistAction      string   `json:"tracklist_action,omitempty"` // updated | preserved | none | preview
	LyricsLocalFile      int      `json:"lyrics_local_file"`
	LyricsEmbeddedTag    int      `json:"lyrics_embedded_tag"`
	LyricsSkippedManual  int      `json:"lyrics_skipped_manual"`
	LyricsSkippedLocal   int      `json:"lyrics_skipped_local_file"`
	LyricsSkippedInvalid int      `json:"lyrics_skipped_invalid"`
	WorkAction           string   `json:"work_action,omitempty"` // linked_new | linked_reused | already_linked | skipped_classical | none | preview
	WorkID               string   `json:"work_id,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
}

type syncSummaryReport struct {
	DryRun               bool                `json:"dry_run"`
	TotalReleases        int                 `json:"total_releases"`
	SyncedReleases       int                 `json:"synced_releases"`
	SkippedUnmappedRoot  int                 `json:"skipped_unmapped_root"`
	FailedReleases       int                 `json:"failed_releases"`
	CoversRegistered     int                 `json:"covers_registered"`
	CoversUpdated        int                 `json:"covers_updated"`
	CoversFromExternal   int                 `json:"covers_from_external"`
	CoversFromEmbedded   int                 `json:"covers_from_embedded"`
	TracklistsUpdated    int                 `json:"tracklists_updated"`
	TracklistsPreserved  int                 `json:"tracklists_preserved"`
	LyricsLocalFile      int                 `json:"lyrics_local_file"`
	LyricsEmbeddedTag    int                 `json:"lyrics_embedded_tag"`
	LyricsSkippedManual  int                 `json:"lyrics_skipped_manual"`
	LyricsSkippedLocal   int                 `json:"lyrics_skipped_local_file"`
	LyricsSkippedInvalid int                 `json:"lyrics_skipped_invalid"`
	WorksLinked          int                 `json:"works_linked"`
	Releases             []syncReleaseReport `json:"releases"`
}

type syncAudioFile struct {
	absPath string
	relPath string
}

func parseSyncRootMappings(entries []string) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("%w: at least one --root <root_id=abs_path> is required", core.ErrInvalidInput)
	}
	roots := make(map[string]string, len(entries))
	for _, entry := range entries {
		if strings.ContainsRune(entry, 0) {
			return nil, fmt.Errorf("%w: --root contains NUL byte", core.ErrInvalidInput)
		}
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 || idx == len(entry)-1 {
			return nil, fmt.Errorf("%w: invalid --root %q (expected <root_id=abs_path>)", core.ErrInvalidInput, entry)
		}
		rootID := strings.TrimSpace(entry[:idx])
		rawPath := strings.TrimSpace(entry[idx+1:])
		if rootID == "" || rawPath == "" {
			return nil, fmt.Errorf("%w: invalid --root %q (root_id and abs_path must be non-empty)", core.ErrInvalidInput, entry)
		}
		if _, dup := roots[rootID]; dup {
			return nil, fmt.Errorf("%w: duplicate --root id %q", core.ErrInvalidInput, rootID)
		}
		if !filepath.IsAbs(rawPath) {
			return nil, fmt.Errorf("%w: --root %q path %q must be an absolute path", core.ErrInvalidInput, rootID, rawPath)
		}
		cleanedSlash := strings.ReplaceAll(rawPath, "\\", "/")
		for _, seg := range strings.Split(cleanedSlash, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("%w: --root %q path %q must not contain '..'", core.ErrInvalidInput, rootID, rawPath)
			}
		}
		info, err := os.Stat(rawPath)
		if err != nil {
			return nil, fmt.Errorf("%w: --root %q path %q is unavailable: %v", core.ErrNotFound, rootID, rawPath, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%w: --root %q path %q is not a directory", core.ErrInvalidInput, rootID, rawPath)
		}
		realPath, err := filepath.EvalSymlinks(rawPath)
		if err != nil {
			return nil, fmt.Errorf("%w: resolve --root %q path %q: %v", core.ErrInvalidInput, rootID, rawPath, err)
		}
		roots[rootID] = filepath.Clean(realPath)
	}
	return roots, nil
}

func resolveSafeAlbumDir(realRoot, relDir string) (string, error) {
	if strings.ContainsRune(relDir, 0) {
		return "", errors.New("rel_dir contains NUL byte")
	}
	slash := strings.ReplaceAll(strings.TrimSpace(relDir), "\\", "/")
	if slash == "" || strings.HasPrefix(slash, "/") || filepath.IsAbs(relDir) {
		return "", fmt.Errorf("rel_dir %q must be a relative path inside root", relDir)
	}
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return "", fmt.Errorf("rel_dir %q escapes storage root", relDir)
		}
	}
	cleanRel := filepath.Clean(filepath.FromSlash(slash))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("rel_dir %q escapes storage root", relDir)
	}
	candidate := filepath.Join(realRoot, cleanRel)
	linfo, err := os.Lstat(candidate)
	if err != nil {
		return "", fmt.Errorf("album directory %q unavailable: %w", relDir, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("album directory %q must not be a symbolic link", relDir)
	}
	if !linfo.IsDir() {
		return "", fmt.Errorf("album path %q is not a directory", relDir)
	}
	realAlbum, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve album directory %q: %w", relDir, err)
	}
	realAlbum = filepath.Clean(realAlbum)
	relCheck, err := filepath.Rel(realRoot, realAlbum)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("album directory %q escapes storage root", relDir)
	}
	return realAlbum, nil
}

func validateCoverDirForSync(coverDir string) error {
	if strings.TrimSpace(coverDir) == "" {
		return fmt.Errorf("%w: --cover-dir is required", core.ErrInvalidInput)
	}
	if strings.ContainsRune(coverDir, 0) {
		return fmt.Errorf("%w: --cover-dir contains NUL byte", core.ErrInvalidInput)
	}
	info, err := os.Stat(coverDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect --cover-dir %q: %w", coverDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: --cover-dir %q is not a directory", core.ErrInvalidInput, coverDir)
	}
	return nil
}

func writeCoverCacheAtomic(coverDir, relPOSIX string, data []byte, expectedSHA string) (action string, err error) {
	if strings.ContainsRune(relPOSIX, 0) || strings.HasPrefix(relPOSIX, "/") {
		return "", fmt.Errorf("invalid cache relative path %q", relPOSIX)
	}
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		return "", fmt.Errorf("create cover directory %q: %w", coverDir, err)
	}
	realRoot, err := filepath.EvalSymlinks(coverDir)
	if err != nil {
		return "", fmt.Errorf("resolve cover directory %q: %w", coverDir, err)
	}
	realRoot = filepath.Clean(realRoot)

	dst := filepath.Join(realRoot, filepath.FromSlash(relPOSIX))
	relCheck, err := filepath.Rel(realRoot, dst)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("cover cache path %q escapes cover directory", relPOSIX)
	}

	parentDir := filepath.Dir(dst)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", fmt.Errorf("create cover cache subdir %q: %w", parentDir, err)
	}

	// Verify target path if it already exists: reuse only when it is a regular
	// file inside coverDir with identical SHA-256 digest.
	if existingPath, status, _ := resolveSafeCoverPath(coverDir, relPOSIX); status == 0 {
		existingBytes, rerr := readFileWithLimit(existingPath, maxCoverFileBytes)
		if rerr == nil {
			sum := sha256.Sum256(existingBytes)
			if strings.EqualFold(hex.EncodeToString(sum[:]), expectedSHA) {
				return "reused", nil
			}
		}
	}

	tmp, err := os.CreateTemp(parentDir, ".cover-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp cover file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write temp cover file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("sync temp cover file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp cover file: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return "", fmt.Errorf("chmod temp cover file: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return "", fmt.Errorf("rename temp cover file into cache: %w", err)
	}
	cleanup = false

	if _, status, msg := resolveSafeCoverPath(coverDir, relPOSIX); status != 0 {
		return "", fmt.Errorf("cached cover path verification failed: %s", msg)
	}
	return "written", nil
}

func lyricsSourceRank(src string) int {
	switch src {
	case string(gallery.LyricsSourceManual):
		return 4
	case string(gallery.LyricsSourceLocalFile):
		return 3
	case string(gallery.LyricsSourceEmbeddedTag):
		return 2
	case string(gallery.LyricsSourceLRCLIB):
		return 1
	default:
		return 0
	}
}

func scanAlbumForSync(albumDir string) (topFiles []string, audioFiles []syncAudioFile, lyricsFiles []lyricsCandidate, err error) {
	entries, err := os.ReadDir(albumDir)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read album directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			continue
		}
		topFiles = append(topFiles, entry.Name())
	}

	err = filepath.WalkDir(albumDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Type()&os.ModeSymlink != 0 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(albumDir, p)
		if rerr != nil {
			return rerr
		}
		relPOSIX := filepath.ToSlash(rel)
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if gallery.IsSyncAudioExt(ext) {
			audioFiles = append(audioFiles, syncAudioFile{absPath: p, relPath: relPOSIX})
			return nil
		}
		if ext == ".lrc" || ext == ".txt" {
			if ref, ok := gallery.ParseLyricsFilename(relPOSIX); ok {
				lyricsFiles = append(lyricsFiles, lyricsCandidate{
					absPath: p,
					relPath: relPOSIX,
					ext:     ext,
					disc:    ref.DiscNumber,
					track:   ref.TrackNumber,
					title:   ref.TrackTitle,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}

	sort.Slice(audioFiles, func(i, j int) bool {
		return audioFiles[i].relPath < audioFiles[j].relPath
	})
	sort.Slice(lyricsFiles, func(i, j int) bool {
		a, b := lyricsFiles[i], lyricsFiles[j]
		if a.disc != b.disc {
			return a.disc < b.disc
		}
		if a.track != b.track {
			return a.track < b.track
		}
		if a.ext != b.ext {
			return a.ext == ".lrc"
		}
		return a.relPath < b.relPath
	})
	return topFiles, audioFiles, lyricsFiles, nil
}

func runGallerySync(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery sync", stderr)
	var dataDir, dbPath, coverDir, releaseID, reportOut string
	var rootsFlag rootMappingFlag
	var linkWorks, dryRun, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "cover cache directory (content-addressed writes)")
	fsFlags.StringVar(&reportOut, "report-out", "", "optional diagnostic_report/v1 JSON path (defaults to <data-dir>/reports/gallery-sync-<ts>.json when not --dry-run)")
	fsFlags.Var(&rootsFlag, "root", "mapping root_id=abs_path (repeatable)")
	fsFlags.StringVar(&releaseID, "release", "", "optional single release ID to sync")
	fsFlags.BoolVar(&linkWorks, "link-works", false, "link unlinked non-classical releases to album gallery_works")
	fsFlags.BoolVar(&dryRun, "dry-run", false, "read-only preview without writing database, cover cache, or automatic reports")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery sync [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] [--report-out <path>] --root <root_id=abs_path> [--root <root_id2=abs_path2>...] [--release <id>] [--link-works] [--dry-run] [--json]"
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
	dbPath = resolvedDB
	coverDir = resolvedCover
	releaseID = strings.TrimSpace(releaseID)
	if dbPath == "" || coverDir == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db and --cover-dir (or --data-dir) are required", usage, ExitUsage)
	}
	nowFn := time.Now
	if deps.now != nil {
		nowFn = deps.now
	}
	// Owner decision: gallery sync --dry-run stays strictly zero-write unless explicit --report-out.
	reportPath, reportEnsureDir, err := resolveReportOutPath(reportOut, layout, hasDataDir, !dryRun, "gallery-sync", nowFn())
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	if err := validateCoverDirForSync(coverDir); err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	rootMap, err := parseSyncRootMappings(rootsFlag.entries)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitValidation)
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

	gStore := storage.NewGalleryStore(db)
	if deps.now != nil {
		gStore.SetClock(deps.now)
	}

	snapshot, err := gStore.LoadGallerySyncSnapshot(ctx, releaseID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if releaseID != "" && len(snapshot.Releases) == 0 {
		if _, gerr := NewLedgerService(db).GetRelease(ctx, releaseID); gerr != nil {
			return mapLedgerError(stderr, asJSON, gerr)
		}
	}

	prober := deps.prober
	proberInitErr := error(nil)
	getProber := func() (core.TagProber, error) {
		if prober != nil || proberInitErr != nil {
			return prober, proberInitErr
		}
		p, perr := ffprobe.NewDefault()
		if perr != nil {
			proberInitErr = perr
			return nil, perr
		}
		prober = p
		return prober, nil
	}

	summary := syncSummaryReport{
		DryRun:        dryRun,
		TotalReleases: len(snapshot.Releases),
		Releases:      make([]syncReleaseReport, 0, len(snapshot.Releases)),
	}

	for _, rel := range snapshot.Releases {
		rep := syncReleaseReport{
			ReleaseID: rel.ReleaseID,
			Title:     rel.Title,
			RootID:    rel.RootID,
			RelDir:    rel.RelDir,
		}

		realRoot, ok := rootMap[rel.RootID]
		if !ok {
			rep.Status = "skipped_unmapped_root"
			summary.SkippedUnmappedRoot++
			summary.Releases = append(summary.Releases, rep)
			continue
		}

		albumDir, err := resolveSafeAlbumDir(realRoot, rel.RelDir)
		if err != nil {
			rep.Status = "error"
			rep.Error = err.Error()
			summary.FailedReleases++
			summary.Releases = append(summary.Releases, rep)
			continue
		}

		topFiles, audioFiles, lyricsFiles, err := scanAlbumForSync(albumDir)
		if err != nil {
			rep.Status = "error"
			rep.Error = err.Error()
			summary.FailedReleases++
			summary.Releases = append(summary.Releases, rep)
			continue
		}

		// Step 1: Cover discovery, safe content-addressed cache, dominant RGB.
		var (
			coverData   []byte
			coverMeta   gallery.CoverMetadata
			coverSource string
		)
		for _, candName := range gallery.RankExternalCoverCandidates(topFiles) {
			candPath := filepath.Join(albumDir, candName)
			linfo, lerr := os.Lstat(candPath)
			if lerr != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
				continue
			}
			data, rerr := readFileWithLimit(candPath, maxCoverFileBytes)
			if rerr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("cover read %s: %v", candName, rerr))
				continue
			}
			meta, merr := gallery.AnalyzeCoverImage(data)
			if merr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("cover analyze %s: %v", candName, merr))
				continue
			}
			coverData = data
			coverMeta = meta
			coverSource = "external:" + candName
			break
		}
		if len(coverData) == 0 && len(audioFiles) > 0 {
			firstAudio := audioFiles[0]
			if embData, eerr := rawmeta.ExtractPrimaryCover(firstAudio.absPath); eerr == nil && len(embData) > 0 {
				if meta, merr := gallery.AnalyzeCoverImage(embData); merr == nil {
					coverData = embData
					coverMeta = meta
					coverSource = "embedded:" + firstAudio.relPath
				} else {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("embedded cover analyze %s: %v", firstAudio.relPath, merr))
				}
			} else if eerr != nil && !errors.Is(eerr, rawmeta.ErrNoEmbeddedCover) {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("embedded cover extract %s: %v", firstAudio.relPath, eerr))
			}
		}

		if len(coverData) > 0 {
			relCachePath, cerr := gallery.CoverCacheRelPath(coverMeta.SHA256, coverMeta.MimeType)
			if cerr != nil {
				rep.CoverAction = "error"
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("cover cache path: %v", cerr))
			} else {
				rep.CoverSource = coverSource
				rep.CoverRelPath = relCachePath
				rep.DominantRGB = coverMeta.DominantRGB
				if strings.HasPrefix(coverSource, "external:") {
					summary.CoversFromExternal++
				} else {
					summary.CoversFromEmbedded++
				}
				if dryRun {
					rep.CoverAction = "registered"
					rep.CoverCacheAction = "preview"
					summary.CoversRegistered++
				} else {
					cacheAction, werr := writeCoverCacheAtomic(coverDir, relCachePath, coverData, coverMeta.SHA256)
					if werr != nil {
						rep.CoverAction = "error"
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("cover cache write: %v", werr))
					} else {
						rep.CoverCacheAction = cacheAction
						w, h := coverMeta.Width, coverMeta.Height
						savedCov, created, uerr := gStore.UpsertCoverByTargetAndSHA256(ctx, storage.GalleryCoverRow{
							ReleaseID:   rel.ReleaseID,
							RelPath:     relCachePath,
							MimeType:    coverMeta.MimeType,
							Width:       &w,
							Height:      &h,
							DominantRGB: coverMeta.DominantRGB,
							SHA256:      coverMeta.SHA256,
						})
						if uerr != nil {
							rep.CoverAction = "error"
							rep.Warnings = append(rep.Warnings, fmt.Sprintf("cover upsert: %v", uerr))
						} else {
							rep.CoverID = savedCov.ID
							if created {
								rep.CoverAction = "registered"
								summary.CoversRegistered++
							} else {
								rep.CoverAction = "updated"
								summary.CoversUpdated++
							}
						}
					}
				}
			}
		} else {
			rep.CoverAction = "none"
		}

		// Step 2: Local audio tags -> offline tracklist_json.
		var resolvedTracks []gallery.LocalAudioTrackResult
		var tracklistJSON string
		if len(audioFiles) > 0 {
			p, perr := getProber()
			if perr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("ffprobe unavailable: %v", perr))
			} else {
				inputs := make([]gallery.LocalAudioTrackInput, 0, len(audioFiles))
				for _, af := range audioFiles {
					probeRes, rerr := p.Probe(ctx, af.absPath)
					if rerr != nil {
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("probe %s: %v", af.relPath, rerr))
						continue
					}
					inputs = append(inputs, gallery.ParseLocalAudioTrackInput(af.relPath, probeRes))
				}
				built, tlJSON, berr := gallery.BuildLocalTracklistWithAlbumArtist(inputs, rel.PrimaryArtistName)
				if berr != nil {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("build tracklist: %v", berr))
				} else {
					resolvedTracks = built
					tracklistJSON = tlJSON
				}
			}
		}
		rep.TrackCount = len(resolvedTracks)

		if !gallery.ShouldOverwriteLocalTracklist(rel.TracklistJSON, rel.ArchiveSource) {
			rep.TracklistAction = "preserved"
			summary.TracklistsPreserved++
		} else if tracklistJSON != "" {
			if dryRun {
				rep.TracklistAction = "preview"
				summary.TracklistsUpdated++
			} else {
				src := gallery.ArchiveSourceLocalAudio
				if _, uerr := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
					ReleaseID:     rel.ReleaseID,
					TracklistJSON: &tracklistJSON,
					ArchiveSource: &src,
				}); uerr != nil {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("tracklist upsert: %v", uerr))
				} else {
					rep.TracklistAction = "updated"
					summary.TracklistsUpdated++
				}
			}
		} else {
			rep.TracklistAction = "none"
		}

		// Step 3: Dual-path lyrics sync (manual > local_file > embedded_tag).
		existingLyrics := snapshot.ExistingLyrics[rel.ReleaseID]
		localHit := make(map[storage.GalleryLyricTrackKey]bool)

		for _, cand := range lyricsFiles {
			tk := storage.GalleryLyricTrackKey{DiscNumber: cand.disc, TrackNumber: cand.track}
			if localHit[tk] {
				continue
			}
			data, rerr := readFileWithLimit(cand.absPath, maxLyricsFileBytes)
			if rerr != nil {
				rep.LyricsSkippedInvalid++
				summary.LyricsSkippedInvalid++
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("lyrics read %s: %v", cand.relPath, rerr))
				continue
			}
			parsed, ok := gallery.ParseLyricsContent(cand.ext, string(data))
			if !ok {
				rep.LyricsSkippedInvalid++
				summary.LyricsSkippedInvalid++
				continue
			}
			localHit[tk] = true

			if dryRun {
				if existingLyrics[tk] == string(gallery.LyricsSourceManual) {
					rep.LyricsSkippedManual++
					summary.LyricsSkippedManual++
				} else {
					rep.LyricsLocalFile++
					summary.LyricsLocalFile++
				}
				continue
			}
			id, idErr := core.NewUUIDv4()
			if idErr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("lyrics id %s: %v", cand.relPath, idErr))
				continue
			}
			saved, uerr := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
				ID:          id,
				ReleaseID:   rel.ReleaseID,
				DiscNumber:  cand.disc,
				TrackNumber: cand.track,
				TrackTitle:  cand.title,
				PlainText:   parsed.PlainText,
				SyncedLRC:   parsed.SyncedLRC,
				Source:      string(gallery.LyricsSourceLocalFile),
			})
			if uerr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("lyrics upsert %s: %v", cand.relPath, uerr))
				continue
			}
			if saved.Source == string(gallery.LyricsSourceManual) {
				rep.LyricsSkippedManual++
				summary.LyricsSkippedManual++
			} else {
				rep.LyricsLocalFile++
				summary.LyricsLocalFile++
			}
		}

		for _, tr := range resolvedTracks {
			tk := storage.GalleryLyricTrackKey{DiscNumber: tr.DiscNumber, TrackNumber: tr.TrackNumber}
			if localHit[tk] {
				continue
			}
			rawLyric, found := gallery.ExtractEmbeddedLyricsTag(tr.RawTags)
			if !found {
				continue
			}
			parsed, ok := gallery.ParseEmbeddedLyrics(rawLyric)
			if !ok {
				rep.LyricsSkippedInvalid++
				summary.LyricsSkippedInvalid++
				continue
			}
			if dryRun {
				existingSrc := existingLyrics[tk]
				switch {
				case existingSrc == string(gallery.LyricsSourceManual):
					rep.LyricsSkippedManual++
					summary.LyricsSkippedManual++
				case existingSrc == string(gallery.LyricsSourceLocalFile):
					rep.LyricsSkippedLocal++
					summary.LyricsSkippedLocal++
				case lyricsSourceRank(string(gallery.LyricsSourceEmbeddedTag)) >= lyricsSourceRank(existingSrc):
					rep.LyricsEmbeddedTag++
					summary.LyricsEmbeddedTag++
				}
				continue
			}
			id, idErr := core.NewUUIDv4()
			if idErr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("embedded lyrics id d%dt%d: %v", tr.DiscNumber, tr.TrackNumber, idErr))
				continue
			}
			saved, uerr := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
				ID:          id,
				ReleaseID:   rel.ReleaseID,
				DiscNumber:  tr.DiscNumber,
				TrackNumber: tr.TrackNumber,
				TrackTitle:  tr.Title,
				PlainText:   parsed.PlainText,
				SyncedLRC:   parsed.SyncedLRC,
				Source:      string(gallery.LyricsSourceEmbeddedTag),
			})
			if uerr != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("embedded lyrics upsert d%dt%d: %v", tr.DiscNumber, tr.TrackNumber, uerr))
				continue
			}
			switch saved.Source {
			case string(gallery.LyricsSourceManual):
				rep.LyricsSkippedManual++
				summary.LyricsSkippedManual++
			case string(gallery.LyricsSourceLocalFile):
				rep.LyricsSkippedLocal++
				summary.LyricsSkippedLocal++
			default:
				rep.LyricsEmbeddedTag++
				summary.LyricsEmbeddedTag++
			}
		}

		// Step 4: Optional album work linking (never link classical releases).
		if linkWorks {
			if rel.HasLinkedWork {
				rep.WorkAction = "already_linked"
			} else if rel.Repertoire == string(gallery.RepertoireClassical) {
				rep.WorkAction = "skipped_classical"
			} else if dryRun {
				rep.WorkAction = "preview"
				summary.WorksLinked++
			} else {
				linked, lerr := gStore.LinkReleaseToAlbumWork(ctx, storage.LinkReleaseAlbumWorkParams{
					ReleaseID:        rel.ReleaseID,
					Title:            rel.Title,
					PrimaryArtistID:  rel.PrimaryArtistID,
					FirstReleaseYear: rel.ReleaseYear,
					FirstReleaseDate: rel.ReleaseDateText,
				})
				if lerr != nil {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("link work: %v", lerr))
				} else {
					rep.WorkID = linked.Work.ID
					switch {
					case linked.AlreadyLinked:
						rep.WorkAction = "already_linked"
					case linked.WorkCreated:
						rep.WorkAction = "linked_new"
						summary.WorksLinked++
					default:
						rep.WorkAction = "linked_reused"
						summary.WorksLinked++
					}
				}
			}
		} else {
			rep.WorkAction = "none"
		}

		if rep.Status == "" {
			rep.Status = "synced"
			summary.SyncedReleases++
		}
		summary.Releases = append(summary.Releases, rep)
	}

	var diagReport *DiagnosticReport
	if reportPath != "" {
		dr := buildGallerySyncDiagnosticReport(summary, nowFn())
		if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
			return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
		}
		diagReport = &dr
	}

	if asJSON {
		_ = writeJSON(stdout, summary)
		if releaseID != "" && summary.FailedReleases > 0 {
			return ExitValidation
		}
		return ExitOK
	}

	mode := ""
	if dryRun {
		mode = "（dry-run 预览，未写入数据库或封面缓存）"
	}
	fmt.Fprintf(stdout, "展厅离线同步完成%s: 扫描 %d 张，成功 %d，跳过未映射 root %d，失败 %d\n",
		mode, summary.TotalReleases, summary.SyncedReleases, summary.SkippedUnmappedRoot, summary.FailedReleases)
	fmt.Fprintf(stdout, "  封面: 新增 %d / 更新 %d（外置 %d，内嵌 %d）\n",
		summary.CoversRegistered, summary.CoversUpdated, summary.CoversFromExternal, summary.CoversFromEmbedded)
	fmt.Fprintf(stdout, "  曲目表: 写入 %d / 保留外部档案 %d\n",
		summary.TracklistsUpdated, summary.TracklistsPreserved)
	fmt.Fprintf(stdout, "  歌词: local_file %d / embedded_tag %d（保护 manual %d，保护 local_file %d，跳过无效 %d）\n",
		summary.LyricsLocalFile, summary.LyricsEmbeddedTag, summary.LyricsSkippedManual, summary.LyricsSkippedLocal, summary.LyricsSkippedInvalid)
	if linkWorks {
		fmt.Fprintf(stdout, "  关联作品: %d\n", summary.WorksLinked)
	}
	for _, r := range summary.Releases {
		if r.Status != "synced" {
			fmt.Fprintf(stdout, "  [%s] %s (%s): root=%s rel_dir=%s %s\n",
				r.Status, r.Title, r.ReleaseID, r.RootID, r.RelDir, r.Error)
		}
	}
	if diagReport != nil {
		fmt.Fprintf(stdout, "诊断报告: %s（异常 %d 条）\n", reportPath, diagReport.Summary.IssueCount)
	}
	if !dryRun && summary.SyncedReleases > 0 {
		if hasDataDir {
			fmt.Fprintf(stdout, "下一步: 运行 `musiclib gallery search-reindex --data-dir %s` 更新全库搜索索引\n", ShellQuote(layout.Root))
		} else {
			fmt.Fprintf(stdout, "下一步: 运行 `musiclib gallery search-reindex --db %s` 更新全库搜索索引\n", ShellQuote(dbPath))
		}
	}
	if releaseID != "" && summary.FailedReleases > 0 {
		return ExitValidation
	}
	return ExitOK
}

func buildGallerySyncDiagnosticReport(summary syncSummaryReport, now time.Time) DiagnosticReport {
	issues := make([]DiagnosticIssue, 0)
	for _, r := range summary.Releases {
		src := r.RelDir
		if r.RootID != "" && r.RelDir != "" {
			src = r.RootID + ":" + r.RelDir
		}
		hint := ""
		if r.ReleaseID != "" {
			hint = fmt.Sprintf("musiclib gallery sync --release %s", r.ReleaseID)
		}
		if r.Status == "error" || r.Status == "skipped_unmapped_root" {
			msg := r.Error
			if msg == "" {
				msg = r.Status
			}
			issues = append(issues, DiagnosticIssue{
				Category:   DiagProcessingFailure,
				Severity:   "error",
				ReleaseID:  r.ReleaseID,
				SourcePath: src,
				Title:      r.Title,
				Code:       strings.ToUpper(r.Status),
				Message:    msg,
				RetryHint:  hint,
			})
			continue
		}
		if r.CoverAction == "none" || r.CoverAction == "error" {
			sev := "warn"
			msg := "未找到可用外置或内嵌封面"
			if r.CoverAction == "error" {
				sev = "error"
				msg = "封面处理或写入失败"
			}
			issues = append(issues, DiagnosticIssue{
				Category:   DiagMissingCover,
				Severity:   sev,
				ReleaseID:  r.ReleaseID,
				SourcePath: src,
				Title:      r.Title,
				Code:       "COVER_" + strings.ToUpper(r.CoverAction),
				Message:    msg,
				RetryHint:  hint,
			})
		}
		if r.TrackCount == 0 && r.TracklistAction != "preserved" {
			issues = append(issues, DiagnosticIssue{
				Category:   DiagNoTracks,
				Severity:   "warn",
				ReleaseID:  r.ReleaseID,
				SourcePath: src,
				Title:      r.Title,
				Code:       "NO_TRACKS",
				Message:    "未探测到有效音频曲目",
				RetryHint:  hint,
			})
		}
	}
	return newDiagnosticReport("gallery sync", summary.DryRun, summary.TotalReleases, issues, now)
}
