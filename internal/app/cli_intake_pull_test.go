package app

import (
	"bytes"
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
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestCLIIntakePullPreviewApplySelectiveAckAndFailureWarning(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "pull.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}

	// Pre-seed one Discogs edition so a second item with the same discogs_release_id is blocked.
	wdb, oerr := storage.OpenGalleryWriter(ctx, dbPath)
	if oerr != nil {
		t.Fatalf("OpenGalleryWriter: %v", oerr)
	}
	if _, err := NewIntakeService(wdb, IntakeServiceDeps{Offline: true}).Commit(ctx, mustParseSingleIntake(t, `{"idempotency_key":"seed-dup","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":77777}`)); err != nil {
		_ = wdb.Close()
		t.Fatalf("seed Commit: %v", err)
	}
	_ = wdb.Close()

	var (
		mu             sync.Mutex
		ackedBatches   [][]string
		failAck        atomic.Bool
		pendingPayload = `{"updated_at":"2027-01-02T12:00:00Z","items":[
			{"idempotency_key":"q-new-1","artist":"Lamp","title":"恋人へ","format":"CD"},
			{"idempotency_key":"seed-dup","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":77777},
			{"idempotency_key":"q-blocked-1","artist":"Miles Davis","title":"Kind of Blue","discogs_release_id":77777},
			{"idempotency_key":"q-bad-1","artist":"","title":"Missing Artist"}
		]}`
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(intakequeue.HeaderScoutToken) != "tok-cli" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case intakequeue.PendingPath:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(pendingPayload))
		case intakequeue.AckPath:
			if failAck.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			var body struct {
				IdempotencyKeys []string `json:"idempotency_keys"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			ackedBatches = append(ackedBatches, body.IdempotencyKeys)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"acked":` + string(rune('0'+len(body.IdempotencyKeys))) + `}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Track PostIntakeWorker MB search calls to confirm drain completes before CLI returns.
	var mbCalled atomic.Int32
	mbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mbCalled.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"releases":[]}`))
	}))
	defer mbSrv.Close()

	deps := intakeCLIDeps{
		queueClient: intakequeue.NewClient(intakequeue.ClientOptions{AllowInsecureLoopback: true}),
		mbBaseURL:   mbSrv.URL,
		httpClient:  mbSrv.Client(),
		minInterval: -1,
		retryBase:   -1,
	}

	// 1. Env fallback check + default preview (zero DB write, zero Ack).
	t.Setenv(EnvIntakeQueueURL, srv.URL)
	t.Setenv(EnvIntakeQueueToken, "tok-cli")
	var stdout, stderr bytes.Buffer
	code := runIntakeWithDeps([]string{"pull", "--db", dbPath, "--offline", "--json"}, &stdout, &stderr, deps)
	if code != ExitValidation {
		t.Fatalf("preview exit=%d stderr=%s, want %d (1 invalid item)", code, stderr.String(), ExitValidation)
	}
	var pvRep intakePullReport
	if err := json.Unmarshal(stdout.Bytes(), &pvRep); err != nil {
		t.Fatalf("decode preview report: %v\n%s", err, stdout.String())
	}
	if pvRep.Applied || pvRep.Total != 4 || pvRep.WillAdd != 1 || pvRep.Replayed != 1 || pvRep.Blocked != 1 || pvRep.Failed != 1 || pvRep.Acked != 0 {
		t.Fatalf("unexpected preview report: %+v", pvRep)
	}
	mu.Lock()
	if len(ackedBatches) != 0 {
		t.Fatalf("preview must not call ack, got %+v", ackedBatches)
	}
	mu.Unlock()
	roDB, _ := storage.OpenQueryOnly(ctx, dbPath)
	statsBefore, _ := NewLedgerService(roDB).Stats(ctx)
	_ = roDB.Close()
	if statsBefore.TotalItems != 1 {
		t.Fatalf("preview must not write DB, got %d items (want 1 seed)", statsBefore.TotalItems)
	}

	// 2. --apply with Ack failure: commits new item, drains worker, warns without rollback.
	failAck.Store(true)
	stdout.Reset()
	stderr.Reset()
	code = runIntakeWithDeps([]string{"pull", "--db", dbPath, "--apply", "--json"}, &stdout, &stderr, deps)
	if code != ExitValidation {
		t.Fatalf("apply(ack fail) exit=%d stderr=%s", code, stderr.String())
	}
	var failAckRep intakePullReport
	if err := json.Unmarshal(stdout.Bytes(), &failAckRep); err != nil {
		t.Fatalf("decode apply report: %v", err)
	}
	if failAckRep.Committed != 1 || failAckRep.Replayed != 1 || failAckRep.Blocked != 1 || failAckRep.Failed != 1 {
		t.Fatalf("unexpected apply report: %+v", failAckRep)
	}
	if failAckRep.Acked != 0 || !strings.Contains(failAckRep.AckWarning, "ack") {
		t.Fatalf("expected ack warning without rollback, got %+v", failAckRep)
	}
	if mbCalled.Load() == 0 {
		t.Fatalf("expected PostIntakeWorker to drain and call MB search before CLI exit")
	}
	roDB, _ = storage.OpenQueryOnly(ctx, dbPath)
	statsAfter, _ := NewLedgerService(roDB).Stats(ctx)
	_ = roDB.Close()
	if statsAfter.TotalItems != 2 {
		t.Fatalf("ledger must stay committed after ack failure, got %d items (want 2)", statsAfter.TotalItems)
	}

	// 3. Re-run --apply when Ack recovers: replays both committed items and acks ONLY them.
	failAck.Store(false)
	stdout.Reset()
	stderr.Reset()
	code = runIntakeWithDeps([]string{"pull", "--db", dbPath, "--apply", "--offline", "--json"}, &stdout, &stderr, deps)
	if code != ExitValidation {
		t.Fatalf("replay apply exit=%d stderr=%s", code, stderr.String())
	}
	var replayRep intakePullReport
	if err := json.Unmarshal(stdout.Bytes(), &replayRep); err != nil {
		t.Fatalf("decode replay report: %v", err)
	}
	if replayRep.Committed != 0 || replayRep.Replayed != 2 || replayRep.Acked != 2 || replayRep.AckWarning != "" {
		t.Fatalf("unexpected replay report: %+v", replayRep)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ackedBatches) != 1 || len(ackedBatches[0]) != 2 {
		t.Fatalf("expected 1 ack batch with 2 keys, got %+v", ackedBatches)
	}
	joined := strings.Join(ackedBatches[0], ",")
	if !strings.Contains(joined, "q-new-1") || !strings.Contains(joined, "seed-dup") {
		t.Fatalf("missing committed/replayed keys in ack: %v", ackedBatches[0])
	}
	if strings.Contains(joined, "q-blocked-1") || strings.Contains(joined, "q-bad-1") {
		t.Fatalf("blocked/error keys must NEVER be acked: %v", ackedBatches[0])
	}
}

func TestCLIIntakePullMissingConfigAndFlagPrecedence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pull-cfg.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	_ = db.Close()

	t.Setenv(EnvIntakeQueueURL, "")
	t.Setenv(EnvIntakeQueueToken, "")
	var stdout, stderr bytes.Buffer
	code := RunIntake([]string{"pull", "--db", dbPath}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("missing config exit=%d, want %d", code, ExitUsage)
	}

	// Explicit flags override invalid env vars.
	t.Setenv(EnvIntakeQueueURL, "https://wrong-env.example.invalid")
	t.Setenv(EnvIntakeQueueToken, "wrong-tok")
	var gotTok atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTok.Store(r.Header.Get(intakequeue.HeaderScoutToken))
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()

	stdout.Reset()
	stderr.Reset()
	code = runIntakeWithDeps(
		[]string{"pull", "--db", dbPath, "--queue-url", srv.URL, "--queue-token", "flag-tok", "--json"},
		&stdout, &stderr,
		intakeCLIDeps{queueClient: intakequeue.NewClient(intakequeue.ClientOptions{AllowInsecureLoopback: true})},
	)
	if code != ExitOK {
		t.Fatalf("flag override exit=%d stderr=%s", code, stderr.String())
	}
	if gotTok.Load() != "flag-tok" {
		t.Fatalf("expected flag-tok to override env, got %v", gotTok.Load())
	}
}
