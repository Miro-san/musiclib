package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func makeTestPNG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	c := color.RGBA{R: r, G: g, B: b, A: 255}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

type intakeRTFunc func(*http.Request) (*http.Response, error)

func (fn intakeRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestIntakeCoverFourTierFallbackAndSSRFWarning(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "intake-cover.db")
	coverDir := filepath.Join(t.TempDir(), "covers")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var requested []string
	pngFallback := makeTestPNG(t, 200, 60, 40)
	hc := &http.Client{
		Transport: intakeRTFunc(func(req *http.Request) (*http.Response, error) {
			requested = append(requested, req.URL.String())
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("nope")),
				Request:    req,
			}, nil
		}),
	}
	svc := NewIntakeService(db, IntakeServiceDeps{
		CoverDir:     coverDir,
		CoverFetcher: lookup.NewCoverFetcher(lookup.CoverFetchOptions{HTTPClient: hc}),
	})

	res, err := svc.Commit(ctx, intake.IntakeItem{
		IdempotencyKey:   "cover-fallback-1",
		Artist:           "Fallback Artist",
		Title:            "Fallback Album",
		ITunesArtworkURL: "https://is1-ssl.mzstatic.com/image/thumb/Music/100x100bb.jpg",
		MBID:             "11111111-2222-3333-4444-555555555555",
		DiscogsCoverURL:  "https://i.discogs.com/missing.jpg",
		CoverDataBase64:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngFallback),
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.CoverSource != string(intake.CoverSourceInlineBase64) || res.CoverID == "" || res.DominantRGB == "" {
		t.Fatalf("expected inline_base64 fallback cover, got %+v", res)
	}
	if len(requested) != 4 {
		t.Fatalf("expected 4 remote attempts (itunes 1200, itunes orig, caa, discogs), got %v", requested)
	}
	if !strings.Contains(requested[0], "1200x1200bb.jpg") || !strings.Contains(requested[1], "100x100bb.jpg") ||
		!strings.Contains(requested[2], "coverartarchive.org") || !strings.Contains(requested[3], "i.discogs.com") {
		t.Fatalf("unexpected fallback order: %v", requested)
	}
	if len(res.Warnings) < 4 {
		t.Fatalf("expected warnings for failed remote tiers, got %v", res.Warnings)
	}
}

func TestIntakeLampMinimalPendingAndGalleryVisible(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "lamp.db")
	coverDir := filepath.Join(t.TempDir(), "covers")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	svc := NewIntakeService(db, IntakeServiceDeps{
		CoverDir: coverDir,
		Offline:  true,
	})
	pngBytes := makeTestPNG(t, 40, 120, 180)
	price := int64(28000)
	y := 2004

	pv, err := svc.Preview(ctx, intake.IntakeItem{
		Artist:          "Lamp",
		Title:           "恋人へ",
		ReleaseYear:     &y,
		Format:          "CD",
		CoverDataBase64: base64.StdEncoding.EncodeToString(pngBytes),
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if pv.Status != intake.StatusReady || pv.ReleaseStatus != core.ReleasePendingConfirmation {
		t.Fatalf("unexpected preview: %+v", pv)
	}

	res, err := svc.Commit(ctx, intake.IntakeItem{
		IdempotencyKey:     "lamp-koibito-e-1",
		Artist:             "Lamp",
		Title:              "恋人へ",
		ReleaseYear:        &y,
		Format:             "CD",
		ReleaseType:        "studio",
		AcquiredOn:         "2026-12-30",
		AcquisitionChannel: "Disk Union",
		PriceCents:         &price,
		Currency:           "JPY",
		Condition:          "NM",
		ShelfLocation:      "JP-Indie-01",
		Notes:              "no barcode indie press",
		CoverDataBase64:    base64.StdEncoding.EncodeToString(pngBytes),
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.ReleaseStatus != core.ReleasePendingConfirmation || res.WorkID == "" || res.CoverID == "" || res.Repertoire != "pop" {
		t.Fatalf("unexpected Lamp commit result: %+v", res)
	}

	status, err := storage.NewGalleryStore(db).GetGalleryIngestStatus(ctx)
	if err != nil {
		t.Fatalf("GetGalleryIngestStatus: %v", err)
	}
	if status.ActiveReleases != 1 || status.LinkedWorkReleases != 1 || status.ReleasesWithCover != 1 || status.ReleasesWithDominantRGB != 1 {
		t.Fatalf("unexpected gallery status: %+v", status)
	}

	// Verify personal attributes persisted on collection_items.
	detail, err := NewLedgerService(db).GetItem(ctx, res.ItemID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if detail.Item.Kind != core.KindPhysical || detail.Item.ShelfLocation != "JP-Indie-01" || detail.Item.Condition != "NM" {
		t.Fatalf("unexpected collection item: %+v", detail.Item)
	}
}

func TestIntakeLinkSameWorkWithExistingDigitalAlbum(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "merge.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	gStore := storage.NewGalleryStore(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "David Tao"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	y := 1997
	digRel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{Title: "David Tao", ReleaseYear: &y, Format: "FLAC", Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "David Tao"}}},
	})
	if err != nil {
		t.Fatalf("CreateRelease digital: %v", err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{ReleaseID: digRel.Value.ID, Kind: core.KindDigital, Reason: "digital buy", DecidedBy: "owner"}}); err != nil {
		t.Fatalf("AddItem digital: %v", err)
	}
	linked, err := gStore.LinkReleaseToAlbumWork(ctx, storage.LinkReleaseAlbumWorkParams{
		ReleaseID:        digRel.Value.ID,
		Title:            "David Tao",
		PrimaryArtistID:  art.Value.ID,
		FirstReleaseYear: &y,
	})
	if err != nil {
		t.Fatalf("LinkReleaseToAlbumWork: %v", err)
	}

	svc := NewIntakeService(db, IntakeServiceDeps{Offline: true})
	pv, err := svc.Preview(ctx, intake.IntakeItem{
		Artist: "David Tao",
		Title:  "David Tao",
		Format: "Vinyl LP",
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if pv.ConflictKind != intake.ConflictExistingWorkMatch || pv.RecommendedResolution != intake.ResolutionLinkSameWork || pv.ProposedWorkID != linked.Work.ID {
		t.Fatalf("unexpected preview for existing digital album: %+v", pv)
	}

	res, err := svc.Commit(ctx, intake.IntakeItem{
		IdempotencyKey: "dt-vinyl-1",
		Artist:         "David Tao",
		Title:          "David Tao",
		ReleaseYear:    &y,
		Format:         "Vinyl LP",
		Resolution:     intake.ResolutionLinkSameWork,
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.ReleaseID == digRel.Value.ID || res.WorkID != linked.Work.ID {
		t.Fatalf("expected new physical release linked to same work %s, got %+v", linked.Work.ID, res)
	}

	albums, err := NewGalleryService(db, ledger, NewAssetService(db)).ListPopAlbums(ctx)
	if err != nil {
		t.Fatalf("ListPopAlbums: %v", err)
	}
	if albums.Total != 1 || albums.Albums[0].ReleaseCount != 2 || albums.Albums[0].CopyCount != 2 {
		t.Fatalf("expected 1 merged gallery booth with 2 releases and 2 copies, got %+v", albums)
	}
}

func TestIntakeDuplicateEditionBlockAddCopyAndIdempotentReplay(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "dup.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	svc := NewIntakeService(db, IntakeServiceDeps{Offline: true})
	first := intake.IntakeItem{
		IdempotencyKey:   "dup-key-1",
		Artist:           "Miles Davis",
		Title:            "Kind of Blue",
		Barcode:          "07464-64935-2",
		Format:           "CD",
		DiscogsReleaseID: 778899,
		DiscogsMasterID:  112233,
	}
	r1, err := svc.Commit(ctx, first)
	if err != nil {
		t.Fatalf("first Commit: %v", err)
	}
	if r1.ReleaseStatus != core.ReleaseConfirmed || len(r1.ExternalIdentityIDs) != 1 {
		t.Fatalf("expected confirmed release with 1 discogs external identity, got %+v", r1)
	}

	// Identical replay with same idempotency_key must NOT self-block.
	replay, err := svc.Commit(ctx, first)
	if err != nil {
		t.Fatalf("replay Commit: %v", err)
	}
	if !replay.Replayed || replay.ItemID != r1.ItemID || replay.ReleaseID != r1.ReleaseID {
		t.Fatalf("unexpected replay: %+v vs %+v", replay, r1)
	}

	// Same idempotency_key with different payload fails with ErrIdempotencyConflict.
	modified := first
	modified.Condition = "VG+"
	if _, err := svc.Commit(ctx, modified); !errors.Is(err, storage.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// New key matching same Discogs release ID is blocked fail-closed.
	dupDiscogs := first
	dupDiscogs.IdempotencyKey = "dup-key-2"
	var blk *IntakeBlockedError
	if _, err := svc.Commit(ctx, dupDiscogs); !errors.As(err, &blk) || blk.Code != "DUPLICATE_EDITION" {
		t.Fatalf("expected DUPLICATE_EDITION block for discogs_release_id, got %v", err)
	}

	// New key matching normalized barcode only is also blocked.
	dupBarcode := intake.IntakeItem{
		IdempotencyKey: "dup-key-bc",
		Artist:         "Miles Davis",
		Title:          "Kind of Blue",
		Barcode:        "07464649352",
		Format:         "CD",
	}
	if _, err := svc.Commit(ctx, dupBarcode); !errors.As(err, &blk) || blk.Code != "DUPLICATE_EDITION" {
		t.Fatalf("expected DUPLICATE_EDITION block for barcode, got %v", err)
	}

	// Explicit resolution=add_copy succeeds and records 2nd physical copy.
	dupDiscogs.Resolution = intake.ResolutionAddCopy
	r2, err := svc.Commit(ctx, dupDiscogs)
	if err != nil {
		t.Fatalf("add_copy Commit: %v", err)
	}
	if r2.ReleaseID != r1.ReleaseID || r2.ItemID == r1.ItemID {
		t.Fatalf("expected second physical item on same release, got %+v vs %+v", r2, r1)
	}

	stats, err := NewLedgerService(db).Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.PhysicalItems != 2 || stats.TotalDistinctReleases != 1 || stats.ConfirmedReleases != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestIntakeEnrichFromMockDiscogs(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "enrich.db")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	mockClient := &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{
			"id": 5566,
			"title": "Test Vinyl",
			"year": 2020,
			"tracklist": [{"position": "A1", "title": "Opening", "duration": "4:12"}],
			"extraartists": [{"name": "Jane Doe", "role": "Producer"}]
		}`)),
				Request: r,
			}, nil
		}),
	}

	svc := NewIntakeService(db, IntakeServiceDeps{
		DiscogsBaseURL: "https://mock.discogs.local",
		HTTPClient:     mockClient,
		CacheDir:       cacheDir,
		MinInterval:    -1,
		RetryBase:      -1,
	})
	res, err := svc.Commit(ctx, intake.IntakeItem{
		IdempotencyKey:   "enrich-1",
		Artist:           "Enrich Artist",
		Title:            "Test Vinyl",
		Format:           "Vinyl",
		DiscogsReleaseID: 5566,
		Enrich:           true,
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.EnrichedSource != "discogs:5566" || res.EnrichedTracks != 1 || res.EnrichedCredits != 1 {
		t.Fatalf("unexpected enrichment result: %+v", res)
	}
	prof, err := storage.NewGalleryStore(db).GetReleaseProfile(ctx, res.ReleaseID)
	if err != nil {
		t.Fatalf("GetReleaseProfile: %v", err)
	}
	if !strings.Contains(prof.TracklistJSON, "Opening") || !strings.Contains(prof.CreditsJSON, "Jane Doe") {
		t.Fatalf("expected persisted tracklist/credits, got %+v", prof)
	}
}

func TestIntakeAddCopyOnDigitalOnlyDuplicateRelease(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "dig-dup.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Solo Artist"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "Shared Edition",
			Barcode: "4988000000001",
			Format:  "Digital",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Solo Artist"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindDigital, Reason: "digital buy", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("AddItem digital: %v", err)
	}

	svc := NewIntakeService(db, IntakeServiceDeps{Offline: true})
	res, err := svc.Commit(ctx, intake.IntakeItem{
		IdempotencyKey: "dig-to-phys-1",
		Artist:         "Solo Artist",
		Title:          "Shared Edition",
		Barcode:        "4988000000001",
		Format:         "CD",
		Resolution:     intake.ResolutionAddCopy,
	})
	if err != nil {
		t.Fatalf("expected add_copy onto digital-only duplicate to succeed without ErrNoExistingCopyForAdditional, got %v", err)
	}
	if res.ReleaseID != rel.Value.ID {
		t.Fatalf("got release_id=%s, want %s", res.ReleaseID, rel.Value.ID)
	}
}

func TestIntakePreviewReplayAndConflict(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pv-replay.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	svc := NewIntakeService(db, IntakeServiceDeps{Offline: true})
	item := intake.IntakeItem{
		IdempotencyKey:   "pv-key-1",
		Artist:           "Fishmans",
		Title:            "Long Season",
		Format:           "CD",
		DiscogsReleaseID: 123456,
	}
	if _, err := svc.Commit(ctx, item); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	pv, err := svc.Preview(ctx, item)
	if err != nil {
		t.Fatalf("Preview replay: %v", err)
	}
	if !pv.Replayed || pv.Status != intake.StatusReady {
		t.Fatalf("expected Replayed=true Status=ready, got %+v", pv)
	}

	modified := item
	modified.Condition = "VG"
	if _, err := svc.Preview(ctx, modified); !errors.Is(err, storage.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict from Preview, got %v", err)
	}
}
