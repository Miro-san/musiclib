package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/storage"
)

func TestGalleryEnrichBatchEndToEndMocked(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "batch.db")
	cacheDir := t.TempDir()

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("exec %s: %v", q, err)
		}
	}
	const ts = "2026-12-29T12:00:00Z"

	// Artists & releases:
	// 1. rel-mb: has MusicBrainz ID, local duration tracklist, Japanese lyrics to fetch & translate.
	// 2. rel-auto: no external ID, unique MB auto-match candidate.
	// 3. rel-ambig: no external ID, ambiguous MB auto-match -> needs_review.
	// 4. rel-zh: has local Chinese lyrics -> translation skipped.
	// 5. rel-class: classical repertoire -> skipped by default for lyrics/translation.
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-jp', 'Utada Hikaru', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-zh', '林俊杰', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-cl', 'Glenn Gould', 1, ?, ?)`, ts, ts)

	addRel := func(id, title, artID string, year int, kind string) {
		exec(`INSERT INTO releases (id, title, release_year, year_precision, status, version, created_at, updated_at) VALUES (?, ?, ?, 'exact', 'confirmed', 1, ?, ?)`, id, title, year, ts, ts)
		exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', (SELECT canonical_name FROM artists WHERE id = ?))`, id, artID, artID)
		exec(`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES (?, ?, ?, 'active', 1, ?, ?)`, "ci-"+id, id, kind, ts, ts)
	}
	addRel("rel-mb", "First Love", "art-jp", 1999, "digital")
	addRel("rel-auto", "Unique Album", "art-jp", 2001, "digital")
	addRel("rel-ambig", "Ambig Album", "art-jp", 2002, "digital")
	addRel("rel-zh", "江南", "art-zh", 2004, "digital")
	addRel("rel-class", "Goldberg", "art-cl", 1981, "physical")

	exec(`INSERT INTO external_identities (id, provider, entity_type, entity_id, external_id, status, first_seen_at, created_at, updated_at)
	      VALUES ('ext-1', 'musicbrainz', 'release', 'rel-mb', '11111111-1111-4111-8111-111111111111', 'active', ?, ?, ?)`, ts, ts, ts)

	gStore := storage.NewGalleryStore(db)
	tlMB := `[{"disc_number":1,"track_number":1,"title":"First Love","duration":"4:18"},{"disc_number":1,"track_number":2,"title":"Manual Track","duration":"3:00"}]`
	tlAuto := `[{"disc_number":1,"track_number":1,"title":"Auto Song","duration":"3:30"}]`
	tlZH := `[{"disc_number":1,"track_number":1,"title":"江南","duration":"4:28"}]`
	tlCL := `[{"disc_number":1,"track_number":1,"title":"Aria","duration":"3:05"}]`
	srcLocal := "local_audio"
	for _, item := range []struct{ id, tl, rep string }{
		{"rel-mb", tlMB, "pop"},
		{"rel-auto", tlAuto, "pop"},
		{"rel-zh", tlZH, "pop"},
		{"rel-class", tlCL, "classical"},
	} {
		tl := item.tl
		if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
			ReleaseID: item.id, TracklistJSON: &tl, ArchiveSource: &srcLocal,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := gStore.SetReleaseRepertoire(ctx, item.id, item.rep); err != nil {
			t.Fatal(err)
		}
	}
	// Pre-populate manual lyrics on rel-mb track 2 (must NEVER be overwritten by LRCLIB).
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "lyr-manual", ReleaseID: "rel-mb", DiscNumber: 1, TrackNumber: 2, PlainText: "Manual English line", Source: "manual",
	}); err != nil {
		t.Fatal(err)
	}
	// Pre-populate Chinese lyrics on rel-zh track 1 (must be skipped by translator).
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "lyr-zh", ReleaseID: "rel-zh", DiscNumber: 1, TrackNumber: 1, PlainText: "风到这里就是粘", SyncedLRC: "[00:01.00]风到这里就是粘", Source: "local_file",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Mock MusicBrainz, LRCLIB, and OpenAI-compatible translate endpoints via in-memory httptest.NewTestServer.
	var translateCalls atomic.Int32
	mockSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "mb.fixture.invalid":
			switch r.URL.Path {
			case "/ws/2/release/11111111-1111-4111-8111-111111111111":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "11111111-1111-4111-8111-111111111111", "title": "First Love", "date": "1999-03-10",
					"media": []map[string]any{{
						"position": 1, "track-count": 2,
						"tracks": []map[string]any{
							{"position": 1, "number": "1", "id": "t1", "title": "First Love", "recording": map[string]any{"id": "r1", "title": "First Love", "relations": []map[string]any{{"target-type": "artist", "type": "producer", "artist": map[string]any{"id": "a1", "name": "Prod A"}}}}},
							{"position": 2, "number": "2", "id": "t2", "title": "Manual Track", "recording": map[string]any{"id": "r2", "title": "Manual Track"}},
						},
					}},
				})
			case "/ws/2/release/22222222-2222-4222-8222-222222222222":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "22222222-2222-4222-8222-222222222222", "title": "Unique Album", "date": "2001",
					"media": []map[string]any{{
						"position": 1, "track-count": 1,
						"tracks": []map[string]any{
							{"position": 1, "number": "1", "id": "t3", "title": "Auto Song", "recording": map[string]any{"id": "r3", "title": "Auto Song"}},
						},
					}},
				})
			case "/ws/2/release/":
				q := r.URL.Query().Get("query")
				switch q {
				case `release:"Unique Album" AND artist:"Utada Hikaru"`:
					_ = json.NewEncoder(w).Encode(map[string]any{"releases": []map[string]any{
						{"id": "22222222-2222-4222-8222-222222222222", "title": "Unique Album", "date": "2001", "track-count": 1, "artist-credit": []map[string]any{{"name": "Utada Hikaru"}}},
					}})
				case `release:"Ambig Album" AND artist:"Utada Hikaru"`:
					_ = json.NewEncoder(w).Encode(map[string]any{"releases": []map[string]any{
						{"id": "33333333-3333-4333-8333-333333333333", "title": "Ambig Album", "date": "2002", "track-count": 5, "artist-credit": []map[string]any{{"name": "Utada Hikaru"}}},
						{"id": "44444444-4444-4444-8444-444444444444", "title": "Ambig Album", "date": "2002", "track-count": 5, "artist-credit": []map[string]any{{"name": "Utada Hikaru"}}},
					}})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{"releases": []map[string]any{}})
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "lrclib.fixture.invalid":
			if r.URL.Path == "/api/get" && r.URL.Query().Get("track_name") == "First Love" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 1, "trackName": "First Love", "artistName": "Utada Hikaru", "albumName": "First Love",
					"duration": 258.0, "plainLyrics": "最後のキスは\nタバコのflavorがした",
					"syncedLyrics": "[00:01.50]最後のキスは\n[00:05.20]タバコのflavorがした",
				})
				return
			}
			if r.URL.Path == "/api/get" && r.URL.Query().Get("track_name") == "Auto Song" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 2, "trackName": "Auto Song", "artistName": "Utada Hikaru", "albumName": "Unique Album",
					"duration": 210.0, "instrumental": true,
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case "translate.fixture.invalid":
			translateCalls.Add(1)
			var body struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			var req struct {
				Lines []string `json:"lines"`
			}
			_ = json.Unmarshal([]byte(body.Messages[1].Content), &req)
			if len(req.Lines) == 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{
						{"message": map[string]any{"content": `{"lines":["最后的吻","带着香烟的味道"]}`}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": `{"lines":["人工英语译文"]}`}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	deps := galleryCLIDeps{
		mbBaseURL:        "https://mb.fixture.invalid",
		lrclibBaseURL:    "https://lrclib.fixture.invalid",
		translateBaseURL: "https://translate.fixture.invalid",
		translateAPIKey:  "test-key",
		translateModel:   "test-model",
		httpClient:       mockSrv.Client(),
		minInterval:      time.Millisecond,
		retryBase:        time.Millisecond,
	}

	// 0. Missing API key online fails closed with ExitUsage.
	var out, errBuf bytes.Buffer
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--translate-lang", "zh-Hans", "--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, galleryCLIDeps{translateBaseURL: "https://translate.fixture.invalid", translateModel: "test-model"}); code != ExitUsage {
		t.Fatalf("missing API key exit = %d, want ExitUsage (%d): %s", code, ExitUsage, errBuf.String())
	}

	// 1. --dry-run does NOT write to database.
	beforeBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--auto-match", "--with-lyrics", "--translate-lang", "zh-Hans",
		"--cache-dir", cacheDir, "--dry-run", "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("dry-run failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	afterBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("dry-run modified SQLite database bytes")
	}

	// 2. Real batch run (idempotency & full flow).
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--auto-match", "--with-lyrics", "--translate-lang", "zh-Hans",
		"--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("enrich-batch failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var sum enrichBatchSummaryReport
	if err := json.Unmarshal(out.Bytes(), &sum); err != nil {
		t.Fatalf("decode summary: %v\n%s", err, out.String())
	}
	if sum.ArchiveEnriched != 2 || sum.NeedsReview != 1 || sum.SkippedNoExternalID != 2 ||
		sum.LyricsFetched != 1 || sum.LyricsInstrumental != 1 || sum.LyricsSkippedExisting != 2 ||
		sum.LyricsSkippedClassic != 1 || sum.TranslationsCreated != 2 || sum.TranslationsSkippedZH != 1 ||
		sum.TranslationsSkippedClass != 1 {
		t.Fatalf("unexpected batch summary: %+v", sum)
	}

	// Verify DB invariants: no auto-written MBID in external_identities, LRC timestamps preserved, manual lyrics intact.
	ro, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var extCount int
	if err := ro.QueryRowContext(ctx, `SELECT COUNT(*) FROM external_identities`).Scan(&extCount); err != nil || extCount != 1 {
		t.Fatalf("external_identities modified: count=%d err=%v, want 1", extCount, err)
	}
	roStore := storage.NewGalleryStore(ro)
	tr, err := roStore.GetTrackLyricTranslation(ctx, "rel-mb", 1, 1, "zh-Hans")
	if err != nil || tr.SourceLang != "ja" || tr.SyncedLRC != "[00:01.50]最后的吻\n[00:05.20]带着香烟的味道" {
		t.Fatalf("unexpected ja translation: (%+v, %v)", tr, err)
	}
	if _, err := roStore.GetTrackLyricTranslation(ctx, "rel-zh", 1, 1, "zh-Hans"); err == nil {
		t.Fatal("Chinese lyrics should NOT have been translated")
	}
	manLyr, err := roStore.GetTrackLyrics(ctx, "rel-mb", 1, 2)
	if err != nil || manLyr.Source != "manual" || manLyr.PlainText != "Manual English line" {
		t.Fatalf("manual lyrics damaged: (%+v, %v)", manLyr, err)
	}
	st, err := roStore.GetGalleryIngestStatus(ctx)
	_ = ro.Close()
	if err != nil || st.TranslatedLyricTracks != 2 {
		t.Fatalf("gallery status TranslatedLyricTracks = (%+v, %v), want 2", st, err)
	}

	// 3. Second run skips unchanged source_hash translations & existing archives/lyrics without calling translate API again.
	callsBefore := translateCalls.Load()
	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--auto-match", "--with-lyrics", "--translate-lang", "zh-Hans",
		"--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("second enrich-batch failed (%d): %s", code, errBuf.String())
	}
	var sum2 enrichBatchSummaryReport
	if err := json.Unmarshal(out.Bytes(), &sum2); err != nil {
		t.Fatal(err)
	}
	if sum2.TranslationsCreated != 0 || sum2.TranslationsSkippedSame != 2 || translateCalls.Load() != callsBefore {
		t.Fatalf("expected idempotent skip on unchanged source_hash, got sum2=%+v calls=%d->%d", sum2, callsBefore, translateCalls.Load())
	}
}

func TestGalleryEnrichBatchCompilationArtistAndLRCLIBValidation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "va-lrclib.db")
	cacheDir := t.TempDir()

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("exec %s: %v", q, err)
		}
	}
	const ts = "2026-12-30T12:00:00Z"
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-va', 'Various Artists', 1, ?, ?)`, ts, ts)
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES ('art-solo', 'Main Singer', 1, ?, ?)`, ts, ts)

	addRel := func(id, title, artID string) {
		exec(`INSERT INTO releases (id, title, release_year, year_precision, status, version, created_at, updated_at) VALUES (?, ?, 2024, 'exact', 'confirmed', 1, ?, ?)`, id, title, ts, ts)
		exec(`INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', (SELECT canonical_name FROM artists WHERE id = ?))`, id, artID, artID)
		exec(`INSERT INTO collection_items (id, release_id, kind, status, version, created_at, updated_at) VALUES (?, ?, 'digital', 'active', 1, ?, ?)`, "ci-"+id, id, ts, ts)
	}
	addRel("rel-va", "OST Collection", "art-va")
	addRel("rel-fallback", "Solo Album", "art-solo")

	gStore := storage.NewGalleryStore(db)
	srcLocal := "local_audio"
	// rel-va:
	//   d1t1: Alice (duration 3:00) -> clean match
	//   d1t2: Bob (duration 0:30) -> short track with 6 lines (short_track_long_lyrics)
	//   d1t3: Carol (duration 1:00) -> timestamp 2:00 exceeds 60+15 (lrc_duration_overflow)
	//   d1t4: Dave (duration 2:00) -> duplicate body matching d1t1 Alice (duplicate_album_lyrics)
	//   d1t5: Eve (duration 2:00) -> pre-existing manual lyrics (MUST remain untouched)
	tlVA := `[
		{"disc_number":1,"track_number":1,"title":"Song One","artist":"Alice","duration":"3:00"},
		{"disc_number":1,"track_number":2,"title":"Brief Intro","artist":"Bob","duration":"0:30"},
		{"disc_number":1,"track_number":3,"title":"Overflow Track","artist":"Carol","duration":"1:00"},
		{"disc_number":1,"track_number":4,"title":"Dup Track","artist":"Dave","duration":"2:00"},
		{"disc_number":1,"track_number":5,"title":"Locked Manual","artist":"Eve","duration":"2:00"}
	]`
	tlFallback := `[{"disc_number":1,"track_number":1,"title":"Collab Song","artist":"Main Singer feat. Guest","duration":"3:20"}]`
	if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
		ReleaseID: "rel-va", TracklistJSON: &tlVA, ArchiveSource: &srcLocal,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := gStore.UpsertReleaseArchiveCache(ctx, storage.GalleryReleaseArchiveCachePatch{
		ReleaseID: "rel-fallback", TracklistJSON: &tlFallback, ArchiveSource: &srcLocal,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := gStore.UpsertTrackLyrics(ctx, storage.GalleryTrackLyricsRow{
		ID: "lyr-man-va", ReleaseID: "rel-va", DiscNumber: 1, TrackNumber: 5,
		TrackTitle: "Locked Manual", PlainText: "Keep manual intact", Source: "manual",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	var queriedArtists []string
	mockClient := &http.Client{
		Transport: intakeRTFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "lrclib.local" {
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			}
			artist := r.URL.Query().Get("artist_name")
			track := r.URL.Query().Get("track_name")
			if r.URL.Path == "/api/get" {
				queriedArtists = append(queriedArtists, artist+":"+track)
			}
			jsonResp := func(body string) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}, nil
			}
			switch {
			case artist == "Alice" && track == "Song One":
				return jsonResp(`{"id":1,"trackName":"Song One","artistName":"Alice","albumName":"OST Collection","duration":180,"plainLyrics":"Alpha line\nBeta line","syncedLyrics":"[00:10.00]Alpha line\n[00:20.00]Beta line"}`)
			case artist == "Bob" && track == "Brief Intro":
				return jsonResp(`{"id":2,"trackName":"Brief Intro","artistName":"Bob","albumName":"OST Collection","duration":30,"plainLyrics":"l1\nl2\nl3\nl4\nl5\nl6","syncedLyrics":""}`)
			case artist == "Carol" && track == "Overflow Track":
				return jsonResp(`{"id":3,"trackName":"Overflow Track","artistName":"Carol","albumName":"OST Collection","duration":60,"plainLyrics":"line","syncedLyrics":"[02:00.00]line"}`)
			case artist == "Dave" && track == "Dup Track":
				return jsonResp(`{"id":4,"trackName":"Dup Track","artistName":"Dave","albumName":"OST Collection","duration":120,"plainLyrics":"alpha line\nbeta line","syncedLyrics":""}`)
			case artist == "Main Singer" && track == "Collab Song":
				return jsonResp(`{"id":5,"trackName":"Collab Song","artistName":"Main Singer","albumName":"Solo Album","duration":200,"plainLyrics":"Fallback hit","syncedLyrics":"[00:05.00]Fallback hit"}`)
			default:
				if r.URL.Path == "/api/search" {
					return jsonResp(`[]`)
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			}
		}),
	}

	deps := galleryCLIDeps{
		lrclibBaseURL: "https://lrclib.local",
		httpClient:    mockClient,
		minInterval:   time.Millisecond,
		retryBase:     -1,
	}

	// 1. Default mode (non-strict): writes all matched LRCLIB rows and emits warnings for all 3 dirty-data checks.
	var out, errBuf bytes.Buffer
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--with-lyrics", "--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("default enrich-batch failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var rep enrichBatchSummaryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v\n%s", err, out.String())
	}
	if rep.StrictLRCLIB || rep.LyricsFetched != 5 || rep.LyricsSkippedSuspicious != 0 {
		t.Fatalf("unexpected default report: %+v", rep)
	}
	// Verify Various Artists was NEVER queried and fallback to Main Singer happened.
	sawAlice, sawFallback := false, false
	for _, qa := range queriedArtists {
		if strings.HasPrefix(qa, "Various Artists:") {
			t.Fatalf("should NOT query LRCLIB with Various Artists: %v", queriedArtists)
		}
		if qa == "Alice:Song One" {
			sawAlice = true
		}
		if qa == "Main Singer:Collab Song" {
			sawFallback = true
		}
	}
	if !sawAlice || !sawFallback {
		t.Fatalf("expected Alice and fallback Main Singer queries, got %v", queriedArtists)
	}

	warnCodes := map[string]bool{}
	for _, r := range rep.Releases {
		if r.ReleaseID == "rel-va" {
			for _, w := range r.LyricWarnings {
				warnCodes[w.Code] = true
			}
		}
	}
	for _, want := range []string{"lrc_duration_overflow", "short_track_long_lyrics", "duplicate_album_lyrics"} {
		if !warnCodes[want] {
			t.Fatalf("missing expected warning code %q in %+v", want, warnCodes)
		}
	}

	// 2. --strict-lrclib --force on a fresh DB state skips Bob & Carol while keeping Alice, Dave, and manual Eve.
	db2, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewGalleryStore(db2).ClearCachedTrackLyrics(ctx, "rel-va"); err != nil {
		t.Fatal(err)
	}
	_ = db2.Close()

	out.Reset()
	errBuf.Reset()
	if code := runGalleryWithDeps([]string{
		"enrich-batch", "--db", dbPath, "--release", "rel-va", "--with-lyrics", "--strict-lrclib",
		"--cache-dir", cacheDir, "--json",
	}, &out, &errBuf, deps); code != ExitOK {
		t.Fatalf("strict enrich-batch failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var strictRep enrichBatchSummaryReport
	if err := json.Unmarshal(out.Bytes(), &strictRep); err != nil {
		t.Fatal(err)
	}
	if !strictRep.StrictLRCLIB || strictRep.LyricsSkippedSuspicious != 2 || strictRep.LyricsFetched != 2 {
		t.Fatalf("unexpected strict report: %+v", strictRep)
	}

	ro, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	roStore := storage.NewGalleryStore(ro)
	if _, err := roStore.GetTrackLyrics(ctx, "rel-va", 1, 2); err == nil {
		t.Fatal("strict-lrclib should have skipped short-track d1t2")
	}
	if _, err := roStore.GetTrackLyrics(ctx, "rel-va", 1, 3); err == nil {
		t.Fatal("strict-lrclib should have skipped overflow d1t3")
	}
	man, err := roStore.GetTrackLyrics(ctx, "rel-va", 1, 5)
	if err != nil || man.Source != "manual" || man.PlainText != "Keep manual intact" {
		t.Fatalf("manual lyrics damaged under strict-lrclib: (%+v, %v)", man, err)
	}
}
