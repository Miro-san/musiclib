package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotatingFileWriterRetainsMaxBackups(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "server.log")

	w, err := NewRotatingFileWriter(logPath, 50, 5)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter: %v", err)
	}
	defer w.Close()

	// Each line is 30 bytes; every 2nd line triggers rotation.
	for i := 0; i < 16; i++ {
		line := strings.Repeat("x", 29) + "\n"
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	for i := 1; i <= 5; i++ {
		p := logPath + "." + string(rune('0'+i))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected rotated backup %s to exist: %v", p, err)
		}
	}
	if _, err := os.Stat(logPath + ".6"); !os.IsNotExist(err) {
		t.Fatalf("expected .6 to be removed, stat err=%v", err)
	}
}

func TestServerLoggerErrorsSlowPanicAndClientCanceled(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC)
	logger := NewServerLogger(&buf, 300*time.Millisecond)
	logger.now = func() time.Time { return now }

	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/err400", func(w http.ResponseWriter, r *http.Request) {
		writeHTTPError(w, http.StatusBadRequest, "INVALID_INPUT", "bad", "")
	})
	mux.HandleFunc("/err500", func(w http.ResponseWriter, r *http.Request) {
		writeHTTPError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "boom", "")
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		now = now.Add(450 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("unexpected nil deref")
	})
	mux.HandleFunc("/panic-after-write", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		panic("late boom")
	})
	mux.HandleFunc("/abort", func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	})
	mux.HandleFunc("/canceled", func(w http.ResponseWriter, r *http.Request) {
		writeReadError(w, context.Canceled)
	})

	h := logger.Wrap(mux)

	// Fast 200 -> not logged.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/ok = %d", rec.Code)
	}

	// 400 -> logged as warn http_error with error_code.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/err400", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("/err400 = %d", rec.Code)
	}

	// 500 -> logged as error http_error.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/err500", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("/err500 = %d", rec.Code)
	}

	// Slow 200 (>300ms) -> logged as warn slow_request.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/slow", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/slow = %d", rec.Code)
	}

	// Panic before header -> 500 JSON + error panic entry with stack.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "INTERNAL_ERROR") {
		t.Fatalf("/panic = %d body=%s", rec.Code, rec.Body.String())
	}

	// Panic after header -> logged without crashing.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic-after-write", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/panic-after-write = %d", rec.Code)
	}

	// http.ErrAbortHandler -> re-panicked unchanged.
	func() {
		defer func() {
			if r := recover(); r != http.ErrAbortHandler {
				t.Fatalf("/abort recovered = %v, want http.ErrAbortHandler", r)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/abort", nil))
	}()

	// Client context.Canceled -> NOT logged as 500.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/canceled", nil).WithContext(cctx))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 JSONL entries (400, 500, slow, panic, panic-after-write), got %d:\n%s", len(lines), buf.String())
	}
	var entries []ServerLogEntry
	for _, line := range lines {
		var e ServerLogEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("invalid JSONL line %q: %v", line, err)
		}
		entries = append(entries, e)
	}

	if entries[0].Event != "http_error" || entries[0].Status != 400 || entries[0].ErrorCode != "INVALID_INPUT" || entries[0].Level != "warn" {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].Event != "http_error" || entries[1].Status != 500 || entries[1].ErrorCode != "INTERNAL_ERROR" || entries[1].Level != "error" {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
	if entries[2].Event != "slow_request" || entries[2].Status != 200 || entries[2].DurationMS < 450 {
		t.Fatalf("unexpected entry[2]: %+v", entries[2])
	}
	if entries[3].Event != "panic" || entries[3].Status != 500 || entries[3].ErrorCode != "PANIC" || !strings.Contains(entries[3].Panic, "unexpected nil deref") || !strings.Contains(entries[3].Stack, "goroutine") {
		t.Fatalf("unexpected entry[3]: %+v", entries[3])
	}
	if entries[4].Event != "panic" || entries[4].ErrorCode != "PANIC" || !strings.Contains(entries[4].Panic, "late boom") {
		t.Fatalf("unexpected entry[4]: %+v", entries[4])
	}
}
