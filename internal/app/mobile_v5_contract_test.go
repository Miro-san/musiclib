package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestMobileV5ClassicalWorksAndPerformers(t *testing.T) {
	db, handler := setupClassicalTestEnv(t)
	ctx := context.Background()

	t.Run("P0-1 classical works list includes single-recording works filters pagination and cover fallback", func(t *testing.T) {
		rec, _ := doJSONGet(t, handler, "/api/v1/classical/works")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/classical/works = %d body=%s", rec.Code, rec.Body.String())
		}
		var resp ClassicalWorksResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		// Must include ALL 3 active classical compositions (including 1-recording w-op125 & w-op125-exc),
		// and exclude w-pop-1.
		if resp.Total != 3 || len(resp.Works) != 3 {
			t.Fatalf("works total=%d len=%d, want 3/3: %+v", resp.Total, len(resp.Works), resp.Works)
		}
		byID := map[string]ClassicalWorkSummaryDTO{}
		for _, w := range resp.Works {
			byID[w.WorkID] = w
		}
		bwv, ok := byID["w-bwv988"]
		if !ok {
			t.Fatalf("missing w-bwv988")
		}
		// Cover falls back to release cover cov-im37779 when work cover is absent.
		if bwv.CoverURL == nil || *bwv.CoverURL != "/api/v1/gallery/covers/cov-im37779" {
			t.Fatalf("w-bwv988 cover fallback = %v, want /api/v1/gallery/covers/cov-im37779", bwv.CoverURL)
		}
		if bwv.RecordingCount != 2 || bwv.RepresentativeRecording == nil || bwv.RepresentativeRecording.RecordingID != "rec-gould-1955" {
			t.Fatalf("w-bwv988 representative = %+v", bwv.RepresentativeRecording)
		}
		if _, ok := byID["w-op125"]; !ok || byID["w-op125"].RecordingCount != 1 {
			t.Fatalf("single-recording work w-op125 missing or wrong count: %+v", byID["w-op125"])
		}
		if _, ok := byID["w-pop-1"]; ok {
			t.Fatalf("pop album leaked into classical works list")
		}

		// Work-level cover takes precedence over release cover.
		if _, err := db.ExecContext(ctx,
			`INSERT INTO gallery_covers (id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at)
			 VALUES ('cov-work-bwv988', 'w-bwv988', NULL, 'covers/bwv988.jpg', 'image/jpeg', 600, 600, '#223344', 'sha-w', '2026-12-01T00:00:00Z')`); err != nil {
			t.Fatalf("insert work cover: %v", err)
		}
		rec2, _ := doJSONGet(t, handler, "/api/v1/classical/works?era=baroque")
		if rec2.Code != http.StatusOK {
			t.Fatalf("GET era=baroque = %d", rec2.Code)
		}
		var baroqueResp ClassicalWorksResponse
		_ = json.Unmarshal(rec2.Body.Bytes(), &baroqueResp)
		if baroqueResp.Total != 1 || len(baroqueResp.Works) != 1 || baroqueResp.Works[0].WorkID != "w-bwv988" {
			t.Fatalf("baroque filter = %+v", baroqueResp)
		}
		if baroqueResp.Works[0].CoverURL == nil || *baroqueResp.Works[0].CoverURL != "/api/v1/gallery/covers/cov-work-bwv988" {
			t.Fatalf("work cover precedence failed: %v", baroqueResp.Works[0].CoverURL)
		}

		// Form + pagination keeps full filtered total.
		rec3, _ := doJSONGet(t, handler, "/api/v1/classical/works?form=symphony&limit=1&offset=1")
		if rec3.Code != http.StatusOK {
			t.Fatalf("GET form=symphony = %d", rec3.Code)
		}
		var symResp ClassicalWorksResponse
		_ = json.Unmarshal(rec3.Body.Bytes(), &symResp)
		if symResp.Total != 2 || len(symResp.Works) != 1 {
			t.Fatalf("symphony paginated = total:%d len:%d, want 2/1", symResp.Total, len(symResp.Works))
		}

		// Invalid query params return 400.
		bad := httptest.NewRecorder()
		handler.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/classical/works?limit=-1", nil))
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("GET limit=-1 = %d, want 400", bad.Code)
		}
	})

	t.Run("P0-2 classical performers aggregation deduplicates multi-work box sets and serves detail", func(t *testing.T) {
		rec, _ := doJSONGet(t, handler, "/api/v1/classical/performers")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/classical/performers = %d body=%s", rec.Code, rec.Body.String())
		}
		var resp ClassicalPerformersResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Total != 2 || len(resp.Performers) != 2 {
			t.Fatalf("performers total=%d len=%d, want 2: %+v", resp.Total, len(resp.Performers), resp.Performers)
		}
		// Glenn Gould has 2 recordings across 3 unique releases (ml5060, im37779, gould-box),
		// where gould-box carries BOTH recordings — release_count must be 3 and box_set_count must be 1.
		gould := resp.Performers[0]
		if gould.PerformerKey != "art-gould" || gould.RecordingCount != 2 || gould.WorkCount != 1 || gould.ReleaseCount != 3 || gould.BoxSetCount != 1 {
			t.Fatalf("gould summary = %+v, want key=art-gould rec=2 work=1 rel=3 box=1", gould)
		}
		bernstein := resp.Performers[1]
		if bernstein.PerformerKey != "name:leonard bernstein" || bernstein.ArtistID != nil || bernstein.RecordingCount != 1 || bernstein.ReleaseCount != 1 || bernstein.BoxSetCount != 0 {
			t.Fatalf("bernstein summary = %+v", bernstein)
		}

		// Bound performer detail.
		detRec, _ := doJSONGet(t, handler, "/api/v1/classical/performers/art-gould")
		if detRec.Code != http.StatusOK {
			t.Fatalf("GET performer art-gould = %d body=%s", detRec.Code, detRec.Body.String())
		}
		var gouldDet ClassicalPerformerDetailResponse
		_ = json.Unmarshal(detRec.Body.Bytes(), &gouldDet)
		if len(gouldDet.Recordings) != 2 || gouldDet.Performer.ReleaseCount != 3 || gouldDet.Performer.BoxSetCount != 1 {
			t.Fatalf("gould detail = %+v", gouldDet)
		}

		// Unbound performer detail via URL-encoded key.
		encodedKey := url.PathEscape("name:leonard bernstein")
		bernRec, _ := doJSONGet(t, handler, "/api/v1/classical/performers/"+encodedKey)
		if bernRec.Code != http.StatusOK {
			t.Fatalf("GET performer bernstein = %d body=%s", bernRec.Code, bernRec.Body.String())
		}
		var bernDet ClassicalPerformerDetailResponse
		_ = json.Unmarshal(bernRec.Body.Bytes(), &bernDet)
		if len(bernDet.Recordings) != 1 || bernDet.Recordings[0].WorkID != "w-op125" {
			t.Fatalf("bernstein detail = %+v", bernDet)
		}

		// Unknown performer -> 404; POST -> 405.
		miss := httptest.NewRecorder()
		handler.ServeHTTP(miss, httptest.NewRequest(http.MethodGet, "/api/v1/classical/performers/nonexistent", nil))
		if miss.Code != http.StatusNotFound {
			t.Fatalf("GET missing performer = %d, want 404", miss.Code)
		}
		post := httptest.NewRecorder()
		handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/v1/classical/performers", nil))
		if post.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST performers = %d, want 405", post.Code)
		}
	})
}

func TestMobileV5UnifiedSearchDiacriticFolding(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "search-diacritics.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ts := "2026-12-01T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("exec: %v\n%s", err, q)
		}
	}

	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES
		('art-dvorak', 'Antonín Dvořák', 1, ?, ?),
		('art-bohm', 'Karl Böhm', 1, ?, ?)`, ts, ts, ts, ts)
	exec(`INSERT INTO releases (id, title, label, catalog_number, release_year, year_precision, format, status, version, created_at, updated_at) VALUES
		('rel-dvorak9', 'Dvořák: Symphony No. 9', 'DG', '447 412-2', 1979, 'exact', 'CD', 'confirmed', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES
		('rel-dvorak9', 'art-dvorak', 1, 'composer', 'Antonín Dvořák')`)
	exec(`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES
		('item-dv-1', 'rel-dvorak9', 'physical', 'active', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, created_at, updated_at) VALUES
		('rel-dvorak9', 'classical', 0, ?, ?)`, ts, ts)
	exec(`INSERT INTO gallery_works (id, kind, title, primary_artist_id, original_title, catalogue_system, catalogue_number, work_form, created_at, updated_at) VALUES
		('w-dv9', 'composition', '第九交响曲', 'art-dvorak', 'Symfonie č. 9 e moll', 'Op.', '95', 'symphony', ?, ?)`, ts, ts)
	exec(`INSERT INTO gallery_recordings (id, work_id, performers_json, recording_year_start, audio_channel, is_live, is_excerpt, created_at, updated_at) VALUES
		('rec-dv9', 'w-dv9', '[{"role":"conductor","name":"Karl Böhm","artist_id":"art-bohm"},{"role":"soloist","name":"Witold Lutosławski","artist_id":null}]', 1979, 'stereo', 0, 0, ?, ?)`, ts, ts)
	exec(`INSERT INTO gallery_release_contents (id, release_id, recording_id, position) VALUES
		('rc-dv9', 'rel-dvorak9', 'rec-dv9', 1)`)

	gs := storage.NewGalleryStore(db)
	if _, err := gs.RebuildSearchIndex(ctx); err != nil {
		t.Fatalf("RebuildSearchIndex: %v", err)
	}

	handler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{})

	for _, tc := range []struct {
		query     string
		wantTitle string
	}{
		{"Dvorak", "Antonín Dvořák"},
		{"Bohm", "Karl Böhm"},
		{"Lutoslawski", "Witold Lutosławski"},
	} {
		rec, _ := doJSONGet(t, handler, "/api/v1/search?q="+url.QueryEscape(tc.query))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/search?q=%s = %d body=%s", tc.query, rec.Code, rec.Body.String())
		}
		var resp SearchResponseDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range resp.People {
			if item.Title == tc.wantTitle {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("search %q did not match %q in people: %+v", tc.query, tc.wantTitle, resp.People)
		}
	}
}

func TestMobileV5PopAlbumsQueryAndDetail(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pop-v5.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	t0 := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	gSvc := NewGalleryService(db, ledger, assets)
	gSvc.SetClock(func() time.Time { return t0 })
	gStore := storage.NewGalleryStore(db)
	gStore.SetClock(func() time.Time { return t0 })

	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Test Pop Artist"})
	if err != nil {
		t.Fatal(err)
	}

	makeAlbum := func(workID, title string, year int, tracksJSON, creditsJSON, liner string) {
		t.Helper()
		r, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title:       title,
				ReleaseYear: &year,
				Format:      "CD",
				Artists:     []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Test Pop Artist"}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
			ReleaseID: r.Value.ID, Reason: "ok", EvidenceJSON: `{"ok":true}`, DecidedBy: "owner",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{ReleaseID: r.Value.ID, Kind: core.KindPhysical, Reason: "buy", DecidedBy: "owner"},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := gSvc.UpsertWork(ctx, storage.GalleryWorkRow{
			ID: workID, Kind: "album", Title: title, PrimaryArtistID: art.Value.ID,
			ReleaseType: "studio", FirstReleaseYear: &year,
		}); err != nil {
			t.Fatal(err)
		}
		recRow, err := gSvc.EnsureAlbumDefaultRecording(ctx, workID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gStore.UpsertReleaseContent(ctx, storage.GalleryReleaseContentRow{
			ID: "rc-" + workID, ReleaseID: r.Value.ID, RecordingID: recRow.ID, Position: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
			ReleaseID:     r.Value.ID,
			TracklistJSON: &tracksJSON,
			CreditsJSON:   &creditsJSON,
			LinerNotes:    &liner,
		}); err != nil {
			t.Fatal(err)
		}
	}

	makeAlbum("w-beta", "Beta 1995", 1995,
		`[{"disc_number":1,"track_number":1,"title":"Track B1"}]`,
		`[{"role":"Producer","value":"Prod B"}]`,
		"Liner notes for Beta.")
	makeAlbum("w-alpha", "Alpha 2021", 2021,
		`[{"disc_number":1,"track_number":1,"title":"Track A1"}]`,
		`[{"role":"Producer","value":"Prod A"}]`,
		"Liner notes for Alpha.")

	// Touch view on w-alpha so sort=recent places it first.
	if _, err := gSvc.RecordWorkView(ctx, "w-alpha"); err != nil {
		t.Fatal(err)
	}

	handler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{Now: func() time.Time { return t0 }})

	// 1. Default (no params) keeps exact PC-compatible full payload (year asc, tracks & liner notes present).
	recFull, _ := doJSONGet(t, handler, "/api/v1/pop/albums")
	if recFull.Code != http.StatusOK {
		t.Fatalf("GET full = %d", recFull.Code)
	}
	var fullResp PopAlbumsResponse
	_ = json.Unmarshal(recFull.Body.Bytes(), &fullResp)
	if fullResp.Total != 2 || fullResp.Albums[0].ID != "w-beta" || len(fullResp.Albums[0].Releases[0].Tracks) != 1 || fullResp.Albums[0].Archive.LinerNotes == "" {
		t.Fatalf("default full response broken: %+v", fullResp)
	}

	// 2. ?view=summary omits tracks, credits, and liner_notes.
	recSum, _ := doJSONGet(t, handler, "/api/v1/pop/albums?view=summary")
	if recSum.Code != http.StatusOK {
		t.Fatalf("GET summary = %d", recSum.Code)
	}
	if strings.Contains(recSum.Body.String(), "Track B1") || strings.Contains(recSum.Body.String(), "Liner notes for Beta") {
		t.Fatalf("summary leaked tracks or liner notes: %s", recSum.Body.String())
	}
	var sumResp PopAlbumsResponse
	_ = json.Unmarshal(recSum.Body.Bytes(), &sumResp)
	if len(sumResp.Albums[0].Releases[0].Tracks) != 0 || len(sumResp.Albums[0].Archive.Credits) != 0 || sumResp.Albums[0].Archive.LinerNotes != "" {
		t.Fatalf("summary did not strip archive fields: %+v", sumResp.Albums[0])
	}

	// 3. Decade filter + sort=recent + sort=title + pagination.
	recDec, _ := doJSONGet(t, handler, "/api/v1/pop/albums?decade=1990s")
	var decResp PopAlbumsResponse
	_ = json.Unmarshal(recDec.Body.Bytes(), &decResp)
	if decResp.Total != 1 || len(decResp.Albums) != 1 || decResp.Albums[0].ID != "w-beta" {
		t.Fatalf("decade=1990s = %+v", decResp)
	}

	recRecent, _ := doJSONGet(t, handler, "/api/v1/pop/albums?sort=recent&limit=1&offset=0")
	var recentResp PopAlbumsResponse
	_ = json.Unmarshal(recRecent.Body.Bytes(), &recentResp)
	if recentResp.Total != 2 || len(recentResp.Albums) != 1 || recentResp.Albums[0].ID != "w-alpha" {
		t.Fatalf("sort=recent = %+v", recentResp)
	}

	recTitle, _ := doJSONGet(t, handler, "/api/v1/pop/albums?sort=title")
	var titleResp PopAlbumsResponse
	_ = json.Unmarshal(recTitle.Body.Bytes(), &titleResp)
	if titleResp.Albums[0].ID != "w-alpha" || titleResp.Albums[1].ID != "w-beta" {
		t.Fatalf("sort=title order = %s, %s", titleResp.Albums[0].ID, titleResp.Albums[1].ID)
	}

	// 4. GET /api/v1/pop/albums/{id} returns full album detail.
	recDet, _ := doJSONGet(t, handler, "/api/v1/pop/albums/w-beta")
	if recDet.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums/w-beta = %d body=%s", recDet.Code, recDet.Body.String())
	}
	var det PopAlbumDTO
	_ = json.Unmarshal(recDet.Body.Bytes(), &det)
	if det.ID != "w-beta" || len(det.Releases[0].Tracks) != 1 || det.Archive.Tier != gallery.ArchiveTierEditorial || det.Archive.LinerNotes != "Liner notes for Beta." {
		t.Fatalf("album detail = %+v", det)
	}

	// 5. Validation & 404 checks.
	for _, badURL := range []string{
		"/api/v1/pop/albums?view=bad",
		"/api/v1/pop/albums?sort=bad",
		"/api/v1/pop/albums?decade=1995",
		"/api/v1/pop/albums?limit=-1",
	} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, badURL, nil))
		if r.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d, want 400", badURL, r.Code)
		}
	}
	miss := httptest.NewRecorder()
	handler.ServeHTTP(miss, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums/nonexistent", nil))
	if miss.Code != http.StatusNotFound {
		t.Fatalf("GET missing album = %d, want 404", miss.Code)
	}
}

func TestClassicalUncataloguedReleases(t *testing.T) {
	db, handler := setupClassicalTestEnv(t)
	ctx := context.Background()
	ledger := NewLedgerService(db)
	gStore := storage.NewGalleryStore(db)

	createClassical := func(title, label, catNo, format string, year int, kind core.CollectionKind, artistName string) (relID, itemID string) {
		t.Helper()
		artRes, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: artistName})
		if err != nil {
			t.Fatal(err)
		}
		y := year
		relRes, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title:         title,
				Label:         label,
				CatalogNumber: catNo,
				Format:        format,
				ReleaseYear:   &y,
				Artists:       []core.CreateReleaseArtistInput{{ArtistID: artRes.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: artistName}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		itemRes, err := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{ReleaseID: relRes.Value.ID, Kind: kind, Reason: "owner", DecidedBy: "owner"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gStore.SetReleaseRepertoire(ctx, relRes.Value.ID, "classical"); err != nil {
			t.Fatal(err)
		}
		return relRes.Value.ID, itemRes.Value.Item.ID
	}

	// Older physical-only uncatalogued classical release.
	relPhys, _ := createClassical("Brahms Symphonies", "DG", "419 233-2", "CD", 1986, core.KindPhysical, "Karajan")
	_, _ = db.ExecContext(ctx, `UPDATE collection_items SET created_at = '2026-12-01T00:00:00Z' WHERE release_id = ?`, relPhys)

	// Newer digital uncatalogued classical release.
	relDig, _ := createClassical("Mahler Symphony No. 5", "Decca", "478 001", "FLAC", 2008, core.KindDigital, "Solti")
	_, _ = db.ExecContext(ctx, `UPDATE collection_items SET created_at = '2026-12-10T00:00:00Z' WHERE release_id = ?`, relDig)

	// Revoked uncatalogued classical release (must NOT appear).
	_, itemRev := createClassical("Revoked Classical", "EMI", "CDM 7", "CD", 1990, core.KindPhysical, "Klemperer")
	if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{
		Input: core.RevokeItemInput{ItemID: itemRev, Reason: "sold", DecidedBy: "owner"},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Standalone endpoint returns both active uncatalogued releases ordered by added_at DESC.
	rec, _ := doJSONGet(t, handler, "/api/v1/classical/uncatalogued")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/classical/uncatalogued = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp ClassicalUncataloguedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Total != 2 || len(resp.UncataloguedReleases) != 2 {
		t.Fatalf("uncatalogued total=%d len=%d, want 2/2: %+v", resp.Total, len(resp.UncataloguedReleases), resp.UncataloguedReleases)
	}
	if resp.UncataloguedReleases[0].ReleaseID != relDig || !resp.UncataloguedReleases[0].HasDigital {
		t.Fatalf("expected digital Mahler first with has_digital=true, got %+v", resp.UncataloguedReleases[0])
	}
	if resp.UncataloguedReleases[1].ReleaseID != relPhys || resp.UncataloguedReleases[1].HasDigital || resp.UncataloguedReleases[1].CopyCount != 1 {
		t.Fatalf("expected physical Brahms second with has_digital=false, got %+v", resp.UncataloguedReleases[1])
	}
	if resp.UncataloguedReleases[1].Label == nil || *resp.UncataloguedReleases[1].Label != "DG" || resp.UncataloguedReleases[1].CatalogNumber == nil || *resp.UncataloguedReleases[1].CatalogNumber != "419 233-2" {
		t.Fatalf("missing label/catalog_number on Brahms: %+v", resp.UncataloguedReleases[1])
	}

	// 2. Also exposed on GET /api/v1/classical/composers.
	compRec, _ := doJSONGet(t, handler, "/api/v1/classical/composers")
	if compRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/classical/composers = %d body=%s", compRec.Code, compRec.Body.String())
	}
	var compResp ClassicalComposersResponse
	if err := json.Unmarshal(compRec.Body.Bytes(), &compResp); err != nil {
		t.Fatal(err)
	}
	if len(compResp.UncataloguedReleases) != 2 || compResp.UncataloguedReleases[0].ReleaseID != relDig {
		t.Fatalf("composers.uncatalogued_releases = %+v", compResp.UncataloguedReleases)
	}

	// 3. Once linked to a composition recording, it disappears from uncatalogued.
	if _, err := gStore.UpsertReleaseContent(ctx, storage.GalleryReleaseContentRow{
		ID: "rc-link-brahms", ReleaseID: relPhys, RecordingID: "rec-gould-1955", Position: 1,
	}); err != nil {
		t.Fatal(err)
	}
	recAfter, _ := doJSONGet(t, handler, "/api/v1/classical/uncatalogued")
	var respAfter ClassicalUncataloguedResponse
	_ = json.Unmarshal(recAfter.Body.Bytes(), &respAfter)
	if respAfter.Total != 1 || respAfter.UncataloguedReleases[0].ReleaseID != relDig {
		t.Fatalf("expected Brahms removed after linking, got %+v", respAfter)
	}

	// 4. POST must return 405.
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/api/v1/classical/uncatalogued", nil))
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/classical/uncatalogued = %d, want 405", postRec.Code)
	}
}
