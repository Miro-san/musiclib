package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/musiclib/internal/storage"
)

func seedGalleryDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gallery-app.db")
	db, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatalf("open synthetic db: %v", err)
	}
	stmts := []string{
		`INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('a1','歌手甲','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO artists (id, canonical_name, created_at, updated_at) VALUES ('a2','歌手乙','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO releases (id, title, label, catalog_number, release_year, year_precision, status, created_at, updated_at)
		 VALUES ('r1','再想想','独立厂牌','CAT-001',2020,'exact','confirmed','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO releases (id, title, release_year, year_precision, status, created_at, updated_at)
		 VALUES ('r2','待确认专辑',NULL,'unknown','pending_confirmation','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r1','a1',1,'main','歌手甲')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r1','a2',2,'featured','歌手乙')`,
		`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES ('r2','a1',1,'main','歌手甲')`,
		`INSERT INTO collection_items (id, release_id, kind, notes, shelf_location, price_cents, currency, condition, created_at, updated_at)
		 VALUES ('ci_1','r1','physical','首版','箱子A',12800,'CNY','VG+','2026-12-26T10:00:00Z','2026-12-26T10:00:00Z')`,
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

func newGalleryServiceForTest(t *testing.T, dbPath string) *GalleryService {
	t.Helper()
	rm, err := storage.OpenReadModel(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	t.Cleanup(func() { _ = rm.Close() })
	return NewGalleryService(rm)
}

func TestGalleryListMappingPaginationAndCounts(t *testing.T) {
	ctx := context.Background()
	dbPath := seedGalleryDB(t)
	svc := newGalleryServiceForTest(t, dbPath)

	res, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Items) != 3 || res.Page.TotalItems != 3 || res.Page.TotalPages != 1 || res.Page.Number != 1 || res.Page.Size != 20 {
		t.Fatalf("page = %+v len=%d", res.Page, len(res.Items))
	}
	if res.Counts.Physical != 2 || res.Counts.Digital != 1 || res.Counts.Total != 3 {
		t.Fatalf("counts = %+v", res.Counts)
	}
	first := res.Items[0]
	if first.CollectionItemID != "ci_3" || first.Kind != "physical" || first.Release.ID != "r1" || first.Release.Title != "再想想" {
		t.Fatalf("first item = %+v", first)
	}
	if first.Release.Status != "confirmed" || first.Release.YearPrecision != "exact" || first.Release.ReleaseYear == nil || *first.Release.ReleaseYear != 2020 {
		t.Fatalf("first release = %+v", first.Release)
	}
	if len(first.Release.ArtistCreditedNames) != 2 || first.Release.ArtistCreditedNames[0] != "歌手甲" {
		t.Fatalf("artists = %v", first.Release.ArtistCreditedNames)
	}
	if !first.Cover.Placeholder {
		t.Fatal("cover placeholder must be true")
	}
	pending := res.Items[1]
	if pending.CollectionItemID != "ci_2" || pending.Kind != "digital" || pending.Release.Status != "pending_confirmation" {
		t.Fatalf("pending item = %+v", pending)
	}
	if pending.Release.ReleaseYear != nil {
		t.Fatalf("pending release_year = %v, want nil", *pending.Release.ReleaseYear)
	}

	// Page 2 of size 2: one item, totals still global.
	p2, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "", Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(p2.Items) != 1 || p2.Items[0].CollectionItemID != "ci_1" || p2.Page.TotalItems != 3 || p2.Page.TotalPages != 2 {
		t.Fatalf("page2 = %+v items=%+v", p2.Page, p2.Items)
	}
	if p2.Counts.Physical != 2 || p2.Counts.Digital != 1 || p2.Counts.Total != 3 {
		t.Fatalf("page2 counts = %+v", p2.Counts)
	}
	// Beyond-end page: empty slice (never nil), real totals.
	p9, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "", Page: 9, PageSize: 20})
	if err != nil {
		t.Fatalf("page9: %v", err)
	}
	if p9.Items == nil || len(p9.Items) != 0 || p9.Page.TotalItems != 3 {
		t.Fatalf("beyond-end page = %+v items nil=%v", p9.Page, p9.Items == nil)
	}
}

func TestGalleryKindFilterAndValidation(t *testing.T) {
	ctx := context.Background()
	svc := newGalleryServiceForTest(t, seedGalleryDB(t))

	dig, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "digital", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("digital: %v", err)
	}
	if len(dig.Items) != 1 || dig.Items[0].CollectionItemID != "ci_2" || dig.Page.TotalItems != 1 {
		t.Fatalf("digital = %+v", dig)
	}
	if dig.Counts.Total != 3 {
		t.Fatalf("counts must stay global: %+v", dig.Counts)
	}

	bad := []ListCollectionParams{
		{Kind: "vinyl", Page: 1, PageSize: 20},
		{Kind: "", Page: 0, PageSize: 20},
		{Kind: "", Page: -1, PageSize: 20},
		{Kind: "", Page: 1, PageSize: 0},
		{Kind: "", Page: 1, PageSize: 101},
	}
	for _, p := range bad {
		if _, err := svc.ListCollection(ctx, p); !errors.Is(err, ErrGalleryInvalidArgument) {
			t.Errorf("ListCollection(%+v) err = %v, want ErrGalleryInvalidArgument", p, err)
		}
	}
	if _, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "", Page: 1, PageSize: 100}); err != nil {
		t.Fatalf("page_size=100 should be allowed: %v", err)
	}
}

func TestGalleryDetailNotFoundAndIDValidation(t *testing.T) {
	ctx := context.Background()
	dbPath := seedGalleryDB(t)
	svc := newGalleryServiceForTest(t, dbPath)

	d, err := svc.GetItem(ctx, "ci_1")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d.CollectionItemID != "ci_1" || d.Kind != "physical" || d.Notes == nil || *d.Notes != "首版" ||
		d.ShelfLocation == nil || *d.ShelfLocation != "箱子A" || d.PriceCents == nil || *d.PriceCents != 12800 {
		t.Fatalf("detail fields = %+v", d)
	}
	if d.Release.ID != "r1" || d.Release.Label == nil || *d.Release.Label != "独立厂牌" || d.Release.CatalogNumber == nil || *d.Release.CatalogNumber != "CAT-001" {
		t.Fatalf("detail release = %+v", d.Release)
	}
	if len(d.Release.ArtistCreditedNames) != 2 {
		t.Fatalf("detail artists = %v", d.Release.ArtistCreditedNames)
	}
	if d.ReleaseCounts.Physical != 2 || d.ReleaseCounts.Digital != 0 {
		t.Fatalf("release counts = %+v", d.ReleaseCounts)
	}
	if d.AuditSummary != nil {
		t.Fatalf("audit summary should be omitted on 001-only catalog: %+v", d.AuditSummary)
	}
	if !d.Cover.Placeholder {
		t.Fatal("detail cover placeholder must be true")
	}

	// Pending item detail: status shown read-only.
	dp, err := svc.GetItem(ctx, "ci_2")
	if err != nil {
		t.Fatalf("pending detail: %v", err)
	}
	if dp.Release.Status != "pending_confirmation" {
		t.Fatalf("pending status = %q", dp.Release.Status)
	}

	if _, err := svc.GetItem(ctx, "ci_missing"); !errors.Is(err, ErrGalleryNotFound) {
		t.Fatalf("missing err = %v, want ErrGalleryNotFound", err)
	}
	for _, id := range []string{"", "a/b", "../x", "a b", "a.b", strings.Repeat("a", 65), "-abc"} {
		if _, err := svc.GetItem(ctx, id); !errors.Is(err, ErrGalleryInvalidArgument) {
			t.Errorf("GetItem(%q) err = %v, want ErrGalleryInvalidArgument", id, err)
		}
	}
}

func TestGalleryStatsHealthAndZeroWrite(t *testing.T) {
	ctx := context.Background()
	dbPath := seedGalleryDB(t)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read bytes: %v", err)
	}
	svc := newGalleryServiceForTest(t, dbPath)

	st, err := svc.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if st.Items.Physical != 2 || st.Items.Digital != 1 || st.Items.Total != 3 ||
		st.Releases.Total != 2 || st.Releases.PendingConfirmation != 1 || st.Artists.Total != 2 {
		t.Fatalf("stats = %+v", st)
	}
	h, err := svc.Health(ctx)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	want, _ := storage.ExpectedSchemaVersion()
	if h.Status != "ok" || !h.ReadOnly || h.SchemaVersion != want {
		t.Fatalf("health = %+v, want schema %d", h, want)
	}
	// Exercise list/detail/stats/health, then re-check DB bytes: zero writes
	// and the pending release status is untouched.
	if _, err := svc.ListCollection(ctx, ListCollectionParams{Kind: "", Page: 1, PageSize: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetItem(ctx, "ci_2"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read bytes after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("gallery read paths modified the database")
	}
}

func TestGalleryAuditSummaryMappingWhenPresent(t *testing.T) {
	ctx := context.Background()
	dbPath := seedGalleryDB(t)
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	// 集成态（R-003b 002 已并入）下审计表已由迁移创建且含 claim_id 列；
	// 独立分支（001-only）下需自行建一张最小审计表模拟“表已存在”。
	if galleryAuditHasColumn(t, db, "claim_id") {
		if _, err := db.Exec(`INSERT INTO collection_claim_decisions
			(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent,
			 existing_count, claim_ordinal, release_resolution, edition_evidence_level, year_mismatch_overridden,
			 mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
			VALUES ('aud_1','ci_1','r1','claim_1','prop_1',?, 'physical','initial',
			 0,1,'existing_confirmed','local_evidence_consistent',1,
			 '本地年份与发行年份不一致','owner','2026-12-26T00:00:00Z',
			 '{"secret":"do-not-leak"}',NULL,'2026-12-26T00:00:00Z')`, strings.Repeat("a", 64)); err != nil {
			db.Close()
			t.Fatalf("insert 002 audit row: %v", err)
		}
	} else {
		for _, q := range []string{
			`CREATE TABLE collection_claim_decisions (
				id TEXT PRIMARY KEY,
				collection_item_id TEXT NOT NULL,
				release_resolution TEXT NOT NULL,
				edition_evidence_level TEXT NOT NULL,
				decided_at TEXT NOT NULL,
				year_mismatch_overridden INTEGER NOT NULL DEFAULT 0,
				evidence_json TEXT NOT NULL DEFAULT '{}'
			)`,
			`INSERT INTO collection_claim_decisions (id, collection_item_id, release_resolution, edition_evidence_level, decided_at, year_mismatch_overridden, evidence_json)
			 VALUES ('aud_1','ci_1','existing_confirmed','local_evidence_consistent','2026-12-26T00:00:00Z',1,'{"secret":"do-not-leak"}')`,
		} {
			if _, err := db.Exec(q); err != nil {
				db.Close()
				t.Fatalf("exec %q: %v", q, err)
			}
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	svc := newGalleryServiceForTest(t, dbPath)
	d, err := svc.GetItem(ctx, "ci_1")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d.AuditSummary == nil {
		t.Fatal("audit summary missing when audit table exists")
	}
	if d.AuditSummary.ReleaseResolution != "existing_confirmed" || d.AuditSummary.EditionEvidenceLevel != "local_evidence_consistent" ||
		d.AuditSummary.DecidedAt != "2026-12-26T00:00:00Z" || !d.AuditSummary.YearMismatchOverridden {
		t.Fatalf("audit summary = %+v", d.AuditSummary)
	}
	// 明细传输对象不得带出 evidence_json 原文。
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	if strings.Contains(string(raw), "do-not-leak") || strings.Contains(string(raw), "evidence_json") {
		t.Fatalf("detail leaks evidence_json: %s", raw)
	}
}

// galleryAuditHasColumn reports whether collection_claim_decisions exists and
// has the given column.
func galleryAuditHasColumn(t *testing.T, db *sql.DB, col string) bool {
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
