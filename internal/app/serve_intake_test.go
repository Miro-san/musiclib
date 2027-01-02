package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/storage"
)

func TestServeIntakeDisabledReturns403EvenWithGalleryState(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "serve-gate.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	qo, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	t.Cleanup(func() { _ = qo.Close() })

	for _, tc := range []struct {
		name            string
		galleryWritable bool
	}{
		{"default read-only", false},
		{"gallery-state only", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewReadOnlyAPIHandler(NewLedgerService(qo), NewAssetService(qo), ServeOptions{
				AppVersion:      "test",
				GalleryWritable: tc.galleryWritable,
				GalleryWriteDB:  db,
				IntakeEnabled:   false,
			})
			for _, ep := range []struct {
				method string
				path   string
				body   string
			}{
				{http.MethodPost, "/api/v1/intake/preview", `{"artist":"Lamp","title":"恋人へ"}`},
				{http.MethodPost, "/api/v1/intake/commit", `{"idempotency_key":"k1","artist":"Lamp","title":"恋人へ"}`},
				{http.MethodGet, "/api/v1/intake/search?artist=Lamp&title=恋人へ", ""},
			} {
				req := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s %s = %d body=%s, want 403 FORBIDDEN", ep.method, ep.path, rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), "FORBIDDEN") {
					t.Fatalf("expected FORBIDDEN code in body: %s", rec.Body.String())
				}
			}
		})
	}
}

func TestServeIntakeEnabledPreviewCommitAndSearch(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "serve-intake.db")
	coverDir := filepath.Join(t.TempDir(), "covers")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	mockClient := &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "mock.discogs.local" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{
			"pagination": {"page": 1, "pages": 1},
			"results": [{
				"id": 9001,
				"master_id": 4001,
				"type": "release",
				"title": "Lamp - 恋人へ",
				"country": "Japan",
				"year": "2004",
				"label": ["Motel Bleu"],
				"catno": "MB-001",
				"barcode": [],
				"format": ["CD", "Album"],
				"cover_image": "https://i.discogs.com/lamp.jpg"
			}]
		}`)),
					Request: r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{
			"releases": [{
				"id": "11111111-2222-3333-4444-555555555555",
				"title": "恋人へ",
				"date": "2004-02-11",
				"country": "JP",
				"track-count": 8,
				"artist-credit": [{"name": "Lamp"}]
			}]
		}`)),
				Request: r,
			}, nil
		}),
	}

	handler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		AppVersion:    "test",
		CoverDir:      coverDir,
		IntakeEnabled: true,
		IntakeWriteDB: db,
		IntakeDeps: IntakeServiceDeps{
			CoverDir:       coverDir,
			CacheDir:       cacheDir,
			DiscogsBaseURL: "https://mock.discogs.local",
			MBBaseURL:      "https://mock.mb.local",
			HTTPClient:     mockClient,
			Offline:        false,
			MinInterval:    -1,
			RetryBase:      -1,
		},
	})

	// meta reports intake_enabled=true.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/meta = %d", rec.Code)
	}
	var meta apiMetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if !meta.IntakeEnabled || meta.ReadOnly {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	// Search by artist + title merges Discogs + MusicBrainz candidates.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/intake/search?artist=Lamp&title=Koibito", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/intake/search = %d body=%s", rec.Code, rec.Body.String())
	}
	var searchRes IntakeSearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &searchRes); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(searchRes.Candidates) != 2 {
		t.Fatalf("expected 2 candidates (discogs+mb), got %+v", searchRes)
	}

	// Preview.
	pngB64 := base64.StdEncoding.EncodeToString(makeTestPNG(t, 20, 80, 140))
	body := `{"idempotency_key":"http-lamp-1","artist":"Lamp","title":"恋人へ","format":"CD","cover_data_base64":"` + pngB64 + `"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/preview", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/intake/preview = %d body=%s", rec.Code, rec.Body.String())
	}

	// Commit.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/intake/commit = %d body=%s", rec.Code, rec.Body.String())
	}
	var commitRes IntakeCommitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &commitRes); err != nil {
		t.Fatalf("decode commit: %v", err)
	}
	if commitRes.ItemID == "" || commitRes.WorkID == "" {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// Replay returns 200 with replayed=true.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("replay commit = %d body=%s", rec.Code, rec.Body.String())
	}
	var replayRes IntakeCommitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &replayRes); err != nil {
		t.Fatalf("decode replay: %v", err)
	}
	if !replayRes.Replayed || replayRes.ItemID != commitRes.ItemID {
		t.Fatalf("expected replayed commit, got %+v", replayRes)
	}

	// Immediately visible in Pop Gallery.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pop/albums", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/pop/albums = %d", rec.Code)
	}
	var albums PopAlbumsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &albums); err != nil {
		t.Fatalf("decode albums: %v", err)
	}
	if albums.Total != 1 || albums.Albums[0].Title != "恋人へ" {
		t.Fatalf("expected Lamp album immediately visible in gallery, got %+v", albums)
	}

	// Single duplicate edition commit returns 409 CONFLICT.
	dupBody := `{"idempotency_key":"http-dc-1","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":9999}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(dupBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("first discogs commit = %d body=%s", rec.Code, rec.Body.String())
	}
	dupBody2 := `{"idempotency_key":"http-dc-2","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":9999}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(dupBody2)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate commit = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "DUPLICATE_EDITION") {
		t.Fatalf("expected DUPLICATE_EDITION in 409 body: %s", rec.Body.String())
	}

	// Batch array commit returns per-item statuses.
	batchBody := `[
		{"idempotency_key":"http-batch-1","artist":"Fishmans","title":"Long Season","format":"CD"},
		{"idempotency_key":"http-dc-3","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":9999}
	]`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/commit", strings.NewReader(batchBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("batch commit = %d body=%s", rec.Code, rec.Body.String())
	}
	var batchOut struct {
		Total     int `json:"total"`
		Committed int `json:"committed"`
		Blocked   int `json:"blocked"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batchOut); err != nil {
		t.Fatalf("decode batch out: %v", err)
	}
	if batchOut.Total != 2 || batchOut.Committed != 1 || batchOut.Blocked != 1 {
		t.Fatalf("unexpected batch out: %+v", batchOut)
	}
}

func TestServeWriteCSRFAndOriginGuard(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "serve-csrf.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	handler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		AppVersion:      "test",
		GalleryWritable: true,
		GalleryWriteDB:  db,
		IntakeEnabled:   true,
		IntakeWriteDB:   db,
	})

	blockedCases := []struct {
		name         string
		method       string
		path         string
		secFetchSite string
		origin       string
		host         string
	}{
		{"intake cross-site Sec-Fetch-Site", http.MethodPost, "/api/v1/intake/preview", "cross-site", "", "127.0.0.1:8080"},
		{"intake cross-origin Origin", http.MethodPost, "/api/v1/intake/preview", "", "https://evil.example", "127.0.0.1:8080"},
		{"intake null Origin", http.MethodPost, "/api/v1/intake/commit", "", "null", "127.0.0.1:8080"},
		{"gallery cross-site Sec-Fetch-Site", http.MethodPost, "/api/v1/pop/views", "cross-site", "", "127.0.0.1:8080"},
		{"gallery cross-origin Origin", http.MethodPut, "/api/v1/pop/wishlist", "", "https://evil.example", "127.0.0.1:8080"},
	}
	for _, tc := range blockedCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"artist":"Lamp","title":"恋人へ"}`))
			req.Host = tc.host
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d body=%s, want 403 FORBIDDEN", rec.Code, rec.Body.String())
			}
		})
	}

	// Same-origin and loopback dev proxy (localhost -> 127.0.0.1) are permitted.
	for _, tc := range []struct {
		name   string
		origin string
		host   string
	}{
		{"same-origin", "http://127.0.0.1:8080", "127.0.0.1:8080"},
		{"loopback dev proxy", "http://localhost:5173", "127.0.0.1:8080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/intake/preview", strings.NewReader(`{"artist":"Lamp","title":"恋人へ"}`))
			req.Host = tc.host
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d body=%s, want 200", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestServeCORSOriginAllowlist(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "serve-cors.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// 1. Default disabled rejects cross-origin OPTIONS and POST with 403 and no CORS headers.
	defaultHandler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		AppVersion:      "test",
		GalleryWritable: true,
		GalleryWriteDB:  db,
		IntakeEnabled:   true,
		IntakeWriteDB:   db,
	})
	for _, method := range []string{http.MethodOptions, http.MethodPost} {
		req := httptest.NewRequest(method, "/api/v1/intake/preview", strings.NewReader(`{"artist":"Lamp","title":"恋人へ"}`))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "https://cratescout.example.com")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		defaultHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("default %s status=%d body=%s, want 403", method, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("default %s unexpectedly set Access-Control-Allow-Origin=%q", method, got)
		}
	}

	// 2. Whitelisted Origin allows OPTIONS (204), POST (200), and GET with CORS headers.
	corsHandler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		AppVersion:      "test",
		GalleryWritable: true,
		GalleryWriteDB:  db,
		IntakeEnabled:   true,
		IntakeWriteDB:   db,
		CORSOrigins:     []string{"https://cratescout.example.com", "http://192.168.1.10:3000"},
	})

	optReq := httptest.NewRequest(http.MethodOptions, "/api/v1/intake/preview", nil)
	optReq.Host = "127.0.0.1:8080"
	optReq.Header.Set("Origin", "https://cratescout.example.com")
	optReq.Header.Set("Access-Control-Request-Method", "POST")
	optReq.Header.Set("Access-Control-Request-Headers", "Content-Type")
	optRec := httptest.NewRecorder()
	corsHandler.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("whitelisted OPTIONS status=%d body=%s, want 204", optRec.Code, optRec.Body.String())
	}
	if optRec.Header().Get("Access-Control-Allow-Origin") != "https://cratescout.example.com" {
		t.Fatalf("bad ACAO: %q", optRec.Header().Get("Access-Control-Allow-Origin"))
	}
	if optRec.Header().Get("Vary") != "Origin" {
		t.Fatalf("bad Vary: %q", optRec.Header().Get("Vary"))
	}
	if optRec.Header().Get("Access-Control-Allow-Methods") != "GET, POST, OPTIONS" {
		t.Fatalf("bad Allow-Methods: %q", optRec.Header().Get("Access-Control-Allow-Methods"))
	}
	if optRec.Header().Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Fatalf("bad Allow-Headers: %q", optRec.Header().Get("Access-Control-Allow-Headers"))
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/intake/preview", strings.NewReader(`{"artist":"Lamp","title":"恋人へ"}`))
	postReq.Host = "127.0.0.1:8080"
	postReq.Header.Set("Origin", "https://cratescout.example.com")
	postReq.Header.Set("Sec-Fetch-Site", "cross-site")
	postRec := httptest.NewRecorder()
	corsHandler.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("whitelisted POST status=%d body=%s, want 200", postRec.Code, postRec.Body.String())
	}
	if postRec.Header().Get("Access-Control-Allow-Origin") != "https://cratescout.example.com" {
		t.Fatalf("whitelisted POST missing ACAO: %q", postRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 3. Non-whitelisted Origin still receives 403 and no CORS headers.
	for _, method := range []string{http.MethodOptions, http.MethodPost} {
		req := httptest.NewRequest(method, "/api/v1/intake/preview", strings.NewReader(`{"artist":"Lamp","title":"恋人へ"}`))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "https://evil.example.com")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		corsHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("unlisted %s status=%d body=%s, want 403", method, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("unlisted %s unexpectedly set ACAO=%q", method, got)
		}
	}

	// 4. Intake disabled + whitelisted Origin OPTIONS still returns 403 without CORS headers.
	disabledHandler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		AppVersion:    "test",
		IntakeEnabled: false,
		CORSOrigins:   []string{"https://cratescout.example.com"},
	})
	disReq := httptest.NewRequest(http.MethodOptions, "/api/v1/intake/preview", nil)
	disReq.Host = "127.0.0.1:8080"
	disReq.Header.Set("Origin", "https://cratescout.example.com")
	disRec := httptest.NewRecorder()
	disabledHandler.ServeHTTP(disRec, disReq)
	if disRec.Code != http.StatusForbidden || disRec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disabled intake OPTIONS status=%d ACAO=%q, want 403 and empty ACAO",
			disRec.Code, disRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 5. Non-intake routes do NOT emit CORS headers and still block cross-origin writes.
	metaReq := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	metaReq.Host = "127.0.0.1:8080"
	metaReq.Header.Set("Origin", "https://cratescout.example.com")
	metaRec := httptest.NewRecorder()
	corsHandler.ServeHTTP(metaRec, metaReq)
	if metaRec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("non-intake GET /api/v1/meta leaked ACAO=%q", metaRec.Header().Get("Access-Control-Allow-Origin"))
	}
	popReq := httptest.NewRequest(http.MethodPost, "/api/v1/pop/views", strings.NewReader(`{"work_id":"w1"}`))
	popReq.Host = "127.0.0.1:8080"
	popReq.Header.Set("Origin", "https://cratescout.example.com")
	popReq.Header.Set("Sec-Fetch-Site", "cross-site")
	popRec := httptest.NewRecorder()
	corsHandler.ServeHTTP(popRec, popReq)
	if popRec.Code != http.StatusForbidden || popRec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("non-intake POST /api/v1/pop/views status=%d ACAO=%q, want 403 and empty ACAO",
			popRec.Code, popRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 6. RunServe rejects wildcard '*' and invalid Origin strings with ExitUsage.
	for _, bad := range []string{
		"*",
		"https://cratescout.example.com,*",
		"https://cratescout.example.com/api",
		"ftp://cratescout.example.com",
		"cratescout.example.com",
		"https://cratescout.example.com?a=1",
	} {
		code, _, errOut := execCLI(t, func(a []string, o, e *bytes.Buffer) int { return RunServe(a, o, e) },
			"--db", dbPath, "--enable-intake", "--cors-origin", bad)
		if code != ExitUsage {
			t.Fatalf("RunServe --cors-origin %q exit=%d stderr=%s, want %d", bad, code, errOut, ExitUsage)
		}
	}
}
