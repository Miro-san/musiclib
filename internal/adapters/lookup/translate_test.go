package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTranslateClientConfigAndCache(t *testing.T) {
	if _, err := NewTranslateClient(TranslateOptions{Model: "m", CacheDir: t.TempDir()}); !errors.Is(err, ErrTranslateConfigInvalid) {
		t.Fatalf("expected ErrTranslateConfigInvalid when APIKey missing, got %v", err)
	}
	if _, err := NewTranslateClient(TranslateOptions{APIKey: "k", CacheDir: t.TempDir()}); !errors.Is(err, ErrTranslateConfigInvalid) {
		t.Fatalf("expected ErrTranslateConfigInvalid when Model missing, got %v", err)
	}

	var calls atomic.Int32
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			t.Errorf("missing auth header: %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "```json\n{\"lines\":[\"第一行\",\"第二行\"]}\n```"}},
			},
		})
	}))

	cacheDir := t.TempDir()
	client, err := NewTranslateClient(TranslateOptions{
		BaseURL: "https://translate.fixture.invalid", APIKey: "secret-key", Model: "test-model", CacheDir: cacheDir, HTTPClient: srv.Client(), RetryBase: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := TranslateRequest{TargetLang: "zh-Hans", SourceLang: "ja", SourceHash: "hash1", Lines: []string{"一行目", "二行目"}}
	res, err := client.TranslateLines(context.Background(), req)
	if err != nil {
		t.Fatalf("TranslateLines: %v", err)
	}
	if res.FromCache || len(res.Lines) != 2 || res.Lines[0] != "第一行" || res.Lines[1] != "第二行" {
		t.Fatalf("unexpected translate result: %+v", res)
	}

	// Offline mode serves from cache without API key.
	offClient, err := NewTranslateClient(TranslateOptions{
		BaseURL: "https://translate.fixture.invalid", Model: "test-model", CacheDir: cacheDir, Offline: true,
	})
	if err != nil {
		t.Fatalf("offline client without key should succeed: %v", err)
	}
	cached, err := offClient.TranslateLines(context.Background(), req)
	if err != nil || !cached.FromCache || calls.Load() != 1 {
		t.Fatalf("cached = (%+v, %v), calls=%d", cached, err, calls.Load())
	}

	// Cache miss offline fails closed.
	reqMiss := req
	reqMiss.SourceHash = "hash-miss"
	if _, err := offClient.TranslateLines(context.Background(), reqMiss); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expected ErrOfflineOrUnavailable on cache miss, got %v", err)
	}
}

func TestTranslateClientLineCountMismatchFailsClosed(t *testing.T) {
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": `{"lines":["only one"]}`}},
			},
		})
	}))

	client, err := NewTranslateClient(TranslateOptions{
		BaseURL: "https://translate.fixture.invalid", APIKey: "k", Model: "m", CacheDir: t.TempDir(), HTTPClient: srv.Client(), RetryBase: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.TranslateLines(context.Background(), TranslateRequest{
		TargetLang: "zh-Hans", SourceLang: "en", SourceHash: "h-bad", Lines: []string{"line 1", "line 2"},
	})
	if err == nil || !strings.Contains(err.Error(), "line count mismatch") {
		t.Fatalf("expected line count mismatch error, got %v", err)
	}
}
