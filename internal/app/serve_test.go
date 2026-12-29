package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

type serveFixture struct {
	handler   http.Handler
	dbPath    string
	artistA   string
	artistB   string
	relR1     string
	relR2     string
	relR3     string
	relR4     string
	itemA1    string
	itemA2    string
	itemR1Rev string
	itemD1    string
	itemR3Rev string
	itemP1    string
}

func newServeFixture(t *testing.T, staticFS fstest.MapFS) serveFixture {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ledger.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)

	artA, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Miles Davis"})
	if err != nil {
		t.Fatalf("CreateArtist A: %v", err)
	}
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{
		ArtistID:    artA.Value.ID,
		DisplayName: "迈尔斯·戴维斯",
		Reason:      "personal preference",
	}); err != nil {
		t.Fatalf("SetDisplayName: %v", err)
	}
	artB, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Glenn Gould"})
	if err != nil {
		t.Fatalf("CreateArtist B: %v", err)
	}

	y1959 := 1959
	y2015 := 2015
	y1981 := 1981

	// R1 (confirmed): 2 active physical (A1, A2) + 1 revoked physical (R1_rev)
	r1, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:         "Kind of Blue",
			Label:         "Columbia",
			CatalogNumber: "CL 1355",
			ReleaseYear:   &y1959,
			Format:        "LP",
			Country:       "US",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: artA.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Miles Davis"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease R1: %v", err)
	}
	if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
		ReleaseID:    r1.Value.ID,
		Reason:       "verified sleeve",
		EvidenceJSON: `{"source":"manual"}`,
		DecidedBy:    "owner",
	}); err != nil {
		t.Fatalf("ConfirmRelease R1: %v", err)
	}

	// R2 (confirmed, same artist A): 1 active digital (D1)
	r2, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:         "Kind of Blue (Hi-Res)",
			Label:         "Columbia",
			CatalogNumber: "CL-1355-HR",
			ReleaseYear:   &y2015,
			Format:        "Digital",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: artA.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Miles Davis"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease R2: %v", err)
	}
	if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
		ReleaseID:    r2.Value.ID,
		Reason:       "store receipt",
		EvidenceJSON: `{"source":"manual"}`,
		DecidedBy:    "owner",
	}); err != nil {
		t.Fatalf("ConfirmRelease R2: %v", err)
	}

	// R3 (pending, same artist A): ONLY 1 revoked physical (R3_rev)
	r3, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title: "Revoked Only Release",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: artA.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Miles Davis"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease R3: %v", err)
	}

	// R4 (pending, artist B): 1 active physical (P1)
	r4, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:       "Goldberg Variations",
			ReleaseYear: &y1981,
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: artB.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Glenn Gould"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease R4: %v", err)
	}

	addItem := func(relID string, kind core.CollectionKind, additional bool, shelf, cond string) string {
		res, aerr := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{
				ReleaseID:      relID,
				Kind:           kind,
				AdditionalCopy: additional,
				ShelfLocation:  shelf,
				Condition:      cond,
				Reason:         "test add",
				DecidedBy:      "owner",
			},
		})
		if aerr != nil {
			t.Fatalf("AddItem(%s, %s): %v", relID, kind, aerr)
		}
		return res.Value.Item.ID
	}

	a1 := addItem(r1.Value.ID, core.KindPhysical, false, "Jazz Shelf A", "VG+")
	a2 := addItem(r1.Value.ID, core.KindPhysical, true, "Jazz Shelf A", "NM")
	r1Rev := addItem(r1.Value.ID, core.KindPhysical, true, "Jazz Shelf A", "G")
	d1 := addItem(r2.Value.ID, core.KindDigital, false, "", "")
	r3Rev := addItem(r3.Value.ID, core.KindPhysical, false, "Temp", "")
	p1 := addItem(r4.Value.ID, core.KindPhysical, false, "Classical B", "")

	for _, revID := range []string{r1Rev, r3Rev} {
		if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{
			Input: core.RevokeItemInput{
				ItemID:    revID,
				Reason:    "sold or entered by mistake",
				DecidedBy: "owner",
			},
		}); err != nil {
			t.Fatalf("RevokeItem(%s): %v", revID, err)
		}
	}

	// Register B2 storage locations & assets:
	// - a1: no asset rows -> not_recorded / no_files / unknown / playable=false
	// - a2: primary only -> digitized / single_copy_only / unknown / playable=true
	// - d1: primary + verified backup on distinct device -> archived / verified_backed_up / consistency=true / distinct_device_unconfirmed / earliest last_verified_at / playable=true
	if _, err := assets.AddLocation(ctx, AddLocationRequest{
		RootID: "nas-primary", Name: "NAS Primary", Kind: asset.LocationPrimaryLibrary,
	}); err != nil {
		t.Fatalf("AddLocation primary: %v", err)
	}
	if _, err := assets.AddLocation(ctx, AddLocationRequest{
		RootID: "cold-hdd", Name: "Cold HDD", Kind: asset.LocationBackup,
	}); err != nil {
		t.Fatalf("AddLocation backup: %v", err)
	}

	sampleHash := strings.Repeat("a", 64)
	if _, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: a2,
		Provenance:       asset.ProvenanceVinylRip,
		RootID:           "nas-primary",
		RelDir:           "Miles Davis/Kind of Blue (1959)",
		Role:             asset.RolePrimary,
		VerifyStatus:     asset.VerifyUnverified,
		PhysicalIdentity: `{"real_path":"/nas/kob-a2","dev_id":"100","dir_ino":"10"}`,
		Files: []asset.AssetFile{
			{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 1024, SHA256: sampleHash},
		},
	}); err != nil {
		t.Fatalf("RegisterCopy a2: %v", err)
	}

	d1Reg, err := assets.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: d1,
		Provenance:       asset.ProvenanceTidyArchive,
		RootID:           "nas-primary",
		RelDir:           "Miles Davis/Kind of Blue Hi-Res",
		Role:             asset.RolePrimary,
		VerifyStatus:     asset.VerifyVerified,
		PhysicalIdentity: `{"real_path":"/nas/kob-d1","dev_id":"100","dir_ino":"20"}`,
		Files: []asset.AssetFile{
			{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 2048, SHA256: sampleHash},
		},
	})
	if err != nil {
		t.Fatalf("RegisterCopy d1: %v", err)
	}
	d1Backup, err := assets.RegisterBackup(ctx, RegisterBackupRequest{
		DigitalCopyID:    d1Reg.Value.Copy.ID,
		RootID:           "cold-hdd",
		RelDir:           "Miles Davis/Kind of Blue Hi-Res",
		VerifyStatus:     asset.VerifyVerified,
		PhysicalIdentity: `{"real_path":"/cold/kob-d1","dev_id":"200","dir_ino":"30"}`,
		Files: []asset.AssetFile{
			{RelPath: "01.flac", FileRole: asset.FileRoleAudio, SizeBytes: 2048, SHA256: sampleHash},
		},
	})
	if err != nil {
		t.Fatalf("RegisterBackup d1: %v", err)
	}

	// Set deterministic timestamps so we verify earliest last_verified_at is reported.
	if _, err := db.ExecContext(ctx, `UPDATE asset_file_sets SET last_verified_at = ? WHERE id = ?`,
		"2026-12-20T10:00:00Z", d1Reg.Value.FileSet.ID); err != nil {
		t.Fatalf("update primary last_verified_at: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE asset_file_sets SET last_verified_at = ? WHERE id = ?`,
		"2026-12-15T08:00:00Z", d1Backup.Value.ID); err != nil {
		t.Fatalf("update backup last_verified_at: %v", err)
	}

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })

	var sfs fstest.MapFS
	if staticFS != nil {
		sfs = staticFS
	}
	var handler http.Handler
	if sfs != nil {
		handler = NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{StaticFS: sfs, AppVersion: "test-ver"})
	} else {
		handler = NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{AppVersion: "test-ver"})
	}
	return serveFixture{
		handler:   handler,
		dbPath:    dbPath,
		artistA:   artA.Value.ID,
		artistB:   artB.Value.ID,
		relR1:     r1.Value.ID,
		relR2:     r2.Value.ID,
		relR3:     r3.Value.ID,
		relR4:     r4.Value.ID,
		itemA1:    a1,
		itemA2:    a2,
		itemR1Rev: r1Rev,
		itemD1:    d1,
		itemR3Rev: r3Rev,
		itemP1:    p1,
	}
}

func TestServeMetaAndStatsAndIssue27RevocationGate(t *testing.T) {
	fix := newServeFixture(t, nil)

	// 1. /api/v1/meta
	rec := httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/meta = %d, body=%s", rec.Code, rec.Body.String())
	}
	var meta apiMetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if meta.Mode != "live" || !meta.ReadOnly || meta.SchemaVersion != storage.LatestSchemaVersion {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	// 2. /api/v1/stats excludes revoked items and revoked-only releases
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/stats = %d, body=%s", rec.Code, rec.Body.String())
	}
	var stats core.CollectionStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.TotalItems != 4 || stats.PhysicalItems != 3 || stats.DigitalItems != 1 ||
		stats.TotalDistinctReleases != 3 || stats.ConfirmedReleases != 2 || stats.PendingConfirmationReleases != 1 {
		t.Fatalf("unexpected stats (Issue #27): %+v", stats)
	}

	// 3. /api/v1/copies strictly excludes revoked items even when caller asks for them
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies?status=revoked&include_revoked=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/copies = %d, body=%s", rec.Code, rec.Body.String())
	}
	var list apiCopyListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode copies: %v", err)
	}
	if list.Total != 4 || len(list.Copies) != 4 {
		t.Fatalf("expected 4 active copies, got total=%d len=%d", list.Total, len(list.Copies))
	}
	byID := map[string]apiCopySummaryDTO{}
	for _, c := range list.Copies {
		byID[c.Item.ID] = c
		if c.Item.ID == fix.itemR1Rev || c.Item.ID == fix.itemR3Rev {
			t.Fatalf("revoked item %s leaked in /api/v1/copies", c.Item.ID)
		}
	}
	if byID[fix.itemA1].DuplicateCount != 2 || byID[fix.itemA2].DuplicateCount != 2 {
		t.Fatalf("expected duplicate_count=2 for active R1 copies, got A1=%d A2=%d",
			byID[fix.itemA1].DuplicateCount, byID[fix.itemA2].DuplicateCount)
	}
	if byID[fix.itemA1].Release.ArtistDisplay != "迈尔斯·戴维斯" {
		t.Fatalf("expected display_name preferred in artist_display, got %q", byID[fix.itemA1].Release.ArtistDisplay)
	}

	// 4. B2 status honest passthrough on /api/v1/copies
	stA1 := byID[fix.itemA1].AssetStatus
	if stA1.DigitizationStatus != asset.DigitizationNotRecorded ||
		stA1.BackupStatus != asset.BackupNoFiles ||
		stA1.ConsistencyVerified ||
		stA1.StorageIndependence != asset.StorageIndependenceUnknown ||
		stA1.LastVerifiedAt != nil ||
		stA1.Playable {
		t.Fatalf("unexpected B2 status for A1 (unrecorded): %+v", stA1)
	}
	stA2 := byID[fix.itemA2].AssetStatus
	if stA2.DigitizationStatus != asset.DigitizationDigitized ||
		stA2.BackupStatus != asset.BackupSingleCopyOnly ||
		stA2.ConsistencyVerified ||
		stA2.StorageIndependence != asset.StorageIndependenceUnknown ||
		!stA2.Playable {
		t.Fatalf("unexpected B2 status for A2 (single copy): %+v", stA2)
	}
	stD1 := byID[fix.itemD1].AssetStatus
	if stD1.DigitizationStatus != asset.DigitizationArchived ||
		stD1.BackupStatus != asset.BackupVerified ||
		!stD1.ConsistencyVerified ||
		stD1.StorageIndependence != asset.StorageIndependenceDistinctDeviceUnconfirms ||
		stD1.LastVerifiedAt == nil || *stD1.LastVerifiedAt != "2026-12-15T08:00:00Z" ||
		!stD1.Playable {
		t.Fatalf("unexpected B2 status for D1 (verified backup): %+v", stD1)
	}

	// 5. Revoked or missing IDs return 404
	for _, badID := range []string{fix.itemR1Rev, fix.itemR3Rev, "does-not-exist"} {
		rec = httptest.NewRecorder()
		fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies/"+badID, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /api/v1/copies/%s = %d, want 404 (body=%s)", badID, rec.Code, rec.Body.String())
		}
	}

	// 6. Detail endpoint excludes revoked siblings and revoked-only related releases
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies/"+fix.itemA1, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/copies/A1 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var detail apiCopyDetailResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.DuplicateCount != 2 || len(detail.SiblingCopies) != 1 || detail.SiblingCopies[0].ID != fix.itemA2 {
		t.Fatalf("unexpected siblings: dup=%d siblings=%+v", detail.DuplicateCount, detail.SiblingCopies)
	}
	if len(detail.RelatedReleases) != 1 || detail.RelatedReleases[0].Release.ID != fix.relR2 {
		t.Fatalf("expected only R2 in related_releases (R3 revoked-only excluded), got %+v", detail.RelatedReleases)
	}

	// 7. Detail endpoint preserves B2 fields faithfully for D1
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies/"+fix.itemD1, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/copies/D1 = %d", rec.Code)
	}
	var d1Detail apiCopyDetailResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &d1Detail); err != nil {
		t.Fatalf("decode d1 detail: %v", err)
	}
	if d1Detail.AssetStatus.BackupStatus != asset.BackupVerified ||
		!d1Detail.AssetStatus.ConsistencyVerified ||
		d1Detail.AssetStatus.StorageIndependence != asset.StorageIndependenceDistinctDeviceUnconfirms ||
		d1Detail.AssetStatus.LastVerifiedAt == nil || *d1Detail.AssetStatus.LastVerifiedAt != "2026-12-15T08:00:00Z" {
		t.Fatalf("unexpected d1 detail asset_status: %+v", d1Detail.AssetStatus)
	}
}

func TestServeReadOnlyMethodsAndSPA(t *testing.T) {
	static := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>MusicLib</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('ok');")},
	}
	fix := newServeFixture(t, static)

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, target := range []string{"/api/v1/meta", "/api/v1/copies", "/api/v1/copies/" + fix.itemA1, "/api/v1/stats", "/"} {
			rec := httptest.NewRecorder()
			fix.handler.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s = %d, want 405", method, target, rec.Code)
			}
			if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
				t.Fatalf("%s %s Allow = %q, want GET, HEAD", method, target, got)
			}
		}
	}

	for _, target := range []string{"/api/v1/meta", "/api/v1/copies"} {
		rec := httptest.NewRecorder()
		fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("HEAD %s = %d, want 200", target, rec.Code)
		}
	}

	// SPA routes fall back to index.html; static file serves content; missing asset & unknown API return 404.
	for _, spa := range []string{"/", "/wall", "/copy/abc-123"} {
		rec := httptest.NewRecorder()
		fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, spa, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "MusicLib") {
			t.Fatalf("GET %s = %d body=%q, want 200 index.html", spa, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("GET /assets/app.js = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/missing.js = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	fix.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET /api/v1/unknown = %d content-type=%q, want JSON 404", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestServeIssue27RevokeLastActiveItemZerosCountsAndPreservesCatalog(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ledger-issue27.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ledger := NewLedgerService(db)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Test Artist"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}

	createRelease := func(title string, confirm bool) string {
		res, rerr := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title: title,
				Artists: []core.CreateReleaseArtistInput{
					{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Test Artist"},
				},
			},
		})
		if rerr != nil {
			t.Fatalf("CreateRelease(%s): %v", title, rerr)
		}
		if confirm {
			if _, cerr := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
				ReleaseID:    res.Value.ID,
				Reason:       "confirmed for test",
				EvidenceJSON: `{"source":"manual"}`,
				DecidedBy:    "owner",
			}); cerr != nil {
				t.Fatalf("ConfirmRelease(%s): %v", title, cerr)
			}
		}
		return res.Value.ID
	}

	// Release A (confirmed): 2 items; Release B (confirmed): 1 item; Release C (pending): 0 items (catalog-only).
	relA := createRelease("Release A", true)
	relB := createRelease("Release B", true)
	relC := createRelease("Release C", false)

	addItem := func(relID string, additional bool) string {
		res, aerr := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{
				ReleaseID:      relID,
				Kind:           core.KindPhysical,
				AdditionalCopy: additional,
				Reason:         "initial claim",
				DecidedBy:      "owner",
			},
		})
		if aerr != nil {
			t.Fatalf("AddItem(%s): %v", relID, aerr)
		}
		return res.Value.Item.ID
	}

	itemA1 := addItem(relA, false)
	itemA2 := addItem(relA, true)
	itemB1 := addItem(relB, false)

	revoke := func(itemID string) {
		if _, rerr := ledger.RevokeItem(ctx, RevokeItemRequest{
			Input: core.RevokeItemInput{
				ItemID:    itemID,
				Reason:    "removed",
				DecidedBy: "owner",
			},
		}); rerr != nil {
			t.Fatalf("RevokeItem(%s): %v", itemID, rerr)
		}
	}

	// Revoke one copy of A and the only copy of B -> only itemA1 remains active.
	revoke(itemA2)
	revoke(itemB1)

	newHandler := func() (http.Handler, func()) {
		qo, qerr := storage.OpenQueryOnly(ctx, dbPath)
		if qerr != nil {
			t.Fatalf("OpenQueryOnly: %v", qerr)
		}
		return NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{AppVersion: "test-ver"}),
			func() { _ = qo.Close() }
	}

	handler, closeQO := newHandler()
	defer closeQO()

	// Step 1: 1 active copy (A1), 1 active release (confirmed), 0 pending, 1 pop album.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/copies = %d, body=%s", rec.Code, rec.Body.String())
	}
	var list apiCopyListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode copies: %v", err)
	}
	if list.Total != 1 || len(list.Copies) != 1 || list.Copies[0].Item.ID != itemA1 || list.Copies[0].DuplicateCount != 1 {
		t.Fatalf("unexpected copies before final revoke: total=%d copies=%+v", list.Total, list.Copies)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/stats = %d, body=%s", rec.Code, rec.Body.String())
	}
	var stats core.CollectionStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.TotalItems != 1 || stats.PhysicalItems != 1 || stats.DigitalItems != 0 ||
		stats.TotalDistinctReleases != 1 || stats.ConfirmedReleases != 1 || stats.PendingConfirmationReleases != 0 {
		t.Fatalf("unexpected stats before final revoke: %+v", stats)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d, body=%s", rec.Code, rec.Body.String())
	}
	var pop PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pop); err != nil {
		t.Fatalf("decode pop albums: %v", err)
	}
	if pop.Total != 1 || len(pop.Albums) != 1 {
		t.Fatalf("unexpected pop albums before final revoke: total=%d len=%d", pop.Total, len(pop.Albums))
	}

	// Step 2: revoke the last remaining active item (itemA1).
	revoke(itemA1)

	// Re-open query-only handle to guarantee fresh snapshot visibility.
	handlerAfter, closeQOAfter := newHandler()
	defer closeQOAfter()

	rec = httptest.NewRecorder()
	handlerAfter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/copies after final revoke = %d, body=%s", rec.Code, rec.Body.String())
	}
	list = apiCopyListResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode copies after final revoke: %v", err)
	}
	if list.Total != 0 || len(list.Copies) != 0 {
		t.Fatalf("expected 0 active copies after final revoke, got total=%d copies=%+v", list.Total, list.Copies)
	}

	rec = httptest.NewRecorder()
	handlerAfter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/stats after final revoke = %d, body=%s", rec.Code, rec.Body.String())
	}
	stats = core.CollectionStats{}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats after final revoke: %v", err)
	}
	if stats != (core.CollectionStats{}) {
		t.Fatalf("expected all-zero stats after final revoke, got %+v", stats)
	}

	rec = httptest.NewRecorder()
	handlerAfter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/copies/"+itemA1, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/v1/copies/%s after final revoke = %d, want 404 (body=%s)", itemA1, rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handlerAfter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums after final revoke = %d, body=%s", rec.Code, rec.Body.String())
	}
	pop = PopAlbumsResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &pop); err != nil {
		t.Fatalf("decode pop albums after final revoke: %v", err)
	}
	if pop.Total != 0 || len(pop.Albums) != 0 {
		t.Fatalf("expected 0 pop albums after final revoke, got total=%d len=%d", pop.Total, len(pop.Albums))
	}

	// Step 3: catalog releases and revoked audit history must remain preserved.
	rels, err := ledger.FindReleaseCandidates(ctx, storage.ReleaseFilter{})
	if err != nil {
		t.Fatalf("FindReleaseCandidates: %v", err)
	}
	if len(rels) != 3 {
		t.Fatalf("expected 3 catalog releases preserved (A, B, C), got %d", len(rels))
	}
	gotRelIDs := map[string]bool{}
	for _, r := range rels {
		gotRelIDs[r.ID] = true
	}
	for _, id := range []string{relA, relB, relC} {
		if !gotRelIDs[id] {
			t.Fatalf("catalog release %s missing after final revoke", id)
		}
	}

	allItems, err := ledger.ListItems(ctx, storage.ItemFilter{IncludeRevoked: true, Limit: 50})
	if err != nil {
		t.Fatalf("ListItems IncludeRevoked: %v", err)
	}
	if len(allItems.Items) != 3 {
		t.Fatalf("expected 3 revoked items preserved in history, got %d", len(allItems.Items))
	}
	gotItemIDs := map[string]bool{}
	for _, it := range allItems.Items {
		if it.Status != core.ItemRevoked {
			t.Fatalf("expected item %s to have status revoked, got %s", it.ID, it.Status)
		}
		gotItemIDs[it.ID] = true
	}
	for _, id := range []string{itemA1, itemA2, itemB1} {
		if !gotItemIDs[id] {
			t.Fatalf("revoked item %s missing from history", id)
		}
	}

	detail, err := ledger.GetItem(ctx, itemA1)
	if err != nil {
		t.Fatalf("GetItem(%s): %v", itemA1, err)
	}
	if detail.Item.Status != core.ItemRevoked || detail.ClaimDecision == nil || detail.RevokeDecision == nil {
		t.Fatalf("expected preserved revoked item with claim & revoke decisions, got %+v", detail)
	}
}
