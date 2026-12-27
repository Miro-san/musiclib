package storage

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rmFixture struct {
	path string
}

// seedReadModelDB creates a synthetic catalog via the embedded migration and
// inserts 3 items (2 physical on confirmed release r1, 1 digital on pending
// release r2).
func seedReadModelDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gallery-readmodel.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open synthetic db: %v", err)
	}
	stmts := []string{
		`INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('a1','歌手甲','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('a2','歌手乙','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('a3','歌手丙','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO releases (id, title, label, catalog_number, barcode, release_year, year_precision, country, format, status, created_at, updated_at)
		 VALUES ('r1','再想想','独立厂牌','CAT-001','690000000001',2020,'exact','CN','CD','confirmed','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO releases (id, title, release_year, year_precision, status, created_at, updated_at)
		 VALUES ('r2','待确认专辑',NULL,'unknown','pending_confirmation','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r1','a1',1,'main','歌手甲')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r1','a2',2,'featured','歌手乙')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r2','a1',1,'main','歌手甲')`,
		`INSERT INTO collection_items (id, release_id, kind, acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, created_at, updated_at)
		 VALUES ('ci_1','r1','physical','二手店','2026-12-01',12800,'CNY','VG+','箱子A','首版','2026-12-26T10:00:00Z','2026-12-26T10:00:00Z')`,
		`INSERT INTO collection_items (id, release_id, kind, created_at, updated_at)
		 VALUES ('ci_2','r2','digital','2026-12-26T11:00:00Z','2026-12-26T11:00:00Z')`,
		`INSERT INTO collection_items (id, release_id, kind, created_at, updated_at)
		 VALUES ('ci_3','r1','physical','2026-12-26T12:00:00Z','2026-12-26T12:00:00Z')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			_ = db.Close()
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close synthetic db: %v", err)
	}
	return path
}

func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatalf("stat %s: %v", e.Name(), err)
		}
		out[e.Name()] = info.Mode().String() + ":" + itoa(info.Size())
	}
	return out
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestReadModelListPaginationOrderAndFilter(t *testing.T) {
	ctx := context.Background()
	path := seedReadModelDB(t)
	rm, err := OpenReadModel(ctx, path)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	defer rm.Close()

	// All: created_at DESC → ci_3, ci_2, ci_1.
	rows, total, err := rm.ListCollectionItems(ctx, "", 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(rows))
	}
	if rows[0].CollectionItemID != "ci_3" || rows[1].CollectionItemID != "ci_2" || rows[2].CollectionItemID != "ci_1" {
		t.Fatalf("order = %s,%s,%s, want ci_3,ci_2,ci_1", rows[0].CollectionItemID, rows[1].CollectionItemID, rows[2].CollectionItemID)
	}
	if rows[2].ReleaseTitle != "再想想" || rows[2].ReleaseYear == nil || *rows[2].ReleaseYear != 2020 || rows[2].YearPrecision != "exact" || rows[2].ReleaseStatus != "confirmed" {
		t.Fatalf("unexpected release fields on ci_1: %+v", rows[2])
	}
	if rows[2].AcquisitionChannel == nil || *rows[2].AcquisitionChannel != "二手店" || rows[2].AcquiredOn == nil || *rows[2].AcquiredOn != "2026-12-01" {
		t.Fatalf("unexpected acquisition fields: %+v", rows[2])
	}
	if rows[1].ReleaseYear != nil || rows[1].ReleaseStatus != "pending_confirmation" {
		t.Fatalf("pending release fields: %+v", rows[1])
	}

	// Pagination page 2 size 2 → only ci_1.
	page2, total, err := rm.ListCollectionItems(ctx, "", 2, 2)
	if err != nil {
		t.Fatalf("list page2: %v", err)
	}
	if total != 3 || len(page2) != 1 || page2[0].CollectionItemID != "ci_1" {
		t.Fatalf("page2 total=%d rows=%+v", total, page2)
	}

	// Kind filter digital → ci_2 only.
	dig, total, err := rm.ListCollectionItems(ctx, "digital", 10, 0)
	if err != nil {
		t.Fatalf("list digital: %v", err)
	}
	if total != 1 || len(dig) != 1 || dig[0].CollectionItemID != "ci_2" {
		t.Fatalf("digital total=%d rows=%+v", total, dig)
	}

	// Empty page beyond end returns zero rows and the real total.
	empty, total, err := rm.ListCollectionItems(ctx, "", 10, 50)
	if err != nil {
		t.Fatalf("list offset: %v", err)
	}
	if total != 3 || len(empty) != 0 {
		t.Fatalf("offset beyond end total=%d rows=%d", total, len(empty))
	}
}

func TestReadModelArtistBatchAndDetail(t *testing.T) {
	ctx := context.Background()
	path := seedReadModelDB(t)
	rm, err := OpenReadModel(ctx, path)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	defer rm.Close()

	names, err := rm.ArtistNamesForReleases(ctx, []string{"r1", "r2", "r1"})
	if err != nil {
		t.Fatalf("artist names: %v", err)
	}
	if got := names["r1"]; len(got) != 2 || got[0] != "歌手甲" || got[1] != "歌手乙" {
		t.Fatalf("r1 artists = %v, want [歌手甲 歌手乙] ordered by position", got)
	}
	if got := names["r2"]; len(got) != 1 || got[0] != "歌手甲" {
		t.Fatalf("r2 artists = %v", got)
	}

	row, artists, found, err := rm.GetCollectionItem(ctx, "ci_1")
	if err != nil || !found {
		t.Fatalf("get ci_1 found=%v err=%v", found, err)
	}
	if row.Kind != "physical" || row.Notes == nil || *row.Notes != "首版" || row.ShelfLocation == nil || *row.ShelfLocation != "箱子A" {
		t.Fatalf("detail item fields: %+v", row)
	}
	if row.PriceCents == nil || *row.PriceCents != 12800 || row.Currency == nil || *row.Currency != "CNY" || row.Condition == nil || *row.Condition != "VG+" {
		t.Fatalf("detail price/condition: %+v", row)
	}
	if row.ReleaseLabel == nil || *row.ReleaseLabel != "独立厂牌" || row.CatalogNumber == nil || *row.CatalogNumber != "CAT-001" ||
		row.Barcode == nil || *row.Barcode != "690000000001" || row.Country == nil || *row.Country != "CN" || row.Format == nil || *row.Format != "CD" {
		t.Fatalf("detail release facts: %+v", row)
	}
	if len(artists) != 2 || artists[0] != "歌手甲" || artists[1] != "歌手乙" {
		t.Fatalf("detail artists = %v", artists)
	}

	if _, _, found, err := rm.GetCollectionItem(ctx, "ci_missing"); err != nil || found {
		t.Fatalf("missing item found=%v err=%v, want false/nil", found, err)
	}

	counts, err := rm.ReleaseKindCounts(ctx, "r1")
	if err != nil {
		t.Fatalf("release counts: %v", err)
	}
	if counts["physical"] != 2 || counts["digital"] != 0 {
		t.Fatalf("r1 counts = %v, want physical=2 digital=0", counts)
	}
}

func TestReadModelStatsSchemaVersionAndAuditAbsent(t *testing.T) {
	ctx := context.Background()
	path := seedReadModelDB(t)
	rm, err := OpenReadModel(ctx, path)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	defer rm.Close()

	st, err := rm.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if st.ItemsPhysical != 2 || st.ItemsDigital != 1 || st.ReleasesTotal != 2 || st.ReleasesPending != 1 || st.ArtistsTotal != 3 {
		t.Fatalf("stats = %+v", st)
	}

	want, err := ExpectedSchemaVersion()
	if err != nil {
		t.Fatalf("expected schema version: %v", err)
	}
	got, err := rm.SchemaVersion(ctx)
	if err != nil || got != want {
		t.Fatalf("schema version = %d (err %v), want %d", got, err, want)
	}

	// No audit rows (table absent on a 001-only catalog, or empty after 002)
	// → audit omitted, not an error.
	if a, ok, err := rm.LatestClaimAudit(ctx, "ci_1"); err != nil || ok {
		t.Fatalf("audit absent: ok=%v err=%v rows=%+v", ok, err, a)
	}
}

func TestReadModelLatestClaimAuditWhenPresent(t *testing.T) {
	ctx := context.Background()
	path := seedReadModelDB(t)
	db, err := sql.Open(sqliteDriverName, "file:"+path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	// 集成态（002 已并入）审计表已存在：每项仅一条（collection_item_id UNIQUE），
	// 直接写入合法 002 行；独立分支（001-only）下自建最小表并验证“取最新一条”。
	if rmAuditHasColumn(t, db, "claim_id") {
		if _, err := db.Exec(`INSERT INTO collection_claim_decisions
			(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent,
			 existing_count, claim_ordinal, release_resolution, edition_evidence_level, year_mismatch_overridden,
			 mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
			VALUES ('aud_new','ci_1','r1','claim_1','prop_1',?, 'physical','initial',
			 0,1,'existing_confirmed','local_evidence_consistent',1,
			 '本地年份与发行年份不一致','owner','2026-12-26T00:00:00Z',
			 '{"basis":"local"}',NULL,'2026-12-26T00:00:00Z')`, strings.Repeat("b", 64)); err != nil {
			db.Close()
			t.Fatalf("insert 002 audit row: %v", err)
		}
	} else {
		stmts := []string{
			`CREATE TABLE collection_claim_decisions (
				id TEXT PRIMARY KEY,
				collection_item_id TEXT NOT NULL,
				release_resolution TEXT NOT NULL,
				edition_evidence_level TEXT NOT NULL,
				decided_at TEXT NOT NULL,
				year_mismatch_overridden INTEGER NOT NULL DEFAULT 0
			)`,
			`INSERT INTO collection_claim_decisions (id, collection_item_id, release_resolution, edition_evidence_level, decided_at, year_mismatch_overridden)
			 VALUES ('aud_old','ci_1','existing_pending','human_selected_candidate','2026-12-25T00:00:00Z',0)`,
			`INSERT INTO collection_claim_decisions (id, collection_item_id, release_resolution, edition_evidence_level, decided_at, year_mismatch_overridden)
			 VALUES ('aud_new','ci_1','existing_confirmed','local_evidence_consistent','2026-12-26T00:00:00Z',1)`,
		}
		for _, q := range stmts {
			if _, err := db.Exec(q); err != nil {
				db.Close()
				t.Fatalf("exec %q: %v", q, err)
			}
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	rm, err := OpenReadModel(ctx, path)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	defer rm.Close()
	a, ok, err := rm.LatestClaimAudit(ctx, "ci_1")
	if err != nil || !ok {
		t.Fatalf("audit ok=%v err=%v", ok, err)
	}
	if a.ReleaseResolution != "existing_confirmed" || a.EditionEvidenceLevel != "local_evidence_consistent" ||
		a.DecidedAt != "2026-12-26T00:00:00Z" || !a.YearMismatchOverridden {
		t.Fatalf("audit = %+v, want newest row", a)
	}
	if _, ok, err := rm.LatestClaimAudit(ctx, "ci_2"); err != nil || ok {
		t.Fatalf("item without audit ok=%v err=%v, want false/nil", ok, err)
	}
}

// rmAuditHasColumn reports whether collection_claim_decisions exists and has
// the given column.
func rmAuditHasColumn(t *testing.T, db *sql.DB, col string) bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info('collection_claim_decisions')`)
	if err != nil {
		t.Fatalf("inspect claim audit table: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		if name == col {
			return true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate columns: %v", err)
	}
	return false
}

func TestReadModelZeroWriteAndMissingPath(t *testing.T) {
	ctx := context.Background()
	// Missing path is never created.
	missing := filepath.Join(t.TempDir(), "never-created.db")
	if _, err := OpenReadModel(ctx, missing); err == nil {
		t.Fatal("OpenReadModel on missing path unexpectedly succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("read-only open created a database file: err=%v", err)
	}

	path := seedReadModelDB(t)
	dir := filepath.Dir(path)
	beforeBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bytes: %v", err)
	}
	beforeDir := snapshotDir(t, dir)
	rm, err := OpenReadModel(ctx, path)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	// Exercise every read path.
	if _, _, err := rm.ListCollectionItems(ctx, "", 10, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := rm.GetCollectionItem(ctx, "ci_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.ArtistNamesForReleases(ctx, []string{"r1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.ReleaseKindCounts(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rm.LatestClaimAudit(ctx, "ci_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.Stats(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.SchemaVersion(ctx); err != nil {
		t.Fatal(err)
	}
	// Write attempts through the read-only handle must fail.
	if _, err := rm.db.ExecContext(ctx, `INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('x','x','x','x')`); err == nil {
		t.Fatal("write through read-only handle succeeded")
	}
	if err := rm.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bytes after: %v", err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("database bytes changed after read-only queries")
	}
	afterDir := snapshotDir(t, dir)
	if len(afterDir) != len(beforeDir) {
		t.Fatalf("database directory changed: before=%v after=%v", beforeDir, afterDir)
	}
	for k, v := range beforeDir {
		if afterDir[k] != v {
			t.Fatalf("directory entry %s changed: %s → %s", k, v, afterDir[k])
		}
	}
}
