package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestAppleClientExactIDAndCacheHit(t *testing.T) {
	var hits atomic.Int32
	offline := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if offline {
			return nil, errors.New("network offline")
		}
		hits.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/lookup") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		return fakeHTTPResponse(http.StatusOK, `{
			"resultCount": 1,
			"results": [{
				"wrapperType": "collection",
				"collectionId": 123456,
				"collectionName": "再想想",
				"artistName": "宋冬野",
				"releaseDate": "2026-06-29T07:00:00Z",
				"trackCount": 11,
				"country": "JPN"
			}]
		}`), nil
	})

	cacheDir := t.TempDir()
	client, err := NewAppleClient(Options{
		BaseURL:     "https://apple.test",
		CacheDir:    cacheDir,
		HTTPClient:  &http.Client{Transport: rt},
		MinInterval: -1,
		RetryBase:   -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.LookupAlbum(context.Background(), Query{
		Album:         "再想想",
		Artist:        "宋冬野",
		TrackCount:    11,
		ITunesAlbumID: "123456",
		Countries:     []string{"jp"},
	})
	if err != nil {
		t.Fatalf("LookupAlbum: %v", err)
	}
	if res.Status != StatusUnique || res.FromCache || res.Best == nil || res.Best.ReleaseYear != 2026 {
		t.Fatalf("unexpected result: %+v", res)
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(res.EvidenceJSON), &ev); err != nil {
		t.Fatalf("invalid evidence_json: %v", err)
	}
	if ev["provider"] != "apple" || ev["payload_sha256"] == "" {
		t.Fatalf("evidence missing fields: %+v", ev)
	}

	// Go offline: second lookup must hit standalone file cache.
	offline = true
	res2, err := client.LookupAlbum(context.Background(), Query{
		Album:         "再想想",
		Artist:        "宋冬野",
		TrackCount:    11,
		ITunesAlbumID: "123456",
		Countries:     []string{"jp"},
	})
	if err != nil {
		t.Fatalf("cached LookupAlbum failed: %v", err)
	}
	if !res2.FromCache || hits.Load() != 1 {
		t.Fatalf("expected cache hit with 1 HTTP call, got FromCache=%v hits=%d", res2.FromCache, hits.Load())
	}
}

func TestAppleClientSearchAmbiguousAndNotFound(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		term := r.URL.Query().Get("term")
		if strings.Contains(term, "重复专辑") {
			return fakeHTTPResponse(http.StatusOK, `{
				"resultCount": 2,
				"results": [
					{"wrapperType":"collection","collectionId":1,"collectionName":"重复专辑","artistName":"测试艺人","releaseDate":"2004-01-01T00:00:00Z","trackCount":10,"country":"TWN"},
					{"wrapperType":"collection","collectionId":2,"collectionName":"重复专辑","artistName":"测试艺人","releaseDate":"2014-01-01T00:00:00Z","trackCount":10,"country":"TWN"}
				]
			}`), nil
		}
		return fakeHTTPResponse(http.StatusOK, `{"resultCount": 0, "results": []}`), nil
	})

	client, err := NewAppleClient(Options{
		BaseURL:     "https://apple.test",
		CacheDir:    t.TempDir(),
		HTTPClient:  &http.Client{Transport: rt},
		MinInterval: -1,
		RetryBase:   -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	resAmb, err := client.LookupAlbum(context.Background(), Query{Album: "重复专辑", Artist: "测试艺人", TrackCount: 10, Countries: []string{"tw"}})
	if err != nil || resAmb.Status != StatusAmbiguous || len(resAmb.Candidates) != 2 {
		t.Fatalf("expected ambiguous(2), got res=%+v err=%v", resAmb, err)
	}
	resNone, err := client.LookupAlbum(context.Background(), Query{Album: "不存在专辑", Countries: []string{"cn"}})
	if err != nil || resNone.Status != StatusNotFound {
		t.Fatalf("expected not_found, got res=%+v err=%v", resNone, err)
	}

	// Wrong-artist collision must be rejected as not_found (prevents "她说" -> unrelated singer).
	rtWrong := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return fakeHTTPResponse(http.StatusOK, `{
			"resultCount": 1,
			"results": [
				{"wrapperType":"collection","collectionId":999,"collectionName":"她说","artistName":"无关歌手","releaseDate":"2023-01-01T00:00:00Z","trackCount":2,"country":"TWN"}
			]
		}`), nil
	})
	wrongClient, err := NewAppleClient(Options{
		BaseURL:     "https://apple.test",
		CacheDir:    t.TempDir(),
		HTTPClient:  &http.Client{Transport: rtWrong},
		MinInterval: -1,
		RetryBase:   -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	resWrong, err := wrongClient.LookupAlbum(context.Background(), Query{Album: "她说 概念自选集", Artist: "林俊杰", TrackCount: 13, Countries: []string{"tw"}})
	if err != nil || resWrong.Status != StatusNotFound {
		t.Fatalf("wrong artist should be rejected as not_found, got res=%+v err=%v", resWrong, err)
	}
}

func TestAppleClientOfflineAndExpiredCacheFailClosed(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return fakeHTTPResponse(http.StatusInternalServerError, "down"), nil
	})

	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	cacheDir := t.TempDir()
	client, err := NewAppleClient(Options{
		BaseURL:     "https://apple.test",
		CacheDir:    cacheDir,
		CacheTTL:    time.Hour,
		HTTPClient:  &http.Client{Transport: rt},
		MinInterval: -1,
		RetryBase:   time.Millisecond,
		MaxRetries:  1,
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	// HTTP 500 exhausted -> ErrOfflineOrUnavailable.
	if _, err := client.LookupAlbum(context.Background(), Query{Album: "江南", Countries: []string{"cn"}}); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("HTTP 500 err = %v, want ErrOfflineOrUnavailable", err)
	}

	// Expired cache while server is offline must NOT serve stale data.
	urlKey := "https://apple.test/search?term=%E6%B1%9F%E5%8D%97&media=music&entity=album&limit=10&country=cn"
	_, _ = client.cache.put(ProviderApple, urlKey, []byte(`{"resultCount":1,"results":[{"wrapperType":"collection","collectionId":9,"collectionName":"江南","artistName":"林俊杰","releaseDate":"2004-06-04T00:00:00Z","trackCount":15}]}`), now.Add(-2*time.Hour))
	if _, err := client.LookupAlbum(context.Background(), Query{Album: "江南", Countries: []string{"cn"}}); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expired cache offline err = %v, want ErrOfflineOrUnavailable", err)
	}
}

func TestAppleClientStorefrontFallbackAndCache(t *testing.T) {
	var called []string
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		ct := r.URL.Query().Get("country")
		called = append(called, ct)
		if ct == "de" {
			return fakeHTTPResponse(http.StatusOK, `{
				"resultCount": 1,
				"results": [{
					"wrapperType": "collection",
					"collectionId": 4242,
					"collectionName": "In Aller Stille",
					"artistName": "Die Toten Hosen",
					"releaseDate": "2008-11-14T08:00:00Z",
					"trackCount": 13,
					"country": "DEU",
					"artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/Music/100x100bb.jpg"
				}]
			}`), nil
		}
		return fakeHTTPResponse(http.StatusOK, `{"resultCount": 0, "results": []}`), nil
	})

	client, err := NewAppleClient(Options{
		BaseURL:     "https://apple.test",
		CacheDir:    t.TempDir(),
		HTTPClient:  &http.Client{Transport: rt},
		MinInterval: -1,
		RetryBase:   -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Single storefront override via Query.Country.
	singleRes, err := client.LookupAlbum(context.Background(), Query{
		Album:   "In Aller Stille",
		Artist:  "Die Toten Hosen",
		Country: "de",
	})
	if err != nil || singleRes.Status != StatusUnique || singleRes.Best == nil || singleRes.Best.CollectionID != 4242 {
		t.Fatalf("Query.Country lookup failed: res=%+v err=%v", singleRes, err)
	}
	if len(called) != 1 || called[0] != "de" {
		t.Fatalf("expected single 'de' call, got %v", called)
	}

	// Fallback stops immediately at 'de' without querying 'jp' or 'gb', and hits cache for 'de'.
	called = nil
	res, err := client.LookupAlbumAcrossStorefronts(context.Background(), Query{
		Album:  "In Aller Stille",
		Artist: "Die Toten Hosen",
	})
	if err != nil || res.Status != StatusUnique || res.Best == nil || res.Best.ArtworkURL == "" {
		t.Fatalf("LookupAlbumAcrossStorefronts failed: res=%+v err=%v", res, err)
	}
	if !res.FromCache {
		t.Fatalf("expected 'de' storefront hit to reuse file cache")
	}
	if len(called) != 1 || called[0] != "us" {
		t.Fatalf("expected only 'us' HTTP call before cached 'de' hit, got %v", called)
	}

	// SearchAlbumStorefront returns parsed candidates and reuses cache.
	cands, fromCache, err := client.SearchAlbumStorefront(context.Background(), "In Aller Stille", "Die Toten Hosen", "DE")
	if err != nil || !fromCache || len(cands) != 1 || cands[0].ArtworkURL == "" {
		t.Fatalf("SearchAlbumStorefront failed: cands=%+v fromCache=%v err=%v", cands, fromCache, err)
	}

	// HTTP 429 fails closed with ErrOfflineOrUnavailable.
	rlClient, err := NewAppleClient(Options{
		BaseURL:  "https://apple.test",
		CacheDir: t.TempDir(),
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return fakeHTTPResponse(http.StatusTooManyRequests, "limit"), nil
		})},
		MinInterval: -1,
		RetryBase:   time.Millisecond,
		MaxRetries:  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rlClient.SearchAlbumStorefront(context.Background(), "In Aller Stille", "Die Toten Hosen", "de"); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expected ErrOfflineOrUnavailable on 429, got %v", err)
	}
}
