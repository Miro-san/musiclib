package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/musiclib/internal/app"
	"example.com/musiclib/internal/storage"
)

const testListen = "127.0.0.1:8787"

func seedHTTPTestDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gallery-http.db")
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

func newTestHandler(t *testing.T, dbPath, webDir string) http.Handler {
	t.Helper()
	rm, err := storage.OpenReadModel(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open readmodel: %v", err)
	}
	t.Cleanup(func() { _ = rm.Close() })
	h, err := NewServer(Config{
		ListenAddr: testListen,
		WebDir:     webDir,
		Gallery:    app.NewGalleryService(rm),
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return h
}

func doReq(h http.Handler, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+testListen+target, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) (code, message string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code, body.Error.Message
}

func TestValidateListenAddrLoopbackOnly(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8787", "127.0.0.1:0", "[::1]:8787", "localhost:8787"} {
		if _, err := validateListenAddr(ok); err != nil {
			t.Errorf("validateListenAddr(%q) = %v, want ok", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8787", ":8787", "192.168.1.5:8787", "[::]:8787", "127.0.0.1", "127.0.0.1:abc", "127.0.0.1:70000", "example.com:8787"} {
		if _, err := validateListenAddr(bad); err == nil {
			t.Errorf("validateListenAddr(%q) succeeded, want error (loopback only)", bad)
		}
	}
}

func TestAPIHealthStatsAndListContract(t *testing.T) {
	h := newTestHandler(t, seedHTTPTestDB(t), "")

	rec := doReq(h, "GET", "/api/v1/health")
	if rec.Code != 200 {
		t.Fatalf("health status = %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("health content-type = %q", ct)
	}
	var health map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	wantSchema, _ := storage.ExpectedSchemaVersion()
	if health["status"] != "ok" || health["read_only"] != true || int(health["schema_version"].(float64)) != wantSchema {
		t.Fatalf("health = %v, want status ok/read_only true/schema %d", health, wantSchema)
	}

	rec = doReq(h, "GET", "/api/v1/stats")
	if rec.Code != 200 {
		t.Fatalf("stats status = %d", rec.Code)
	}
	var stats struct {
		Items    struct{ Physical, Digital, Total int } `json:"items"`
		Releases struct {
			Total               int `json:"total"`
			PendingConfirmation int `json:"pending_confirmation"`
		} `json:"releases"`
		Artists struct{ Total int } `json:"artists"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Items.Physical != 2 || stats.Items.Digital != 1 || stats.Items.Total != 3 ||
		stats.Releases.Total != 2 || stats.Releases.PendingConfirmation != 1 || stats.Artists.Total != 2 {
		t.Fatalf("stats = %+v", stats)
	}

	rec = doReq(h, "GET", "/api/v1/collection")
	if rec.Code != 200 {
		t.Fatalf("collection status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	items, ok := list["items"].([]any)
	if !ok || len(items) != 3 {
		t.Fatalf("items = %v (want 3)", list["items"])
	}
	first := items[0].(map[string]any)
	if first["collection_item_id"] != "ci_3" || first["kind"] != "physical" {
		t.Fatalf("first item = %v (expected created_at DESC: ci_3)", first)
	}
	for _, forbidden := range []string{"notes", "shelf_location", "evidence_json", "price_cents"} {
		if _, exists := first[forbidden]; exists {
			t.Errorf("list item must not include %q", forbidden)
		}
	}
	rel := first["release"].(map[string]any)
	for _, key := range []string{"id", "title", "release_year", "year_precision", "status", "artist_credited_names"} {
		if _, ok := rel[key]; !ok {
			t.Errorf("release missing key %q: %v", key, rel)
		}
	}
	names := rel["artist_credited_names"].([]any)
	if len(names) != 2 || names[0] != "歌手甲" {
		t.Fatalf("artist_credited_names = %v", names)
	}
	cover := first["cover"].(map[string]any)
	if cover["placeholder"] != true {
		t.Fatalf("cover = %v", cover)
	}
	page := list["page"].(map[string]any)
	if int(page["number"].(float64)) != 1 || int(page["size"].(float64)) != 20 ||
		int(page["total_items"].(float64)) != 3 || int(page["total_pages"].(float64)) != 1 {
		t.Fatalf("page = %v", page)
	}
	counts := list["counts"].(map[string]any)
	if int(counts["physical"].(float64)) != 2 || int(counts["digital"].(float64)) != 1 || int(counts["total"].(float64)) != 3 {
		t.Fatalf("counts = %v", counts)
	}

	// Second item is the pending digital release; status shown read-only.
	pending := items[1].(map[string]any)
	if pending["collection_item_id"] != "ci_2" || pending["kind"] != "digital" {
		t.Fatalf("pending item = %v", pending)
	}
	if pending["release"].(map[string]any)["status"] != "pending_confirmation" {
		t.Fatalf("pending release status = %v", pending["release"])
	}
	if pending["release"].(map[string]any)["release_year"] != nil {
		t.Fatalf("pending release_year = %v, want null", pending["release"].(map[string]any)["release_year"])
	}
}

func TestAPIListParamsAndErrors(t *testing.T) {
	h := newTestHandler(t, seedHTTPTestDB(t), "")

	rec := doReq(h, "GET", "/api/v1/collection?kind=digital")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ci_2"`) {
		t.Fatalf("digital filter status=%d body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 1 {
		t.Fatalf("digital items = %d, want 1", len(list.Items))
	}

	// page/page_size valid edge.
	rec = doReq(h, "GET", "/api/v1/collection?page=2&page_size=2")
	if rec.Code != 200 {
		t.Fatalf("page2 size2 status=%d body=%s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0]["collection_item_id"] != "ci_1" {
		t.Fatalf("page2 items = %v", list.Items)
	}

	badQueries := []string{
		"/api/v1/collection?kind=vinyl",
		"/api/v1/collection?page=0",
		"/api/v1/collection?page=-1",
		"/api/v1/collection?page=abc",
		"/api/v1/collection?page_size=0",
		"/api/v1/collection?page_size=101",
		"/api/v1/collection?page_size=abc",
	}
	for _, target := range badQueries {
		rec := doReq(h, "GET", target)
		if rec.Code != 400 {
			t.Errorf("%s status = %d, want 400 (body %s)", target, rec.Code, rec.Body.String())
			continue
		}
		if code, _ := decodeError(t, rec); code != "INVALID_ARGUMENT" {
			t.Errorf("%s error code = %q, want INVALID_ARGUMENT", target, code)
		}
	}
	if rec := doReq(h, "GET", "/api/v1/collection?page=1&page_size=100"); rec.Code != 200 {
		t.Fatalf("page_size=100 status = %d", rec.Code)
	}
}

func TestAPIDetailContractAndErrors(t *testing.T) {
	h := newTestHandler(t, seedHTTPTestDB(t), "")

	rec := doReq(h, "GET", "/api/v1/collection/ci_1")
	if rec.Code != 200 {
		t.Fatalf("detail status = %d body=%s", rec.Code, rec.Body.String())
	}
	var d map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if d["collection_item_id"] != "ci_1" || d["kind"] != "physical" || d["notes"] != "首版" || d["shelf_location"] != "箱子A" ||
		int(d["price_cents"].(float64)) != 12800 || d["currency"] != "CNY" || d["condition"] != "VG+" {
		t.Fatalf("detail = %v", d)
	}
	rel := d["release"].(map[string]any)
	for _, key := range []string{"id", "title", "release_year", "year_precision", "status", "label", "catalog_number", "barcode", "country", "format", "artist_credited_names"} {
		if _, ok := rel[key]; !ok {
			t.Errorf("detail release missing key %q", key)
		}
	}
	if rel["label"] != "独立厂牌" || rel["catalog_number"] != "CAT-001" {
		t.Fatalf("detail release facts = %v", rel)
	}
	if rc := d["release_counts"].(map[string]any); int(rc["physical"].(float64)) != 2 || int(rc["digital"].(float64)) != 0 {
		t.Fatalf("release_counts = %v", rc)
	}
	if _, hasAudit := d["audit_summary"]; hasAudit {
		t.Fatalf("audit_summary must be omitted when audit table is absent: %v", d["audit_summary"])
	}
	if d["cover"].(map[string]any)["placeholder"] != true {
		t.Fatalf("detail cover = %v", d["cover"])
	}

	// Not found.
	rec = doReq(h, "GET", "/api/v1/collection/ci_missing")
	if rec.Code != 404 {
		t.Fatalf("missing status = %d", rec.Code)
	}
	if code, _ := decodeError(t, rec); code != "NOT_FOUND" {
		t.Fatalf("missing error code = %q", code)
	}
	// Invalid id charset → 400 INVALID_ARGUMENT.
	rec = doReq(h, "GET", "/api/v1/collection/bad.id")
	if rec.Code != 400 {
		t.Fatalf("bad id status = %d body=%s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeError(t, rec); code != "INVALID_ARGUMENT" {
		t.Fatalf("bad id error code = %q", code)
	}
	// Extra path segments / unknown API route → 404 NOT_FOUND JSON.
	for _, target := range []string{"/api/v1/collection/ci_1/extra", "/api/v1/unknown", "/api/v1"} {
		rec := doReq(h, "GET", target)
		if rec.Code != 404 {
			t.Errorf("%s status = %d, want 404", target, rec.Code)
		}
		if code, _ := decodeError(t, rec); code != "NOT_FOUND" {
			t.Errorf("%s error code = %q, want NOT_FOUND", target, code)
		}
	}
}

// TestAPIDegradesGracefullyOn001OnlyCatalog pins the agreed degradation
// behavior for a catalog created before R-003b migration 002: the read model
// and HTTP API stay 200 and omit audit_summary (the audit table is absent),
// counts/pending badge still work, nothing is written, and `serve` refuses
// the older schema instead of implicitly migrating it (exit 5, bytes intact).
func TestAPIDegradesGracefullyOn001OnlyCatalog(t *testing.T) {
	ctx := context.Background()
	dbPath := seedHTTPTestDB(t)
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	for _, q := range []string{
		`DROP TABLE IF EXISTS collection_claim_decisions`,
		`DELETE FROM schema_migrations WHERE version > 1`,
	} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			t.Fatalf("downgrade to 001-only (%s): %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	h := newTestHandler(t, dbPath, "")
	beforeDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read bytes before: %v", err)
	}
	beforeDir := snapshotGalleryDir(t, filepath.Dir(dbPath))

	rec := doReq(h, "GET", "/api/v1/collection/ci_1")
	if rec.Code != 200 {
		t.Fatalf("001-only detail status = %d body=%s", rec.Code, rec.Body.String())
	}
	var d map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if _, hasAudit := d["audit_summary"]; hasAudit {
		t.Fatalf("001-only detail must omit audit_summary: %v", d["audit_summary"])
	}
	if d["release"].(map[string]any)["status"] != "confirmed" || d["collection_item_id"] != "ci_1" {
		t.Fatalf("001-only detail = %v", d)
	}
	if rc := d["release_counts"].(map[string]any); int(rc["physical"].(float64)) != 2 || int(rc["digital"].(float64)) != 0 {
		t.Fatalf("001-only release_counts = %v", rc)
	}

	rec = doReq(h, "GET", "/api/v1/collection/ci_2")
	var pending map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &pending) != nil {
		t.Fatalf("001-only pending detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	if pending["release"].(map[string]any)["status"] != "pending_confirmation" {
		t.Fatalf("pending badge source status = %v", pending["release"])
	}

	rec = doReq(h, "GET", "/api/v1/collection?page=1&page_size=20")
	if rec.Code != 200 {
		t.Fatalf("001-only list status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Counts struct {
			Physical int `json:"physical"`
			Digital  int `json:"digital"`
			Total    int `json:"total"`
		} `json:"counts"`
		Page struct {
			TotalItems int `json:"total_items"`
		} `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Counts.Physical != 2 || list.Counts.Digital != 1 || list.Counts.Total != 3 || list.Page.TotalItems != 3 {
		t.Fatalf("001-only list counts = %+v page=%+v", list.Counts, list.Page)
	}

	rec = doReq(h, "GET", "/api/v1/health")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"schema_version":1`) {
		t.Fatalf("001-only health status=%d body=%s", rec.Code, rec.Body.String())
	}

	afterDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read bytes after: %v", err)
	}
	if string(beforeDB) != string(afterDB) {
		t.Fatal("001-only browsing modified the database")
	}
	if got := snapshotGalleryDir(t, filepath.Dir(dbPath)); !equalStringMap(beforeDir, got) {
		t.Fatalf("001-only browsing changed catalog dir: before=%v after=%v", beforeDir, got)
	}

	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		t.Fatalf("expected schema version: %v", err)
	}
	if want > 1 {
		// Integrated build: serve refuses the older schema, never migrates it.
		var o, e strings.Builder
		code := RunContext(ctx, []string{"--db", dbPath, "--listen", "127.0.0.1:0"}, &o, &e)
		if code != app.ExitRuntime {
			t.Fatalf("serve on 001-only db exit = %d, want %d (stderr=%s)", code, app.ExitRuntime, e.String())
		}
		if !strings.Contains(e.String(), "不会隐式迁移") {
			t.Fatalf("serve 001-only stderr = %q, want fail-closed message", e.String())
		}
		again, _ := os.ReadFile(dbPath)
		if string(beforeDB) != string(again) {
			t.Fatal("serve attempt on 001-only catalog modified the database")
		}
	}
}

func snapshotGalleryDir(t *testing.T, dir string) map[string]string {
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
		out[e.Name()] = fmt.Sprintf("%s:%d", info.Mode(), info.Size())
	}
	return out
}

func equalStringMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestMethodsHostOriginAndSecurityHeaders(t *testing.T) {
	h := newTestHandler(t, seedHTTPTestDB(t), "")

	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		rec := doReq(h, method, "/api/v1/collection")
		if rec.Code != 405 {
			t.Errorf("%s status = %d, want 405", method, rec.Code)
			continue
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("%s Allow = %q, want GET, HEAD", method, got)
		}
		if code, _ := decodeError(t, rec); code != "METHOD_NOT_ALLOWED" {
			t.Errorf("%s error code = %q", method, code)
		}
	}

	// Wrong Host header (DNS rebinding defense).
	for _, host := range []string{"evil.example:8787", "127.0.0.1:9999", "127.0.0.1", "192.168.1.2:8787"} {
		req := httptest.NewRequest("GET", "http://"+testListen+"/api/v1/health", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 400 {
			t.Errorf("Host %q status = %d, want 400", host, rec.Code)
		}
	}
	// Accepted loopback Host aliases.
	for _, host := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8787/api/v1/health", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("Host %q status = %d, want 200 (body %s)", host, rec.Code, rec.Body.String())
		}
	}
	// Cross-site Origin rejected (no CORS).
	req := httptest.NewRequest("GET", "http://"+testListen+"/api/v1/health", nil)
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("Origin request status = %d, want 400", rec.Code)
	}
	if code, _ := decodeError(t, rec); code != "INVALID_ORIGIN" {
		t.Fatalf("origin error code = %q", code)
	}
	// Same-origin Origin is allowed (module scripts are fetched in CORS mode
	// and carry Origin; this is what the built SPA does on every asset load).
	req = httptest.NewRequest("GET", "http://"+testListen+"/api/v1/health", nil)
	req.Header.Set("Origin", "http://"+testListen)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("same-origin request status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("same-origin response must not enable CORS headers")
	}
	// Same-origin Origin applies to static assets too (module script fetch).
	webParent := t.TempDir()
	webDist := filepath.Join(webParent, "dist")
	if err := os.MkdirAll(webDist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDist, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs := newTestHandler(t, seedHTTPTestDB(t), webDist)
	req = httptest.NewRequest("GET", "http://"+testListen+"/assets/app.js", nil)
	req.Header.Set("Origin", "http://"+testListen)
	rec = httptest.NewRecorder()
	hs.ServeHTTP(rec, req)
	if rec.Code == 400 {
		t.Fatalf("same-origin asset fetch was rejected with 400: %s", rec.Body.String())
	}

	// Security headers on success and error responses.
	for _, rec := range []*httptest.ResponseRecorder{doReq(h, "GET", "/api/v1/health"), doReq(h, "GET", "/api/v1/nope"), doReq(h, "POST", "/api/v1/health")} {
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("CSP %q missing %q", csp, want)
			}
		}
		if strings.Contains(csp, "http://") || strings.Contains(csp, "https://") {
			t.Errorf("CSP must not reference external resources: %q", csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Referrer-Policy") != "no-referrer" ||
			rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("missing security headers on status %d: %v", rec.Code, rec.Header())
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("CORS headers must not be sent")
		}
	}

	// HEAD works.
	if rec := doReq(h, "HEAD", "/api/v1/health"); rec.Code != 200 {
		t.Fatalf("HEAD status = %d", rec.Code)
	}
}

func TestStaticServingAndPathSafety(t *testing.T) {
	// API-only mode: root gives a short hint, SPA route is 404 JSON.
	h := newTestHandler(t, seedHTTPTestDB(t), "")
	rec := doReq(h, "GET", "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "MusicLib Gallery API 运行中") {
		t.Fatalf("hint status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, "GET", "/items/ci_1"); rec.Code != 404 {
		t.Fatalf("no-webdir SPA route status = %d, want 404", rec.Code)
	}

	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte("TOP-SECRET-OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(parent, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html><body>MusicLib SPA shell</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("console.log('musiclib')"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs := newTestHandler(t, seedHTTPTestDB(t), dist)

	if rec := doReq(hs, "GET", "/"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "MusicLib SPA shell") {
		t.Fatalf("index status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := doReq(hs, "GET", "/").Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("index content-type = %q", ct)
	}
	// Client-side route falls back to index.html.
	if rec := doReq(hs, "GET", "/items/ci_1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "MusicLib SPA shell") {
		t.Fatalf("SPA fallback status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Existing asset served.
	if rec := doReq(hs, "GET", "/assets/app.js"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Missing asset with extension → 404 (not HTML fallback).
	if rec := doReq(hs, "GET", "/assets/missing.js"); rec.Code != 404 {
		t.Fatalf("missing asset status = %d, want 404", rec.Code)
	}
	// Traversal attempts never reach files outside webDir.
	for _, target := range []string{"/../secret.txt", "/..%2fsecret.txt", "/assets/../../secret.txt"} {
		rec := doReq(hs, "GET", target)
		if strings.Contains(rec.Body.String(), "TOP-SECRET-OUTSIDE") {
			t.Fatalf("path traversal %q leaked a file outside webDir", target)
		}
	}
}

func TestGalleryZeroWriteAcrossAllRoutes(t *testing.T) {
	dbPath := seedHTTPTestDB(t)
	dir := filepath.Dir(dbPath)
	beforeBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeEntries := listDir(t, dir)
	h := newTestHandler(t, dbPath, "")
	for _, target := range []string{
		"/api/v1/health", "/api/v1/stats", "/api/v1/collection", "/api/v1/collection?kind=physical",
		"/api/v1/collection?kind=digital", "/api/v1/collection/ci_1", "/api/v1/collection/ci_2",
		"/api/v1/collection/ci_missing", "/api/v1/collection/bad.id", "/", "/items/ci_1",
	} {
		_ = doReq(h, "GET", target)
	}
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		_ = doReq(h, m, "/api/v1/collection")
	}
	afterBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeBytes) != string(afterBytes) {
		t.Fatal("database bytes changed after gallery HTTP requests")
	}
	if afterEntries := listDir(t, dir); afterEntries != beforeEntries {
		t.Fatalf("database directory changed: before=%q after=%q", beforeEntries, afterEntries)
	}
}

func listDir(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s:%d;", e.Name(), info.Size())
	}
	return b.String()
}

func TestServeRunCLIErrors(t *testing.T) {
	ctx := context.Background()

	var out, errBuf strings.Builder
	if code := RunContext(ctx, []string{"-h"}, &out, &errBuf); code != 0 {
		t.Fatalf("-h exit = %d, want 0", code)
	}
	if !strings.Contains(errBuf.String(), "usage: musiclib serve") {
		t.Fatalf("-h stderr = %q, want usage", errBuf.String())
	}

	cases := []struct {
		name     string
		args     []string
		wantExit int
		wantErr  string
	}{
		{"missing --db", []string{"--listen", "127.0.0.1:8787"}, app.ExitUsage, "需要 --db"},
		{"non-loopback listen", []string{"--db", "x.db", "--listen", "0.0.0.0:8787"}, app.ExitUsage, "只允许监听回环地址"},
		{"unknown flag", []string{"--bogus"}, app.ExitUsage, "usage: musiclib serve"},
		{"extra positional", []string{"--db", "x.db", "extra"}, app.ExitUsage, "未识别的多余参数"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var o, e strings.Builder
			code := RunContext(ctx, tc.args, &o, &e)
			if code != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stderr=%s)", code, tc.wantExit, e.String())
			}
			if !strings.Contains(e.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", e.String(), tc.wantErr)
			}
		})
	}

	// Missing database file → exit 5, never created.
	missing := filepath.Join(t.TempDir(), "missing.db")
	var o, e strings.Builder
	if code := RunContext(ctx, []string{"--db", missing}, &o, &e); code != app.ExitRuntime {
		t.Fatalf("missing db exit = %d, want %d (stderr=%s)", code, app.ExitRuntime, e.String())
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("serve created a missing database: err=%v", err)
	}

	// Missing web-dir → startup failure exit 5.
	dbPath := seedHTTPTestDB(t)
	o.Reset()
	e.Reset()
	if code := RunContext(ctx, []string{"--db", dbPath, "--listen", "127.0.0.1:0", "--web-dir", filepath.Join(t.TempDir(), "nope")}, &o, &e); code != app.ExitRuntime {
		t.Fatalf("missing web-dir exit = %d, want %d (stderr=%s)", code, app.ExitRuntime, e.String())
	}

	// Schema version mismatch fails closed without migrating or writing.
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen for downgrade: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations`); err != nil {
		t.Fatalf("downgrade schema_migrations: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	before, _ := os.ReadFile(dbPath)
	o.Reset()
	e.Reset()
	if code := RunContext(ctx, []string{"--db", dbPath, "--listen", "127.0.0.1:0"}, &o, &e); code != app.ExitRuntime {
		t.Fatalf("schema mismatch exit = %d, want %d (stderr=%s)", code, app.ExitRuntime, e.String())
	}
	if !strings.Contains(e.String(), "不会隐式迁移") {
		t.Fatalf("schema mismatch stderr = %q, want fail-closed message", e.String())
	}
	after, _ := os.ReadFile(dbPath)
	if string(before) != string(after) {
		t.Fatal("schema mismatch run modified the database")
	}
}

type syncBuf struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestServeIntegrationLoopbackAndGracefulShutdown(t *testing.T) {
	dbPath := seedHTTPTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, errBuf syncBuf
	exitCh := make(chan int, 1)
	go func() {
		exitCh <- RunContext(ctx, []string{"--db", dbPath, "--listen", "127.0.0.1:0"}, &out, &errBuf)
	}()

	var baseURL string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s := out.String()
		if i := strings.Index(s, "http://"); i >= 0 {
			rest := s[i+len("http://"):]
			if j := strings.Index(rest, "（"); j > 0 {
				baseURL = "http://" + strings.TrimSpace(rest[:j])
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if baseURL == "" {
		t.Fatalf("server did not report a listen URL; stdout=%q stderr=%q", out.String(), errBuf.String())
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(baseURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"read_only":true`) {
		t.Fatalf("health status=%d body=%s", resp.StatusCode, body)
	}
	resp, err = client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	hint, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(hint), "MusicLib Gallery") {
		t.Fatalf("root status=%d body=%s", resp.StatusCode, hint)
	}

	cancel()
	select {
	case code := <-exitCh:
		if code != app.ExitOK {
			t.Fatalf("server exit = %d, want 0 (stderr=%s)", code, errBuf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("server did not shut down after context cancel")
	}
}
