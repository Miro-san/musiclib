package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

type enrichBatchReleaseReport struct {
	ReleaseID                string                            `json:"release_id"`
	Title                    string                            `json:"title"`
	Artist                   string                            `json:"artist,omitempty"`
	Repertoire               string                            `json:"repertoire,omitempty"`
	ArchiveAction            string                            `json:"archive_action"` // enriched | skipped_existing | skipped_no_external_id | needs_review | not_found | error | preview
	ArchiveSource            string                            `json:"archive_source,omitempty"`
	AutoMatchStatus          string                            `json:"auto_match_status,omitempty"`
	AutoMatchCandidates      []lookup.AlbumCandidate           `json:"auto_match_candidates,omitempty"`
	TrackCount               int                               `json:"track_count"`
	CreditCount              int                               `json:"credit_count"`
	LyricsFetched            int                               `json:"lyrics_fetched"`
	LyricsSkippedExisting    int                               `json:"lyrics_skipped_existing"`
	LyricsSkippedClassic     int                               `json:"lyrics_skipped_classical"`
	LyricsSkippedSuspicious  int                               `json:"lyrics_skipped_suspicious"`
	LyricsInstrumental       int                               `json:"lyrics_instrumental"`
	LyricsNotFound           int                               `json:"lyrics_not_found"`
	LyricsErrors             int                               `json:"lyrics_errors"`
	TranslationsCreated      int                               `json:"translations_created"`
	TranslationsSkippedZH    int                               `json:"translations_skipped_zh"`
	TranslationsSkippedSame  int                               `json:"translations_skipped_unchanged"`
	TranslationsSkippedMan   int                               `json:"translations_skipped_manual"`
	TranslationsSkippedClass int                               `json:"translations_skipped_classical"`
	TranslationsErrors       int                               `json:"translations_errors"`
	LyricWarnings            []gallery.LRCLIBValidationWarning `json:"lyric_warnings,omitempty"`
	Warnings                 []string                          `json:"warnings,omitempty"`
	Error                    string                            `json:"error,omitempty"`
}

type enrichBatchSummaryReport struct {
	DryRun                   bool                       `json:"dry_run"`
	WithLyrics               bool                       `json:"with_lyrics"`
	StrictLRCLIB             bool                       `json:"strict_lrclib"`
	TranslateLang            string                     `json:"translate_lang,omitempty"`
	AutoMatch                bool                       `json:"auto_match"`
	TotalReleases            int                        `json:"total_releases"`
	ProcessedReleases        int                        `json:"processed_releases"`
	ArchiveEnriched          int                        `json:"archive_enriched"`
	SkippedExistingArchive   int                        `json:"skipped_existing_archive"`
	SkippedNoExternalID      int                        `json:"skipped_no_external_id"`
	NeedsReview              int                        `json:"needs_review"`
	ArchiveFailed            int                        `json:"archive_failed"`
	LyricsFetched            int                        `json:"lyrics_fetched"`
	LyricsSkippedExisting    int                        `json:"lyrics_skipped_existing"`
	LyricsSkippedClassic     int                        `json:"lyrics_skipped_classical"`
	LyricsSkippedSuspicious  int                        `json:"lyrics_skipped_suspicious"`
	LyricsInstrumental       int                        `json:"lyrics_instrumental"`
	LyricsNotFound           int                        `json:"lyrics_not_found"`
	LyricsErrors             int                        `json:"lyrics_errors"`
	TranslationsCreated      int                        `json:"translations_created"`
	TranslationsSkippedZH    int                        `json:"translations_skipped_zh"`
	TranslationsSkippedSame  int                        `json:"translations_skipped_unchanged"`
	TranslationsSkippedMan   int                        `json:"translations_skipped_manual"`
	TranslationsSkippedClass int                        `json:"translations_skipped_classical"`
	TranslationsErrors       int                        `json:"translations_errors"`
	Releases                 []enrichBatchReleaseReport `json:"releases"`
}

func runGalleryEnrichBatch(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery enrich-batch", stderr)
	var dataDir, dbPath, releaseID, translateLang, discogsToken, cacheDir, reportOut string
	var withLyrics, strictLRCLIB, includeClassical, autoMatch, offline, force, dryRun, asJSON bool
	var limit int
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&releaseID, "release", "", "optional single release ID to enrich")
	fsFlags.StringVar(&reportOut, "report-out", "", "optional diagnostic_report/v1 JSON path (defaults to <data-dir>/reports/gallery-enrich-batch-<ts>.json when not --dry-run)")
	fsFlags.BoolVar(&withLyrics, "with-lyrics", false, "fetch missing original-language lyrics from LRCLIB")
	fsFlags.BoolVar(&strictLRCLIB, "strict-lrclib", false, "skip writing LRCLIB lyrics that trigger duration overflow or short-track warnings")
	fsFlags.StringVar(&translateLang, "translate-lang", "", "optional target language for non-Chinese lyric translation (e.g. zh-Hans)")
	fsFlags.BoolVar(&includeClassical, "include-classical", false, "include classical releases in lyrics/translation steps")
	fsFlags.BoolVar(&autoMatch, "auto-match", false, "conservatively auto-match releases without external IDs (ambiguities marked needs_review)")
	fsFlags.StringVar(&discogsToken, "discogs-token", "", "optional Discogs personal token (defaults to MUSICLIB_DISCOGS_TOKEN)")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&offline, "offline", false, "read cache only; fail closed on cache miss")
	fsFlags.IntVar(&limit, "limit", 0, "maximum number of releases to process (0 means unlimited)")
	fsFlags.BoolVar(&force, "force", false, "re-fetch existing external archives, lrclib lyrics, and non-manual translations")
	fsFlags.BoolVar(&dryRun, "dry-run", false, "preview changes read-only without writing to database or automatic reports")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery enrich-batch [--data-dir <dir>] [--db <db>] [--release <id>] [--report-out <path>] [--with-lyrics] [--strict-lrclib] [--translate-lang <lang>] [--include-classical] [--auto-match] [--discogs-token <tok>] [--cache-dir <dir>] [--offline] [--limit <n>] [--force] [--dry-run] [--json]"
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
	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	releaseID = strings.TrimSpace(releaseID)
	translateLang = strings.TrimSpace(translateLang)
	cacheDir = resolvedCacheDir
	discogsToken = strings.TrimSpace(discogsToken)
	if discogsToken == "" {
		discogsToken = strings.TrimSpace(os.Getenv(envDiscogsToken))
	}

	if dbPath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db or --data-dir is required", usage, ExitUsage)
	}
	if limit < 0 {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--limit must be >= 0", usage, ExitUsage)
	}
	nowFn := time.Now
	if deps.now != nil {
		nowFn = deps.now
	}
	// Owner decision: gallery enrich-batch --dry-run stays strictly zero-write unless explicit --report-out.
	reportPath, reportEnsureDir, err := resolveReportOutPath(reportOut, layout, hasDataDir, !dryRun, "gallery-enrich-batch", nowFn())
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}

	// Validate translation configuration up front (fail-closed with ExitUsage).
	var translateClient *lookup.TranslateClient
	if translateLang != "" {
		baseURL := strings.TrimSpace(deps.translateBaseURL)
		if baseURL == "" {
			baseURL = strings.TrimSpace(os.Getenv(lookup.EnvTranslateBaseURL))
		}
		apiKey := strings.TrimSpace(deps.translateAPIKey)
		if apiKey == "" {
			apiKey = strings.TrimSpace(os.Getenv(lookup.EnvTranslateAPIKey))
		}
		model := strings.TrimSpace(deps.translateModel)
		if model == "" {
			model = strings.TrimSpace(os.Getenv(lookup.EnvTranslateModel))
		}
		var terr error
		translateClient, terr = lookup.NewTranslateClient(lookup.TranslateOptions{
			BaseURL:    baseURL,
			APIKey:     apiKey,
			Model:      model,
			CacheDir:   cacheDir,
			HTTPClient: deps.httpClient,
			Offline:    offline,
			RetryBase:  deps.retryBase,
			Now:        deps.now,
		})
		if terr != nil {
			code := "LOOKUP_INIT_FAILED"
			exit := ExitRuntime
			if errors.Is(terr, lookup.ErrTranslateConfigInvalid) {
				code = "USAGE_ERROR"
				exit = ExitUsage
			}
			return writeCLIError(stderr, asJSON, code, terr.Error(),
				"设置 MUSICLIB_TRANSLATE_API_KEY 与 MUSICLIB_TRANSLATE_MODEL（或传入 --offline 仅读取本地缓存）", exit)
		}
	}

	baseLookupOpts := lookup.Options{
		CacheDir:    cacheDir,
		Offline:     offline,
		HTTPClient:  deps.httpClient,
		MinInterval: deps.minInterval,
		RetryBase:   deps.retryBase,
		Now:         deps.now,
	}
	mbOpts := baseLookupOpts
	mbOpts.BaseURL = deps.mbBaseURL
	mbClient, err := lookup.NewMusicBrainzClient(mbOpts)
	if err != nil {
		return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", err.Error(), "", ExitValidation)
	}
	dgOpts := baseLookupOpts
	dgOpts.BaseURL = deps.discogsBaseURL
	dgClient, err := lookup.NewDiscogsClient(dgOpts, discogsToken)
	if err != nil {
		return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", err.Error(), "", ExitValidation)
	}

	var lrclibClient *lookup.LRCLIBClient
	if withLyrics {
		lrcOpts := baseLookupOpts
		lrcOpts.BaseURL = deps.lrclibBaseURL
		lrclibClient, err = lookup.NewLRCLIBClient(lrcOpts)
		if err != nil {
			return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", err.Error(), "", ExitValidation)
		}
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

	// Single read-only snapshot (no N+1 per-release queries).
	snap, err := gStore.LoadGalleryEnrichBatchSnapshot(ctx, releaseID, translateLang)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	if releaseID != "" && len(snap.Releases) == 0 {
		if _, gerr := NewLedgerService(db).GetRelease(ctx, releaseID); gerr != nil {
			return mapLedgerError(stderr, asJSON, gerr)
		}
	}

	summary := enrichBatchSummaryReport{
		DryRun:        dryRun,
		WithLyrics:    withLyrics,
		StrictLRCLIB:  strictLRCLIB,
		TranslateLang: translateLang,
		AutoMatch:     autoMatch,
		TotalReleases: len(snap.Releases),
		Releases:      []enrichBatchReleaseReport{},
	}

	releases := snap.Releases
	if limit > 0 && len(releases) > limit {
		releases = releases[:limit]
	}

	for _, rel := range releases {
		summary.ProcessedReleases++
		rep := enrichBatchReleaseReport{
			ReleaseID:  rel.ReleaseID,
			Title:      rel.Title,
			Artist:     rel.PrimaryArtistName,
			Repertoire: rel.Repertoire,
		}

		currentTracklistJSON := rel.TracklistJSON
		isClassical := strings.EqualFold(strings.TrimSpace(rel.Repertoire), string(gallery.RepertoireClassical))

		// 1. Archive enrichment (MusicBrainz / Discogs, optional conservative --auto-match).
		hasExternalArchive := isExternalArchiveSource(rel.ArchiveSource)
		if hasExternalArchive && !force {
			rep.ArchiveAction = "skipped_existing"
			rep.ArchiveSource = rel.ArchiveSource
			summary.SkippedExistingArchive++
		} else {
			mbid, dgID := resolveBatchExternalIDs(rel, force)
			if mbid == "" && dgID == 0 && autoMatch {
				localTracks := parseArchiveTracksSafe(currentTracklistJSON)
				q := lookup.Query{
					Album:      rel.Title,
					Artist:     rel.PrimaryArtistName,
					TrackCount: len(localTracks),
				}
				cands, _, serr := mbClient.SearchReleaseCandidates(ctx, q)
				if serr != nil {
					rep.ArchiveAction = "error"
					rep.Error = serr.Error()
					summary.ArchiveFailed++
				} else {
					dec := gallery.SelectUniqueAutoMatch(gallery.AutoMatchQuery{
						Title:           rel.Title,
						Artist:          rel.PrimaryArtistName,
						CanonicalArtist: rel.CanonicalArtistName,
						LocalTrackCount: len(localTracks),
					}, cands)
					rep.AutoMatchStatus = dec.Status
					if dec.Status == "matched" && dec.Matched != nil {
						mbid = dec.Matched.MBID
					} else if dec.Status == "needs_review" {
						rep.ArchiveAction = "needs_review"
						rep.AutoMatchCandidates = dec.Candidates
						summary.NeedsReview++
					} else {
						rep.ArchiveAction = "not_found"
						summary.SkippedNoExternalID++
					}
				}
			} else if mbid == "" && dgID == 0 {
				rep.ArchiveAction = "skipped_no_external_id"
				summary.SkippedNoExternalID++
			}

			if rep.ArchiveAction == "" && (mbid != "" || dgID > 0) {
				var (
					enriched gallery.EnrichedArchive
					ferr     error
				)
				if mbid != "" {
					graph, gerr := mbClient.GetReleaseGraph(ctx, mbid)
					if gerr != nil {
						ferr = gerr
					} else {
						enriched, ferr = gallery.EnrichFromMusicBrainzGraph(graph)
					}
				} else {
					drel, derr := dgClient.GetRelease(ctx, dgID)
					if derr != nil {
						ferr = derr
					} else {
						enriched, ferr = gallery.EnrichFromDiscogsRelease(drel)
					}
				}
				if ferr != nil {
					rep.ArchiveAction = "error"
					rep.Error = ferr.Error()
					summary.ArchiveFailed++
				} else {
					// Preserve local durations when external archive lacks them (helps LRCLIB matching).
					enriched = gallery.MergeLocalTrackDurations(enriched, currentTracklistJSON)
					rep.ArchiveSource = enriched.ArchiveSource
					rep.TrackCount = len(enriched.Tracks)
					rep.CreditCount = len(enriched.Credits)
					if enriched.TracklistJSON != "" {
						currentTracklistJSON = enriched.TracklistJSON
					}
					if dryRun {
						rep.ArchiveAction = "preview"
						summary.ArchiveEnriched++
					} else {
						src := enriched.ArchiveSource
						patch := storage.GalleryReleaseArchiveCachePatch{
							ReleaseID:     rel.ReleaseID,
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
						if _, uerr := gStore.UpsertReleaseArchiveCache(ctx, patch); uerr != nil {
							rep.ArchiveAction = "error"
							rep.Error = uerr.Error()
							summary.ArchiveFailed++
						} else {
							rep.ArchiveAction = "enriched"
							summary.ArchiveEnriched++
						}
					}
				}
			}
		}

		// Copy current lyrics map for this release so step 3 sees newly fetched LRCLIB rows.
		lyricsMap := make(map[storage.GalleryLyricTrackKey]storage.GalleryTrackLyricsRow)
		for k, v := range snap.ExistingLyrics[rel.ReleaseID] {
			lyricsMap[k] = v
		}

		// 2. Optional LRCLIB lyrics backfill (--with-lyrics).
		if withLyrics {
			if isClassical && !includeClassical {
				rep.LyricsSkippedClassic++
				summary.LyricsSkippedClassic++
			} else {
				tracks := parseArchiveTracksSafe(currentTracklistJSON)
				trackTitles := make(map[storage.GalleryLyricTrackKey]string, len(tracks))
				if len(tracks) == 0 {
					rep.Warnings = append(rep.Warnings, "missing tracklist_json; skipped LRCLIB lyrics lookup")
				}
				for _, tr := range tracks {
					disc := tr.DiscNumber
					if disc <= 0 {
						disc = 1
					}
					if tr.TrackNumber <= 0 {
						continue
					}
					key := storage.GalleryLyricTrackKey{DiscNumber: disc, TrackNumber: tr.TrackNumber}
					if tTitle := strings.TrimSpace(tr.Title); tTitle != "" {
						trackTitles[key] = tTitle
					}
					if existing, ok := lyricsMap[key]; ok {
						src := strings.ToLower(strings.TrimSpace(existing.Source))
						if src == string(gallery.LyricsSourceManual) ||
							src == string(gallery.LyricsSourceLocalFile) ||
							src == string(gallery.LyricsSourceEmbeddedTag) ||
							(!force && src == string(gallery.LyricsSourceLRCLIB)) {
							rep.LyricsSkippedExisting++
							summary.LyricsSkippedExisting++
							continue
						}
					}
					durSec := gallery.ParseTrackDurationSeconds(tr.Duration)
					artistCandidates := gallery.ResolveLRCLIBArtistCandidates(tr.Artist, rel.PrimaryArtistName)
					var (
						lrcRes lookup.LRCLIBResult
						lerr   error
					)
					for _, candArtist := range artistCandidates {
						lrcRes, lerr = lrclibClient.LookupTrackLyrics(ctx, lookup.LRCLIBQuery{
							Artist:      candArtist,
							Track:       tr.Title,
							Album:       rel.Title,
							DurationSec: durSec,
						})
						if lerr != nil || lrcRes.Status != lookup.LRCLIBStatusNotFound {
							break
						}
					}
					if len(artistCandidates) == 0 {
						lrcRes = lookup.LRCLIBResult{Status: lookup.LRCLIBStatusNotFound}
					}
					if lerr != nil {
						rep.LyricsErrors++
						summary.LyricsErrors++
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("lrclib d%dt%d %q: %v", disc, tr.TrackNumber, tr.Title, lerr))
						continue
					}
					switch lrcRes.Status {
					case lookup.LRCLIBStatusInstrumental:
						rep.LyricsInstrumental++
						summary.LyricsInstrumental++
					case lookup.LRCLIBStatusNotFound:
						rep.LyricsNotFound++
						summary.LyricsNotFound++
					case lookup.LRCLIBStatusMatched:
						plain := strings.TrimSpace(lrcRes.PlainLyrics)
						synced := strings.TrimSpace(lrcRes.SyncedLyrics)
						if synced != "" && plain == "" {
							if parsed, ok := gallery.ParseLyricsContent(".lrc", synced); ok {
								plain = parsed.PlainText
								synced = parsed.SyncedLRC
							}
						}
						if plain == "" && synced == "" {
							rep.LyricsNotFound++
							summary.LyricsNotFound++
							continue
						}
						valWarns := gallery.ValidateLRCLIBLyrics(disc, tr.TrackNumber, tr.Title, durSec, plain, synced)
						if len(valWarns) > 0 {
							rep.LyricWarnings = append(rep.LyricWarnings, valWarns...)
							for _, vw := range valWarns {
								rep.Warnings = append(rep.Warnings, fmt.Sprintf("[%s] d%dt%d %q: %s", vw.Code, vw.DiscNumber, vw.TrackNumber, vw.TrackTitle, vw.Message))
							}
							if strictLRCLIB {
								rep.LyricsSkippedSuspicious++
								summary.LyricsSkippedSuspicious++
								continue
							}
						}
						if dryRun {
							lyricsMap[key] = storage.GalleryTrackLyricsRow{
								ReleaseID:   rel.ReleaseID,
								DiscNumber:  disc,
								TrackNumber: tr.TrackNumber,
								TrackTitle:  tr.Title,
								PlainText:   plain,
								SyncedLRC:   synced,
								Source:      string(gallery.LyricsSourceLRCLIB),
							}
							rep.LyricsFetched++
							summary.LyricsFetched++
							continue
						}
						id, idErr := core.NewUUIDv4()
						if idErr != nil {
							rep.LyricsErrors++
							summary.LyricsErrors++
							rep.Warnings = append(rep.Warnings, idErr.Error())
							continue
						}
						saved, uerr := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
							ID:          id,
							ReleaseID:   rel.ReleaseID,
							DiscNumber:  disc,
							TrackNumber: tr.TrackNumber,
							TrackTitle:  tr.Title,
							PlainText:   plain,
							SyncedLRC:   synced,
							Source:      string(gallery.LyricsSourceLRCLIB),
						})
						if uerr != nil {
							rep.LyricsErrors++
							summary.LyricsErrors++
							rep.Warnings = append(rep.Warnings, fmt.Sprintf("save lrclib d%dt%d: %v", disc, tr.TrackNumber, uerr))
							continue
						}
						lyricsMap[key] = saved
						if saved.Source == string(gallery.LyricsSourceLRCLIB) {
							rep.LyricsFetched++
							summary.LyricsFetched++
						} else {
							rep.LyricsSkippedExisting++
							summary.LyricsSkippedExisting++
						}
					}
				}
				// Album-wide duplicate lyric body check across distinct tracks/titles.
				if len(lyricsMap) >= 2 {
					samples := make([]gallery.AlbumTrackLyricSample, 0, len(lyricsMap))
					for _, k := range sortedLyricKeys(lyricsMap) {
						row := lyricsMap[k]
						title := strings.TrimSpace(row.TrackTitle)
						if title == "" {
							title = trackTitles[k]
						}
						samples = append(samples, gallery.AlbumTrackLyricSample{
							DiscNumber:  k.DiscNumber,
							TrackNumber: k.TrackNumber,
							TrackTitle:  title,
							PlainText:   row.PlainText,
							SyncedLRC:   row.SyncedLRC,
							Source:      row.Source,
						})
					}
					if dupWarns := gallery.DetectAlbumLyricDuplicates(samples); len(dupWarns) > 0 {
						rep.LyricWarnings = append(rep.LyricWarnings, dupWarns...)
						for _, dw := range dupWarns {
							rep.Warnings = append(rep.Warnings, fmt.Sprintf("[%s] d%dt%d %q: %s", dw.Code, dw.DiscNumber, dw.TrackNumber, dw.TrackTitle, dw.Message))
						}
					}
				}
			}
		}

		// 3. Optional isolated non-Chinese lyric translation (--translate-lang).
		if translateLang != "" {
			if isClassical && !includeClassical {
				rep.TranslationsSkippedClass++
				summary.TranslationsSkippedClass++
			} else {
				transMap := snap.ExistingTranslations[rel.ReleaseID]
				for _, key := range sortedLyricKeys(lyricsMap) {
					lyr := lyricsMap[key]
					if strings.TrimSpace(lyr.PlainText) == "" && strings.TrimSpace(lyr.SyncedLRC) == "" {
						continue
					}
					detectInput := lyr.PlainText
					if strings.TrimSpace(detectInput) == "" {
						detectInput = lyr.SyncedLRC
					}
					srcLang := gallery.DetectLyricsLanguage(detectInput)
					if srcLang == "zh" {
						rep.TranslationsSkippedZH++
						summary.TranslationsSkippedZH++
						continue
					}
					srcHash := gallery.ComputeLyricSourceHash(lyr.PlainText, lyr.SyncedLRC)
					if existing, ok := transMap[key]; ok {
						if existing.Provider == "manual" {
							rep.TranslationsSkippedMan++
							summary.TranslationsSkippedMan++
							continue
						}
						if !force && existing.SourceHash == srcHash {
							rep.TranslationsSkippedSame++
							summary.TranslationsSkippedSame++
							continue
						}
					}
					tpl, lines := gallery.DecomposeLyricsForTranslation(lyr.PlainText, lyr.SyncedLRC)
					if len(lines) == 0 {
						continue
					}
					trRes, terr := translateClient.TranslateLines(ctx, lookup.TranslateRequest{
						TargetLang: translateLang,
						SourceLang: srcLang,
						SourceHash: srcHash,
						Lines:      lines,
					})
					if terr != nil {
						rep.TranslationsErrors++
						summary.TranslationsErrors++
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("translate d%dt%d: %v", key.DiscNumber, key.TrackNumber, terr))
						continue
					}
					plainTr, syncedTr, rerr := gallery.ReconstructTranslatedLyrics(tpl, trRes.Lines)
					if rerr != nil {
						rep.TranslationsErrors++
						summary.TranslationsErrors++
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("reconstruct translation d%dt%d: %v", key.DiscNumber, key.TrackNumber, rerr))
						continue
					}
					if dryRun {
						rep.TranslationsCreated++
						summary.TranslationsCreated++
						continue
					}
					id, idErr := core.NewUUIDv4()
					if idErr != nil {
						rep.TranslationsErrors++
						summary.TranslationsErrors++
						rep.Warnings = append(rep.Warnings, idErr.Error())
						continue
					}
					saved, uerr := gStore.UpsertTrackLyricTranslation(ctx, storage.GalleryTrackLyricTranslationRow{
						ID:          id,
						ReleaseID:   rel.ReleaseID,
						DiscNumber:  key.DiscNumber,
						TrackNumber: key.TrackNumber,
						TargetLang:  translateLang,
						SourceLang:  srcLang,
						PlainText:   plainTr,
						SyncedLRC:   syncedTr,
						Provider:    lookup.ProviderOpenAICompat,
						Model:       trRes.Model,
						SourceHash:  srcHash,
					})
					if uerr != nil {
						rep.TranslationsErrors++
						summary.TranslationsErrors++
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("save translation d%dt%d: %v", key.DiscNumber, key.TrackNumber, uerr))
						continue
					}
					if saved.Provider == "manual" {
						rep.TranslationsSkippedMan++
						summary.TranslationsSkippedMan++
					} else {
						rep.TranslationsCreated++
						summary.TranslationsCreated++
					}
				}
			}
		}

		summary.Releases = append(summary.Releases, rep)
	}

	var diagReport *DiagnosticReport
	if reportPath != "" {
		dr := buildGalleryEnrichBatchDiagnosticReport(summary, nowFn())
		if werr := writeDiagnosticReportAtomic(reportPath, reportEnsureDir, dr); werr != nil {
			return writeCLIError(stderr, asJSON, "REPORT_WRITE_FAILED", werr.Error(), "检查 --report-out 路径及目录权限", ExitRuntime)
		}
		diagReport = &dr
	}

	if asJSON {
		_ = writeJSON(stdout, summary)
		return ExitOK
	}
	mode := "写入"
	if dryRun {
		mode = "预览(dry-run)"
	}
	fmt.Fprintf(stdout, "批量展厅补全完成（%s）: 处理=%d/%d\n", mode, summary.ProcessedReleases, summary.TotalReleases)
	fmt.Fprintf(stdout, "  档案: enriched=%d, skipped_existing=%d, skipped_no_id=%d, needs_review=%d, failed=%d\n",
		summary.ArchiveEnriched, summary.SkippedExistingArchive, summary.SkippedNoExternalID, summary.NeedsReview, summary.ArchiveFailed)
	if withLyrics {
		fmt.Fprintf(stdout, "  歌词(LRCLIB): fetched=%d, skipped_existing=%d, skipped_classical=%d, skipped_suspicious=%d, instrumental=%d, not_found=%d, errors=%d\n",
			summary.LyricsFetched, summary.LyricsSkippedExisting, summary.LyricsSkippedClassic, summary.LyricsSkippedSuspicious, summary.LyricsInstrumental, summary.LyricsNotFound, summary.LyricsErrors)
	}
	if translateLang != "" {
		fmt.Fprintf(stdout, "  译文(%s): created=%d, skipped_zh=%d, skipped_unchanged=%d, skipped_manual=%d, skipped_classical=%d, errors=%d\n",
			translateLang, summary.TranslationsCreated, summary.TranslationsSkippedZH, summary.TranslationsSkippedSame, summary.TranslationsSkippedMan, summary.TranslationsSkippedClass, summary.TranslationsErrors)
	}
	if diagReport != nil {
		fmt.Fprintf(stdout, "诊断报告: %s（异常 %d 条）\n", reportPath, diagReport.Summary.IssueCount)
	}
	return ExitOK
}

func buildGalleryEnrichBatchDiagnosticReport(summary enrichBatchSummaryReport, now time.Time) DiagnosticReport {
	issues := make([]DiagnosticIssue, 0)
	for _, r := range summary.Releases {
		hint := ""
		if r.ReleaseID != "" {
			hint = fmt.Sprintf("musiclib gallery enrich-batch --release %s", r.ReleaseID)
		}
		switch r.ArchiveAction {
		case "skipped_no_external_id", "not_found":
			issues = append(issues, DiagnosticIssue{
				Category:  DiagUnmatchedIdentifier,
				Severity:  "warn",
				ReleaseID: r.ReleaseID,
				Artist:    r.Artist,
				Title:     r.Title,
				Code:      strings.ToUpper(r.ArchiveAction),
				Message:   "缺少外部 ID 或未命中外部档案匹配",
				RetryHint: hint,
			})
		case "needs_review":
			issues = append(issues, DiagnosticIssue{
				Category:  DiagLowConfidenceMetadata,
				Severity:  "warn",
				ReleaseID: r.ReleaseID,
				Artist:    r.Artist,
				Title:     r.Title,
				Code:      "NEEDS_REVIEW",
				Message:   fmt.Sprintf("自动匹配存在歧义（候选 %d 条），需人工复核", len(r.AutoMatchCandidates)),
				RetryHint: hint,
			})
		case "error":
			issues = append(issues, DiagnosticIssue{
				Category:  DiagProcessingFailure,
				Severity:  "error",
				ReleaseID: r.ReleaseID,
				Artist:    r.Artist,
				Title:     r.Title,
				Code:      "ARCHIVE_ERROR",
				Message:   r.Error,
				RetryHint: hint,
			})
		}
		if len(r.LyricWarnings) > 0 {
			issues = append(issues, DiagnosticIssue{
				Category:  DiagLowConfidenceMetadata,
				Severity:  "warn",
				ReleaseID: r.ReleaseID,
				Artist:    r.Artist,
				Title:     r.Title,
				Code:      "LYRIC_VALIDATION_WARNING",
				Message:   fmt.Sprintf("检测到 %d 条歌词置信度/时长告警", len(r.LyricWarnings)),
				RetryHint: hint,
			})
		}
		if r.LyricsErrors > 0 || r.TranslationsErrors > 0 {
			issues = append(issues, DiagnosticIssue{
				Category:  DiagProcessingFailure,
				Severity:  "error",
				ReleaseID: r.ReleaseID,
				Artist:    r.Artist,
				Title:     r.Title,
				Code:      "LYRIC_OR_TRANSLATION_ERROR",
				Message:   fmt.Sprintf("歌词错误 %d 条，译文错误 %d 条", r.LyricsErrors, r.TranslationsErrors),
				RetryHint: hint,
			})
		}
	}
	return newDiagnosticReport("gallery enrich-batch", summary.DryRun, summary.ProcessedReleases, issues, now)
}

func isExternalArchiveSource(src string) bool {
	s := strings.TrimSpace(src)
	return s != "" && s != gallery.ArchiveSourceLocalAudio
}

func resolveBatchExternalIDs(rel storage.EnrichBatchReleaseRow, force bool) (mbid string, dgID int64) {
	if strings.TrimSpace(rel.MusicBrainzReleaseID) != "" {
		return strings.TrimSpace(rel.MusicBrainzReleaseID), 0
	}
	if rel.DiscogsReleaseID > 0 {
		return "", rel.DiscogsReleaseID
	}
	if force {
		src := strings.TrimSpace(rel.ArchiveSource)
		if strings.HasPrefix(src, "musicbrainz:") {
			return strings.TrimSpace(strings.TrimPrefix(src, "musicbrainz:")), 0
		}
		if strings.HasPrefix(src, "discogs:") {
			if id, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(src, "discogs:")), 10, 64); err == nil && id > 0 {
				return "", id
			}
		}
	}
	return "", 0
}

func parseArchiveTracksSafe(tracklistJSON string) []gallery.ArchiveTrack {
	tl := strings.TrimSpace(tracklistJSON)
	if tl == "" || tl == "[]" || tl == "null" {
		return nil
	}
	var tracks []gallery.ArchiveTrack
	if err := json.Unmarshal([]byte(tl), &tracks); err != nil {
		return nil
	}
	return tracks
}

func sortedLyricKeys(m map[storage.GalleryLyricTrackKey]storage.GalleryTrackLyricsRow) []storage.GalleryLyricTrackKey {
	keys := make([]storage.GalleryLyricTrackKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0; j-- {
			a, b := keys[j-1], keys[j]
			if a.DiscNumber < b.DiscNumber || (a.DiscNumber == b.DiscNumber && a.TrackNumber <= b.TrackNumber) {
				break
			}
			keys[j-1], keys[j] = b, a
		}
	}
	return keys
}
