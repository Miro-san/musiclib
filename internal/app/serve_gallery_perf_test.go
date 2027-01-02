package app

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// --- SQL counting driver wrapper (test-only) ---

var (
	registerCountingOnce sync.Once
	activeSQLCounter     atomic.Int64
	activeSelectCounter  atomic.Int64
)

func ensureCountingDriver(t *testing.T) {
	t.Helper()
	registerCountingOnce.Do(func() {
		baseDB, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			panic(err)
		}
		baseDrv := baseDB.Driver()
		_ = baseDB.Close()
		sql.Register("sqlite_counting", &countingDriver{base: baseDrv})
	})
}

type countingDriver struct {
	base driver.Driver
}

func (d *countingDriver) Open(name string) (driver.Conn, error) {
	c, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingConn{inner: c}, nil
}

type countingConn struct {
	inner driver.Conn
}

func recordSQLQuery(query string) {
	activeSQLCounter.Add(1)
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(query)), "SELECT") {
		activeSelectCounter.Add(1)
	}
}

func (c *countingConn) Prepare(query string) (driver.Stmt, error) {
	st, err := c.inner.Prepare(query)
	if err != nil {
		return nil, err
	}
	return &countingStmt{inner: st, query: query}, nil
}

func (c *countingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if pc, ok := c.inner.(driver.ConnPrepareContext); ok {
		st, err := pc.PrepareContext(ctx, query)
		if err != nil {
			return nil, err
		}
		return &countingStmt{inner: st, query: query}, nil
	}
	return c.Prepare(query)
}

func (c *countingConn) Close() error { return c.inner.Close() }

func (c *countingConn) Begin() (driver.Tx, error) {
	activeSQLCounter.Add(1)
	return c.inner.Begin()
}

func (c *countingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	activeSQLCounter.Add(1)
	if bt, ok := c.inner.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return c.inner.Begin()
}

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if qc, ok := c.inner.(driver.QueryerContext); ok {
		recordSQLQuery(query)
		return qc.QueryContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ec, ok := c.inner.(driver.ExecerContext); ok {
		recordSQLQuery(query)
		return ec.ExecContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

type countingStmt struct {
	inner driver.Stmt
	query string
}

func (s *countingStmt) Close() error  { return s.inner.Close() }
func (s *countingStmt) NumInput() int { return s.inner.NumInput() }

func (s *countingStmt) Exec(args []driver.Value) (driver.Result, error) {
	recordSQLQuery(s.query)
	return s.inner.Exec(args)
}

func (s *countingStmt) Query(args []driver.Value) (driver.Rows, error) {
	recordSQLQuery(s.query)
	return s.inner.Query(args)
}

func (s *countingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	recordSQLQuery(s.query)
	if ec, ok := s.inner.(driver.StmtExecContext); ok {
		return ec.ExecContext(ctx, args)
	}
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return s.inner.Exec(vals)
}

func (s *countingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	recordSQLQuery(s.query)
	if qc, ok := s.inner.(driver.StmtQueryContext); ok {
		return qc.QueryContext(ctx, args)
	}
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return s.inner.Query(vals)
}

func openCountingQueryOnly(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	ensureCountingDriver(t)
	dsn, err := storage.QueryOnlyDSN(dbPath)
	if err != nil {
		t.Fatalf("QueryOnlyDSN: %v", err)
	}
	db, err := sql.Open("sqlite_counting", dsn)
	if err != nil {
		t.Fatalf("sql.Open sqlite_counting: %v", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		t.Fatalf("ping sqlite_counting: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedBulkPopLibrary(t *testing.T, numAlbums int) string {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), fmt.Sprintf("bulk-%d.db", numAlbums))
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	ts := "2026-12-01T00:00:00Z"
	oldTS := "2026-10-01T00:00:00Z"
	sampleHash := strings.Repeat("a", 64)

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed exec failed: %v\nquery=%s", err, query)
		}
	}

	exec(`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at) VALUES ('loc-nas', 'nas', 'NAS', 'primary_library', ?, ?)`, ts, ts)
	exec(`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at) VALUES ('loc-bak', 'bak', 'Backup', 'backup', ?, ?)`, ts, ts)

	numArtists := 50
	if numAlbums < numArtists {
		numArtists = numAlbums
	}
	for a := 0; a < numArtists; a++ {
		aid := fmt.Sprintf("art-%04d", a)
		exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
			aid, fmt.Sprintf("Artist %04d", a), ts, ts)
		if a%3 == 0 {
			exec(`INSERT INTO display_preferences (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at)
			      VALUES (?, 'artist', ?, 'display_name', ?, ?, ?, ?)`,
				fmt.Sprintf("dp-%04d", a), aid, fmt.Sprintf("艺人 %04d", a), ts, ts, ts)
			exec(`INSERT INTO gallery_artist_profiles (artist_id, bio_short, celebrated_studio_at, updated_at)
			      VALUES (?, 'bio', ?, ?)`, aid, ts, ts)
		}
		exec(`INSERT INTO artist_aliases (id, artist_id, alias, kind, created_at) VALUES (?, ?, ?, 'alternate', ?)`,
			fmt.Sprintf("al-%04d", a), aid, fmt.Sprintf("Alias %04d", a), ts)
		exec(`INSERT INTO gallery_wishlist (id, artist_id, work_title, release_type, created_at)
		      VALUES (?, ?, ?, 'studio', ?)`, fmt.Sprintf("wl-%04d", a), aid, fmt.Sprintf("Wish %04d", a), ts)
	}

	for i := 0; i < numAlbums; i++ {
		aid := fmt.Sprintf("art-%04d", i%numArtists)
		rid := fmt.Sprintf("rel-%04d", i)
		iid := fmt.Sprintf("item-%04d", i)
		wid := fmt.Sprintf("work-%04d", i)
		recID := fmt.Sprintf("rec-%04d", i)
		rcID := fmt.Sprintf("rc-%04d", i)
		yr := 1970 + (i % 55)
		dateText := fmt.Sprintf("%d-12-29", yr)
		if i%2 == 0 {
			dateText = fmt.Sprintf("%d-05-10", yr)
		}
		itemTS := fmt.Sprintf("2026-12-01T%02d:%02d:%02dZ", (i/3600)%24, (i/60)%60, i%60)

		exec(`INSERT INTO releases (id, title, release_year, release_date_text, format, status, version, created_at, updated_at)
		      VALUES (?, ?, ?, ?, 'CD', 'confirmed', 1, ?, ?)`,
			rid, fmt.Sprintf("Album %04d", i), yr, dateText, ts, ts)
		exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name)
		      VALUES (?, ?, 1, 'main', ?)`, rid, aid, fmt.Sprintf("Artist %04d", i%numArtists))
		exec(`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at)
		      VALUES (?, ?, 'physical', 'active', 1, ?, ?)`, iid, rid, itemTS, itemTS)

		exec(`INSERT INTO gallery_works (id, kind, title, primary_artist_id, first_release_year, first_release_date, release_type, vinyl_available, created_at, updated_at)
		      VALUES (?, 'album', ?, ?, ?, ?, 'studio', 1, ?, ?)`,
			wid, fmt.Sprintf("Album %04d", i), aid, yr, dateText, ts, ts)
		exec(`INSERT INTO gallery_recordings (id, work_id, performers_json, audio_channel, created_at, updated_at)
		      VALUES (?, ?, '[]', 'stereo', ?, ?)`, recID, wid, ts, ts)
		exec(`INSERT INTO gallery_release_contents (id, release_id, recording_id, position)
		      VALUES (?, ?, ?, 1)`, rcID, rid, recID)
		exec(`INSERT INTO gallery_release_profiles (release_id, repertoire, tracklist_json, credits_json, liner_notes, archive_source, created_at, updated_at)
		      VALUES (?, 'pop', '[{"disc_number":1,"track_number":1,"title":"Track 1"}]', '[{"role":"Producer","value":"Someone"}]', 'Notes', 'manual', ?, ?)`,
			rid, ts, ts)
		exec(`INSERT INTO gallery_covers (id, work_id, rel_path, mime_type, dominant_rgb, sha256, created_at)
		      VALUES (?, ?, ?, 'image/jpeg', '10,20,30', ?, ?)`, fmt.Sprintf("cov-%04d", i), wid, fmt.Sprintf("%04d.jpg", i), sampleHash, ts)
		if i%2 == 0 {
			exec(`INSERT INTO gallery_track_lyrics (id, release_id, disc_number, track_number, plain_text, source, updated_at)
			      VALUES (?, ?, 1, 1, 'Lyric line', 'manual', ?)`, fmt.Sprintf("lyr-%04d", i), rid, ts)
			exec(`INSERT INTO gallery_activity (work_id, last_viewed_at, view_count, updated_at)
			      VALUES (?, ?, 2, ?)`, wid, oldTS, oldTS)
		}

		// Asset metadata: primary + verified backup with 3 tracks each.
		copyID := fmt.Sprintf("dc-%04d", i)
		pSet := fmt.Sprintf("pfs-%04d", i)
		bSet := fmt.Sprintf("bfs-%04d", i)
		exec(`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, created_at, updated_at)
		      VALUES (?, ?, 'cd_rip', ?, ?)`, copyID, iid, ts, ts)
		exec(`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, verify_status, last_verified_at, physical_identity, created_at, updated_at)
		      VALUES (?, ?, 'loc-nas', ?, 'primary', 'verified', ?, '{"real_path":"/nas/a","dev_id":"1","dir_ino":"1"}', ?, ?)`,
			pSet, copyID, fmt.Sprintf("a/%04d", i), ts, ts, ts)
		exec(`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, verify_status, last_verified_at, physical_identity, created_at, updated_at)
		      VALUES (?, ?, 'loc-bak', ?, 'backup', 'verified', ?, '{"real_path":"/bak/a","dev_id":"2","dir_ino":"2"}', ?, ?)`,
			bSet, copyID, fmt.Sprintf("b/%04d", i), ts, ts, ts)
		for trk := 1; trk <= 3; trk++ {
			relPath := fmt.Sprintf("0%d.flac", trk)
			exec(`INSERT INTO asset_files (id, file_set_id, rel_path, file_role, size_bytes, sha256, created_at)
			      VALUES (?, ?, ?, 'audio', 1000, ?, ?)`, fmt.Sprintf("pf-%04d-%d", i, trk), pSet, relPath, sampleHash, ts)
			exec(`INSERT INTO asset_files (id, file_set_id, rel_path, file_role, size_bytes, sha256, created_at)
			      VALUES (?, ?, ?, 'audio', 1000, ?, ?)`, fmt.Sprintf("bf-%04d-%d", i, trk), bSet, relPath, sampleHash, ts)
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit bulk seed: %v", err)
	}
	return dbPath
}

func TestServePopGalleryFirstScreenSQLCount(t *testing.T) {
	measure := func(numAlbums int) (albumsSQL, artistsSQL, todaySQL, copiesSQL, firstScreenTotal int64) {
		dbPath := seedBulkPopLibrary(t, numAlbums)
		cdb := openCountingQueryOnly(t, dbPath)
		fixedNow := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
		handler := NewReadOnlyAPIHandler(NewLedgerService(cdb), NewAssetService(cdb), ServeOptions{
			AppVersion: "test",
			Now:        func() time.Time { return fixedNow },
		})

		hit := func(path string) (int64, int64) {
			activeSQLCounter.Store(0)
			activeSelectCounter.Store(0)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s (%d albums) = %d body=%s", path, numAlbums, rec.Code, rec.Body.String())
			}
			return activeSQLCounter.Load(), activeSelectCounter.Load()
		}

		albAll, albSel := hit("/api/v1/pop/albums")
		artAll, artSel := hit("/api/v1/pop/artists")
		todAll, todSel := hit("/api/v1/pop/today")
		copAll, copSel := hit("/api/v1/copies")
		total := albAll + artAll + todAll
		t.Logf("%d albums: albums=%d(sel=%d) artists=%d(sel=%d) today=%d(sel=%d) copies=%d(sel=%d) => first_screen_total=%d(sel=%d)",
			numAlbums, albAll, albSel, artAll, artSel, todAll, todSel, copAll, copSel, total, albSel+artSel+todSel)
		return albAll, artAll, todAll, copAll, total
	}

	alb100, art100, tod100, cop100, tot100 := measure(100)
	alb1000, art1000, tod1000, cop1000, tot1000 := measure(1000)

	if tot1000 > 100 {
		t.Fatalf("first screen SQL count for 1000 albums = %d, want <= 100", tot1000)
	}
	if tot1000 != tot100 || alb1000 != alb100 || art1000 != art100 || tod1000 != tod100 || cop1000 != cop100 {
		t.Fatalf("SQL count grew with library size: 100=(alb=%d art=%d tod=%d cop=%d tot=%d) vs 1000=(alb=%d art=%d tod=%d cop=%d tot=%d)",
			alb100, art100, tod100, cop100, tot100, alb1000, art1000, tod1000, cop1000, tot1000)
	}
}

func TestServeGallerySemanticEquivalence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "semantic.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fixedNow := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	ledger := NewLedgerService(db)
	gStore := storage.NewGalleryStore(db)
	gStore.SetClock(func() time.Time { return fixedNow })

	// Two distinct artists sharing identical canonical_name (one with display_name, one without).
	art1, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Same Name"})
	if err != nil {
		t.Fatalf("CreateArtist 1: %v", err)
	}
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{
		ArtistID: art1.Value.ID, DisplayName: "同名艺人甲", Reason: "pref",
	}); err != nil {
		t.Fatalf("SetDisplayName 1: %v", err)
	}
	art2, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Same Name"})
	if err != nil {
		t.Fatalf("CreateArtist 2: %v", err)
	}

	y1997 := 1997
	y2000 := 2000
	createConfirmed := func(title, artistID, credited, format, dateText string, year *int) string {
		rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
			Input: core.CreateReleaseInput{
				Title:           title,
				ReleaseYear:     year,
				ReleaseDateText: dateText,
				Format:          format,
				Artists: []core.CreateReleaseArtistInput{
					{ArtistID: artistID, Position: 1, Role: core.RoleMain, CreditedName: credited},
				},
			},
		})
		if err != nil {
			t.Fatalf("CreateRelease %s: %v", title, err)
		}
		if _, err := ledger.ConfirmRelease(ctx, ConfirmReleaseRequest{
			ReleaseID: rel.Value.ID, Reason: "verified", EvidenceJSON: `{"ok":true}`, DecidedBy: "owner",
		}); err != nil {
			t.Fatalf("ConfirmRelease %s: %v", title, err)
		}
		return rel.Value.ID
	}

	relMultiWork := createConfirmed("Multi Work Edition", art1.Value.ID, "Same Name", "CD", "1997-12-29", &y1997)
	relUnlinked := createConfirmed("Unlinked Pop Release", art2.Value.ID, "Same Name", "LP", "2000-12-29", &y2000)
	relClassical := createConfirmed("Classical Suite", art2.Value.ID, "Same Name", "CD", "1997-01-01", &y1997)
	relRevokedOnly := createConfirmed("Revoked Only", art1.Value.ID, "Same Name", "CD", "1997-12-29", &y1997)

	addItem := func(relID string, additional bool) string {
		res, err := ledger.AddItem(ctx, AddItemRequest{
			Input: core.AddItemInput{
				ReleaseID: relID, Kind: core.KindPhysical, AdditionalCopy: additional, Reason: "owner", DecidedBy: "owner",
			},
		})
		if err != nil {
			t.Fatalf("AddItem %s: %v", relID, err)
		}
		return res.Value.Item.ID
	}

	// Duplicate copies on relMultiWork: 2 active + 1 revoked.
	_ = addItem(relMultiWork, false)
	_ = addItem(relMultiWork, true)
	rev1 := addItem(relMultiWork, true)
	_ = addItem(relUnlinked, false)
	_ = addItem(relClassical, false)
	revOnlyItem := addItem(relRevokedOnly, false)

	for _, id := range []string{rev1, revOnlyItem} {
		if _, err := ledger.RevokeItem(ctx, RevokeItemRequest{
			Input: core.RevokeItemInput{ItemID: id, Reason: "sold", DecidedBy: "owner"},
		}); err != nil {
			t.Fatalf("RevokeItem %s: %v", id, err)
		}
	}

	// Multi-work release: position 1 = composition, position 2 = album (album must win grouping).
	if _, err := gStore.UpsertWork(ctx, storage.GalleryWorkRow{
		ID: "w-comp", Kind: "composition", Title: "Comp Piece", PrimaryArtistID: art1.Value.ID,
	}); err != nil {
		t.Fatalf("upsert comp work: %v", err)
	}
	if _, err := gStore.UpsertWork(ctx, storage.GalleryWorkRow{
		ID: "w-album", Kind: "album", Title: "Preferred Album Work", PrimaryArtistID: art1.Value.ID,
		FirstReleaseYear: &y1997, FirstReleaseDate: "1997-12-29", ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("upsert album work: %v", err)
	}
	if _, err := gStore.UpsertRecording(ctx, storage.GalleryRecordingRow{ID: "r-comp", WorkID: "w-comp"}); err != nil {
		t.Fatalf("upsert rec comp: %v", err)
	}
	if _, err := gStore.UpsertRecording(ctx, storage.GalleryRecordingRow{ID: "r-album", WorkID: "w-album"}); err != nil {
		t.Fatalf("upsert rec album: %v", err)
	}
	if _, err := gStore.UpsertReleaseContent(ctx, storage.GalleryReleaseContentRow{
		ID: "rc-1", ReleaseID: relMultiWork, RecordingID: "r-comp", Position: 1,
	}); err != nil {
		t.Fatalf("rc-1: %v", err)
	}
	if _, err := gStore.UpsertReleaseContent(ctx, storage.GalleryReleaseContentRow{
		ID: "rc-2", ReleaseID: relMultiWork, RecordingID: "r-album", Position: 2,
	}); err != nil {
		t.Fatalf("rc-2: %v", err)
	}
	if _, err := gStore.SetReleaseRepertoire(ctx, relClassical, "classical"); err != nil {
		t.Fatalf("set classical: %v", err)
	}
	if _, _, err := gStore.RecordCelebration(ctx, art1.Value.ID, "studio"); err != nil {
		t.Fatalf("record celebration: %v", err)
	}
	// Long unplayed activity (> 30 days).
	oldClock := fixedNow.Add(-45 * 24 * time.Hour)
	gStore.SetClock(func() time.Time { return oldClock })
	if _, err := gStore.TouchWorkView(ctx, "w-album"); err != nil {
		t.Fatalf("touch old view: %v", err)
	}

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })
	handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{
		AppVersion: "test",
		Now:        func() time.Time { return fixedNow },
	})

	// 1. /api/v1/pop/albums
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("albums = %d body=%s", rec.Code, rec.Body.String())
	}
	var albums PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albums); err != nil {
		t.Fatalf("decode albums: %v", err)
	}
	if albums.Total != 2 {
		t.Fatalf("albums total = %d, want 2 (classical & revoked-only excluded): %+v", albums.Total, albums.Albums)
	}
	if albums.Albums[0].WorkID != "w-album" || albums.Albums[0].CopyCount != 2 || albums.Albums[0].ArtistDisplay != "同名艺人甲" {
		t.Fatalf("unexpected multi-work album grouping: %+v", albums.Albums[0])
	}
	if albums.Albums[1].WorkID != "" || albums.Albums[1].ID != "release:"+relUnlinked || albums.Albums[1].ArtistDisplay != "Same Name" {
		t.Fatalf("unexpected unlinked release album: %+v", albums.Albums[1])
	}

	// 2. /api/v1/pop/artists keeps both same-name artists distinct.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("artists = %d body=%s", rec.Code, rec.Body.String())
	}
	var artists PopArtistsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &artists); err != nil {
		t.Fatalf("decode artists: %v", err)
	}
	if artists.Total != 2 {
		t.Fatalf("artists total = %d, want 2", artists.Total)
	}

	// 3. /api/v1/pop/artists/{id}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/artists/"+art1.Value.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("artist detail = %d", rec.Code)
	}
	var a1 PopArtistDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &a1); err != nil {
		t.Fatalf("decode artist detail: %v", err)
	}
	if a1.ArtistID != art1.Value.ID || a1.DisplayName != "同名艺人甲" || len(a1.Works) != 1 || a1.Badges.StudioOwned != 1 || a1.Badges.StudioTotal != 0 || a1.Badges.StudioComplete {
		t.Fatalf("unexpected art1 DTO: %+v", a1)
	}

	// 4. /api/v1/pop/today
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/today", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("today = %d body=%s", rec.Code, rec.Body.String())
	}
	var today gallery.TodayCuration
	if err := json.Unmarshal(rec.Body.Bytes(), &today); err != nil {
		t.Fatalf("decode today: %v", err)
	}
	if len(today.OnThisDay) != 2 || len(today.LongUnplayed) != 1 || today.LongUnplayed[0].WorkID != "w-album" || len(today.SetCompleted) != 1 {
		t.Fatalf("unexpected today curation: %+v", today)
	}

	// 5. /api/v1/copies unfiltered & filtered duplicate_count parity.
	for _, path := range []string{"/api/v1/copies", "/api/v1/copies?kind=physical"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, rec.Code)
		}
		var list apiCopyListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if list.Total != 4 {
			t.Fatalf("%s total = %d, want 4", path, list.Total)
		}
	}

	// 6. Real DB error (closed pool) must return HTTP 500, never swallow errors into empty lists.
	_ = qo.Close()
	for _, path := range []string{"/api/v1/pop/albums", "/api/v1/pop/artists", "/api/v1/pop/today", "/api/v1/copies"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("closed DB %s = %d, want 500", path, rec.Code)
		}
	}
}

func TestServeGalleryRWPoolIsolationAndConcurrency(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rwpool.db")
	setupDB, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}

	ledger := NewLedgerService(setupDB)
	art, err := ledger.CreateArtist(ctx, CreateArtistRequest{CanonicalName: "Pool Artist"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	y2000 := 2000
	rel, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title: "Pool Album", ReleaseYear: &y2000, Format: "CD",
			Artists: []core.CreateReleaseArtistInput{{ArtistID: art.Value.ID, Position: 1, Role: core.RoleMain, CreditedName: "Pool Artist"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "owner", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	gStore := storage.NewGalleryStore(setupDB)
	if _, err := gStore.UpsertWork(ctx, storage.GalleryWorkRow{
		ID: "w-pool", Kind: "album", Title: "Pool Album", PrimaryArtistID: art.Value.ID, FirstReleaseYear: &y2000, ReleaseType: "studio",
	}); err != nil {
		t.Fatalf("UpsertWork: %v", err)
	}
	_ = setupDB.Close()

	readDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = readDB.Close() })
	writeDB, err := storage.OpenGalleryWriter(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGalleryWriter: %v", err)
	}
	t.Cleanup(func() { _ = writeDB.Close() })

	// Short busy_timeout on writer so lock-contention test finishes quickly.
	if _, err := writeDB.ExecContext(ctx, `PRAGMA busy_timeout(150)`); err != nil {
		t.Fatalf("set short busy_timeout: %v", err)
	}

	handler := NewReadOnlyAPIHandler(NewLedgerService(readDB), NewAssetService(readDB), ServeOptions{
		AppVersion:      "test",
		GalleryWritable: true,
		GalleryWriteDB:  writeDB,
	})

	// Hold an exclusive write lock on a separate connection.
	locker, err := storage.OpenNoMigrate(ctx, dbPath)
	if err != nil {
		t.Fatalf("open locker: %v", err)
	}
	lockConn, err := locker.Conn(ctx)
	if err != nil {
		_ = locker.Close()
		t.Fatalf("locker.Conn: %v", err)
	}
	if _, err := lockConn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		_ = lockConn.Close()
		_ = locker.Close()
		t.Fatalf("BEGIN IMMEDIATE on locker: %v", err)
	}

	// All reads must STILL return 200 while the write lock is held.
	for _, readPath := range []string{"/api/v1/pop/albums", "/api/v1/pop/artists", "/api/v1/pop/today", "/api/v1/copies"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, readPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("read %s blocked by write lock: status=%d body=%s", readPath, rec.Code, rec.Body.String())
		}
	}

	// All gallery writes must fail fast with HTTP 503 DATABASE_BUSY (never 500).
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/pop/views", `{"work_id":"w-pool"}`},
		{http.MethodPut, "/api/v1/pop/wishlist", `{"id":"wl-lock","work_title":"Locked Wish"}`},
		{http.MethodPost, "/api/v1/pop/celebrations", `{"artist_id":"` + art.Value.ID + `","badge":"studio"}`},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("write %s %s under lock = %d body=%s, want 503", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") == "" {
			t.Fatalf("write %s %s missing Retry-After header", tc.method, tc.path)
		}
		var env apiErrorEnvelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code != "DATABASE_BUSY" {
			t.Fatalf("unexpected busy error envelope: %s", rec.Body.String())
		}
	}

	// Verify failed view write was NOT auto-retried or persisted.
	if _, err := storage.NewGalleryStore(readDB).GetWorkActivity(ctx, "w-pool"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("locked view write unexpectedly persisted: %v", err)
	}

	// Release write lock and restore normal busy_timeout.
	_, _ = lockConn.ExecContext(ctx, `ROLLBACK`)
	_ = lockConn.Close()
	_ = locker.Close()
	if _, err := writeDB.ExecContext(ctx, `PRAGMA busy_timeout(5000)`); err != nil {
		t.Fatalf("restore busy_timeout: %v", err)
	}

	// 20 concurrent views + 20 concurrent celebrations + 20 concurrent wishlist upserts.
	const n = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(n * 3)

	viewCounts := make([]int, n)
	viewCodes := make([]int, n)
	celNewly := make([]bool, n)
	celTS := make([]string, n)
	celCodes := make([]int, n)
	wlCodes := make([]int, n)

	for i := 0; i < n; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pop/views", bytes.NewReader([]byte(`{"work_id":"w-pool"}`))))
			viewCodes[idx] = rec.Code
			var row storage.GalleryActivityRow
			if err := json.Unmarshal(rec.Body.Bytes(), &row); err == nil {
				viewCounts[idx] = row.ViewCount
			}
		}(i)
		go func(idx int) {
			defer wg.Done()
			<-start
			body := fmt.Sprintf(`{"artist_id":%q,"badge":"studio"}`, art.Value.ID)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pop/celebrations", strings.NewReader(body)))
			celCodes[idx] = rec.Code
			var res RecordCelebrationResult
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err == nil {
				celNewly[idx] = res.NewlyRecorded
				celTS[idx] = res.CelebratedAt
			}
		}(i)
		go func(idx int) {
			defer wg.Done()
			<-start
			body := fmt.Sprintf(`{"id":"wl-c-%02d","artist_id":%q,"work_title":"Wish %02d"}`, idx, art.Value.ID, idx)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/pop/wishlist", strings.NewReader(body)))
			wlCodes[idx] = rec.Code
		}(i)
	}
	close(start)
	wg.Wait()

	seenViews := make(map[int]bool, n)
	newlyCount := 0
	var firstTS string
	for i := 0; i < n; i++ {
		if viewCodes[i] != http.StatusOK {
			t.Fatalf("view[%d] status = %d, want 200", i, viewCodes[i])
		}
		if viewCounts[i] < 1 || viewCounts[i] > n || seenViews[viewCounts[i]] {
			t.Fatalf("invalid/duplicate view count at %d: %d (all=%v)", i, viewCounts[i], viewCounts)
		}
		seenViews[viewCounts[i]] = true

		if celCodes[i] != http.StatusOK {
			t.Fatalf("celebration[%d] status = %d, want 200", i, celCodes[i])
		}
		if celNewly[i] {
			newlyCount++
		}
		if firstTS == "" {
			firstTS = celTS[i]
		} else if celTS[i] != firstTS {
			t.Fatalf("celebration timestamp diverged: %q vs %q", celTS[i], firstTS)
		}

		if wlCodes[i] != http.StatusOK {
			t.Fatalf("wishlist[%d] status = %d, want 200", i, wlCodes[i])
		}
	}
	if newlyCount != 1 {
		t.Fatalf("newly_recorded count = %d, want 1", newlyCount)
	}

	act, err := storage.NewGalleryStore(readDB).GetWorkActivity(ctx, "w-pool")
	if err != nil || act.ViewCount != n {
		t.Fatalf("final view_count = (%+v, %v), want %d", act, err, n)
	}
	wl, err := storage.NewGalleryStore(readDB).ListAllWishlist(ctx)
	if err != nil || len(wl) != n {
		t.Fatalf("wishlist len = (%d, %v), want %d", len(wl), err, n)
	}
}
