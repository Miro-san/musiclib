package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/intakequeue"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/storage"
)

func mustParseSingleIntake(t *testing.T, raw string) intake.IntakeItem {
	t.Helper()
	var it intake.IntakeItem
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		t.Fatalf("unmarshal intake item: %v", err)
	}
	return it
}

func TestServeIntakePullEndpointsGatesAndFlow(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "serve-pull.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// 1. Disabled --enable-intake returns 403 FORBIDDEN even when queue is configured.
	disabledHandler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		IntakeEnabled:    false,
		IntakeQueueURL:   "https://queue.example.com",
		IntakeQueueToken: "tok",
	})
	rec := httptest.NewRecorder()
	disabledHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	var meta apiMetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if !meta.IntakeQueueConfigured || meta.IntakeEnabled {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	for _, path := range []string{"/api/v1/intake/pull-preview", "/api/v1/intake/pull-commit"} {
		rec = httptest.NewRecorder()
		disabledHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "FORBIDDEN") {
			t.Fatalf("%s disabled = %d body=%s, want 403 FORBIDDEN", path, rec.Code, rec.Body.String())
		}
	}

	// 2. Enabled --enable-intake without queue config returns meta=false and 400 QUEUE_NOT_CONFIGURED.
	unconfiguredHandler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		IntakeEnabled: true,
		IntakeWriteDB: db,
	})
	rec = httptest.NewRecorder()
	unconfiguredHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if meta.IntakeQueueConfigured {
		t.Fatalf("expected intake_queue_configured=false, got %+v", meta)
	}
	for _, path := range []string{"/api/v1/intake/pull-preview", "/api/v1/intake/pull-commit"} {
		rec = httptest.NewRecorder()
		unconfiguredHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "QUEUE_NOT_CONFIGURED") {
			t.Fatalf("%s unconfigured = %d body=%s, want 400 QUEUE_NOT_CONFIGURED", path, rec.Code, rec.Body.String())
		}
	}

	// 3. Full pull-preview / pull-commit flow with partial block and ack failure warning.
	seedSvc := NewIntakeService(db, IntakeServiceDeps{Offline: true})
	if _, err := seedSvc.Commit(ctx, mustParseSingleIntake(t, `{"idempotency_key":"srv-seed","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":55555}`)); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	var (
		mu      sync.Mutex
		acks    [][]string
		mode    atomic.Int32 // 0=ok, 1=401, 2=503, 3=ack503
		payload = `{"items":[
			{"idempotency_key":"srv-new","artist":"Fishmans","title":"Long Season","format":"CD"},
			{"idempotency_key":"srv-seed","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":55555},
			{"idempotency_key":"srv-dup","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":55555}
		]}`
	)
	qSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case intakequeue.PendingPath:
			if mode.Load() == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if mode.Load() == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(payload))
		case intakequeue.AckPath:
			if mode.Load() == 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			var body struct {
				IdempotencyKeys []string `json:"idempotency_keys"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			acks = append(acks, body.IdempotencyKeys)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"acked":2,"remaining":1}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qSrv.Close()

	handler := NewReadOnlyAPIHandler(NewLedgerService(db), NewAssetService(db), ServeOptions{
		IntakeEnabled:     true,
		IntakeWriteDB:     db,
		IntakeQueueURL:    qSrv.URL,
		IntakeQueueToken:  "srv-tok",
		IntakeQueueClient: intakequeue.NewClient(intakequeue.ClientOptions{AllowInsecureLoopback: true}),
		IntakeDeps:        IntakeServiceDeps{Offline: true},
	})

	// CSRF cross-origin rejected on pull endpoints.
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-preview", nil)
	csrfReq.Host = "127.0.0.1:8080"
	csrfReq.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin pull-preview = %d, want 403", rec.Code)
	}

	// Method check (GET rejected with 405).
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/intake/pull-preview", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET pull-preview = %d, want 405", rec.Code)
	}

	// Upstream 401 -> 502 QUEUE_AUTH_FAILED, 503 -> 503 QUEUE_UNAVAILABLE.
	mode.Store(1)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-preview", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "QUEUE_AUTH_FAILED") {
		t.Fatalf("401 mapping = %d body=%s", rec.Code, rec.Body.String())
	}
	mode.Store(2)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-preview", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "QUEUE_UNAVAILABLE") {
		t.Fatalf("503 mapping = %d body=%s", rec.Code, rec.Body.String())
	}

	// Preview succeeds with zero writes and zero ack.
	mode.Store(0)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-preview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pull-preview = %d body=%s", rec.Code, rec.Body.String())
	}
	var pv IntakeBatchPreviewResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatalf("decode pull-preview: %v", err)
	}
	if pv.Total != 3 || pv.WillAdd != 1 || pv.Replayed != 1 || pv.Blocked != 1 {
		t.Fatalf("unexpected pull-preview: %+v", pv)
	}
	stats, _ := NewLedgerService(db).Stats(ctx)
	if stats.TotalItems != 1 {
		t.Fatalf("pull-preview wrote DB: got %d items", stats.TotalItems)
	}

	// Commit with ack failure returns 200 with committed=1, replayed=1, blocked=1, acked=0, ack_warning set.
	mode.Store(3)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-commit", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pull-commit(ack fail) = %d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Committed  int    `json:"committed"`
		Replayed   int    `json:"replayed"`
		Blocked    int    `json:"blocked"`
		Acked      int    `json:"acked"`
		AckWarning string `json:"ack_warning"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode pull-commit: %v", err)
	}
	if out.Committed != 1 || out.Replayed != 1 || out.Blocked != 1 || out.Acked != 0 || out.AckWarning == "" {
		t.Fatalf("unexpected pull-commit(ack fail): %+v", out)
	}

	// Second commit replays both and acks only committed/replayed keys.
	mode.Store(0)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/intake/pull-commit", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pull-commit replay = %d body=%s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Committed != 0 || out.Replayed != 2 || out.Blocked != 1 || out.Acked != 2 {
		t.Fatalf("unexpected pull-commit replay: %+v", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(acks) != 1 || len(acks[0]) != 2 || strings.Contains(strings.Join(acks[0], ","), "srv-dup") {
		t.Fatalf("unexpected ack keys: %+v", acks)
	}
}
