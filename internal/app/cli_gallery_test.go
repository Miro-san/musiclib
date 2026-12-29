package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func writeTestPNG(t *testing.T, p string, c color.Color, w, h int) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return buf.Bytes()
}

func writeTestJPEG(t *testing.T, p string, c color.Color, w, h int) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return buf.Bytes()
}

func setupGalleryCLIFixture(t *testing.T) (dbPath, artistID, releaseID, classicalReleaseID string) {
	t.Helper()
	ctx := context.Background()
	dbPath = filepath.Join(t.TempDir(), "gallery-cli.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()

	ledger := NewLedgerService(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Test Performer"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	artistID = art.Value.ID

	y2001 := 2001
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title:       "Midnight Album",
		ReleaseYear: &y2001,
		Format:      "CD",
		Artists: []core.CreateReleaseArtistInput{
			{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: "Test Performer"},
		},
	}})
	if err != nil {
		t.Fatalf("CreateRelease pop: %v", err)
	}
	releaseID = rel.Value.ID
	if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
		ReleaseID:    releaseID,
		Reason:       "verified sleeve",
		EvidenceJSON: `{"source":"manual"}`,
		DecidedBy:    "owner",
	}); err != nil {
		t.Fatalf("ConfirmRelease: %v", err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
		ReleaseID: releaseID,
		Kind:      core.KindPhysical,
		Reason:    "owner bought CD",
		DecidedBy: "owner",
	}}); err != nil {
		t.Fatalf("AddItem pop: %v", err)
	}

	y1981 := 1981
	cRel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title:       "Goldberg Study",
		ReleaseYear: &y1981,
		Format:      "CD",
		Artists: []core.CreateReleaseArtistInput{
			{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: "Test Performer"},
		},
	}})
	if err != nil {
		t.Fatalf("CreateRelease classical: %v", err)
	}
	classicalReleaseID = cRel.Value.ID
	if _, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
		ReleaseID: classicalReleaseID,
		Kind:      core.KindPhysical,
		Reason:    "owner bought classical CD",
		DecidedBy: "owner",
	}}); err != nil {
		t.Fatalf("AddItem classical: %v", err)
	}

	// Revoked item on an extra release must not inflate gallery status counts.
	revRel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title: "Revoked Album",
		Artists: []core.CreateReleaseArtistInput{
			{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: "Test Performer"},
		},
	}})
	if err != nil {
		t.Fatalf("CreateRelease revoked: %v", err)
	}
	revItem, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
		ReleaseID: revRel.Value.ID,
		Kind:      core.KindPhysical,
		Reason:    "mistake",
		DecidedBy: "owner",
	}})
	if err != nil {
		t.Fatalf("AddItem revoked: %v", err)
	}
	if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{Input: core.RevokeItemInput{
		ItemID:    revItem.Value.Item.ID,
		Reason:    "returned",
		DecidedBy: "owner",
	}}); err != nil {
		t.Fatalf("RevokeItem: %v", err)
	}

	gStore := storage.NewGalleryStore(db)
	if _, err := gStore.SetReleaseRepertoire(ctx, classicalReleaseID, "classical"); err != nil {
		t.Fatalf("SetReleaseRepertoire: %v", err)
	}
	return dbPath, artistID, releaseID, classicalReleaseID
}

func TestGalleryCLIEndToEndAndHTTPReadback(t *testing.T) {
	ctx := context.Background()
	dbPath, artistID, releaseID, classicalReleaseID := setupGalleryCLIFixture(t)
	tmp := t.TempDir()
	coverDir := filepath.Join(tmp, "covers")
	outsideDir := filepath.Join(tmp, "outside")
	lyricsDir := filepath.Join(tmp, "album-lyrics")
	cacheDir := filepath.Join(tmp, "lookup-cache")

	// Prepare cover files + escaping file + symlink escape.
	pngBytes := writeTestPNG(t, filepath.Join(coverDir, "albums", "midnight.png"), color.NRGBA{R: 25, G: 130, B: 230, A: 255}, 48, 48)
	writeTestJPEG(t, filepath.Join(coverDir, "works", "work-cover.jpg"), color.NRGBA{R: 210, G: 60, B: 45, A: 255}, 32, 32)
	outsideCover := filepath.Join(outsideDir, "secret.png")
	writeTestPNG(t, outsideCover, color.NRGBA{R: 10, G: 20, B: 30, A: 255}, 16, 16)
	symlinkEscape := filepath.Join(coverDir, "albums", "escape.png")
	if err := os.Symlink(outsideCover, symlinkEscape); err != nil {
		t.Fatalf("os.Symlink: %v", err)
	}

	// 1. cover-register: reject traversal, absolute outside path, and symlink escape.
	var out, errBuf bytes.Buffer
	for _, bad := range []string{"../outside/secret.png", outsideCover, "albums/escape.png"} {
		out.Reset()
		errBuf.Reset()
		if code := RunGallery([]string{
			"cover-register", "--db", dbPath, "--cover-dir", coverDir,
			"--release", releaseID, "--file", bad, "--json",
		}, &out, &errBuf); code == ExitOK {
			t.Fatalf("expected cover-register to reject escaping path %q", bad)
		}
	}

	// Register valid PNG cover for release, then re-run idempotently.
	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{
		"cover-register", "--db", dbPath, "--cover-dir", coverDir,
		"--release", releaseID, "--file", filepath.Join("albums", "midnight.png"), "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("cover-register failed (%d): %s", code, errBuf.String())
	}
	var covResp1 struct {
		Cover   storage.GalleryCoverRow `json:"cover"`
		Created bool                    `json:"created"`
	}
	if err := json.Unmarshal(out.Bytes(), &covResp1); err != nil {
		t.Fatalf("decode covResp1: %v", err)
	}
	if !covResp1.Created || covResp1.Cover.RelPath != "albums/midnight.png" ||
		covResp1.Cover.MimeType != "image/png" || covResp1.Cover.DominantRGB != "25,130,230" ||
		covResp1.Cover.Width == nil || *covResp1.Cover.Width != 48 {
		t.Fatalf("unexpected covResp1: %+v", covResp1)
	}

	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{
		"cover-register", "--db", dbPath, "--cover-dir", coverDir,
		"--release", releaseID, "--file", filepath.Join(coverDir, "albums", "midnight.png"), "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("cover-register rerun failed (%d): %s", code, errBuf.String())
	}
	var covResp2 struct {
		Cover   storage.GalleryCoverRow `json:"cover"`
		Created bool                    `json:"created"`
	}
	if err := json.Unmarshal(out.Bytes(), &covResp2); err != nil {
		t.Fatalf("decode covResp2: %v", err)
	}
	if covResp2.Created || covResp2.Cover.ID != covResp1.Cover.ID {
		t.Fatalf("expected idempotent reuse, got %+v vs %+v", covResp1, covResp2)
	}

	// 2. lyrics-import: pre-seed manual lyrics on (1, 2) so it must be protected.
	db, err := storage.OpenNoMigrate(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenNoMigrate: %v", err)
	}
	if _, err := storage.NewGalleryStore(db).UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "manual-d1t2", ReleaseID: releaseID, DiscNumber: 1, TrackNumber: 2,
		PlainText: "Manual Owner Lyrics", Source: "manual",
	}); err != nil {
		t.Fatalf("seed manual lyrics: %v", err)
	}
	_ = db.Close()

	if err := os.MkdirAll(filepath.Join(lyricsDir, "CD2"), 0o755); err != nil {
		t.Fatalf("mkdir lyricsDir: %v", err)
	}
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(lyricsDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("01 - Opening.lrc", "[ti:Opening]\n[00:01.00]Hello world\n[00:05.50]Second line\n")
	mustWrite("1-02 Second.lrc", "[00:01.00]Should not overwrite manual\n")
	mustWrite("CD2/03.txt", "Disc two plain lyrics")
	mustWrite("04 - Blank.txt", "   \n\t\n")
	mustWrite("README.txt", "Not a track lyric")

	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{
		"lyrics-import", "--db", dbPath, "--release", releaseID, "--dir", lyricsDir, "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("lyrics-import dir failed (%d): %s", code, errBuf.String())
	}
	var lyrResp struct {
		Imported       int `json:"imported"`
		SkippedManual  int `json:"skipped_manual"`
		SkippedInvalid int `json:"skipped_invalid"`
	}
	if err := json.Unmarshal(out.Bytes(), &lyrResp); err != nil {
		t.Fatalf("decode lyrResp: %v", err)
	}
	if lyrResp.Imported != 2 || lyrResp.SkippedManual != 1 || lyrResp.SkippedInvalid != 2 {
		t.Fatalf("unexpected lyrics import stats: %+v (%s)", lyrResp, out.String())
	}

	// Single-file import mode.
	singleFile := filepath.Join(tmp, "extra.txt")
	if err := os.WriteFile(singleFile, []byte("Bonus verse"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{
		"lyrics-import", "--db", dbPath, "--release", releaseID,
		"--file", singleFile, "--disc", "1", "--track", "5", "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("lyrics-import single file failed (%d): %s", code, errBuf.String())
	}

	// 3. enrich: mock MusicBrainz ReleaseGraph & Discogs via in-memory httptest.NewTestServer (no sockets/DNS).
	const mbid = "11111111-2222-3333-4444-555555555555"
	var mbHits atomic.Int32
	var discogsAuthSeen string
	mockSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Host {
		case "mb.fixture.invalid":
			mbHits.Add(1)
			_, _ = w.Write([]byte(`{
				"id":"` + mbid + `",
				"title":"Midnight Album",
				"date":"2001-05-01",
				"media":[{
					"position":1,
					"track-count":2,
					"tracks":[
						{"id":"t1","position":1,"number":"1","title":"Opening","recording":{
							"id":"r1","title":"Opening","relations":[
								{"target-type":"artist","type":"producer","artist":{"id":"a1","name":"Jane Producer"}}
							]
						}},
						{"id":"t2","position":2,"number":"2","title":"Second","recording":{
							"id":"r2","title":"Second","relations":[
								{"target-type":"artist","type":"instrument","attributes":["piano"],"artist":{"id":"a2","name":"Bob Pianist"}}
							]
						}}
					]
				}]
			}`))
		case "discogs.fixture.invalid":
			discogsAuthSeen = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{
				"id":9001,
				"title":"Goldberg Study",
				"year":1981,
				"extraartists":[{"name":"Classic Producer","role":"Produced By"}],
				"tracklist":[
					{"position":"1","title":"Aria","duration":"3:05"}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))

	deps := galleryCLIDeps{
		mbBaseURL:      "https://mb.fixture.invalid",
		discogsBaseURL: "https://discogs.fixture.invalid",
		httpClient:     mockSrv.Client(),
		now:            func() time.Time { return time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC) },
	}

	// 3a. --offline fails closed on cache miss.
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich", "--db", dbPath, "--release", releaseID,
		"--mbid", mbid, "--cache-dir", cacheDir, "--offline", "--json",
	}, &out, &errBuf, deps); code == ExitOK {
		t.Fatalf("expected --offline cache miss to fail closed")
	}

	// 3b. --dry-run warms cache and previews JSON without writing DB.
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich", "--db", dbPath, "--release", releaseID,
		"--mbid", mbid, "--cache-dir", cacheDir, "--dry-run", "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("enrich --dry-run failed (%d): %s", code, errBuf.String())
	}
	var dryPreview map[string]any
	if err := json.Unmarshal(out.Bytes(), &dryPreview); err != nil {
		t.Fatalf("decode dryPreview: %v", err)
	}
	if dryPreview["dry_run"] != true || dryPreview["archive_source"] != "musicbrainz:"+mbid {
		t.Fatalf("unexpected dryPreview: %+v", dryPreview)
	}
	db, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewGalleryStore(db).GetReleaseProfile(ctx, releaseID); err == nil {
		t.Fatal("expected --dry-run not to create gallery_release_profiles row")
	}
	_ = db.Close()

	// 3c. --offline + --link-work hits cache (no extra HTTP request) and writes DB.
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich", "--db", dbPath, "--release", releaseID,
		"--mbid", mbid, "--cache-dir", cacheDir, "--offline", "--link-work", "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("enrich --offline --link-work failed (%d): %s", code, errBuf.String())
	}
	if mbHits.Load() != 1 {
		t.Fatalf("expected offline enrich to reuse cache (1 HTTP hit), got %d", mbHits.Load())
	}
	var enrichResp struct {
		FromCache  bool                                `json:"from_cache"`
		LinkedWork *storage.LinkReleaseAlbumWorkResult `json:"linked_work"`
	}
	if err := json.Unmarshal(out.Bytes(), &enrichResp); err != nil {
		t.Fatalf("decode enrichResp: %v", err)
	}
	if !enrichResp.FromCache || enrichResp.LinkedWork == nil || !enrichResp.LinkedWork.WorkCreated {
		t.Fatalf("unexpected enrichResp: %+v", enrichResp)
	}
	if enrichResp.LinkedWork.Recording.RecordingYearStart != nil || enrichResp.LinkedWork.Recording.RecordingYearEnd != nil {
		t.Fatalf("expected default recording years to stay nil, got %+v", enrichResp.LinkedWork.Recording)
	}

	// Register a work cover to exercise --work mode too.
	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{
		"cover-register", "--db", dbPath, "--cover-dir", coverDir,
		"--work", enrichResp.LinkedWork.Work.ID, "--file", "works/work-cover.jpg", "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("cover-register --work failed (%d): %s", code, errBuf.String())
	}

	// 3d. Discogs enrich via MUSICLIB_DISCOGS_TOKEN preserves existing repertoire='classical'.
	t.Setenv(envDiscogsToken, "tok-secret-123")
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich", "--db", dbPath, "--release", classicalReleaseID,
		"--discogs-id", "9001", "--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("discogs enrich failed (%d): %s", code, errBuf.String())
	}
	if discogsAuthSeen != "Discogs token=tok-secret-123" {
		t.Fatalf("unexpected Discogs Authorization header: %q", discogsAuthSeen)
	}
	db, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cProf, err := storage.NewGalleryStore(db).GetReleaseProfile(ctx, classicalReleaseID)
	_ = db.Close()
	if err != nil || cProf.Repertoire != "classical" || cProf.ArchiveSource != "discogs:9001" {
		t.Fatalf("expected existing classical repertoire preserved, got %+v err=%v", cProf, err)
	}

	// Explicit --repertoire updates it.
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich", "--db", dbPath, "--release", classicalReleaseID,
		"--discogs-id", "9001", "--cache-dir", cacheDir, "--offline", "--repertoire", "other", "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("discogs enrich --repertoire failed (%d): %s", code, errBuf.String())
	}
	db, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cProf, err = storage.NewGalleryStore(db).GetReleaseProfile(ctx, classicalReleaseID)
	_ = db.Close()
	if err != nil || cProf.Repertoire != "other" {
		t.Fatalf("expected explicit --repertoire=other, got %+v err=%v", cProf, err)
	}

	// 4. status (read-only) reflects exact coverage excluding revoked release.
	out.Reset()
	errBuf.Reset()
	if code := RunGallery([]string{"status", "--db", dbPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("gallery status failed (%d): %s", code, errBuf.String())
	}
	var st storage.GalleryIngestStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	wantStatus := storage.GalleryIngestStatus{
		ActiveReleases:          2,
		LinkedWorkReleases:      1,
		ReleasesWithCover:       1,
		ReleasesWithDominantRGB: 1,
		ReleasesWithTracklist:   2,
		ReleasesWithCredits:     2,
		ReleasesWithLyrics:      1,
		LyricTracks:             4, // d1t1, d1t2(manual), d1t5, d2t3
	}
	if st != wantStatus {
		t.Fatalf("status = %+v, want %+v", st, wantStatus)
	}

	// 5. Verify HTTP API readback via NewReadOnlyAPIHandler.
	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	defer qo.Close()

	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{
		AppVersion: "test",
		CoverDir:   coverDir,
	})

	// /api/v1/pop/albums
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d body=%s", rec.Code, rec.Body.String())
	}
	var albumsResp PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albumsResp); err != nil {
		t.Fatalf("decode albumsResp: %v", err)
	}
	var popAlbum *PopAlbumDTO
	for i := range albumsResp.Albums {
		if albumsResp.Albums[i].Title == "Midnight Album" {
			popAlbum = &albumsResp.Albums[i]
			break
		}
	}
	if popAlbum == nil {
		t.Fatalf("Midnight Album missing from /api/v1/pop/albums: %+v", albumsResp)
	}
	if popAlbum.PrimaryArtistID != artistID || !strings.HasPrefix(popAlbum.DominantRGB, "2") || strings.Count(popAlbum.DominantRGB, ",") != 2 {
		t.Fatalf("expected work cover dominant RGB & artist, got %+v", popAlbum)
	}
	// Verify stored work cover RGB matches returned album dominant RGB (lossy JPEG tolerance).
	db, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workCovers, err := storage.NewGalleryStore(db).ListCoversByWork(ctx, enrichResp.LinkedWork.Work.ID)
	_ = db.Close()
	if err != nil || len(workCovers) != 1 || workCovers[0].MimeType != "image/jpeg" || workCovers[0].DominantRGB != popAlbum.DominantRGB {
		t.Fatalf("expected work cover to match popAlbum dominant RGB, got %+v (err=%v)", workCovers, err)
	}
	if len(popAlbum.Releases) != 1 || popAlbum.Releases[0].DominantRGB != "25,130,230" {
		t.Fatalf("expected release cover dominant RGB, got %+v", popAlbum.Releases)
	}
	relDTO := popAlbum.Releases[0]
	if relDTO.Archive.Tier != gallery.ArchiveTierCredits || len(relDTO.Archive.Credits) != 2 {
		t.Fatalf("expected credits tier with 2 credits, got %+v", relDTO.Archive)
	}
	if len(relDTO.Tracks) != 2 || !relDTO.Tracks[0].HasLyrics || !relDTO.Tracks[1].HasLyrics {
		t.Fatalf("expected 2 tracks with has_lyrics=true, got %+v", relDTO.Tracks)
	}

	// /api/v1/gallery/covers/{id}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, relDTO.CoverURL, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("GET %s failed: code=%d ct=%q len=%d", relDTO.CoverURL, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// /api/v1/pop/lyrics (d1t1 local_file with synced_lrc + stripped plain_text)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+releaseID+"&disc=1&track=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/lyrics d1t1 = %d body=%s", rec.Code, rec.Body.String())
	}
	var lyr1 storage.GalleryTrackLyricsRow
	if err := json.Unmarshal(rec.Body.Bytes(), &lyr1); err != nil {
		t.Fatalf("decode lyr1: %v", err)
	}
	if lyr1.Source != "local_file" || lyr1.PlainText != "Hello world\nSecond line" || !strings.Contains(lyr1.SyncedLRC, "[00:01.00]") {
		t.Fatalf("unexpected lyr1: %+v", lyr1)
	}

	// /api/v1/pop/lyrics (d1t2 manual must remain untouched)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+releaseID+"&disc=1&track=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/lyrics d1t2 = %d", rec.Code)
	}
	var lyr2 storage.GalleryTrackLyricsRow
	if err := json.Unmarshal(rec.Body.Bytes(), &lyr2); err != nil {
		t.Fatalf("decode lyr2: %v", err)
	}
	if lyr2.Source != "manual" || lyr2.PlainText != "Manual Owner Lyrics" {
		t.Fatalf("manual lyrics were overwritten: %+v", lyr2)
	}
}
