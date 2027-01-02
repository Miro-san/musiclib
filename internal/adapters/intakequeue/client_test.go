package intakequeue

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

func TestValidateBaseURLAndToken(t *testing.T) {
	cases := []struct {
		name     string
		url      string
		loopback bool
		wantOK   bool
	}{
		{"https ok", "https://cratescout.example.com", false, true},
		{"https trailing slash trimmed", "https://cratescout.example.com/sub/", false, true},
		{"http rejected without loopback flag", "http://127.0.0.1:8080", false, false},
		{"http loopback allowed with flag", "http://127.0.0.1:8080", true, true},
		{"http localhost allowed with flag", "http://localhost:8788", true, true},
		{"http non-loopback rejected even with flag", "http://example.com", true, false},
		{"empty rejected", "   ", true, false},
		{"ftp rejected", "ftp://example.com", true, false},
		{"userinfo rejected", "https://user:pass@example.com", true, false},
		{"query rejected", "https://example.com?foo=bar", true, false},
		{"fragment rejected", "https://example.com#frag", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, err := ValidateBaseURL(tc.url, tc.loopback)
			if tc.wantOK && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.url, err)
			}
			if !tc.wantOK {
				if err == nil || !errors.Is(err, ErrInvalidConfig) {
					t.Fatalf("expected ErrInvalidConfig for %q, got %v", tc.url, err)
				}
				return
			}
			if strings.HasSuffix(u.Path, "/") {
				t.Fatalf("expected trailing slash trimmed, got %q", u.Path)
			}
		})
	}

	if _, err := ValidateToken("   "); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty token, got %v", err)
	}
	if _, err := ValidateToken("bad\ntoken"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for newline token, got %v", err)
	}
	if _, err := ValidateToken("secret-tok"); err != nil {
		t.Fatalf("expected valid token, got %v", err)
	}
}

func TestFetchPendingEnvelopeArrayAndEmpty(t *testing.T) {
	const token = "scout-secret-123"
	t.Run("envelope with items", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != PendingPath {
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
			if got := r.Header.Get(HeaderScoutToken); got != token {
				t.Errorf("X-Scout-Token = %q, want %q", got, token)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"updated_at":"2027-01-02T10:00:00Z","items":[{"idempotency_key":"k1","artist":"Lamp","title":"恋人へ"}]}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.FetchPending(context.Background(), srv.URL, token)
		if err != nil {
			t.Fatalf("FetchPending: %v", err)
		}
		if res.UpdatedAt != "2027-01-02T10:00:00Z" || len(res.Items) != 1 {
			t.Fatalf("unexpected response: %+v", res)
		}
	})

	t.Run("bare array", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"artist":"A","title":"1"},{"artist":"B","title":"2"}]`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.FetchPending(context.Background(), srv.URL, token)
		if err != nil {
			t.Fatalf("FetchPending: %v", err)
		}
		if len(res.Items) != 2 {
			t.Fatalf("expected 2 items, got %d", len(res.Items))
		}
	})

	t.Run("empty envelope null items", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"items":null}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.FetchPending(context.Background(), srv.URL, token)
		if err != nil {
			t.Fatalf("FetchPending: %v", err)
		}
		if res.Items == nil || len(res.Items) != 0 {
			t.Fatalf("expected empty non-nil items, got %#v", res.Items)
		}
	})
}

func TestFetchPendingErrorsAndTLS(t *testing.T) {
	const token = "do-not-leak-me"
	cases := []struct {
		name       string
		status     int
		body       string
		wantTarget error
	}{
		{"401 unauthorized", http.StatusUnauthorized, `{"error":"bad token"}`, ErrUnauthorized},
		{"403 forbidden", http.StatusForbidden, `{"error":"forbidden"}`, ErrUnauthorized},
		{"404 not found", http.StatusNotFound, `not found`, ErrInvalidResponse},
		{"503 unavailable", http.StatusServiceUnavailable, `down`, ErrUnavailable},
		{"html body", http.StatusOK, `<!doctype html><html>login</html>`, ErrInvalidResponse},
		{"malformed json", http.StatusOK, `{broken`, ErrInvalidResponse},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient(ClientOptions{AllowInsecureLoopback: true})
			_, err := c.FetchPending(context.Background(), srv.URL, token)
			if !errors.Is(err, tc.wantTarget) {
				t.Fatalf("err = %v, want %v", err, tc.wantTarget)
			}
			if strings.Contains(err.Error(), token) {
				t.Fatalf("error leaked raw token: %v", err)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(150 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{Timeout: 40 * time.Millisecond, AllowInsecureLoopback: true})
		_, err := c.FetchPending(context.Background(), srv.URL, token)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected ErrUnavailable on timeout, got %v", err)
		}
	})

	t.Run("response too large", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"items":[{"title":"` + strings.Repeat("a", 200) + `"}]}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{MaxBytes: 64, AllowInsecureLoopback: true})
		_, err := c.FetchPending(context.Background(), srv.URL, token)
		if !errors.Is(err, ErrResponseTooLarge) {
			t.Fatalf("expected ErrResponseTooLarge, got %v", err)
		}
	})

	t.Run("TLS untrusted cert rejected by default", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer srv.Close()

		_, err := FetchPending(context.Background(), srv.URL, token)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected TLS failure mapped to ErrUnavailable, got %v", err)
		}
		if !strings.Contains(err.Error(), "证书") {
			t.Fatalf("expected Chinese TLS cert hint, got %v", err)
		}

		// Trusted test client succeeds.
		c := NewClient(ClientOptions{HTTPClient: srv.Client()})
		res, err := c.FetchPending(context.Background(), srv.URL, token)
		if err != nil || len(res.Items) != 0 {
			t.Fatalf("expected TLS client to succeed, got res=%+v err=%v", res, err)
		}
	})

	t.Run("cross-host redirect blocked", func(t *testing.T) {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer other.Close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+PendingPath, http.StatusFound)
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		_, err := c.FetchPending(context.Background(), srv.URL, token)
		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for cross-host redirect, got %v", err)
		}
	})
}

func TestAckBehavior(t *testing.T) {
	const token = "ack-tok"

	t.Run("empty keys is noop", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.Ack(context.Background(), srv.URL, token, []string{"", "   "})
		if err != nil {
			t.Fatalf("Ack noop: %v", err)
		}
		if res.Acked != 0 || hits.Load() != 0 {
			t.Fatalf("expected zero HTTP calls and acked=0, got hits=%d res=%+v", hits.Load(), res)
		}
	})

	t.Run("deduplicates keys and parses flexible responses", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != AckPath {
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get(HeaderScoutToken) != token {
				t.Errorf("missing token")
			}
			var body struct {
				IdempotencyKeys []string `json:"idempotency_keys"`
				Keys            []string `json:"keys"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			if len(body.IdempotencyKeys) != 2 || len(body.Keys) != 2 {
				t.Errorf("expected 2 deduplicated keys, got %+v", body)
			}
			_, _ = w.Write([]byte(`{"acked":2,"remaining":1}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.Ack(context.Background(), srv.URL, token, []string{"k1", " k2 ", "k1", ""})
		if err != nil {
			t.Fatalf("Ack: %v", err)
		}
		if res.Acked != 2 || res.Remaining == nil || *res.Remaining != 1 {
			t.Fatalf("unexpected ack result: %+v", res)
		}
	})

	t.Run("acked as string slice", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"acked":["k1","k2"],"remaining":0}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.Ack(context.Background(), srv.URL, token, []string{"k1", "k2"})
		if err != nil {
			t.Fatalf("Ack: %v", err)
		}
		if res.Acked != 2 || len(res.AckedKeys) != 2 {
			t.Fatalf("unexpected ack result: %+v", res)
		}
	})

	t.Run("ok true fallback count", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()

		c := NewClient(ClientOptions{AllowInsecureLoopback: true})
		res, err := c.Ack(context.Background(), srv.URL, token, []string{"k1", "k2"})
		if err != nil {
			t.Fatalf("Ack: %v", err)
		}
		if res.Acked != 2 {
			t.Fatalf("expected fallback acked=2, got %+v", res)
		}
	})
}
