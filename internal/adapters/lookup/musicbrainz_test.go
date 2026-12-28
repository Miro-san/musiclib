package lookup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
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
