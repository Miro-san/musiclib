package lookup

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Go 1.27's NewTestServer routes *all* hosts through its in-memory network.
// No listener, DNS, credentials, wall-clock sleeps or real provider access.
func fixtureOptions(t *testing.T, h http.HandlerFunc) Options {
	s := httptest.NewTestServer(t, h)
	return Options{BaseURL: "https://fixture.invalid", CacheDir: t.TempDir(), HTTPClient: s.Client()}
}

const (
	testMBID     = "e3544b10-99b6-44e3-9378-a29656a71234"
	groupFixture = `{"release-group-offset":0,"release-group-count":8,"release-groups":[
 {"id":"a","primary-type":"Album","secondary-types":[],"title":"First","first-release-date":"1994-03"},
 {"id":"b","primary-type":"Album","secondary-types":["Compilation","Live"],"title":"B"},
 {"id":"c","primary-type":"Album","secondary-types":["Soundtrack"],"title":"C"},
 {"id":"d","primary-type":"EP","secondary-types":[],"title":"D"},
 {"id":"e","primary-type":"Single","secondary-types":[],"title":"E"},
 {"id":"f","primary-type":"Album","secondary-types":["Live"],"title":"F"}
 ]}`
	groupLast = `{"release-group-offset":6,"release-group-count":8,"release-groups":[
 {"id":"a","primary-type":"Album","secondary-types":[],"title":"First"},
 {"id":"g","primary-type":"Album","secondary-types":[],"title":"Second","first-release-date":"2001"}
 ]}`
	graphFixture = `{"id":"e3544b10-99b6-44e3-9378-a29656a71234","title":"Recital","date":"2025-02-01","media":[
 {"position":1,"track-count":1,"tracks":[{"id":"t1","position":1,"number":"A1","title":"Medley","recording":{
 "id":"r1","title":"Session","first-release-date":"1995","relations":[
 {"target-type":"artist","type":"conductor","artist":{"id":"a1","name":"Maestro"}},
 {"target-type":"artist","type":"performing orchestra","artist":{"id":"a2","name":"Players"}},
 {"target-type":"artist","type":"instrument","artist":{"id":"a3","name":"Soloist"},"attributes":["solo","piano"]},
 {"target-type":"work","type":"performance","begin":"1981-04","end":"1981-05","work":{"id":"w1","title":"Theme, BWV 988","relations":[
 {"target-type":"artist","type":"composer","artist":{"id":"a4","name":"Composer"}}]}},
 {"target-type":"work","type":"performance","begin":"1981","work":{"id":"w2","title":"Finale","relations":[
 {"target-type":"series","type":"part of","series":{"type":"Catalogue","name":"Catalogue"},"attributes":["number"],"attribute-values":{"number":"op. 68"}}]}}
 ]}}]},
 {"position":2,"track-count":1,"tracks":[{"id":"t2","position":1,"number":"1","title":"Andante","recording":{
 "id":"r2","title":"Andante","first-release-date":"1993","relations":[
 {"target-type":"work","type":"performance","begin":null,"work":{"id":"w3","title":"Symphony, K. 550: II"}}]}}]}]}`
	searchFixture = `{"pagination":{"page":1,"pages":2,"items":105,"per_page":100},"results":[
 {"type":"release","id":101,"master_id":707,"title":"Artist - Album","year":"1999","label":["Label B"],"catno":"B-01","format":["Vinyl","LP"],"barcode":["001234"]},
 {"type":"release","id":102,"title":"Artist - Album","year":"2001","label":["Label B"],"format":["CD","Album"],"barcode":["001234"]},
 {"type":"release","id":103,"title":"Download","format":["File","FLAC","Album"]},
 {"type":"master","id":104,"title":"Album","format":["CD"]}]}`
	discFixture = `{"id":101,"master_id":707,"title":"Album","artists":[{"name":"Artist","id":4}],"country":"US","year":1999,
 "labels":[{"id":5,"name":"Label B","catno":"B-01"},{"id":6,"name":"Label C","catno":"C-02"}],
 "formats":[{"name":"Vinyl","qty":"2","descriptions":["LP","Reissue"]}],
 "notes":"Gatefold","companies":[{"entity_type_name":"Pressed By","name":"Plant","id":71}],
 "identifiers":[{"type":"Barcode","value":"001234"},{"type":"Matrix / Runout","value":"B01-A"}],
 "images":[{"type":"secondary","uri":"https://images.invalid/back"},{"type":"primary","uri":"https://images.invalid/front"}],
 "extraartists":[{"name":"Producer","role":"Produced By"}],
 "tracklist":[{"position":"A1","type_":"index","title":"Suite","sub_tracks":[
 {"type_":"track","position":"A1a","title":"Intro","duration":"1:10","extraartists":[{"name":"Guest","role":"Voice"}]}]}]}`
)

func TestStudioDiscography(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			q := r.URL.Query()
			if r.Method != "GET" || r.URL.Path != "/ws/2/release-group" || q.Get("artist") != testMBID || q.Get("type") != "album" || q.Get("fmt") != "json" || q.Get("limit") != "100" || !strings.Contains(r.UserAgent(), "github.com/Miro-san/musiclib") {
				t.Errorf("bad request: %v", r)
			}
			switch q.Get("offset") {
			case "0":
				fmt.Fprint(w, groupFixture)
			case "6":
				fmt.Fprint(w, groupLast)
			default:
				t.Errorf("unexpected offset %s", q.Get("offset"))
			}
		})
		o.MinInterval = -1
		c, err := NewMusicBrainzClient(o)
		if err != nil {
			t.Fatal(err)
		}
		if c.limiter != musicBrainzLimit || c.limiter.minInterval < time.Second {
			t.Fatal("client bypasses shared budget")
		}
		c.limiter = &rateLimiter{minInterval: defaultMBMinInterval}
		start := time.Now()
		d, err := c.GetArtistStudioDiscography(t.Context(), testMBID)
		if err != nil || len(d.Albums) != 2 || d.Albums[0].FirstReleaseDate != "1994-03" || d.Albums[1].MBID != "g" || len(d.Evidence) != 2 || time.Since(start) < time.Second {
			t.Fatalf("discography: %+v, %v", d.Albums, err)
		}
		o.Offline = true
		cached, _ := NewMusicBrainzClient(o)
		got, err := cached.GetArtistStudioDiscography(t.Context(), testMBID)
		if err != nil || !got.Evidence[1].FromCache || hits.Load() != 2 {
			t.Fatalf("cached pages: %v", err)
		}
		if err := os.Remove(c.cache.entryPath(ProviderMusicBrainz, d.Evidence[1].URL)); err != nil {
			t.Fatal(err)
		}
		partial, err := cached.GetArtistStudioDiscography(t.Context(), testMBID)
		if !errors.Is(err, ErrOfflineOrUnavailable) || len(partial.Albums) != 0 || hits.Load() != 2 {
			t.Fatal("returned partial discography")
		}
	})
}

func TestClassicalGraph(t *testing.T) {
	o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
		for _, inc := range []string{"recordings", "recording-level-rels", "work-rels", "work-level-rels", "artist-rels", "series-rels"} {
			if !strings.Contains(r.URL.Query().Get("inc"), inc) {
				t.Errorf("missing %s", inc)
			}
		}
		if r.URL.Path != "/ws/2/release/"+testMBID {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, graphFixture)
	})
	c, _ := NewMusicBrainzClient(o)
	c.limiter = &rateLimiter{}
	g, err := c.GetReleaseGraph(t.Context(), testMBID)
	if err != nil || len(g.Tracks) != 2 || g.Tracks[1].Disc != 2 || g.Tracks[0].Number != "A1" || string(g.Evidence.RawJSON) != graphFixture {
		t.Fatalf("graph: %v", err)
	}
	a, b := g.Tracks[0].Recording, g.Tracks[1].Recording
	if a.RecordingYear != 1981 || b.RecordingYear != 0 || a.Credits[0].Role != "conductor" || a.Credits[1].Role != "performing orchestra" || a.Credits[2].Attributes[0] != "solo" || a.Works[0].Credits[0].Role != "composer" {
		t.Fatalf("recording: %+v", a)
	}
	if len(a.Works) != 2 || a.Works[0].Catalogues[0] != (Catalogue{"BWV", "988", "title"}) || a.Works[1].Catalogues[0] != (Catalogue{"Op.", "68", "series"}) || b.Works[0].Catalogues[0] != (Catalogue{"K.", "550", "title"}) {
		t.Fatal("wrong catalogues")
	}
}

func TestDiscogsEditions(t *testing.T) {
	queries := []struct {
		q    DiscogsQuery
		want string
	}{
		{DiscogsQuery{Barcode: "001234"}, "barcode=001234"},
		{DiscogsQuery{CatNo: "B-01", Label: "Label B"}, "catno=B-01&label=Label+B"},
		{DiscogsQuery{Artist: "A & B", Title: "Edition / 2"}, "artist=A+%26+B&release_title=Edition+%2F+2"},
	}
	for _, tc := range queries {
		t.Run(tc.want, func(t *testing.T) {
			o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
				v := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/database/search" || v.Get("type") != "release" || v.Get("page") != "1" || r.Header.Get("Authorization") != "Discogs token=fixture-token" {
					t.Error("wrong search or authorization")
				}
				v.Del("type")
				v.Del("page")
				v.Del("per_page")
				if v.Encode() != tc.want {
					t.Errorf("got %s", v.Encode())
				}
				fmt.Fprint(w, searchFixture)
			})
			c, err := NewDiscogsClient(o, "fixture-token")
			if err != nil {
				t.Fatal(err)
			}
			c.limiter = &rateLimiter{}
			p, err := c.SearchReleases(t.Context(), tc.q)
			if err != nil || len(p.Candidates) != 2 || p.Candidates[0].ID != 101 || p.Candidates[0].MasterID != 707 || p.Candidates[1].MasterID != 0 || p.Candidates[1].ID != 102 || p.Pages != 2 || strings.Contains(p.Evidence.URL, "fixture-token") {
				t.Fatalf("search: %+v, %v", p.Candidates, err)
			}
			if _, err = c.SearchReleases(t.Context(), DiscogsQuery{CatNo: "bad"}); err == nil {
				t.Fatal("accepted unpaired catno")
			}
		})
	}
}

func TestDiscogsEvidenceAndOffline(t *testing.T) {
	var hits atomic.Int32
	o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/releases/101" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, discFixture)
	})
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	o.CacheTTL = time.Hour
	o.Now = func() time.Time { return now }
	c, _ := NewDiscogsClient(o, "")
	c.limiter = &rateLimiter{}
	d, err := c.GetRelease(t.Context(), 101)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != 101 || d.MasterID != 707 || d.Country != "US" || d.PressingCountry != "" || d.Companies[0].Role != "Pressed By" || d.Identifiers[1].Value != "B01-A" || d.Labels[1].CatNo != "C-02" || d.Year != 1999 || d.Formats[0].Quantity != "2" || d.Tracks[0].SubTracks[0].Credits[0].Name != "Guest" || d.Credits[0].Name != "Producer" || d.Notes != "Gatefold" || d.CoverURL != "https://images.invalid/front" {
		t.Fatalf("release: %+v", d)
	}
	if string(d.Evidence.RawJSON) != discFixture || d.Evidence.PayloadSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(discFixture))) {
		t.Fatal("lost raw evidence")
	}
	o.Offline = true
	offline, _ := NewDiscogsClient(o, "")
	cached, err := offline.GetRelease(t.Context(), 101)
	if err != nil || !cached.Evidence.FromCache || !cached.Evidence.FetchedAt.Equal(now) {
		t.Fatal("not cached")
	}
	now = now.Add(time.Hour)
	if _, err = offline.GetRelease(t.Context(), 101); !errors.Is(err, ErrOfflineOrUnavailable) || hits.Load() != 1 {
		t.Fatal("stale offline hit")
	}
	if _, err = c.GetRelease(t.Context(), 101); err != nil || hits.Load() != 2 {
		t.Fatal("failed refresh")
	}
	path := c.cache.entryPath(ProviderDiscogs, d.Evidence.URL)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var entry cacheEntry
	if err = json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	entry.PayloadSHA256 = "corrupt"
	data, _ = json.Marshal(entry)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = offline.GetRelease(t.Context(), 101); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatal("accepted corrupt cache")
	}
}

func TestDiscogsRetryAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
			switch hits.Add(1) {
			case 1:
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(429)
			case 2:
				w.Header().Set("Retry-After", time.Now().Add(7*time.Second).UTC().Format(http.TimeFormat))
				w.WriteHeader(429)
			default:
				fmt.Fprint(w, discFixture)
			}
		})
		c, _ := NewDiscogsClient(o, "")
		c.limiter = &rateLimiter{minInterval: 3 * time.Second}
		start := time.Now()
		d, err := c.GetRelease(t.Context(), 101)
		if err != nil || d.ID != 101 || hits.Load() != 3 || time.Since(start) != 12*time.Second {
			t.Fatalf("retry: %v, %v", err, time.Since(start))
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err = c.GetRelease(ctx, 102)
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrOfflineOrUnavailable) || hits.Load() != 3 {
			t.Fatalf("cancel: %v", err)
		}
	})
}

func TestSourceFailsClosed(t *testing.T) {
	for _, status := range []int{200, 302, 401, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var hits atomic.Int32
			o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Location", "https://other.invalid/")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"id":102,"title":"wrong","tracklist":[]}`)
			})
			o.MaxRetries = 1
			o.RetryBase = -1
			c, _ := NewDiscogsClient(o, "test-secret")
			c.limiter = &rateLimiter{}
			for range 2 {
				if _, err := c.GetRelease(t.Context(), 101); !errors.Is(err, ErrOfflineOrUnavailable) || strings.Contains(err.Error(), "test-secret") {
					t.Fatalf("unexpected failure: %v", err)
				}
			}
			want := int32(2)
			if status == 429 || status == 503 {
				want = 4
			}
			if hits.Load() != want {
				t.Fatalf("attempts %d want %d", hits.Load(), want)
			}
		})
	}
}

func TestOfflineChainAndInvalidInputs(t *testing.T) {
	o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected HTTP request") })
	o.Offline = true
	chain, err := NewChainedClient(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chain.LookupAlbum(t.Context(), Query{Album: "No cache"}); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatal(err)
	}
	mb, _ := NewMusicBrainzClient(o)
	if _, err := mb.GetReleaseGraph(t.Context(), testMBID); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatal(err)
	}
	if _, err := mb.GetArtistStudioDiscography(t.Context(), "../bad"); err == nil || errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatal("invalid MBID")
	}
	dc, _ := NewDiscogsClient(o, "")
	if dc.cache.ttl != 6*time.Hour {
		t.Error("unexpected TTL")
	}
	if _, err := dc.SearchReleases(t.Context(), DiscogsQuery{Barcode: "abc", Artist: "mix"}); err == nil || errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatal("mixed hints")
	}
}

func TestMusicBrainzSharedPacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
			if hits.Add(1) == 1 {
				w.WriteHeader(429)
				return
			}
			fmt.Fprint(w, graphFixture)
		})
		a, _ := NewMusicBrainzClient(o)
		b, _ := NewMusicBrainzClient(o)
		if a.limiter != b.limiter {
			t.Fatal("missing shared limiter")
		}
		// Use a fresh clock domain, isolated from other tests.
		a.limiter = &rateLimiter{minInterval: a.limiter.minInterval}
		b.limiter = a.limiter
		b.cache.dir = t.TempDir()
		start := time.Now()
		if _, err := a.GetReleaseGraph(t.Context(), testMBID); err != nil {
			t.Fatal(err)
		}
		if _, err := b.GetReleaseGraph(t.Context(), testMBID); err != nil {
			t.Fatal(err)
		}
		if hits.Load() != 3 || time.Since(start) < 2*defaultMBMinInterval {
			t.Fatalf("pacing: %v", time.Since(start))
		}
	})
}

func TestSearchArtistsAndGraphArtistCredits(t *testing.T) {
	var hits atomic.Int32
	graphWithCredits := `{"id":"e3544b10-99b6-44e3-9378-a29656a71234","title":"Album","date":"1997","artist-credit":[{"name":"David Tao","artist":{"id":"11111111-1111-4111-8111-111111111111","name":"David Tao"}}],"media":[{"position":1,"track-count":1,"tracks":[{"id":"t1","position":1,"number":"1","title":"Track 1","recording":{"id":"r1","title":"Track 1","relations":[]}}]}]}`
	artistSearchResp := `{"artists":[{"id":"11111111-1111-4111-8111-111111111111","name":"David Tao","sort-name":"Tao, David","disambiguation":"Taiwanese singer","score":100,"aliases":[{"name":"陶喆"}]}]}`
	o := fixtureOptions(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/ws/2/release/" + testMBID:
			fmt.Fprint(w, graphWithCredits)
		case "/ws/2/artist/":
			if !strings.Contains(r.URL.Query().Get("query"), `artist:"David Tao"`) {
				t.Errorf("unexpected query: %s", r.URL.Query().Get("query"))
			}
			fmt.Fprint(w, artistSearchResp)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	})
	c, err := NewMusicBrainzClient(o)
	if err != nil {
		t.Fatal(err)
	}
	c.limiter = &rateLimiter{}

	g, err := c.GetReleaseGraph(t.Context(), testMBID)
	if err != nil {
		t.Fatalf("GetReleaseGraph: %v", err)
	}
	if len(g.Artists) != 1 || g.Artists[0].MBID != "11111111-1111-4111-8111-111111111111" || g.Artists[0].Name != "David Tao" {
		t.Fatalf("unexpected graph artists: %+v", g.Artists)
	}

	cands, ev, err := c.SearchArtists(t.Context(), "David Tao")
	if err != nil {
		t.Fatalf("SearchArtists: %v", err)
	}
	if len(cands) != 1 || cands[0].Score != 100 || len(cands[0].Aliases) != 1 || cands[0].Aliases[0] != "陶喆" || ev.FromCache {
		t.Fatalf("unexpected artist search: cands=%+v ev=%+v", cands, ev)
	}

	o.Offline = true
	offlineClient, _ := NewMusicBrainzClient(o)
	cachedCands, cachedEv, err := offlineClient.SearchArtists(t.Context(), "David Tao")
	if err != nil || !cachedEv.FromCache || len(cachedCands) != 1 || hits.Load() != 2 {
		t.Fatalf("offline cached SearchArtists: cands=%+v ev=%+v err=%v hits=%d", cachedCands, cachedEv, err, hits.Load())
	}
	if _, _, err := offlineClient.SearchArtists(t.Context(), "Missing Artist"); !errors.Is(err, ErrOfflineOrUnavailable) {
		t.Fatalf("offline miss err = %v, want ErrOfflineOrUnavailable", err)
	}
}
