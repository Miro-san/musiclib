package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

const defaultPostIntakeQueueSize = 64

// PostIntakeJob describes one newly committed intake release queued for
// asynchronous non-blocking enrichment.
type PostIntakeJob struct {
	ReleaseID        string
	ArtistID         string
	Repertoire       string
	DiscogsReleaseID int64
	MBID             string
	CoverDir         string
	CoverSource      string
	AlreadyEnriched  bool
}

// PostIntakeEnqueuer accepts enrichment jobs without blocking callers.
type PostIntakeEnqueuer interface {
	Enqueue(job PostIntakeJob) bool
}

// PostIntakeWorkerOptions configures external clients, cache, logging, and
// queue bounds for PostIntakeWorker.
type PostIntakeWorkerOptions struct {
	Offline          bool
	DiscogsToken     string
	CacheDir         string
	CoverDir         string
	DiscogsBaseURL   string
	MBBaseURL        string
	AppleBaseURL     string
	HTTPClient       *http.Client
	CoverFetcher     *lookup.CoverFetcher
	MinInterval      time.Duration
	RetryBase        time.Duration
	Now              func() time.Time
	Logger           *ServerLogger
	QueueSize        int
	ArtistRefreshTTL time.Duration
}

// PostIntakeWorker executes post-intake release enrichment, artist studio
// discography discovery/caching, and FTS5 reindexing sequentially on a single
// background goroutine sharing the process's MaxOpenConns(1) writer pool.
// HTTP requests are never executed inside SQLite write transactions.
type PostIntakeWorker struct {
	readDB       *sql.DB
	writeDB      *sql.DB
	readLedger   *LedgerService
	readGallery  *storage.GalleryStore
	writeGallery *storage.GalleryStore
	opts         PostIntakeWorkerOptions

	mu       sync.Mutex
	queued   map[string]struct{}
	inFlight map[string]struct{}
	ch       chan PostIntakeJob
	idleCond *sync.Cond
	wg       sync.WaitGroup
	cancel   context.CancelFunc
	started  bool
	stopped  bool
}

// NewPostIntakeWorker constructs a worker bound to readDB and the shared
// writeDB pool. Call Start before Enqueue and Stop/DrainAndStop before closing DBs.
func NewPostIntakeWorker(readDB, writeDB *sql.DB, opts PostIntakeWorkerOptions) *PostIntakeWorker {
	qSize := opts.QueueSize
	if qSize <= 0 {
		qSize = defaultPostIntakeQueueSize
	}
	if opts.ArtistRefreshTTL <= 0 {
		opts.ArtistRefreshTTL = defaultArtistDiscographyRefreshTTL
	}
	readGallery := storage.NewGalleryStore(readDB)
	writeGallery := storage.NewGalleryStore(writeDB)
	if opts.Now != nil {
		readGallery.SetClock(opts.Now)
		writeGallery.SetClock(opts.Now)
	}
	w := &PostIntakeWorker{
		readDB:       readDB,
		writeDB:      writeDB,
		readLedger:   NewLedgerService(readDB),
		readGallery:  readGallery,
		writeGallery: writeGallery,
		opts:         opts,
		queued:       make(map[string]struct{}),
		inFlight:     make(map[string]struct{}),
		ch:           make(chan PostIntakeJob, qSize),
	}
	w.idleCond = sync.NewCond(&w.mu)
	return w
}

// Start launches the background worker goroutine derived from parentCtx.
func (w *PostIntakeWorker) Start(parentCtx context.Context) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	w.mu.Lock()
	if w.started || w.stopped {
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	w.cancel = cancel
	w.started = true
	w.wg.Add(1)
	w.mu.Unlock()

	go w.run(ctx)
}

// Enqueue submits job non-blockingly, deduplicating by ReleaseID against both
// queued and in-flight jobs. Returns false when stopped, duplicate, invalid, or full.
func (w *PostIntakeWorker) Enqueue(job PostIntakeJob) bool {
	job.ReleaseID = strings.TrimSpace(job.ReleaseID)
	job.ArtistID = strings.TrimSpace(job.ArtistID)
	job.MBID = strings.TrimSpace(job.MBID)
	if job.ReleaseID == "" {
		return false
	}

	w.mu.Lock()
	if w.stopped || !w.started {
		w.mu.Unlock()
		return false
	}
	if _, dup := w.queued[job.ReleaseID]; dup {
		w.mu.Unlock()
		return false
	}
	if _, running := w.inFlight[job.ReleaseID]; running {
		w.mu.Unlock()
		return false
	}
	select {
	case w.ch <- job:
		w.queued[job.ReleaseID] = struct{}{}
		w.mu.Unlock()
		return true
	default:
		w.mu.Unlock()
		w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, "QUEUE_FULL", "post-intake enrichment queue is full; job dropped", 0)
		return false
	}
}

// Stop cancels the worker context and waits for the goroutine to exit.
// Pending unstarted jobs are discarded cleanly. Safe to call multiple times.
func (w *PostIntakeWorker) Stop() {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		w.wg.Wait()
		return
	}
	w.stopped = true
	cancel := w.cancel
	w.idleCond.Broadcast()
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	w.wg.Wait()
}

// DrainAndStop stops accepting new jobs, waits for already-queued jobs to
// complete (or until ctx expires), then stops the goroutine cleanly.
func (w *PostIntakeWorker) DrainAndStop(ctx context.Context) error {
	w.mu.Lock()
	if !w.started {
		w.stopped = true
		w.mu.Unlock()
		return nil
	}
	w.stopped = true
	cancel := w.cancel
	w.idleCond.Broadcast()
	w.mu.Unlock()

	err := w.WaitIdle(ctx)
	if cancel != nil {
		cancel()
	}
	w.wg.Wait()
	return err
}

// WaitIdle blocks until no jobs remain queued or in-flight, or ctx is done.
func (w *PostIntakeWorker) WaitIdle(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.mu.Lock()
		defer w.mu.Unlock()
		for len(w.queued) > 0 || len(w.inFlight) > 0 {
			if ctx.Err() != nil {
				return
			}
			w.idleCond.Wait()
		}
	}()
	select {
	case <-done:
		return ctx.Err()
	case <-ctx.Done():
		w.mu.Lock()
		w.idleCond.Broadcast()
		w.mu.Unlock()
		<-done
		return ctx.Err()
	}
}

func (w *PostIntakeWorker) run(ctx context.Context) {
	defer w.wg.Done()
	for {
		select {
		case <-ctx.Done():
			w.drainDroppedQueue()
			return
		case job := <-w.ch:
			w.mu.Lock()
			delete(w.queued, job.ReleaseID)
			w.inFlight[job.ReleaseID] = struct{}{}
			w.mu.Unlock()

			w.processJob(ctx, job)

			w.mu.Lock()
			delete(w.inFlight, job.ReleaseID)
			if len(w.queued) == 0 && len(w.inFlight) == 0 {
				w.idleCond.Broadcast()
			}
			w.mu.Unlock()
		}
	}
}

func (w *PostIntakeWorker) drainDroppedQueue() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		select {
		case job := <-w.ch:
			delete(w.queued, job.ReleaseID)
		default:
			w.idleCond.Broadcast()
			return
		}
	}
}

func (w *PostIntakeWorker) lookupOptions(baseURL string) lookup.Options {
	return lookup.Options{
		BaseURL:     baseURL,
		CacheDir:    strings.TrimSpace(w.opts.CacheDir),
		HTTPClient:  w.opts.HTTPClient,
		MinInterval: w.opts.MinInterval,
		Offline:     w.opts.Offline,
		RetryBase:   w.opts.RetryBase,
		Now:         w.opts.Now,
	}
}

func (w *PostIntakeWorker) processJob(ctx context.Context, job PostIntakeJob) {
	start := time.Now()
	if w.opts.Now != nil {
		start = w.opts.Now()
	}
	defer func() {
		if rec := recover(); rec != nil {
			dur := w.elapsed(start)
			detail := fmt.Sprintf("panic=%v stack=%s", rec, strings.ReplaceAll(string(debug.Stack()), "\n", " | "))
			w.opts.Logger.LogBackgroundEvent("error", "post_intake_panic", job.ReleaseID, job.ArtistID, "PANIC", detail, dur)
		}
	}()

	if ctx.Err() != nil {
		return
	}

	dbChanged := false
	mbClient, mbErr := lookup.NewMusicBrainzClient(w.lookupOptions(w.opts.MBBaseURL))
	if mbErr != nil {
		w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, "LOOKUP_INIT_FAILED", mbErr.Error(), w.elapsed(start))
	}
	dgClient, dgErr := lookup.NewDiscogsClient(w.lookupOptions(w.opts.DiscogsBaseURL), strings.TrimSpace(w.opts.DiscogsToken))
	if dgErr != nil {
		w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, "LOOKUP_INIT_FAILED", dgErr.Error(), w.elapsed(start))
	}

	// Step 1: Release archive enrichment (tracklist, durations, credits).
	resolvedMBID := strings.TrimSpace(job.MBID)
	resolvedDiscogsID := job.DiscogsReleaseID
	extMBID, extDGID, extErr := w.readGallery.ListReleaseExternalIDs(ctx, job.ReleaseID)
	if extErr == nil {
		if resolvedMBID == "" {
			resolvedMBID = extMBID
		}
		if resolvedDiscogsID == 0 {
			resolvedDiscogsID = extDGID
		}
	}

	prof, profErr := w.readGallery.GetReleaseProfile(ctx, job.ReleaseID)
	if profErr != nil && !errors.Is(profErr, core.ErrNotFound) {
		w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, "PROFILE_READ_FAILED", profErr.Error(), w.elapsed(start))
	}
	alreadyHasArchive := job.AlreadyEnriched || (isExternalArchiveSource(prof.ArchiveSource) && strings.TrimSpace(prof.TracklistJSON) != "")

	var hintArtistMBID string
	if !alreadyHasArchive && ctx.Err() == nil {
		enriched, usedMBID, artistMBID, eCode, eDetail := w.enrichRelease(ctx, job, resolvedDiscogsID, resolvedMBID, prof.TracklistJSON, dgClient, mbClient)
		if usedMBID != "" && resolvedMBID == "" {
			resolvedMBID = usedMBID
		}
		if artistMBID != "" {
			hintArtistMBID = artistMBID
		}
		if eCode != "" {
			w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, eCode, eDetail, w.elapsed(start))
		}
		if enriched != nil {
			merged := gallery.MergeLocalTrackDurations(*enriched, prof.TracklistJSON)
			src := merged.ArchiveSource
			patch := storage.GalleryReleaseArchiveCachePatch{
				ReleaseID:     job.ReleaseID,
				ArchiveSource: &src,
			}
			if merged.TracklistJSON != "" {
				tl := merged.TracklistJSON
				patch.TracklistJSON = &tl
			}
			if merged.CreditsJSON != "" {
				cr := merged.CreditsJSON
				patch.CreditsJSON = &cr
			}
			if _, uerr := w.writeGallery.UpsertReleaseArchiveCache(ctx, patch); uerr != nil {
				w.opts.Logger.LogBackgroundEvent("warn", "post_intake_enrich", job.ReleaseID, job.ArtistID, "DB_WRITE_FAILED", uerr.Error(), w.elapsed(start))
			} else {
				dbChanged = true
			}
		}
	}

	// Step 1.5 (Hook-2): iTunes 1200x1200 cover calibration.
	effectiveCoverDir := strings.TrimSpace(job.CoverDir)
	if effectiveCoverDir == "" {
		effectiveCoverDir = strings.TrimSpace(w.opts.CoverDir)
	}
	if effectiveCoverDir != "" && ctx.Err() == nil {
		calCtx, calCancel := context.WithTimeout(ctx, defaultCoverCalibrateTimeout)
		calRes, calErr := CalibrateReleaseCover(calCtx, w.readLedger, w.readGallery, w.writeGallery, CoverCalibrateOptions{
			ReleaseID:       job.ReleaseID,
			CoverDir:        effectiveCoverDir,
			CoverSourceHint: job.CoverSource,
			Offline:         w.opts.Offline,
			CacheDir:        w.opts.CacheDir,
			AppleBaseURL:    w.opts.AppleBaseURL,
			HTTPClient:      w.opts.HTTPClient,
			CoverFetcher:    w.opts.CoverFetcher,
			MinInterval:     w.opts.MinInterval,
			RetryBase:       w.opts.RetryBase,
			Now:             w.opts.Now,
		})
		calCancel()
		if calErr != nil {
			code := "COVER_CALIBRATE_FAILED"
			if errors.Is(calErr, lookup.ErrOfflineOrUnavailable) {
				code = "LOOKUP_OFFLINE"
			}
			w.opts.Logger.LogBackgroundEvent("warn", "post_intake_cover_calibrate", job.ReleaseID, job.ArtistID, code, calErr.Error(), w.elapsed(start))
		} else if calRes.Status == "calibrated" {
			dbChanged = true
		}
	}

	// Step 2: Artist studio discography discovery & cache (pop artists only).
	if job.ArtistID != "" && !strings.EqualFold(strings.TrimSpace(job.Repertoire), string(gallery.RepertoireClassical)) && ctx.Err() == nil && mbClient != nil {
		sr, serr := SyncArtistStudioDiscography(ctx, w.readLedger, w.readGallery, w.writeGallery, mbClient, ArtistDiscographySyncOptions{
			ArtistID:        job.ArtistID,
			HintReleaseMBID: resolvedMBID,
			HintArtistMBID:  hintArtistMBID,
			RefreshTTL:      w.opts.ArtistRefreshTTL,
			Now:             w.opts.Now,
		})
		if serr != nil {
			code := "DISCOGRAPHY_FAILED"
			if errors.Is(serr, lookup.ErrOfflineOrUnavailable) {
				code = "LOOKUP_OFFLINE"
			}
			w.opts.Logger.LogBackgroundEvent("warn", "post_intake_discography", job.ReleaseID, job.ArtistID, code, serr.Error(), w.elapsed(start))
		} else if sr.SkippedReason == "" {
			dbChanged = true
		}
	}

	// Step 3: Rebuild FTS5 search index when enriched data changed.
	if dbChanged && ctx.Err() == nil {
		if _, err := w.writeGallery.RebuildSearchIndex(ctx); err != nil {
			w.opts.Logger.LogBackgroundEvent("warn", "post_intake_reindex", job.ReleaseID, job.ArtistID, "REINDEX_FAILED", err.Error(), w.elapsed(start))
		}
	}
}

func (w *PostIntakeWorker) enrichRelease(
	ctx context.Context,
	job PostIntakeJob,
	discogsID int64,
	mbid string,
	existingTracklistJSON string,
	dgClient *lookup.DiscogsClient,
	mbClient *lookup.MusicBrainzClient,
) (enriched *gallery.EnrichedArchive, usedMBID, hintArtistMBID, errCode, errDetail string) {
	// 1. Discogs release ID has highest priority when present.
	if discogsID > 0 && dgClient != nil {
		drel, derr := dgClient.GetRelease(ctx, discogsID)
		if derr == nil {
			enr, eerr := gallery.EnrichFromDiscogsRelease(drel)
			if eerr == nil {
				return &enr, mbid, "", "", ""
			}
			errCode = "ENRICH_FAILED"
			errDetail = eerr.Error()
		} else {
			errCode = "LOOKUP_OFFLINE"
			if !errors.Is(derr, lookup.ErrOfflineOrUnavailable) {
				errCode = "DISCOGS_FAILED"
			}
			errDetail = derr.Error()
		}
	}

	// 2. MusicBrainz release MBID.
	if mbid != "" && mbClient != nil {
		graph, gerr := mbClient.GetReleaseGraph(ctx, mbid)
		if gerr == nil {
			artistMBID := w.extractArtistMBIDFromGraph(ctx, job.ArtistID, graph.Artists)
			enr, eerr := gallery.EnrichFromMusicBrainzGraph(graph)
			if eerr == nil {
				return &enr, mbid, artistMBID, "", ""
			}
			return nil, mbid, artistMBID, "ENRICH_FAILED", eerr.Error()
		}
		if errCode == "" {
			errCode = "LOOKUP_OFFLINE"
			if !errors.Is(gerr, lookup.ErrOfflineOrUnavailable) {
				errCode = "MB_FAILED"
			}
			errDetail = gerr.Error()
		}
		return nil, mbid, "", errCode, errDetail
	}

	// 3. Conservative auto-match when neither external ID is present (never writes Core external_identities).
	if discogsID == 0 && mbid == "" && mbClient != nil {
		rel, rerr := w.readLedger.GetRelease(ctx, job.ReleaseID)
		if rerr != nil {
			return nil, "", "", errCode, errDetail
		}
		artistName := ""
		canonicalArtist := ""
		if job.ArtistID != "" {
			if art, aerr := w.readLedger.GetArtist(ctx, job.ArtistID); aerr == nil {
				canonicalArtist = art.CanonicalName
				if art.DisplayName != "" {
					artistName = art.DisplayName
				} else {
					artistName = art.CanonicalName
				}
			}
		}
		if artistName == "" && len(rel.Artists) > 0 {
			artistName = strings.TrimSpace(rel.Artists[0].CreditedName)
		}
		if artistName == "" || strings.TrimSpace(rel.Title) == "" {
			return nil, "", "", errCode, errDetail
		}
		localTracks := parseArchiveTracksSafe(existingTracklistJSON)
		cands, _, serr := mbClient.SearchReleaseCandidates(ctx, lookup.Query{
			Album:      rel.Title,
			Artist:     artistName,
			TrackCount: len(localTracks),
		})
		if serr != nil {
			code := "LOOKUP_OFFLINE"
			if !errors.Is(serr, lookup.ErrOfflineOrUnavailable) {
				code = "MB_SEARCH_FAILED"
			}
			return nil, "", "", code, serr.Error()
		}
		dec := gallery.SelectUniqueAutoMatch(gallery.AutoMatchQuery{
			Title:           rel.Title,
			Artist:          artistName,
			CanonicalArtist: canonicalArtist,
			LocalTrackCount: len(localTracks),
		}, cands)
		if dec.Status == "matched" && dec.Matched != nil {
			matchedMBID := strings.TrimSpace(dec.Matched.MBID)
			graph, gerr := mbClient.GetReleaseGraph(ctx, matchedMBID)
			if gerr != nil {
				code := "LOOKUP_OFFLINE"
				if !errors.Is(gerr, lookup.ErrOfflineOrUnavailable) {
					code = "MB_FAILED"
				}
				return nil, matchedMBID, "", code, gerr.Error()
			}
			artistMBID := w.extractArtistMBIDFromGraph(ctx, job.ArtistID, graph.Artists)
			enr, eerr := gallery.EnrichFromMusicBrainzGraph(graph)
			if eerr != nil {
				return nil, matchedMBID, artistMBID, "ENRICH_FAILED", eerr.Error()
			}
			return &enr, matchedMBID, artistMBID, "", ""
		}
	}

	return nil, mbid, "", errCode, errDetail
}

func (w *PostIntakeWorker) extractArtistMBIDFromGraph(ctx context.Context, artistID string, credits []lookup.ArtistCredit) string {
	if artistID == "" || len(credits) == 0 {
		return ""
	}
	var names []string
	if art, err := w.readLedger.GetArtist(ctx, artistID); err == nil {
		if art.CanonicalName != "" {
			names = append(names, art.CanonicalName)
		}
		if art.DisplayName != "" {
			names = append(names, art.DisplayName)
		}
	}
	if aliases, err := w.readGallery.ListArtistAliases(ctx, artistID); err == nil {
		names = append(names, aliases...)
	}
	return gallery.SelectUniqueArtistMBIDFromReleaseCredits(names, credits)
}

func (w *PostIntakeWorker) elapsed(start time.Time) time.Duration {
	if w.opts.Now != nil {
		return w.opts.Now().Sub(start)
	}
	return time.Since(start)
}
