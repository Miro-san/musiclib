package lookup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestChainedClientAppleNotFoundFallsBackToMusicBrainz(t *testing.T) {
	cacheDir := t.TempDir()
	appleRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"resultCount":0,"results":[]}`)),
		}, nil
	})
	mbCalled := 0
	mbRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mbCalled++
		if !strings.Contains(r.Header.Get("User-Agent"), "MusicLib/") {
			t.Errorf("missing MusicLib User-Agent: %q", r.Header.Get("User-Agent"))
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"releases": [{
					"id": "mbid-1234",
					"title": "江南",
					"date": "2004-06-04",
					"country": "TW",
					"artist-credit": [{"name": "林俊杰"}],
					"media": [{"track-count": 15}]
				}]
			}`)),
		}, nil
	})

	apple, err := NewAppleClient(Options{BaseURL: "https://apple.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: appleRT}, MinInterval: -1, RetryBase: -1})
	if err != nil {
		t.Fatal(err)
	}
	mb, err := NewMusicBrainzClient(Options{BaseURL: "https://mb.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: mbRT}, MinInterval: -1, RetryBase: -1})
	if err != nil {
		t.Fatal(err)
	}
	chain := NewChainedClientWithProviders(apple, mb)

	res, err := chain.LookupAlbum(context.Background(), Query{Album: "江南", Artist: "林俊杰", TrackCount: 15})
	if err != nil {
		t.Fatalf("LookupAlbum: %v", err)
	}
	if mbCalled == 0 {
		t.Fatal("expected MusicBrainz fallback to be called on Apple not_found")
	}
	if res.Provider != ProviderMusicBrainz || res.Status != StatusUnique {
		t.Fatalf("res = (%s, %s), want (musicbrainz, unique)", res.Provider, res.Status)
	}
	if res.Best == nil || res.Best.MBID != "mbid-1234" || res.Best.ReleaseYear != 2004 || res.Best.TrackCount != 15 {
		t.Fatalf("unexpected best candidate: %+v", res.Best)
	}
	if !strings.Contains(res.EvidenceJSON, `"provider":"musicbrainz"`) || !strings.Contains(res.EvidenceJSON, `"mbid":"mbid-1234"`) {
		t.Fatalf("evidence missing fields: %s", res.EvidenceJSON)
	}
}

func TestChainedClientFailsClosedOnPrimaryOfflineAndFallback503(t *testing.T) {
	cacheDir := t.TempDir()
	// 1. Apple offline -> must fail closed immediately without calling MusicBrainz.
	appleErrRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("network unreachable")
	})
	mbCalled := 0
	mbOKRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mbCalled++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"releases":[]}`))}, nil
	})
	appleOffline, _ := NewAppleClient(Options{BaseURL: "https://apple.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: appleErrRT}, MinInterval: -1, RetryBase: -1, MaxRetries: 1})
	mbOK, _ := NewMusicBrainzClient(Options{BaseURL: "https://mb.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: mbOKRT}, MinInterval: -1, RetryBase: -1, MaxRetries: 1})
	if _, err := NewChainedClientWithProviders(appleOffline, mbOK).LookupAlbum(context.Background(), Query{Album: "江南", Artist: "林俊杰"}); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expected ErrOfflineOrUnavailable, got %v", err)
	}
	if mbCalled != 0 {
		t.Fatalf("fallback must NOT be called when primary fails offline (called=%d)", mbCalled)
	}

	// 2. Apple not_found + MusicBrainz 503 -> must fail closed.
	appleEmptyRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"resultCount":0,"results":[]}`))}, nil
	})
	mb503RT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`busy`))}, nil
	})
	appleEmpty, _ := NewAppleClient(Options{BaseURL: "https://apple.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: appleEmptyRT}, MinInterval: -1, RetryBase: -1, MaxRetries: 1})
	mb503, _ := NewMusicBrainzClient(Options{BaseURL: "https://mb.test", CacheDir: cacheDir, HTTPClient: &http.Client{Transport: mb503RT}, MinInterval: -1, RetryBase: -1, MaxRetries: 1})
	if _, err := NewChainedClientWithProviders(appleEmpty, mb503).LookupAlbum(context.Background(), Query{Album: "她说", Artist: "林俊杰"}); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expected ErrOfflineOrUnavailable on MusicBrainz 503, got %v", err)
	}
}

func TestMusicBrainz503BackoffAndCooldown(t *testing.T) {
	t.Run("defaults are 2s retry base and 3 retries", func(t *testing.T) {
		mb, err := NewMusicBrainzClient(Options{BaseURL: "https://mb.test", CacheDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if mb.retryBase != 2*time.Second || mb.maxRetries != 3 {
			t.Fatalf("got retryBase=%v maxRetries=%d, want 2s and 3", mb.retryBase, mb.maxRetries)
		}
	})

	t.Run("recovers after three 503s with 2s-4s-8s backoff", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var hits atomic.Int32
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if hits.Add(1) <= 3 {
					return &http.Response{
						StatusCode: http.StatusServiceUnavailable,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("busy")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"releases":[]}`)),
				}, nil
			})
			mb, err := NewMusicBrainzClient(Options{
				BaseURL:    "https://mb.test",
				CacheDir:   t.TempDir(),
				HTTPClient: &http.Client{Transport: rt},
			})
			if err != nil {
				t.Fatal(err)
			}
			mb.limiter = &rateLimiter{minInterval: defaultMBMinInterval}
			start := time.Now()
			_, _, err = mb.SearchReleaseCandidates(t.Context(), Query{Album: "Test", Artist: "Artist"})
			if err != nil {
				t.Fatalf("expected recovery on 4th attempt, got %v", err)
			}
			if hits.Load() != 4 {
				t.Fatalf("hits=%d, want 4", hits.Load())
			}
			if elapsed := time.Since(start); elapsed != 14*time.Second {
				t.Fatalf("elapsed=%v, want 14s (2s+4s+8s)", elapsed)
			}
		})
	})

	t.Run("exhausted 503 triggers ErrOfflineOrUnavailable and cools down shared limiter", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var hits atomic.Int32
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits.Add(1)
				h := make(http.Header)
				h.Set("Retry-After", "5")
				return &http.Response{
					StatusCode: http.StatusServiceUnavailable,
					Header:     h,
					Body:       io.NopCloser(strings.NewReader("busy")),
				}, nil
			})
			shared := &rateLimiter{minInterval: defaultMBMinInterval}
			mb, err := NewMusicBrainzClient(Options{
				BaseURL:    "https://mb.test",
				CacheDir:   t.TempDir(),
				HTTPClient: &http.Client{Transport: rt},
				RetryBase:  time.Second,
				MaxRetries: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			mb.limiter = shared

			start := time.Now()
			_, _, err = mb.SearchReleaseCandidates(t.Context(), Query{Album: "Fail", Artist: "Artist"})
			if !errors.Is(err, ErrOfflineOrUnavailable) {
				t.Fatalf("err=%v, want ErrOfflineOrUnavailable", err)
			}
			if hits.Load() != 2 {
				t.Fatalf("hits=%d, want 2", hits.Load())
			}
			// First 503 had Retry-After: 5 -> cooled down for 5s before retry.
			if elapsed := time.Since(start); elapsed < 5*time.Second {
				t.Fatalf("expected Retry-After 5s wait, got %v", elapsed)
			}
			// Sibling request must observe the cooldown left by the 2nd 503.
			waitStart := time.Now()
			if err := shared.waitInterval(t.Context(), 0); err != nil {
				t.Fatal(err)
			}
			if waited := time.Since(waitStart); waited < 4*time.Second {
				t.Fatalf("expected shared limiter cooldown after 503, waited only %v", waited)
			}
		})
	})
}
