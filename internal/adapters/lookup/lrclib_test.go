package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLRCLIBExactHitAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/get" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":           1,
			"trackName":    "First Love",
			"artistName":   "Hikaru Utada",
			"albumName":    "First Love",
			"duration":     258.0,
			"instrumental": false,
			"plainLyrics":  "最後のキスは",
			"syncedLyrics": "[00:01.00]最後のキスは",
		})
	}))

	cacheDir := t.TempDir()
	client, err := NewLRCLIBClient(Options{
		BaseURL:     "https://lrclib.fixture.invalid",
		CacheDir:    cacheDir,
		HTTPClient:  srv.Client(),
		MinInterval: time.Millisecond,
		RetryBase:   time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	q := LRCLIBQuery{Artist: "Hikaru Utada", Track: "First Love", Album: "First Love", DurationSec: 260}
	res, err := client.LookupTrackLyrics(context.Background(), q)
	if err != nil {
		t.Fatalf("LookupTrackLyrics: %v", err)
	}
	if res.Status != LRCLIBStatusMatched || res.MatchMethod != "get" || res.FromCache || res.SyncedLyrics == "" {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Second call hits cache offline.
	offClient, err := NewLRCLIBClient(Options{BaseURL: "https://lrclib.fixture.invalid", CacheDir: cacheDir, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := offClient.LookupTrackLyrics(context.Background(), q)
	if err != nil || !res2.FromCache || res2.Status != LRCLIBStatusMatched || hits.Load() != 1 {
		t.Fatalf("cached lookup = (%+v, %v), hits=%d", res2, err, hits.Load())
	}
}

func TestLRCLIBSearchFallbackDurationAndInstrumental(t *testing.T) {
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			w.WriteHeader(http.StatusNotFound)
		case "/api/search":
			track := r.URL.Query().Get("track_name")
			switch track {
			case "Hero":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id": 10, "trackName": "Hero", "artistName": "David Bowie",
						"duration": 200.0, "plainLyrics": "plain closer", "syncedLyrics": "",
					},
					{
						"id": 11, "trackName": "Hero", "artistName": "David Bowie",
						"duration": 204.0, "plainLyrics": "synced wins", "syncedLyrics": "[00:01.00]synced wins",
					},
					{
						"id": 12, "trackName": "Hero", "artistName": "Wrong Artist",
						"duration": 201.0, "syncedLyrics": "[00:01.00]wrong",
					},
				})
			case "Far":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id": 20, "trackName": "Far", "artistName": "Artist",
						"duration": 210.0, "syncedLyrics": "[00:01.00]too far",
					},
				})
			case "Intro":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id": 30, "trackName": "Intro", "artistName": "Artist",
						"duration": 90.0, "instrumental": true,
					},
				})
			default:
				_ = json.NewEncoder(w).Encode([]map[string]any{})
			}
		}
	}))

	client, err := NewLRCLIBClient(Options{
		BaseURL: "https://lrclib.fixture.invalid", CacheDir: t.TempDir(), HTTPClient: srv.Client(), MinInterval: time.Millisecond, RetryBase: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Strips "(Remastered)" and prefers syncedLyrics within 5s tolerance.
	res, err := client.LookupTrackLyrics(context.Background(), LRCLIBQuery{
		Artist: "David Bowie", Track: "Hero (2017 Remaster)", Album: "Heroes", DurationSec: 201,
	})
	if err != nil || res.Status != LRCLIBStatusMatched || res.MatchMethod != "search" || res.PlainLyrics != "synced wins" {
		t.Fatalf("search fallback = (%+v, %v)", res, err)
	}

	// Duration difference > 5s rejected.
	far, err := client.LookupTrackLyrics(context.Background(), LRCLIBQuery{
		Artist: "Artist", Track: "Far", Album: "A", DurationSec: 200,
	})
	if err != nil || far.Status != LRCLIBStatusNotFound {
		t.Fatalf("expected duration reject not_found, got (%+v, %v)", far, err)
	}

	// Instrumental marked clearly and skipped.
	inst, err := client.LookupTrackLyrics(context.Background(), LRCLIBQuery{
		Artist: "Artist", Track: "Intro", Album: "A", DurationSec: 91,
	})
	if err != nil || inst.Status != LRCLIBStatusInstrumental {
		t.Fatalf("expected instrumental, got (%+v, %v)", inst, err)
	}
}

func TestLRCLIBOfflineFailClosed(t *testing.T) {
	client, err := NewLRCLIBClient(Options{CacheDir: t.TempDir(), Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.LookupTrackLyrics(context.Background(), LRCLIBQuery{
		Artist: "A", Track: "T", Album: "Al", DurationSec: 180,
	})
	if !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("expected ErrOfflineOrUnavailable, got %v", err)
	}
}

func TestStripTrackEditionSuffixes(t *testing.T) {
	cases := map[string]string{
		"Heroes (2017 Remaster)": "Heroes",
		"Song [Live]":            "Song",
		"Track - Radio Edit":     "Track",
		"Ordinary Song":          "Ordinary Song",
	}
	for in, want := range cases {
		if got := StripTrackEditionSuffixes(in); got != want {
			t.Errorf("StripTrackEditionSuffixes(%q) = %q, want %q", in, got, want)
		}
	}
}
