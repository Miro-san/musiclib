package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func newMockEnrichHTTPClient(mbArtistID, mbReleaseID string, blockCh chan struct{}, startedCh chan struct{}, failAll *atomic.Bool) *http.Client {
	var once sync.Once
	return &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			if failAll != nil && failAll.Load() {
				return &http.Response{
					StatusCode: http.StatusBadGateway,
					Header:     http.Header{"Content-Type": []string{"text/plain"}},
					Body:       io.NopCloser(strings.NewReader("upstream error")),
					Request:    r,
				}, nil
			}
			if startedCh != nil {
				once.Do(func() { close(startedCh) })
			}
			if blockCh != nil {
				select {
				case <-blockCh:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			}

			var body string
			switch {
			case r.URL.Host == "mock.discogs.local" && strings.HasPrefix(r.URL.Path, "/releases/"):
				body = `{
					"id": 9001,
					"title": "First Album",
					"year": 1997,
					"extraartists": [{"name": "Jim Lee", "role": "Producer"}],
					"tracklist": [
						{"type_": "track", "position": "1", "title": "Opening Nighttrack", "duration": "4:12"},
						{"type_": "track", "position": "2", "title": "Second Melody", "duration": "3:45"}
					]
				}`
			case r.URL.Host == "mock.mb.local" && strings.HasPrefix(r.URL.Path, "/ws/2/release/"+mbReleaseID):
				body = `{
					"id": "` + mbReleaseID + `",
					"title": "First Album",
					"date": "1997-12-06",
					"artist-credit": [{"name": "David Tao", "artist": {"id": "` + mbArtistID + `", "name": "David Tao"}}],
					"media": [{"position": 1, "track-count": 1, "tracks": [
						{"id": "tr-1", "position": 1, "number": "1", "title": "Opening Nighttrack", "recording": {
							"id": "rec-1", "title": "Opening Nighttrack",
							"relations": [{"target-type": "artist", "type": "producer", "artist": {"id": "p-1", "name": "Jim Lee"}}]
						}}
					]}]
				}`
			case r.URL.Host == "mock.mb.local" && r.URL.Path == "/ws/2/artist/":
				body = `{"artists":[{"id":"` + mbArtistID + `","name":"David Tao","sort-name":"Tao, David","score":100,"aliases":[{"name":"陶喆"}]}]}`
			case r.URL.Host == "mock.mb.local" && r.URL.Path == "/ws/2/release-group":
				body = `{
					"release-group-offset": 0,
					"release-group-count": 4,
					"release-groups": [
						{"id":"rg-1","primary-type":"Album","secondary-types":[],"title":"First Album","first-release-date":"1997-12"},
						{"id":"rg-2","primary-type":"Album","secondary-types":[],"title":"I'm OK","first-release-date":"1999"},
						{"id":"rg-3","primary-type":"Album","secondary-types":[],"title":"Black Tangerine","first-release-date":"2002"},
						{"id":"rg-live","primary-type":"Album","secondary-types":["Live"],"title":"Live Concert","first-release-date":"2003"}
					]
				}`
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{}`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	}
}

func TestPostIntakeHookNonBlockingEnrichmentDiscographyAndSearch(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "post-intake.db")
	cacheDir := filepath.Join(tmp, "cache")
	coverDir := filepath.Join(tmp, "covers")
	const (
		mbArtistID  = "11111111-1111-4111-8111-111111111111"
		mbReleaseID = "22222222-2222-4222-8222-222222222222"
	)

	writeDB, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = writeDB.Close() })

	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = readDB.Close() })

	blockCh := make(chan struct{})
	startedCh := make(chan struct{})
	mockHTTP := newMockEnrichHTTPClient(mbArtistID, mbReleaseID, blockCh, startedCh, nil)
	var logBuf bytes.Buffer
	logger := NewServerLogger(&logBuf, 300*time.Millisecond)

	worker := NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
		CacheDir:       cacheDir,
		DiscogsToken:   "tok-test",
		DiscogsBaseURL: "https://mock.discogs.local",
		MBBaseURL:      "https://mock.mb.local",
		HTTPClient:     mockHTTP,
		MinInterval:    -1,
		RetryBase:      time.Millisecond,
		Logger:         logger,
	})
	worker.Start(ctx)
	t.Cleanup(worker.Stop)

	handler := NewReadOnlyAPIHandler(NewLedgerService(readDB), NewAssetService(readDB), ServeOptions{
		AppVersion:       "test",
		CoverDir:         coverDir,
		GalleryWritable:  true,
		GalleryWriteDB:   writeDB,
		IntakeEnabled:    true,
		IntakeWriteDB:    writeDB,
		PostIntakeWorker: worker,
		IntakeDeps: IntakeServiceDeps{
			CoverDir:       coverDir,
			CacheDir:       cacheDir,
			DiscogsToken:   "tok-test",
			DiscogsBaseURL: "https://mock.discogs.local",
			MBBaseURL:      "https://mock.mb.local",
			HTTPClient:     mockHTTP,
			Offline:        true,
		},
		Logger: logger,
	})

	// Commit while mock external server is blocked. Response must return immediately!
	start := time.Now()
	body := `{
		"idempotency_key": "pi-1",
		"artist": "David Tao",
		"title": "First Album",
		"release_year": 1997,
		"release_type": "studio",
		"discogs_release_id": 9001,
		"mbid": "` + mbReleaseID + `"
	}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(body)))
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("commit = %d body=%s", rec.Code, rec.Body.String())
	}
	if elapsed > 2*time.Second {
		t.Fatalf("commit appears blocked by background enrichment: elapsed=%v", elapsed)
	}
	var commitRes IntakeCommitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &commitRes); err != nil {
		t.Fatalf("decode commit: %v", err)
	}
	if !commitRes.EnrichmentQueued {
		t.Fatalf("expected enrichment_queued=true, got %+v", commitRes)
	}

	// Ensure worker actually reached the blocked mock HTTP request.
	select {
	case <-startedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start HTTP enrichment request")
	}

	// Concurrent gallery write (wishlist) while worker is blocked on HTTP must succeed cleanly.
	wlRec := httptest.NewRecorder()
	handler.ServeHTTP(wlRec, httptest.NewRequest(http.MethodPut, "/api/v1/pop/wishlist",
		strings.NewReader(`{"id":"wl-ok","artist_id":"`+commitRes.ArtistID+`","work_title":"I'm OK","release_year":1999,"release_type":"studio"}`)))
	if wlRec.Code != http.StatusOK {
		t.Fatalf("concurrent wishlist PUT = %d body=%s", wlRec.Code, wlRec.Body.String())
	}

	// Unblock worker and wait until idle.
	close(blockCh)
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := worker.WaitIdle(waitCtx); err != nil {
		t.Fatalf("WaitIdle: %v", err)
	}

	// Verify release archive cache populated from Discogs (priority over MBID).
	gs := storage.NewGalleryStore(readDB)
	prof, err := gs.GetReleaseProfile(ctx, commitRes.ReleaseID)
	if err != nil {
		t.Fatalf("GetReleaseProfile: %v", err)
	}
	if prof.ArchiveSource != "discogs:9001" || !strings.Contains(prof.TracklistJSON, "Opening Nighttrack") || !strings.Contains(prof.CreditsJSON, "Jim Lee") {
		t.Fatalf("unexpected enriched release profile: %+v", prof)
	}

	// Verify artist studio discography cached (3 plain studio albums, Live excluded)
	// and GET /api/v1/pop/artists/{id} excludes owned "First Album" and wishlisted "I'm OK".
	artRec := httptest.NewRecorder()
	handler.ServeHTTP(artRec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+commitRes.ArtistID, nil))
	if artRec.Code != http.StatusOK {
		t.Fatalf("GET artist = %d body=%s", artRec.Code, artRec.Body.String())
	}
	var artDTO PopArtistDTO
	if err := json.Unmarshal(artRec.Body.Bytes(), &artDTO); err != nil {
		t.Fatalf("decode artist DTO: %v", err)
	}
	if artDTO.StudioTotalOverride == nil || *artDTO.StudioTotalOverride != 3 || artDTO.StudioTotalSource != "musicbrainz" {
		t.Fatalf("unexpected studio_total_override: %v source=%q", artDTO.StudioTotalOverride, artDTO.StudioTotalSource)
	}
	if artDTO.Badges.StudioOwned != 1 || artDTO.Badges.StudioTotal != 3 || artDTO.Badges.StudioComplete {
		t.Fatalf("unexpected artist badges: %+v", artDTO.Badges)
	}
	if len(artDTO.MissingStudioAlbums) != 1 || artDTO.MissingStudioAlbums[0].Title != "Black Tangerine" || artDTO.MissingStudioAlbums[0].MBID != "rg-3" {
		t.Fatalf("unexpected missing_studio_albums: %+v", artDTO.MissingStudioAlbums)
	}

	// Verify FTS5 search index was rebuilt with enriched track title & credit.
	searchRec := httptest.NewRecorder()
	handler.ServeHTTP(searchRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=Nighttrack", nil))
	if searchRec.Code != http.StatusOK || !strings.Contains(searchRec.Body.String(), commitRes.ReleaseID) {
		t.Fatalf("search for enriched track failed: code=%d body=%s", searchRec.Code, searchRec.Body.String())
	}
}

func TestPostIntakeWorkerOfflineAndManualOverrideAndDedup(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "post-intake-edge.db")
	cacheDir := filepath.Join(tmp, "cache")
	const (
		mbArtistID  = "33333333-3333-4333-8333-333333333333"
		mbReleaseID = "44444444-4444-4444-8444-444444444444"
	)

	writeDB, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	writeDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = writeDB.Close() })
	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = readDB.Close() })

	ledger := NewLedgerService(writeDB)
	artRes, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "David Tao"})
	if err != nil {
		t.Fatal(err)
	}
	relRes, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "First Album",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: artRes.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "David Tao"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: relRes.Value.ID, Kind: core.KindPhysical, Reason: "owner", DecidedBy: "owner"},
	}); err != nil {
		t.Fatal(err)
	}

	// Set explicit manual override = 12.
	gsWrite := storage.NewGalleryStore(writeDB)
	manual12 := 12
	if _, err := gsWrite.UpsertArtistManualProfile(ctx, storage.GalleryArtistProfileManualPatch{
		ArtistID:            artRes.Value.ID,
		StudioTotalOverride: &manual12,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Offline mode degrades silently and logs structured event.
	var logBuf bytes.Buffer
	logger := NewServerLogger(&logBuf, 300*time.Millisecond)
	offlineWorker := NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
		Offline:   true,
		CacheDir:  cacheDir,
		Logger:    logger,
		QueueSize: 1,
	})
	offlineWorker.Start(ctx)
	if !offlineWorker.Enqueue(PostIntakeJob{ReleaseID: relRes.Value.ID, ArtistID: artRes.Value.ID, Repertoire: "pop", MBID: mbReleaseID}) {
		t.Fatal("expected first enqueue to succeed")
	}
	if offlineWorker.Enqueue(PostIntakeJob{ReleaseID: relRes.Value.ID, ArtistID: artRes.Value.ID, Repertoire: "pop", MBID: mbReleaseID}) {
		t.Fatal("expected duplicate enqueue for same release_id to be rejected")
	}
	drainCtx1, cancel1 := context.WithTimeout(ctx, 10*time.Second)
	defer cancel1()
	if err := offlineWorker.DrainAndStop(drainCtx1); err != nil {
		t.Fatalf("offline DrainAndStop: %v", err)
	}
	if !strings.Contains(logBuf.String(), "post_intake_enrich") || !strings.Contains(logBuf.String(), "LOOKUP_OFFLINE") {
		t.Fatalf("expected offline warning in structured log, got:\n%s", logBuf.String())
	}

	// 2. Online worker populates discography cache WITHOUT overwriting manual override 12.
	mockHTTP := newMockEnrichHTTPClient(mbArtistID, mbReleaseID, nil, nil, nil)
	onlineWorker := NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
		CacheDir:    cacheDir,
		MBBaseURL:   "https://mock.mb.local",
		HTTPClient:  mockHTTP,
		MinInterval: -1,
		RetryBase:   time.Millisecond,
		Logger:      logger,
	})
	onlineWorker.Start(ctx)
	if !onlineWorker.Enqueue(PostIntakeJob{ReleaseID: relRes.Value.ID, ArtistID: artRes.Value.ID, Repertoire: "pop", MBID: mbReleaseID}) {
		t.Fatal("expected online enqueue to succeed")
	}
	drainCtx2, cancel2 := context.WithTimeout(ctx, 10*time.Second)
	defer cancel2()
	if err := onlineWorker.DrainAndStop(drainCtx2); err != nil {
		t.Fatalf("online DrainAndStop: %v", err)
	}

	prof, err := storage.NewGalleryStore(readDB).GetArtistProfile(ctx, artRes.Value.ID)
	if err != nil {
		t.Fatalf("GetArtistProfile: %v", err)
	}
	if prof.StudioTotalOverride == nil || *prof.StudioTotalOverride != 12 || prof.StudioTotalSource != "manual" {
		t.Fatalf("manual override was clobbered by post-intake worker: %+v", prof)
	}
	if prof.MusicBrainzArtistID != mbArtistID || !strings.Contains(prof.StudioDiscographyJSON, "Black Tangerine") {
		t.Fatalf("discography cache should still be populated: %+v", prof)
	}
}

func TestCLIArtistProfileAndIntakeImportPostHook(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cli-hook.db")
	cacheDir := filepath.Join(tmp, "cache")
	coverDir := filepath.Join(tmp, "covers")
	const (
		mbArtistID  = "55555555-5555-4555-8555-555555555555"
		mbReleaseID = "66666666-6666-4666-8666-666666666666"
	)

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	_ = db.Close()

	itemsFile := filepath.Join(tmp, "items.json")
	if err := os.WriteFile(itemsFile, []byte(`[{
		"idempotency_key": "cli-hook-1",
		"artist": "David Tao",
		"title": "First Album",
		"release_year": 1997,
		"release_type": "studio",
		"mbid": "`+mbReleaseID+`"
	}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	mockHTTP := newMockEnrichHTTPClient(mbArtistID, mbReleaseID, nil, nil, nil)
	var out, errOut bytes.Buffer
	code := runIntakeWithDeps([]string{
		"import", "--db", dbPath, "--file", itemsFile, "--cover-dir", coverDir,
		"--cache-dir", cacheDir, "--apply", "--json",
	}, &out, &errOut, intakeCLIDeps{
		mbBaseURL:   "https://mock.mb.local",
		httpClient:  mockHTTP,
		minInterval: -1,
		retryBase:   time.Millisecond,
	})
	if code != ExitOK {
		t.Fatalf("intake import --apply exit=%d stderr=%s", code, errOut.String())
	}
	var rep intakeImportReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if rep.Committed != 1 || rep.Items[0].Result == nil {
		t.Fatalf("unexpected report: %+v", rep)
	}
	artistID := rep.Items[0].Result.ArtistID
	releaseID := rep.Items[0].Result.ReleaseID

	// Verify CLI drained post-intake enrichment before returning.
	ro, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	gs := storage.NewGalleryStore(ro)
	relProf, err := gs.GetReleaseProfile(ctx, releaseID)
	if err != nil || !strings.Contains(relProf.TracklistJSON, "Opening Nighttrack") {
		t.Fatalf("CLI post-intake hook did not enrich release: prof=%+v err=%v", relProf, err)
	}

	// Test `gallery artist-profile` read-only inspect, manual override, and clear.
	out.Reset()
	errOut.Reset()
	code = runGalleryWithDeps([]string{
		"artist-profile", "--db", dbPath, "--artist", artistID, "--studio-total", "8", "--bio", "R&B pioneer", "--json",
	}, &out, &errOut, galleryCLIDeps{
		mbBaseURL:   "https://mock.mb.local",
		httpClient:  mockHTTP,
		minInterval: -1,
		retryBase:   time.Millisecond,
	})
	if code != ExitOK {
		t.Fatalf("artist-profile set exit=%d stderr=%s", code, errOut.String())
	}
	var apOut struct {
		Artist  PopArtistDTO                    `json:"artist"`
		Profile storage.GalleryArtistProfileRow `json:"profile"`
	}
	if err := json.Unmarshal(out.Bytes(), &apOut); err != nil {
		t.Fatalf("decode artist-profile: %v", err)
	}
	if apOut.Profile.StudioTotalOverride == nil || *apOut.Profile.StudioTotalOverride != 8 || apOut.Profile.StudioTotalSource != "manual" || apOut.Profile.BioShort != "R&B pioneer" {
		t.Fatalf("unexpected artist-profile after manual update: %+v", apOut.Profile)
	}

	// --sync-discography must preserve manual override 8.
	out.Reset()
	errOut.Reset()
	code = runGalleryWithDeps([]string{
		"artist-profile", "--db", dbPath, "--artist", artistID, "--cache-dir", cacheDir, "--sync-discography", "--json",
	}, &out, &errOut, galleryCLIDeps{
		mbBaseURL:   "https://mock.mb.local",
		httpClient:  mockHTTP,
		minInterval: -1,
		retryBase:   time.Millisecond,
	})
	if code != ExitOK {
		t.Fatalf("artist-profile sync exit=%d stderr=%s", code, errOut.String())
	}
	if err := json.Unmarshal(out.Bytes(), &apOut); err != nil {
		t.Fatalf("decode sync output: %v", err)
	}
	if apOut.Profile.StudioTotalOverride == nil || *apOut.Profile.StudioTotalOverride != 8 || apOut.Profile.StudioTotalSource != "manual" {
		t.Fatalf("sync-discography overwrote manual override: %+v", apOut.Profile)
	}

	// Clear manual override.
	out.Reset()
	errOut.Reset()
	code = runGalleryWithDeps([]string{
		"artist-profile", "--db", dbPath, "--artist", artistID, "--clear-studio-total", "--json",
	}, &out, &errOut, galleryCLIDeps{})
	if code != ExitOK {
		t.Fatalf("artist-profile clear exit=%d stderr=%s", code, errOut.String())
	}
	var apCleared struct {
		Artist  PopArtistDTO                    `json:"artist"`
		Profile storage.GalleryArtistProfileRow `json:"profile"`
	}
	if err := json.Unmarshal(out.Bytes(), &apCleared); err != nil {
		t.Fatalf("decode clear output: %v", err)
	}
	if apCleared.Profile.StudioTotalOverride != nil || apCleared.Profile.StudioTotalSource != "" || apCleared.Artist.Badges.StudioComplete {
		t.Fatalf("clear studio total failed: %+v badges=%+v", apCleared.Profile, apCleared.Artist.Badges)
	}
}

func makeDarkSleeveWithTinyYellowAccentPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= w/2-2 && x < w/2+2 && y >= h/2-2 && y < h/2+2 {
				img.Set(x, y, color.RGBA{R: 230, G: 194, B: 41, A: 255})
			} else {
				img.Set(x, y, color.RGBA{R: 16, G: 17, B: 19, A: 255})
			}
		}
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestPostIntakeWorkerHook2CoverCalibration(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "hook2.db")
	cacheDir := filepath.Join(tmp, "cache")
	coverDir := filepath.Join(tmp, "covers")

	writeDB, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	writeDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = writeDB.Close() })
	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = readDB.Close() })

	ledger := NewLedgerService(writeDB)
	gsWrite := storage.NewGalleryStore(writeDB)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Die Toten Hosen"})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "In Aller Stille",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Die Toten Hosen"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Seed old non-square Discogs cover with misleading muddy yellow dominant_rgb.
	oldW, oldH := 600, 520
	oldCov, _, err := gsWrite.UpsertCoverByTargetAndSHA256(ctx, storage.GalleryCoverRow{
		ReleaseID:   rel.Value.ID,
		RelPath:     "old/discogs.jpg",
		MimeType:    "image/jpeg",
		Width:       &oldW,
		Height:      &oldH,
		DominantRGB: "230,194,41",
		SHA256:      "old-discogs-sha",
	})
	if err != nil {
		t.Fatal(err)
	}

	calibratedPNG := makeDarkSleeveWithTinyYellowAccentPNG(t, 600, 600)
	var (
		appleCountries []string
		fetchedURLs    []string
		mode           atomic.Int32 // 0=ok(de), 1=tribute-mismatch, 2=429
	)
	mockHTTP := &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "mock.apple.local":
				ct := r.URL.Query().Get("country")
				appleCountries = append(appleCountries, ct)
				switch mode.Load() {
				case 2:
					return &http.Response{StatusCode: http.StatusTooManyRequests, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("429")), Request: r}, nil
				case 1:
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(`{
							"resultCount": 1,
							"results": [{"wrapperType":"collection","collectionId":999,"collectionName":"In Aller Stille (Tribute)","artistName":"Die Toten Hosen Tribute","trackCount":10,"artworkUrl100":"https://is1-ssl.mzstatic.com/image/thumb/Tribute/100x100bb.jpg"}]
						}`)),
						Request: r,
					}, nil
				default:
					if ct == "de" {
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     http.Header{"Content-Type": []string{"application/json"}},
							Body: io.NopCloser(strings.NewReader(`{
								"resultCount": 1,
								"results": [{"wrapperType":"collection","collectionId":8888,"collectionName":"In Aller Stille","artistName":"Die Toten Hosen","trackCount":13,"country":"DEU","artworkUrl100":"https://is1-ssl.mzstatic.com/image/thumb/Music/100x100bb.png"}]
							}`)),
							Request: r,
						}, nil
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"resultCount": 0, "results": []}`)),
						Request:    r,
					}, nil
				}
			case "is1-ssl.mzstatic.com":
				fetchedURLs = append(fetchedURLs, r.URL.String())
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(calibratedPNG)),
					Request:    r,
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
			}
		}),
	}

	// Helper to run one calibration cycle with an isolated lookup cache so each
	// sub-scenario exercises the real mock HTTP response mode instead of a prior
	// cached storefront payload.
	runCycle := func(t *testing.T, cacheSubdir string, m int32) (logOut string) {
		t.Helper()
		mode.Store(m)
		appleCountries = nil
		fetchedURLs = nil
		var buf bytes.Buffer
		lg := NewServerLogger(&buf, 300*time.Millisecond)
		w := NewPostIntakeWorker(readDB, writeDB, PostIntakeWorkerOptions{
			CacheDir:     filepath.Join(cacheDir, cacheSubdir),
			CoverDir:     coverDir,
			AppleBaseURL: "https://mock.apple.local",
			MBBaseURL:    "https://mock.mb.local",
			HTTPClient:   mockHTTP,
			CoverFetcher: lookup.NewCoverFetcher(lookup.CoverFetchOptions{HTTPClient: mockHTTP}),
			MinInterval:  -1,
			RetryBase:    time.Millisecond,
			Logger:       lg,
		})
		w.Start(ctx)
		defer w.Stop()
		w.Enqueue(PostIntakeJob{ReleaseID: rel.Value.ID, ArtistID: art.Value.ID, CoverSource: "discogs"})
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := w.WaitIdle(waitCtx); err != nil {
			t.Fatalf("WaitIdle: %v", err)
		}
		return buf.String()
	}

	// 1. Tribute mismatch must NOT overwrite existing cover.
	runCycle(t, "mismatch", 1)
	covs, _ := storage.NewGalleryStore(readDB).ListCoversByRelease(ctx, rel.Value.ID)
	if len(covs) != 1 || covs[0].ID != oldCov.ID {
		t.Fatalf("tribute mismatch must preserve old cover, got %+v", covs)
	}

	// 2. HTTP 429 logs warning and degrades cleanly without failing worker.
	logOut := runCycle(t, "ratelimit", 2)
	if !strings.Contains(logOut, "post_intake_cover_calibrate") {
		t.Fatalf("expected calibration warning in log on 429, got:\n%s", logOut)
	}

	// 3. Valid 'de' hit (after 'us' miss) upgrades to 1200x1200bb.png, replaces cover ID, and recomputes dark-sleeve dominant_rgb.
	runCycle(t, "calibrated", 0)

	if len(appleCountries) != 2 || appleCountries[0] != "us" || appleCountries[1] != "de" {
		t.Fatalf("expected storefront fallback us -> de and early stop, got %v", appleCountries)
	}
	if len(fetchedURLs) == 0 || !strings.Contains(fetchedURLs[0], "1200x1200bb.png") {
		t.Fatalf("expected upgraded 1200x1200bb.png fetch, got %v", fetchedURLs)
	}
	covs, err = storage.NewGalleryStore(readDB).ListCoversByRelease(ctx, rel.Value.ID)
	if err != nil || len(covs) != 1 {
		t.Fatalf("expected 1 replaced cover, got %+v err=%v", covs, err)
	}
	if covs[0].ID == oldCov.ID || covs[0].DominantRGB == "230,194,41" || covs[0].Width == nil || *covs[0].Width != 600 {
		t.Fatalf("cover was not properly replaced/recomputed: %+v (old=%+v)", covs[0], oldCov)
	}
}
