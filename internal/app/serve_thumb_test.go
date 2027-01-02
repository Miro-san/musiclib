package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func testEncodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8((x * 255) / w), G: uint8((y * 255) / h), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func testEncodeAlphaPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 0})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 100, B: 50, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestThumbCacheLRUEvictionAndSingleflight(t *testing.T) {
	c := newThumbCache(10)
	var calls atomic.Int32

	// Singleflight: 6 concurrent requests for the same key compute only once.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := c.getOrCompute(context.Background(), "k1", func() ([]byte, string, string, error) {
				calls.Add(1)
				return []byte("12345"), "image/jpeg", `"e1"`, nil
			})
			if err != nil || string(e.data) != "12345" {
				t.Errorf("unexpected entry %v err=%v", e, err)
			}
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("singleflight compute calls = %d, want 1", got)
	}

	// Insert k2 (5 bytes -> total 10), touch k1, then insert k3 (5 bytes) -> evicts k2.
	_, _ = c.getOrCompute(context.Background(), "k2", func() ([]byte, string, string, error) {
		return []byte("abcde"), "image/jpeg", `"e2"`, nil
	})
	_, _ = c.getOrCompute(context.Background(), "k1", func() ([]byte, string, string, error) {
		t.Fatalf("expected k1 cache hit")
		return nil, "", "", nil
	})
	_, _ = c.getOrCompute(context.Background(), "k3", func() ([]byte, string, string, error) {
		return []byte("vwxyz"), "image/jpeg", `"e3"`, nil
	})
	entries, used, hits, _ := c.stats()
	if entries != 2 || used != 10 || hits < 1 {
		t.Fatalf("unexpected cache stats: entries=%d used=%d hits=%d", entries, used, hits)
	}
	// k1 should still be present.
	_, _ = c.getOrCompute(context.Background(), "k1", func() ([]byte, string, string, error) {
		t.Fatalf("expected k1 to stay hot in LRU")
		return nil, "", "", nil
	})
}

func TestServeCoverAndHeroThumbnailsAndReadOnlyBoundary(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "thumb.db")
	coverDir := filepath.Join(tmp, "covers")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		t.Fatalf("mkdir covers: %v", err)
	}

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	store := storage.NewGalleryStore(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Bill Evans"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:  "Undercurrent",
			Format: "LP",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Bill Evans"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}

	origJPEG := testEncodeJPEG(t, 1200, 900)
	origSum := sha256.Sum256(origJPEG)
	origSHA := hex.EncodeToString(origSum[:])
	covRel := "cov.jpg"
	if err := os.WriteFile(filepath.Join(coverDir, covRel), origJPEG, 0o644); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	w1200, h900 := 1200, 900
	if _, err := store.CreateCover(ctx, storage.GalleryCoverRow{
		ID: "cov-1", ReleaseID: rel.Value.ID, RelPath: covRel, MimeType: "image/jpeg",
		Width: &w1200, Height: &h900, DominantRGB: "100,100,120", SHA256: origSHA,
		CreatedAt: "2027-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("CreateCover: %v", err)
	}

	heroPNG := testEncodeAlphaPNG(t, 900, 900)
	heroRel := "hero.png"
	if err := os.WriteFile(filepath.Join(coverDir, heroRel), heroPNG, 0o644); err != nil {
		t.Fatalf("write hero: %v", err)
	}
	if _, err := store.UpsertArtistProfile(ctx, storage.GalleryArtistProfileRow{
		ArtistID: art.Value.ID, HeroImageRelPath: heroRel, UpdatedAt: "2027-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("UpsertArtistProfile: %v", err)
	}

	// Enforce read-only cover directory on Unix to prove zero disk writes.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(coverDir, 0o555); err != nil {
			t.Fatalf("chmod coverDir 0555: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(coverDir, 0o755) })
	}

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })

	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{
		AppVersion: "test",
		CoverDir:   coverDir,
	})

	// 1. No ?w= returns byte-identical original with original ETag.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/cov-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET cover original = %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), origJPEG) {
		t.Fatalf("original cover bytes changed")
	}
	if got := rec.Header().Get("ETag"); got != `"`+origSHA+`"` {
		t.Fatalf("original ETag = %q", got)
	}

	// 2. Invalid ?w= returns 400 INVALID_INPUT on both routes.
	for _, path := range []string{
		"/api/v1/gallery/covers/cov-1?w=",
		"/api/v1/gallery/covers/cov-1?w=0",
		"/api/v1/gallery/covers/cov-1?w=299",
		"/api/v1/gallery/covers/cov-1?w=9999",
		"/api/v1/gallery/covers/cov-1?w=abc",
		"/api/v1/gallery/artists/" + art.Value.ID + "/hero?w=450",
	} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d, want 400", path, rec.Code)
		}
	}

	// 3. Cover ?w=300 returns 300x225 JPEG with distinct ETag and 304 support.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/cov-1?w=300", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET cover ?w=300 = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("cover ?w=300 Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || fmtName != "jpeg" || cfg.Width != 300 || cfg.Height != 225 {
		t.Fatalf("cover ?w=300 = %s %dx%d err=%v", fmtName, cfg.Width, cfg.Height, err)
	}
	thumbETag := rec.Header().Get("ETag")
	if thumbETag != `"`+origSHA+`-w300"` {
		t.Fatalf("thumb ETag = %q", thumbETag)
	}
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/cov-1?w=300", nil)
	req304.Header.Set("If-None-Match", thumbETag)
	rec304 := httptest.NewRecorder()
	handler.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match = %d, want 304", rec304.Code)
	}

	// 4. HEAD ?w=600 returns headers with empty body.
	recHead := httptest.NewRecorder()
	handler.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/api/v1/gallery/covers/cov-1?w=600", nil))
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 || recHead.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("HEAD ?w=600 = %d len=%d ct=%q", recHead.Code, recHead.Body.Len(), recHead.Header().Get("Content-Type"))
	}

	// 5. Artist hero alpha PNG ?w=300 stays PNG with ETag & 304.
	recHero := httptest.NewRecorder()
	handler.ServeHTTP(recHero, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/artists/"+art.Value.ID+"/hero?w=300", nil))
	if recHero.Code != http.StatusOK {
		t.Fatalf("GET hero ?w=300 = %d body=%s", recHero.Code, recHero.Body.String())
	}
	if recHero.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("hero ?w=300 Content-Type = %q, want image/png", recHero.Header().Get("Content-Type"))
	}
	heroCfg, heroFmt, err := image.DecodeConfig(bytes.NewReader(recHero.Body.Bytes()))
	if err != nil || heroFmt != "png" || heroCfg.Width != 300 || heroCfg.Height != 300 {
		t.Fatalf("hero ?w=300 = %s %dx%d err=%v", heroFmt, heroCfg.Width, heroCfg.Height, err)
	}
	heroETag := recHero.Header().Get("ETag")
	if heroETag == "" {
		t.Fatalf("hero ?w=300 missing ETag")
	}
	reqHero304 := httptest.NewRequest(http.MethodGet, "/api/v1/gallery/artists/"+art.Value.ID+"/hero?w=300", nil)
	reqHero304.Header.Set("If-None-Match", heroETag)
	recHero304 := httptest.NewRecorder()
	handler.ServeHTTP(recHero304, reqHero304)
	if recHero304.Code != http.StatusNotModified {
		t.Fatalf("hero If-None-Match = %d, want 304", recHero304.Code)
	}

	// 6. Zero new files created inside coverDir.
	entries, err := os.ReadDir(coverDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 files in read-only coverDir, got %d", len(entries))
	}
}

func TestThumbCacheSingleflightCancelIsolationAndPanicSafety(t *testing.T) {
	c := newThumbCache(1024)
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	ctx1, cancel1 := context.WithCancel(context.Background())
	err1Ch := make(chan error, 1)
	go func() {
		_, err := c.getOrCompute(ctx1, "shared", func() ([]byte, string, string, error) {
			calls.Add(1)
			close(started)
			<-release
			return []byte("thumb-bytes"), "image/jpeg", `"etag-1"`, nil
		})
		err1Ch <- err
	}()

	<-started
	res2Ch := make(chan struct {
		data []byte
		err  error
	}, 1)
	go func() {
		entry, err := c.getOrCompute(context.Background(), "shared", func() ([]byte, string, string, error) {
			t.Errorf("second waiter should coalesce instead of recomputing")
			return nil, "", "", nil
		})
		res2Ch <- struct {
			data []byte
			err  error
		}{entry.data, err}
	}()

	// Cancel the first request while compute is still running.
	cancel1()
	if err := <-err1Ch; err != context.Canceled {
		t.Fatalf("caller 1 err = %v, want context.Canceled", err)
	}

	// Let compute finish; caller 2 MUST receive the result with calls == 1.
	close(release)
	res2 := <-res2Ch
	if res2.err != nil || string(res2.data) != "thumb-bytes" {
		t.Fatalf("caller 2 got data=%q err=%v, want thumb-bytes / nil", string(res2.data), res2.err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("compute calls = %d, want 1", got)
	}

	// Panic inside compute must propagate as error instead of deadlocking waiters.
	_, perr := c.getOrCompute(context.Background(), "boom", func() ([]byte, string, string, error) {
		panic("bad decode")
	})
	if perr == nil || !bytes.Contains([]byte(perr.Error()), []byte("panic")) {
		t.Fatalf("expected recovered panic error, got %v", perr)
	}
}

func TestServeThumbCanceledRequestDoesNotLog500(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cancel.db")
	coverDir := filepath.Join(tmp, "covers")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		t.Fatalf("mkdir covers: %v", err)
	}
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger := NewLedgerService(db)
	store := storage.NewGalleryStore(db)
	art, _ := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Artist"})
	rel, _ := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "Album",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Artist"}},
		},
	})
	origJPEG := testEncodeJPEG(t, 600, 600)
	sum := sha256.Sum256(origJPEG)
	origSHA := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(coverDir, "c.jpg"), origJPEG, 0o644); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	w600 := 600
	_, _ = store.CreateCover(ctx, storage.GalleryCoverRow{
		ID: "cov-c", ReleaseID: rel.Value.ID, RelPath: "c.jpg", MimeType: "image/jpeg",
		Width: &w600, Height: &w600, DominantRGB: "10,20,30", SHA256: origSHA, CreatedAt: "2027-01-01T00:00:00Z",
	})
	_, _ = store.UpsertArtistProfile(ctx, storage.GalleryArtistProfileRow{
		ArtistID: art.Value.ID, HeroImageRelPath: "c.jpg", UpdatedAt: "2027-01-01T00:00:00Z",
	})

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })

	var logBuf bytes.Buffer
	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{
		AppVersion: "test",
		CoverDir:   coverDir,
		Logger:     NewServerLogger(&logBuf, 0),
	})

	for _, urlPath := range []string{
		"/api/v1/gallery/covers/cov-c?w=300",
		"/api/v1/gallery/artists/" + art.Value.ID + "/hero?w=300",
	} {
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, urlPath, nil).WithContext(cctx))
		if rec.Code == http.StatusInternalServerError {
			t.Fatalf("%s with canceled context returned 500: %s", urlPath, rec.Body.String())
		}
	}
	if logBuf.Len() != 0 {
		t.Fatalf("canceled thumb requests should not emit 500 logs, got:\n%s", logBuf.String())
	}
}
