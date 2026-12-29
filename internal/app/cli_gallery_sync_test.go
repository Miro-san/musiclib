package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

type fakeSyncProber struct {
	byPath map[string]core.TagProbeResult
	byBase map[string]core.TagProbeResult
}

func (f *fakeSyncProber) Probe(_ context.Context, path string) (core.TagProbeResult, error) {
	if res, ok := f.byPath[path]; ok {
		return res, nil
	}
	if realPath, err := filepath.EvalSymlinks(path); err == nil {
		if res, ok := f.byPath[realPath]; ok {
			return res, nil
		}
	}
	if res, ok := f.byBase[filepath.Base(path)]; ok {
		return res, nil
	}
	return core.TagProbeResult{RawTags: map[string]string{}}, nil
}

func writeSyntheticFLACWithCover(t *testing.T, p string, imgBytes []byte, mimeType string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	var buf bytes.Buffer
	buf.WriteString("fLaC")

	if len(imgBytes) == 0 {
		// STREAMINFO block (type 0, IS last = 0x80, length 34).
		buf.Write([]byte{0x80, 0x00, 0x00, 34})
		buf.Write(make([]byte, 34))
	} else {
		// STREAMINFO block (type 0, not last, length 34).
		buf.Write([]byte{0x00, 0x00, 0x00, 34})
		buf.Write(make([]byte, 34))

		// Build PICTURE payload (type 3 = front cover).
		var pic bytes.Buffer
		var u32 [4]byte
		binary.BigEndian.PutUint32(u32[:], 3)
		pic.Write(u32[:])
		binary.BigEndian.PutUint32(u32[:], uint32(len(mimeType)))
		pic.Write(u32[:])
		pic.WriteString(mimeType)
		binary.BigEndian.PutUint32(u32[:], 0) // description length
		pic.Write(u32[:])
		pic.Write(make([]byte, 16)) // width, height, depth, colors
		binary.BigEndian.PutUint32(u32[:], uint32(len(imgBytes)))
		pic.Write(u32[:])
		pic.Write(imgBytes)

		picBytes := pic.Bytes()
		// PICTURE block (type 6, is last = 0x86).
		buf.Write([]byte{
			0x86,
			byte(len(picBytes) >> 16),
			byte(len(picBytes) >> 8),
			byte(len(picBytes)),
		})
		buf.Write(picBytes)
	}

	// Minimal trailing audio bytes so rawmeta AudioStart < AudioEnd passes.
	buf.Write([]byte{0xff, 0xf8, 0x00, 0x00})

	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func registerTestAsset(t *testing.T, ctx context.Context, assetSvc *AssetService, itemID, rootID, relDir string) {
	t.Helper()
	if _, err := assetSvc.RegisterCopy(ctx, RegisterCopyRequest{
		CollectionItemID: itemID,
		Provenance:       asset.ProvenanceDigitalPurchase,
		RootID:           rootID,
		RelDir:           relDir,
		Role:             asset.RolePrimary,
		VerifyStatus:     asset.VerifyUnverified,
		Files: []asset.AssetFile{
			{RelPath: "dummy.flac", FileRole: asset.FileRoleAudio, SizeBytes: 4, SHA256: strings.Repeat("0", 64)},
		},
	}); err != nil {
		t.Fatalf("RegisterCopy(%s, %s): %v", rootID, relDir, err)
	}
}

func TestGallerySyncValidation(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "ledger.db")
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	_ = db.Close()

	coverDir := filepath.Join(tmp, "covers")
	var out, errBuf bytes.Buffer

	// Relative --root path rejected.
	if code := runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir, "--root", "nas=relative/path",
	}, &out, &errBuf, galleryCLIDeps{}); code == ExitOK {
		t.Fatalf("expected non-zero exit for relative --root, stdout=%s stderr=%s", out.String(), errBuf.String())
	}

	// Non-existent --root path rejected.
	out.Reset()
	errBuf.Reset()
	missing := filepath.Join(tmp, "does-not-exist")
	if code := runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir, "--root", "nas=" + missing,
	}, &out, &errBuf, galleryCLIDeps{}); code == ExitOK {
		t.Fatalf("expected non-zero exit for missing --root, stdout=%s stderr=%s", out.String(), errBuf.String())
	}

	// Traversal in --root path rejected.
	out.Reset()
	errBuf.Reset()
	escRoot := filepath.Join(tmp, "a") + "/../b"
	if code := runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir, "--root", "nas=" + escRoot,
	}, &out, &errBuf, galleryCLIDeps{}); code == ExitOK {
		t.Fatalf("expected non-zero exit for traversal --root, stdout=%s stderr=%s", out.String(), errBuf.String())
	}

	// Traversal in asset rel_dir reports error and fails when targeted with --release.
	ctx := context.Background()
	rwDB, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open rw: %v", err)
	}
	ledger := NewLedgerService(rwDB)
	assetSvc := NewAssetService(rwDB)
	art, _ := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Esc Artist"})
	rel, _ := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
		Title: "Esc Album", Format: "FLAC",
		Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Esc Artist"}},
	}})
	item, _ := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
		ReleaseID: rel.Value.ID, Kind: core.KindDigital, Reason: "test", DecidedBy: "owner",
	}})
	loc, _ := assetSvc.AddLocation(ctx, AddLocationRequest{RootID: "nas", Name: "NAS", Kind: asset.LocationPrimaryLibrary})
	// Insert escaping rel_dir directly to simulate a pre-existing tampered/legacy DB row
	// (RegisterCopy already rejects '../' at registration time).
	ts := "2026-12-29T00:00:00Z"
	if _, err := rwDB.ExecContext(ctx,
		`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at) VALUES ('dc-esc', ?, 'digital_purchase', ?, ?)`,
		item.Value.Item.ID, ts, ts); err != nil {
		t.Fatalf("insert dc-esc: %v", err)
	}
	if _, err := rwDB.ExecContext(ctx,
		`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, created_at, updated_at) VALUES ('fs-esc', 'dc-esc', ?, '../escape', 'primary', ?, ?)`,
		loc.Value.ID, ts, ts); err != nil {
		t.Fatalf("insert fs-esc: %v", err)
	}
	_ = rwDB.Close()

	realRoot := filepath.Join(tmp, "root-real")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatalf("mkdir root-real: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir, "--root", "nas=" + realRoot, "--release", rel.Value.ID, "--json",
	}, &out, &errBuf, galleryCLIDeps{}); code != ExitValidation {
		t.Fatalf("expected ExitValidation for escaping rel_dir, got %d stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
}

func TestGallerySyncEndToEndDryRunIdempotentAndHTTP(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "gallery-sync.db")
	coverDir := filepath.Join(tmp, "cover-cache") // intentionally does not exist before dry-run
	nasRoot := filepath.Join(tmp, "nas-primary")

	// Build DB with 4 active releases:
	// - relA (pop): folder.jpg + large_cover.jpg, platform-ID FLACs, local .lrc on t1, embedded ©lyr on t2, embedded LYRICS on t3, pre-existing manual on t4.
	// - relB (pop): NO external cover, embedded PNG cover in first FLAC, pre-existing musicbrainz:mb-123 archive.
	// - relC (classical): repertoire='classical', must stay classical & not link work.
	// - relD (pop): unmapped root_id='unmounted-nas', must be skipped without aborting batch.
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	ledger := NewLedgerService(db)
	assetSvc := NewAssetService(db)
	gStore := storage.NewGalleryStore(db)
	fixedNow := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	gStore.SetClock(func() time.Time { return fixedNow })

	if _, err := assetSvc.AddLocation(ctx, AddLocationRequest{
		RootID: "nas-primary", Name: "Primary NAS", Kind: asset.LocationPrimaryLibrary,
	}); err != nil {
		t.Fatalf("AddLocation nas-primary: %v", err)
	}
	if _, err := assetSvc.AddLocation(ctx, AddLocationRequest{
		RootID: "unmounted-nas", Name: "Unmounted NAS", Kind: asset.LocationPrimaryLibrary,
	}); err != nil {
		t.Fatalf("AddLocation unmounted-nas: %v", err)
	}

	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Sync Artist"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	makeRelease := func(title string, year int, rootID, relDir string) string {
		y := year
		rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{Input: core.CreateReleaseInput{
			Title: title, ReleaseYear: &y, Format: "FLAC",
			Artists: []core.CreateReleaseArtistInput{
				{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Sync Artist"},
			},
		}})
		if err != nil {
			t.Fatalf("CreateRelease %s: %v", title, err)
		}
		if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
			ReleaseID: rel.Value.ID, Reason: "test", EvidenceJSON: `{"source":"test"}`, DecidedBy: "owner",
		}); err != nil {
			t.Fatalf("ConfirmRelease %s: %v", title, err)
		}
		item, err := ledger.AddItem(ctx, AddItemRequest{Input: core.AddItemInput{
			ReleaseID: rel.Value.ID, Kind: core.KindDigital, Reason: "test", DecidedBy: "owner",
		}})
		if err != nil {
			t.Fatalf("AddItem %s: %v", title, err)
		}
		registerTestAsset(t, ctx, assetSvc, item.Value.Item.ID, rootID, relDir)
		return rel.Value.ID
	}

	relA := makeRelease("Album A", 2001, "nas-primary", "Sync Artist/Album A")
	relB := makeRelease("Album B", 2004, "nas-primary", "Sync Artist/Album B")
	relC := makeRelease("Symphony C", 1978, "nas-primary", "Sync Artist/Symphony C")
	relD := makeRelease("Offline D", 2010, "unmounted-nas", "Sync Artist/Offline D")

	// Pre-seed manual lyric on relA d1t4.
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "manual-t4", ReleaseID: relA, DiscNumber: 1, TrackNumber: 4,
		TrackTitle: "Manual Track", PlainText: "Owner handwritten lyrics", Source: "manual",
	}); err != nil {
		t.Fatalf("seed manual lyrics: %v", err)
	}
	// Pre-seed musicbrainz archive on relB.
	mbTL := `[{"disc_number":1,"track_number":1,"title":"MB Official Track","duration":"3:21"}]`
	mbCR := `[{"role":"Producer","value":"MB Producer"}]`
	mbSrc := "musicbrainz:mb-123"
	if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
		ReleaseID: relB, TracklistJSON: &mbTL, CreditsJSON: &mbCR, ArchiveSource: &mbSrc,
	}); err != nil {
		t.Fatalf("seed relB mb archive: %v", err)
	}
	// Pre-seed classical repertoire on relC.
	if _, err := gStore.SetReleaseRepertoire(ctx, relC, "classical"); err != nil {
		t.Fatalf("seed relC classical: %v", err)
	}
	_ = db.Close()

	// Create synthetic album A files.
	dirA := filepath.Join(nasRoot, "Sync Artist", "Album A")
	_ = writeTestJPEG(t, filepath.Join(dirA, "folder.jpg"), color.NRGBA{R: 20, G: 120, B: 220, A: 255}, 24, 24)
	largeCoverJPG := writeTestJPEG(t, filepath.Join(dirA, "large_cover.jpg"), color.NRGBA{R: 200, G: 40, B: 40, A: 255}, 24, 24)
	writeSyntheticFLACWithCover(t, filepath.Join(dirA, "M5000001.flac"), nil, "image/jpeg")
	writeSyntheticFLACWithCover(t, filepath.Join(dirA, "M5000002.flac"), nil, "image/jpeg")
	writeSyntheticFLACWithCover(t, filepath.Join(dirA, "M5000003.flac"), nil, "image/jpeg")
	writeSyntheticFLACWithCover(t, filepath.Join(dirA, "M5000004.flac"), nil, "image/jpeg")
	if err := os.WriteFile(filepath.Join(dirA, "01 - Opening.lrc"), []byte("[00:01.00]Local file wins\n"), 0o644); err != nil {
		t.Fatalf("write lrc t1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "04 - Manual.lrc"), []byte("[00:01.00]Should not overwrite manual\n"), 0o644); err != nil {
		t.Fatalf("write lrc t4: %v", err)
	}

	// Create synthetic album B files (embedded PNG cover only, no external cover).
	dirB := filepath.Join(nasRoot, "Sync Artist", "Album B")
	tmpPNGPath := filepath.Join(tmp, "embedded-source.png")
	embeddedPNG := writeTestPNG(t, tmpPNGPath, color.NRGBA{R: 30, G: 180, B: 90, A: 255}, 20, 20)
	writeSyntheticFLACWithCover(t, filepath.Join(dirB, "01.flac"), embeddedPNG, "image/png")

	// Create synthetic album C directory (classical).
	dirC := filepath.Join(nasRoot, "Sync Artist", "Symphony C")
	writeSyntheticFLACWithCover(t, filepath.Join(dirC, "01.flac"), nil, "image/jpeg")

	realDirA, _ := filepath.EvalSymlinks(dirA)
	realDirB, _ := filepath.EvalSymlinks(dirB)
	realDirC, _ := filepath.EvalSymlinks(dirC)
	prober := &fakeSyncProber{
		byPath: map[string]core.TagProbeResult{
			filepath.Join(realDirA, "M5000001.flac"): {
				DurationSeconds: 185.4,
				RawTags:         map[string]string{"disc": "1/1", "track": "1/4", "title": "Opening", "©lyr": "[00:01.00]Embedded should lose"},
			},
			filepath.Join(realDirA, "M5000002.flac"): {
				DurationSeconds: 210.2,
				RawTags:         map[string]string{"disc": "1", "track": "2", "title": "Apple Synced", "©lyr": "[00:02.50]Line one\n[00:05.00]Line two"},
			},
			filepath.Join(realDirA, "M5000003.flac"): {
				DurationSeconds: 142.8,
				RawTags:         map[string]string{"disc": "1", "track": "3", "title": "Plain Embedded", "LYRICS": "Plain line A\nPlain line B"},
			},
			filepath.Join(realDirA, "M5000004.flac"): {
				DurationSeconds: 200.0,
				RawTags:         map[string]string{"disc": "1", "track": "4", "title": "Protected Manual", "lyrics": "Embedded blocked by manual"},
			},
			filepath.Join(realDirB, "01.flac"): {
				DurationSeconds: 199.0,
				RawTags:         map[string]string{"disc": "1", "track": "1", "title": "Local Should Not Overwrite MB"},
			},
			filepath.Join(realDirC, "01.flac"): {
				DurationSeconds: 420.0,
				RawTags:         map[string]string{"disc": "1", "track": "1", "title": "Allegro"},
			},
		},
	}

	deps := galleryCLIDeps{
		prober: prober,
		now:    func() time.Time { return fixedNow },
	}

	// 1. Dry-run must NOT create coverDir or modify DB.
	var dryOut, dryErr bytes.Buffer
	code := runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir,
		"--root", "nas-primary=" + nasRoot,
		"--link-works", "--dry-run", "--json",
	}, &dryOut, &dryErr, deps)
	if code != ExitOK {
		t.Fatalf("dry-run exit=%d stderr=%s stdout=%s", code, dryErr.String(), dryOut.String())
	}
	if _, err := os.Stat(coverDir); !os.IsNotExist(err) {
		t.Fatalf("--dry-run must not create coverDir, stat err=%v", err)
	}
	var drySummary syncSummaryReport
	if err := json.Unmarshal(dryOut.Bytes(), &drySummary); err != nil {
		t.Fatalf("decode dry-run JSON: %v\n%s", err, dryOut.String())
	}
	if !drySummary.DryRun || drySummary.TotalReleases != 4 || drySummary.SyncedReleases != 3 ||
		drySummary.SkippedUnmappedRoot != 1 || drySummary.CoversFromExternal != 1 ||
		drySummary.CoversFromEmbedded != 1 || drySummary.TracklistsPreserved != 1 ||
		drySummary.LyricsLocalFile != 1 || drySummary.LyricsEmbeddedTag != 2 ||
		drySummary.LyricsSkippedManual != 1 || drySummary.WorksLinked != 2 {
		t.Fatalf("unexpected dry-run summary: %+v", drySummary)
	}

	// Verify DB untouched after dry-run.
	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly after dry-run: %v", err)
	}
	if covs, err := storage.NewGalleryStore(qo).ListAllCovers(ctx); err != nil || len(covs) != 0 {
		t.Fatalf("dry-run wrote covers: len=%d err=%v", len(covs), err)
	}
	if works, err := storage.NewGalleryStore(qo).ListWorks(ctx); err != nil || len(works) != 0 {
		t.Fatalf("dry-run wrote works: len=%d err=%v", len(works), err)
	}
	_ = qo.Close()

	// 2. Real sync run #1.
	var run1Out, run1Err bytes.Buffer
	code = runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir,
		"--root", "nas-primary=" + nasRoot,
		"--link-works", "--json",
	}, &run1Out, &run1Err, deps)
	if code != ExitOK {
		t.Fatalf("sync #1 exit=%d stderr=%s stdout=%s", code, run1Err.String(), run1Out.String())
	}
	var sum1 syncSummaryReport
	if err := json.Unmarshal(run1Out.Bytes(), &sum1); err != nil {
		t.Fatalf("decode sync #1 JSON: %v", err)
	}
	if sum1.DryRun || sum1.SyncedReleases != 3 || sum1.SkippedUnmappedRoot != 1 ||
		sum1.CoversRegistered != 2 || sum1.CoversFromExternal != 1 || sum1.CoversFromEmbedded != 1 ||
		sum1.TracklistsUpdated != 2 || sum1.TracklistsPreserved != 1 ||
		sum1.LyricsLocalFile != 1 || sum1.LyricsEmbeddedTag != 2 || sum1.LyricsSkippedManual != 1 ||
		sum1.WorksLinked != 2 {
		t.Fatalf("unexpected sync #1 summary: %+v", sum1)
	}

	// Verify large_cover.jpg beat folder.jpg for relA, and embedded PNG cached for relB.
	largeCoverSum := sha256.Sum256(largeCoverJPG)
	largeCoverSHA := hex.EncodeToString(largeCoverSum[:])
	pngSum := sha256.Sum256(embeddedPNG)
	pngSHA := hex.EncodeToString(pngSum[:])

	repByID := make(map[string]syncReleaseReport, len(sum1.Releases))
	for _, r := range sum1.Releases {
		repByID[r.ReleaseID] = r
	}
	if repByID[relA].CoverSource != "external:large_cover.jpg" ||
		repByID[relA].CoverRelPath != "by-sha256/"+largeCoverSHA[:2]+"/"+largeCoverSHA+".jpg" {
		t.Fatalf("relA cover unexpected: %+v", repByID[relA])
	}
	if repByID[relB].CoverSource != "embedded:01.flac" ||
		repByID[relB].CoverRelPath != "by-sha256/"+pngSHA[:2]+"/"+pngSHA+".png" ||
		repByID[relB].TracklistAction != "preserved" {
		t.Fatalf("relB report unexpected: %+v", repByID[relB])
	}
	if repByID[relC].WorkAction != "skipped_classical" {
		t.Fatalf("relC should skip work link: %+v", repByID[relC])
	}
	if repByID[relD].Status != "skipped_unmapped_root" {
		t.Fatalf("relD should be skipped_unmapped_root: %+v", repByID[relD])
	}

	// 3. Real sync run #2 — must be 100% idempotent.
	var run2Out, run2Err bytes.Buffer
	code = runGalleryWithDeps([]string{
		"sync", "--db", dbPath, "--cover-dir", coverDir,
		"--root", "nas-primary=" + nasRoot,
		"--link-works", "--json",
	}, &run2Out, &run2Err, deps)
	if code != ExitOK {
		t.Fatalf("sync #2 exit=%d stderr=%s stdout=%s", code, run2Err.String(), run2Out.String())
	}
	var sum2 syncSummaryReport
	if err := json.Unmarshal(run2Out.Bytes(), &sum2); err != nil {
		t.Fatalf("decode sync #2 JSON: %v", err)
	}
	if sum2.CoversRegistered != 0 || sum2.CoversUpdated != 2 || sum2.WorksLinked != 0 ||
		sum2.TracklistsPreserved != 1 || sum2.LyricsSkippedManual != 1 {
		t.Fatalf("sync #2 not idempotent: %+v", sum2)
	}
	for _, r := range sum2.Releases {
		if r.ReleaseID == relA || r.ReleaseID == relB {
			if r.CoverID != repByID[r.ReleaseID].CoverID {
				t.Fatalf("cover ID changed on idempotent rerun for %s: %q -> %q", r.ReleaseID, repByID[r.ReleaseID].CoverID, r.CoverID)
			}
			if r.CoverCacheAction != "reused" {
				t.Fatalf("expected cache reused on rerun for %s, got %q", r.ReleaseID, r.CoverCacheAction)
			}
		}
	}

	// 4. Verify via read-only HTTP API handler.
	qo, err = storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly after sync: %v", err)
	}
	defer qo.Close()

	// Verify DB invariants for relB (musicbrainz preserved) and relC (classical preserved).
	gRead := storage.NewGalleryStore(qo)
	profB, err := gRead.GetReleaseProfile(ctx, relB)
	if err != nil || profB.ArchiveSource != mbSrc || profB.TracklistJSON != mbTL || profB.CreditsJSON != mbCR {
		t.Fatalf("relB external archive was corrupted: (%+v, %v)", profB, err)
	}
	profC, err := gRead.GetReleaseProfile(ctx, relC)
	if err != nil || profC.Repertoire != "classical" {
		t.Fatalf("relC repertoire was corrupted: (%+v, %v)", profC, err)
	}

	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{CoverDir: coverDir})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d body=%s", rec.Code, rec.Body.String())
	}
	var albumsResp PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albumsResp); err != nil {
		t.Fatalf("decode albums: %v", err)
	}
	// relA, relB, relD are pop; relC is classical and excluded.
	if albumsResp.Total != 3 {
		t.Fatalf("pop albums total = %d, want 3", albumsResp.Total)
	}
	var albumA, albumB *PopAlbumDTO
	for i := range albumsResp.Albums {
		a := &albumsResp.Albums[i]
		switch a.Title {
		case "Album A":
			albumA = a
		case "Album B":
			albumB = a
		}
	}
	if albumA == nil || albumB == nil {
		t.Fatalf("missing Album A or Album B in response: %+v", albumsResp.Albums)
	}
	if albumA.WorkID == "" || albumA.CoverURL == "" || albumA.DominantRGB == "" {
		t.Fatalf("albumA missing synced metadata: %+v", albumA)
	}
	if len(albumA.Releases[0].Tracks) != 4 {
		t.Fatalf("albumA tracks len = %d, want 4", len(albumA.Releases[0].Tracks))
	}
	for _, tr := range albumA.Releases[0].Tracks {
		if !tr.HasLyrics {
			t.Fatalf("expected has_lyrics=true on albumA track %+v", tr)
		}
	}
	if albumA.Releases[0].Tracks[0].Duration != "3:05" {
		t.Fatalf("track 1 duration = %q, want 3:05", albumA.Releases[0].Tracks[0].Duration)
	}
	if albumB.WorkID == "" || albumB.CoverURL == "" || albumB.DominantRGB == "" {
		t.Fatalf("albumB missing synced metadata: %+v", albumB)
	}
	if albumB.Releases[0].Tracks[0].Title != "MB Official Track" {
		t.Fatalf("albumB lost MB tracklist in API: %+v", albumB.Releases[0].Tracks)
	}

	// Verify cover endpoint serves exact embedded PNG bytes for albumB.
	covRec := httptest.NewRecorder()
	handler.ServeHTTP(covRec, httptest.NewRequest(http.MethodGet, albumB.CoverURL, nil))
	if covRec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d body=%s", albumB.CoverURL, covRec.Code, covRec.Body.String())
	}
	gotBytes, _ := io.ReadAll(covRec.Result().Body)
	if !bytes.Equal(gotBytes, embeddedPNG) {
		t.Fatalf("served cover bytes mismatch: got %d bytes, want %d", len(gotBytes), len(embeddedPNG))
	}

	// Verify /api/v1/pop/lyrics for tracks 1..4 of relA.
	checkLyric := func(track string, wantSource, wantPlainSub, wantSyncedSub string) {
		t.Helper()
		lr := httptest.NewRecorder()
		handler.ServeHTTP(lr, httptest.NewRequest(http.MethodGet, "/api/v1/pop/lyrics?release_id="+relA+"&disc=1&track="+track, nil))
		if lr.Code != http.StatusOK {
			t.Fatalf("GET lyrics t%s = %d body=%s", track, lr.Code, lr.Body.String())
		}
		var row storage.GalleryTrackLyricsRow
		if err := json.Unmarshal(lr.Body.Bytes(), &row); err != nil {
			t.Fatalf("decode lyrics t%s: %v", track, err)
		}
		if row.Source != wantSource {
			t.Fatalf("t%s source = %q, want %q", track, row.Source, wantSource)
		}
		if !strings.Contains(row.PlainText, wantPlainSub) {
			t.Fatalf("t%s plain_text = %q, want substring %q", track, row.PlainText, wantPlainSub)
		}
		if wantSyncedSub == "" {
			if row.SyncedLRC != "" {
				t.Fatalf("t%s expected empty synced_lrc, got %q", track, row.SyncedLRC)
			}
		} else if !strings.Contains(row.SyncedLRC, wantSyncedSub) {
			t.Fatalf("t%s synced_lrc = %q, want substring %q", track, row.SyncedLRC, wantSyncedSub)
		}
	}
	checkLyric("1", "local_file", "Local file wins", "[00:01.00]Local file wins")
	checkLyric("2", "embedded_tag", "Line one\nLine two", "[00:02.50]Line one")
	checkLyric("3", "embedded_tag", "Plain line A\nPlain line B", "")
	checkLyric("4", "manual", "Owner handwritten lyrics", "")
}
