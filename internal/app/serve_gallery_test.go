package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestServeGalleryEmptyTablesGracefulDegradationAndReadOnlyGate(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "empty-gallery.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "David Tao"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	y1997 := 1997
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:       "David Tao",
			ReleaseYear: &y1997,
			Format:      "CD",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "David Tao"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{
			ReleaseID: rel.Value.ID,
			Kind:      core.KindPhysical,
			Reason:    "owner add",
			DecidedBy: "owner",
		},
	}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })

	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{AppVersion: "test"})

	// meta reports readonly=true, gallery_writable=false.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/meta = %d", rec.Code)
	}
	var meta apiMetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if !meta.ReadOnly || meta.GalleryWritable {
		t.Fatalf("unexpected meta in read-only mode: %+v", meta)
	}

	// All 4 gallery write endpoints return 405 in default read-only mode.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/pop/views", `{"work_id":"w1"}`},
		{http.MethodPut, "/api/v1/pop/wishlist", `{"work_title":"Album"}`},
		{http.MethodDelete, "/api/v1/pop/wishlist/wl-1", ""},
		{http.MethodPost, "/api/v1/pop/celebrations", `{"artist_id":"a1","badge":"studio"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", tc.method, tc.path, rec.Code)
		}
	}

	// Unlinked release with empty gallery_* tables still renders 1 pop album card.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d body=%s", rec.Code, rec.Body.String())
	}
	var albums PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albums); err != nil {
		t.Fatalf("decode albums: %v", err)
	}
	if albums.Total != 1 || albums.Albums[0].Title != "David Tao" || albums.Albums[0].Archive.Tier != gallery.ArchiveTierMinimal {
		t.Fatalf("unexpected degraded albums: %+v", albums)
	}

	// Today endpoint returns honest non-nil empty slices.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/today", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/today = %d", rec.Code)
	}
	var today gallery.TodayCuration
	if err := json.Unmarshal(rec.Body.Bytes(), &today); err != nil {
		t.Fatalf("decode today: %v", err)
	}
	if today.OnThisDay == nil || len(today.OnThisDay) != 0 ||
		today.SetCompleted == nil || len(today.SetCompleted) != 0 ||
		today.LongUnplayed == nil || len(today.LongUnplayed) != 0 {
		t.Fatalf("expected empty non-nil today slices, got %+v", today)
	}

	_ = assets
}

func TestServeGalleryPopIntegrationAndWritableEndpoints(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "gallery.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	curTime := t0

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	gSvc := NewGalleryService(db, ledger, assets)
	gSvc.SetClock(func() time.Time { return curTime })
	gStore := storage.NewGalleryStore(db)
	gStore.SetClock(func() time.Time { return curTime })

	// Create Core artists & releases.
	artPop, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "David Tao"})
	if err != nil {
		t.Fatalf("CreateArtist pop: %v", err)
	}
	artPop2, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Second Artist"})
	if err != nil {
		t.Fatalf("CreateArtist pop2: %v", err)
	}
	artClassic, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Glenn Gould"})
	if err != nil {
		t.Fatalf("CreateArtist classic: %v", err)
	}

	y1997, y2020, y1981 := 1997, 2020, 1981
	createRel := func(title, artistID, format string, year int, confirm bool) string {
		r, rerr := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title:       title,
				ReleaseYear: &year,
				Format:      format,
				Artists: []core.CreateReleaseArtistInput{
					{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: "Credited"},
				},
			},
		})
		if rerr != nil {
			t.Fatalf("CreateRelease %s: %v", title, rerr)
		}
		if confirm {
			if _, cerr := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
				ReleaseID: r.Value.ID, Reason: "checked", EvidenceJSON: `{"ok":true}`, DecidedBy: "owner",
			}); cerr != nil {
				t.Fatalf("ConfirmRelease %s: %v", title, cerr)
			}
		}
		return r.Value.ID
	}

	// Pop Work #1: 2 editions (CD confirmed editorial + Vinyl confirmed) aggregated into 1 PopAlbum card.
	relCD := createRel("David Tao (1997 CD)", artPop.Value.ID, "CD", y1997, true)
	relLP := createRel("David Tao (2020 LP)", artPop.Value.ID, "Vinyl 2LP", y2020, true)
	// Pending Pop release with liner notes -> must degrade to minimal.
	relPending := createRel("Pending Pop Album", artPop2.Value.ID, "CD", y2020, false)
	// Classical release -> must be excluded from pop endpoints.
	relClassic := createRel("Goldberg Variations", artClassic.Value.ID, "CD", y1981, true)
	// Revoked-only Pop release -> must never appear (Issue #27).
	relRevoked := createRel("Revoked Album", artPop.Value.ID, "CD", y2020, true)

	addCopy := func(relID string, kind core.CollectionKind) string {
		res, aerr := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{ReleaseID: relID, Kind: kind, Reason: "buy", DecidedBy: "owner"},
		})
		if aerr != nil {
			t.Fatalf("AddItem %s: %v", relID, aerr)
		}
		return res.Value.Item.ID
	}
	itemCD := addCopy(relCD, core.KindPhysical)
	_ = addCopy(relLP, core.KindPhysical)
	itemPending := addCopy(relPending, core.KindPhysical)
	_ = addCopy(relClassic, core.KindPhysical)
	itemRev := addCopy(relRevoked, core.KindPhysical)
	if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{
		Input: core.RevokeItemInput{ItemID: itemRev, Reason: "sold", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("RevokeItem: %v", err)
	}

	// B2 assets:
	// - itemCD: playable + verified_backed_up on distinct device -> lossless_verified=true
	// - itemPending: single_copy_only playable -> lossless_verified=false
	if _, err := assets.AddLocation(ctx, AddLocationRequest{RootID: "nas", Name: "NAS", Kind: asset.LocationPrimaryLibrary}); err != nil {
		t.Fatalf("AddLocation nas: %v", err)
	}
	if _, err := assets.AddLocation(ctx, AddLocationRequest{RootID: "bak", Name: "Backup", Kind: asset.LocationBackup}); err != nil {
		t.Fatalf("AddLocation bak: %v", err)
	}
	sampleHash := strings.Repeat("b", 64)
	cdReg, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: itemCD, Provenance: asset.ProvenanceCDRip, RootID: "nas",
		RelDir: "DT/1997", Role: asset.RolePrimary, VerifyStatus: asset.VerifyVerified,
		PhysicalIdentity: `{"real_path":"/nas/dt","dev_id":"1","dir_ino":"1"}`,
		Files:            []asset.AssetFile{{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 100, SHA256: sampleHash}},
	})
	if err != nil {
		t.Fatalf("RegisterCopy cd: %v", err)
	}
	if _, err := assets.RegisterBackup(ctx, RegisterBackupRequest{
		DigitalCopyID: cdReg.Value.Copy.ID, RootID: "bak", RelDir: "DT/1997",
		VerifyStatus:     asset.VerifyVerified,
		PhysicalIdentity: `{"real_path":"/bak/dt","dev_id":"2","dir_ino":"2"}`,
		Files:            []asset.AssetFile{{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 100, SHA256: sampleHash}},
	}); err != nil {
		t.Fatalf("RegisterBackup cd: %v", err)
	}
	if _, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: itemPending, Provenance: asset.ProvenanceCDRip, RootID: "nas",
		RelDir: "Pop2/2020", Role: asset.RolePrimary, VerifyStatus: asset.VerifyUnverified,
		PhysicalIdentity: `{"real_path":"/nas/p2","dev_id":"1","dir_ino":"3"}`,
		Files:            []asset.AssetFile{{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 100, SHA256: sampleHash}},
	}); err != nil {
		t.Fatalf("RegisterCopy pending: %v", err)
	}

	// EnsureAlbumDefaultRecording auto-creates 1 recording and reuses it on repeat calls.
	order1 := 1
	work, err := gSvc.UpsertWork(ctx, storage.GalleryWorkRow{
		ID: "w-dt-1997", Kind: "album", Title: "David Tao", PrimaryArtistID: artPop.Value.ID,
		ReleaseType: "studio", FirstReleaseYear: &y1997, FirstReleaseDate: "1997-12-29",
		VinylAvailable: true, StudioCatalogOrder: &order1,
	})
	if err != nil {
		t.Fatalf("UpsertWork album: %v", err)
	}
	rec1, err := gSvc.EnsureAlbumDefaultRecording(ctx, work.ID)
	if err != nil {
		t.Fatalf("EnsureAlbumDefaultRecording #1: %v", err)
	}
	if rec1.RecordingYearStart != nil || rec1.RecordingYearEnd != nil {
		t.Fatalf("EnsureAlbumDefaultRecording fabricated years: start=%v end=%v, want nil",
			rec1.RecordingYearStart, rec1.RecordingYearEnd)
	}
	rec2, err := gSvc.EnsureAlbumDefaultRecording(ctx, work.ID)
	if err != nil || rec2.ID != rec1.ID {
		t.Fatalf("EnsureAlbumDefaultRecording did not reuse recording: rec1=%s rec2=%s err=%v", rec1.ID, rec2.ID, err)
	}
	if recs, _ := gStore.ListRecordingsByWork(ctx, work.ID); len(recs) != 1 {
		t.Fatalf("expected exactly 1 default recording, got %d", len(recs))
	}

	// Composition work rejected by EnsureAlbumDefaultRecording.
	if _, err := gStore.UpsertWork(ctx, storage.GalleryWorkRow{ID: "w-comp", Kind: "composition", Title: "BWV 988"}); err != nil {
		t.Fatalf("upsert comp: %v", err)
	}
	if _, err := gSvc.EnsureAlbumDefaultRecording(ctx, "w-comp"); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for composition default recording, got %v", err)
	}

	// Link both CD and LP releases to w-dt-1997 via the default recording.
	for i, rID := range []string{relCD, relLP} {
		if _, err := gStore.UpsertReleaseContent(ctx, storage.GalleryReleaseContentRow{
			ID: "rc-dt-" + string(rune('1'+i)), ReleaseID: rID, RecordingID: rec1.ID, Position: 1,
		}); err != nil {
			t.Fatalf("UpsertReleaseContent: %v", err)
		}
	}

	// Profiles: CD editorial with tracklist & 待核对 credit; Pending with notes (must downgrade); Classical excluded.
	cdTracklist := `[{"disc_number":1,"track_number":1,"title":"Airport 10:30"},{"disc_number":1,"track_number":2,"title":"Love Can Be So Simple"}]`
	cdCredits := `[{"role":"Producer","value":"David Tao"},{"role":"Mix","value":"待核对"}]`
	cdNotes := "Landmark Mandarin R&B debut."
	cdSource := "manual"
	if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
		ReleaseID:     relCD,
		TracklistJSON: &cdTracklist,
		CreditsJSON:   &cdCredits,
		LinerNotes:    &cdNotes,
		ArchiveSource: &cdSource,
	}); err != nil {
		t.Fatalf("UpsertReleaseArchiveCache CD: %v", err)
	}
	pendingCredits := `[{"role":"Producer","value":"Real Name"}]`
	pendingNotes := "Real notes that must degrade because release is pending_confirmation."
	if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
		ReleaseID:   relPending,
		CreditsJSON: &pendingCredits,
		LinerNotes:  &pendingNotes,
	}); err != nil {
		t.Fatalf("UpsertReleaseArchiveCache pending: %v", err)
	}
	if _, err := gStore.SetReleaseRepertoire(ctx, relClassic, "classical"); err != nil {
		t.Fatalf("SetReleaseRepertoire classical: %v", err)
	}

	// Lyrics only on track 1 (must NOT appear inline in /api/v1/pop/albums).
	const secretLyricText = "UNIQUE_LYRIC_BODY_MUST_NOT_LEAK_IN_LIST"
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "lyr-1", ReleaseID: relCD, DiscNumber: 1, TrackNumber: 1,
		TrackTitle: "Airport 10:30", PlainText: secretLyricText, Source: "manual",
	}); err != nil {
		t.Fatalf("UpsertTrackLyrics: %v", err)
	}

	// Prepare cover directory with 1 valid image, 1 traversal entry, and 1 escaping symlink.
	coverDir := t.TempDir()
	outsideDir := t.TempDir()
	coverBytes := []byte("fake-jpeg-bytes-12345")
	sum := sha256.Sum256(coverBytes)
	coverSHA := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(coverDir, "dt-1997.jpg"), coverBytes, 0o600); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("SECRET"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(coverDir, "escape.jpg")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if _, err := gStore.CreateCover(ctx, storage.GalleryCoverRow{
		ID: "cov-ok", WorkID: work.ID, RelPath: "dt-1997.jpg", MimeType: "image/jpeg", DominantRGB: "18,52,86", SHA256: coverSHA,
	}); err != nil {
		t.Fatalf("CreateCover ok: %v", err)
	}
	if _, err := gStore.CreateCover(ctx, storage.GalleryCoverRow{
		ID: "cov-dotdot", ReleaseID: relPending, RelPath: "../secret.txt", MimeType: "image/jpeg", SHA256: "deadbeef",
	}); err != nil {
		t.Fatalf("CreateCover dotdot: %v", err)
	}
	if _, err := gStore.CreateCover(ctx, storage.GalleryCoverRow{
		ID: "cov-symlink", ReleaseID: relLP, RelPath: "escape.jpg", MimeType: "image/jpeg", SHA256: "deadbeef",
	}); err != nil {
		t.Fatalf("CreateCover symlink: %v", err)
	}

	// Open handler in --gallery-state mode.
	handler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{
		AppVersion:      "test",
		CoverDir:        coverDir,
		GalleryWritable: true,
		Now:             func() time.Time { return curTime },
	})

	// 1. Meta reports readonly=true, gallery_writable=true.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	var meta apiMetaResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if !meta.ReadOnly || !meta.GalleryWritable {
		t.Fatalf("unexpected meta in gallery-state mode: %+v", meta)
	}

	// 2. Write endpoints work; Core write paths STILL return 405.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pop/views", strings.NewReader(`{"work_id":"w-dt-1997"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/pop/views = %d body=%s", rec.Code, rec.Body.String())
	}
	var act storage.GalleryActivityRow
	_ = json.Unmarshal(rec.Body.Bytes(), &act)
	if act.ViewCount != 1 {
		t.Fatalf("view_count = %d, want 1", act.ViewCount)
	}

	// Wishlist PUT + DELETE.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/pop/wishlist",
		strings.NewReader(`{"id":"wl-1","artist_id":"`+artPop.Value.ID+`","work_title":"Black Tangerine","release_year":2002}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/pop/wishlist = %d body=%s", rec.Code, rec.Body.String())
	}

	// Celebration idempotency.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pop/celebrations",
		strings.NewReader(`{"artist_id":"`+artPop.Value.ID+`","badge":"studio"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/pop/celebrations #1 = %d body=%s", rec.Code, rec.Body.String())
	}
	var cel1 RecordCelebrationResult
	_ = json.Unmarshal(rec.Body.Bytes(), &cel1)
	if !cel1.NewlyRecorded || cel1.CelebratedAt == "" {
		t.Fatalf("celebration #1 = %+v, want newly_recorded=true", cel1)
	}

	curTime = t0.Add(2 * time.Hour)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pop/celebrations",
		strings.NewReader(`{"artist_id":"`+artPop.Value.ID+`","badge":"studio"}`)))
	var cel2 RecordCelebrationResult
	_ = json.Unmarshal(rec.Body.Bytes(), &cel2)
	if cel2.NewlyRecorded || cel2.CelebratedAt != cel1.CelebratedAt {
		t.Fatalf("celebration #2 = %+v, want newly_recorded=false and timestamp %q", cel2, cel1.CelebratedAt)
	}

	// Forbidden write paths remain 405.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/copies"},
		{http.MethodDelete, "/api/v1/copies/" + itemCD},
		{http.MethodPost, "/api/v1/stats"},
		{http.MethodPut, "/api/v1/pop/albums"},
		{http.MethodPost, "/api/v1/meta"},
	} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", tc.method, tc.path, rec.Code)
		}
	}

	// 3. GET /api/v1/pop/albums: aggregation, classical excluded, revoked excluded,
	// pending degraded to minimal, tracks carry has_lyrics without lyric body.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d body=%s", rec.Code, rec.Body.String())
	}
	rawAlbumsBody := rec.Body.String()
	if strings.Contains(rawAlbumsBody, secretLyricText) {
		t.Fatalf("lyric body leaked into /api/v1/pop/albums response")
	}
	var albums PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albums); err != nil {
		t.Fatalf("decode albums: %v", err)
	}
	if albums.Total != 2 {
		t.Fatalf("albums total = %d, want 2 (1 aggregated + 1 pending; classical & revoked excluded): %+v", albums.Total, albums.Albums)
	}
	var agg, pend *PopAlbumDTO
	for i := range albums.Albums {
		switch albums.Albums[i].ID {
		case work.ID:
			agg = &albums.Albums[i]
		case "release:" + relPending:
			pend = &albums.Albums[i]
		}
	}
	if agg == nil || agg.ReleaseCount != 2 || agg.CopyCount != 2 {
		t.Fatalf("expected aggregated album with 2 releases & 2 copies, got %+v", agg)
	}
	if agg.CoverURL != "/api/v1/gallery/covers/cov-ok" || agg.DominantRGB != "18,52,86" || agg.LastViewedAt == nil {
		t.Fatalf("expected cover/dominant_rgb/last_viewed_at on aggregated album, got %+v", agg)
	}
	if agg.Archive.Tier != gallery.ArchiveTierEditorial || len(agg.Archive.Credits) != 1 {
		t.Fatalf("expected editorial archive with placeholder credit stripped, got %+v", agg.Archive)
	}
	if len(agg.Releases[0].Tracks) != 2 || !agg.Releases[0].Tracks[0].HasLyrics || agg.Releases[0].Tracks[1].HasLyrics {
		t.Fatalf("unexpected tracks has_lyrics flags: %+v", agg.Releases[0].Tracks)
	}
	if pend == nil || pend.Archive.Tier != gallery.ArchiveTierMinimal {
		t.Fatalf("expected pending_confirmation album degraded to minimal, got %+v", pend)
	}

	// 4. GET /api/v1/pop/artists/{id}: strict verified_backed_up mapping & no false 1/1 StudioComplete.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+artPop.Value.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/artists/{pop} = %d body=%s", rec.Code, rec.Body.String())
	}
	var popArt PopArtistDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &popArt)
	if popArt.Badges.StudioOwned != 1 || popArt.Badges.StudioTotal != 2 || popArt.Badges.StudioComplete {
		t.Fatalf("expected studio 1/2 incomplete while wishlist has 1 studio item, got %+v", popArt.Badges)
	}
	if !popArt.Badges.VinylComplete || !popArt.Badges.LosslessVerified {
		t.Fatalf("expected vinyl & lossless badges true for artPop, got %+v", popArt.Badges)
	}
	if len(popArt.Wishlist) != 1 || popArt.Wishlist[0].WorkTitle != "Black Tangerine" {
		t.Fatalf("unexpected wishlist: %+v", popArt.Wishlist)
	}
	if popArt.MissingStudioAlbums == nil || len(popArt.MissingStudioAlbums) != 0 {
		t.Fatalf("expected non-nil empty missing_studio_albums, got %#v", popArt.MissingStudioAlbums)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+artPop2.Value.ID, nil))
	var popArt2 PopArtistDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &popArt2)
	if popArt2.Badges.LosslessVerified {
		t.Fatalf("single_copy_only playable release must NOT light lossless_verified: %+v", popArt2.Badges)
	}

	// Delete wishlist item -> with no override and empty wishlist, studio_total=0 & studio_complete=false.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/pop/wishlist/wl-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v1/pop/wishlist/wl-1 = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+artPop.Value.ID, nil))
	var popArtAfterDel PopArtistDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &popArtAfterDel)
	if popArtAfterDel.Badges.StudioOwned != 1 || popArtAfterDel.Badges.StudioTotal != 0 || popArtAfterDel.Badges.StudioComplete {
		t.Fatalf("expected studio 1/0 incomplete after deleting wishlist without override, got %+v", popArtAfterDel.Badges)
	}

	// 5. GET /api/v1/pop/today reflects real anniversary & celebration.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/today", nil))
	var today gallery.TodayCuration
	_ = json.Unmarshal(rec.Body.Bytes(), &today)
	if len(today.OnThisDay) != 1 || today.OnThisDay[0].WorkID != work.ID {
		t.Fatalf("unexpected on_this_day: %+v", today.OnThisDay)
	}
	if len(today.SetCompleted) != 1 || today.SetCompleted[0].ArtistID != artPop.Value.ID {
		t.Fatalf("unexpected set_completed: %+v", today.SetCompleted)
	}

	// 6. GET /api/v1/pop/lyrics lazy-load hit, 404 miss, 400 invalid.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+relCD+"&disc=1&track=1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), secretLyricText) {
		t.Fatalf("GET lyrics hit = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+relCD+"&disc=1&track=9", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET lyrics miss = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+relCD+"&track=0", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET lyrics invalid = %d, want 400", rec.Code)
	}

	// 7. GET /api/v1/gallery/covers/{id}: bytes, ETag, 304, traversal & symlink rejection.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/cov-ok", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), coverBytes) {
		t.Fatalf("GET cover ok = %d len=%d", rec.Code, rec.Body.Len())
	}
	wantETag := `"` + coverSHA + `"`
	if rec.Header().Get("ETag") != wantETag || rec.Header().Get("Content-Type") != "image/jpeg" ||
		rec.Header().Get("Cache-Control") != "public, max-age=86400, immutable" {
		t.Fatalf("unexpected cover headers: %+v", rec.Header())
	}

	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/cov-ok", nil)
	req304.Header.Set("If-None-Match", wantETag)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req304)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("If-None-Match cover = %d len=%d, want 304 empty body", rec.Code, rec.Body.Len())
	}

	for _, badID := range []string{"cov-dotdot", "cov-symlink"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/"+badID, nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET cover %s = %d body=%s, want 403", badID, rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/covers/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET cover missing = %d, want 404", rec.Code)
	}
}

func TestServeGalleryArtistHeroImage(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hero.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	gStore := storage.NewGalleryStore(db)

	artOK, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Hero Artist"})
	if err != nil {
		t.Fatalf("CreateArtist ok: %v", err)
	}
	artBad, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Traversal Artist"})
	if err != nil {
		t.Fatalf("CreateArtist bad: %v", err)
	}
	artSym, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Symlink Artist"})
	if err != nil {
		t.Fatalf("CreateArtist sym: %v", err)
	}
	artEmpty, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Empty Hero"})
	if err != nil {
		t.Fatalf("CreateArtist empty: %v", err)
	}

	coverDir := t.TempDir()
	outsideDir := t.TempDir()
	// Minimal valid PNG header so http.DetectContentType returns image/png.
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	if err := os.WriteFile(filepath.Join(coverDir, "hero-ok.png"), pngBytes, 0o600); err != nil {
		t.Fatalf("write hero png: %v", err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.png")
	if err := os.WriteFile(outsideFile, pngBytes, 0o600); err != nil {
		t.Fatalf("write outside png: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(coverDir, "hero-link.png")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	for _, p := range []storage.GalleryArtistProfileRow{
		{ArtistID: artOK.Value.ID, HeroImageRelPath: "hero-ok.png"},
		{ArtistID: artBad.Value.ID, HeroImageRelPath: "../secret.png"},
		{ArtistID: artSym.Value.ID, HeroImageRelPath: "hero-link.png"},
		{ArtistID: artEmpty.Value.ID, HeroImageRelPath: ""},
	} {
		if _, err := gStore.UpsertArtistProfile(ctx, p); err != nil {
			t.Fatalf("UpsertArtistProfile %s: %v", p.ArtistID, err)
		}
	}

	handler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{
		AppVersion: "test",
		CoverDir:   coverDir,
	})

	// PopArtistDTO.HeroImageURL returns API route when set, empty string when unset.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+artOK.Value.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET artist ok = %d body=%s", rec.Code, rec.Body.String())
	}
	var dtoOK PopArtistDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &dtoOK)
	wantURL := "/api/v1/gallery/artists/" + artOK.Value.ID + "/hero"
	if dtoOK.HeroImageURL != wantURL {
		t.Fatalf("HeroImageURL = %q, want %q", dtoOK.HeroImageURL, wantURL)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+artEmpty.Value.ID, nil))
	var dtoEmpty PopArtistDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &dtoEmpty)
	if dtoEmpty.HeroImageURL != "" {
		t.Fatalf("expected empty HeroImageURL, got %q", dtoEmpty.HeroImageURL)
	}

	// Valid hero route returns 200 with detected Content-Type and Cache-Control.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, wantURL, nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("GET hero ok = %d len=%d", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("unexpected hero headers: %+v", rec.Header())
	}

	// Traversal & escaping symlink return 403.
	for _, badID := range []string{artBad.Value.ID, artSym.Value.ID} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/artists/"+badID+"/hero", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET hero %s = %d body=%s, want 403", badID, rec.Code, rec.Body.String())
		}
	}

	// Empty path or missing profile returns 404.
	for _, missID := range []string{artEmpty.Value.ID, "no-such-artist"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/gallery/artists/"+missID+"/hero", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET hero %s = %d, want 404", missID, rec.Code)
		}
	}

	// Unconfigured CoverDir returns 404.
	noCoverHandler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{AppVersion: "test"})
	rec = httptest.NewRecorder()
	noCoverHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, wantURL, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET hero without cover dir = %d, want 404", rec.Code)
	}
}

func TestServeGalleryLyricsWithTranslationsAndStaleFlag(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "lyrics-tr.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	gStore := storage.NewGalleryStore(db)

	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Utada Hikaru"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:   "First Love",
			Format:  "CD",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Utada Hikaru"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}

	// Track 1: original lyrics + 2 translations (zh-CN fresh, en stale).
	const plain1 = "最後のキスは"
	const synced1 = "[00:01.00]最後のキスは"
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "l-t1", ReleaseID: rel.Value.ID, DiscNumber: 1, TrackNumber: 1,
		TrackTitle: "First Love", PlainText: plain1, SyncedLRC: synced1, Source: "lrclib",
	}); err != nil {
		t.Fatalf("UpsertTrackLyrics t1: %v", err)
	}
	freshHash := gallery.ComputeLyricSourceHash(plain1, synced1)
	if _, err := gStore.UpsertTrackLyricTranslation(ctx, storage.GalleryTrackLyricTranslationRow{
		ID: "tr-zh", ReleaseID: rel.Value.ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "zh-CN", SourceLang: "ja", PlainText: "最后的吻", SyncedLRC: "[00:01.00]最后的吻",
		Provider: "openai_compat", Model: "gpt-test", SourceHash: freshHash,
	}); err != nil {
		t.Fatalf("UpsertTrackLyricTranslation zh-CN: %v", err)
	}
	if _, err := gStore.UpsertTrackLyricTranslation(ctx, storage.GalleryTrackLyricTranslationRow{
		ID: "tr-en", ReleaseID: rel.Value.ID, DiscNumber: 1, TrackNumber: 1,
		TargetLang: "en", SourceLang: "ja", PlainText: "The last kiss", SyncedLRC: "[00:01.00]The last kiss",
		Provider: "manual", SourceHash: strings.Repeat("0", 64),
	}); err != nil {
		t.Fatalf("UpsertTrackLyricTranslation en: %v", err)
	}

	// Track 2: original lyrics with NO translations -> must return "translations": [].
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "l-t2", ReleaseID: rel.Value.ID, DiscNumber: 1, TrackNumber: 2,
		TrackTitle: "Automatic", PlainText: "七回目のベルで", Source: "local_file",
	}); err != nil {
		t.Fatalf("UpsertTrackLyrics t2: %v", err)
	}

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })
	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{AppVersion: "test"})
	_ = assets

	// 1. Track 1 without lang returns both translations + backward-compatible top-level fields + stale flags.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+rel.Value.ID+"&disc=1&track=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET t1 = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp1 PopTrackLyricsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode resp1: %v", err)
	}
	if resp1.ID != "l-t1" || resp1.PlainText != plain1 || resp1.SyncedLRC != synced1 || resp1.Source != "lrclib" {
		t.Fatalf("top-level backward-compat broken: %+v", resp1)
	}
	if len(resp1.Translations) != 2 {
		t.Fatalf("expected 2 translations, got %+v", resp1.Translations)
	}
	if resp1.Translations[0].TargetLang != "en" || !resp1.Translations[0].TranslationStale {
		t.Fatalf("expected en stale=true, got %+v", resp1.Translations[0])
	}
	if resp1.Translations[1].TargetLang != "zh-CN" || resp1.Translations[1].TranslationStale || resp1.Translations[1].Model != "gpt-test" {
		t.Fatalf("expected zh-CN stale=false, got %+v", resp1.Translations[1])
	}

	// 2. ?lang=zh-cn filters case-insensitively.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+rel.Value.ID+"&disc=1&track=1&lang=zh-cn", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET t1 lang=zh-cn = %d body=%s", rec.Code, rec.Body.String())
	}
	var respLang PopTrackLyricsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &respLang); err != nil {
		t.Fatalf("decode respLang: %v", err)
	}
	if len(respLang.Translations) != 1 || respLang.Translations[0].TargetLang != "zh-CN" {
		t.Fatalf("expected only zh-CN, got %+v", respLang.Translations)
	}

	// 3. ?lang=fr returns 200 with explicit empty array (not null).
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+rel.Value.ID+"&disc=1&track=1&lang=fr", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"translations":[]`) {
		t.Fatalf("GET t1 lang=fr = %d body=%s", rec.Code, rec.Body.String())
	}

	// 4. Track 2 with no translations returns explicit empty array.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+rel.Value.ID+"&disc=1&track=2", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"translations":[]`) {
		t.Fatalf("GET t2 = %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Missing original lyrics returns 404.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+rel.Value.ID+"&disc=1&track=9&lang=zh-CN", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing track = %d, want 404", rec.Code)
	}
}
