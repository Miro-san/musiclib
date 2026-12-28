package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func TestRunTidyEndToEndInteractiveAndIdempotentSkip(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	base := t.TempDir()
	inbox := filepath.Join(base, "inbox")
	albDir := filepath.Join(inbox, "TestAlbum")
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	dbPath := filepath.Join(base, "musiclib.db")
	for _, d := range []string{albDir, lib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	genSyntheticAudio(t, ff.Binary(), filepath.Join(albDir, "01.flac"), map[string]string{
		"title": "飞机场的10:30", "artist": "测试歌手", "album": "测试专辑", "track": "1",
	})
	_ = os.WriteFile(filepath.Join(albDir, "01.lrc"), []byte("[00:00.00]test"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "lyrics.zip"), []byte("PK"), 0o644)

	hashesBefore, mtimesBefore := snapshotDirState(t, inbox)

	// Stub Apple lookup returning a unique 1-track match.
	rtOK := docRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"resultCount": 1,
				"results": [{
					"wrapperType": "collection",
					"collectionId": 555666,
					"collectionName": "测试专辑",
					"artistName": "测试歌手",
					"releaseDate": "2020-05-01T00:00:00Z",
					"trackCount": 1,
					"country": "CHN"
				}]
			}`)),
		}, nil
	})
	origFactory := newLookupClient
	defer func() { newLookupClient = origFactory }()
	cacheDir := t.TempDir()
	newLookupClient = func(string) (albumLookupClient, error) {
		return lookup.NewAppleClient(lookup.Options{
			BaseURL: "https://apple.test", CacheDir: cacheDir,
			HTTPClient: &http.Client{Transport: rtOK}, MinInterval: -1, RetryBase: -1,
		})
	}

	// Simulate user inputs (5 lines total, <= 10):
	// 1. Accept Apple suggestion (Enter)
	// 2. Claim choice: 1 (digital collection)
	// 3. P1-1 confirm release via Apple (Enter)
	// 4. Preview tree (p)
	// 5. Confirm start (Enter)
	simInput := "\n1\n\np\n\n"
	var stdout, stderr bytes.Buffer
	code := RunTidy([]string{
		"--dir", inbox,
		"--library-root", lib,
		"--staging-root", stage,
		"--db", dbPath,
		"--lookup",
	}, strings.NewReader(simInput), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunTidy exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	out := stdout.String()
	// Assert zero SHA-256 hex and zero UUID v4 in default interactive output.
	if reSHA256Hex.MatchString(out) || reUUIDv4.MatchString(out) {
		t.Fatalf("interactive tidy leaked hash/UUID:\n%s", out)
	}
	if strings.Count(simInput, "\n") > 10 {
		t.Fatalf("too many simulated inputs: %d", strings.Count(simInput, "\n"))
	}
	// Assert tree preview appeared and .lrc stayed beside audio (NOT Booklet/).
	if !strings.Contains(out, "01 - 飞机场的10_30.lrc") || !strings.Contains(out, "Booklet/lyrics.zip") {
		t.Fatalf("tree preview missing .lrc/Booklet layout:\n%s", out)
	}

	// Verify published files exist in library.
	pubDir := filepath.Join(lib, "测试歌手", "2020 - 测试专辑")
	for _, rel := range []string{"01 - 飞机场的10_30.flac", "01 - 飞机场的10_30.lrc", "Booklet/lyrics.zip", "tidy-manifest.json"} {
		if _, err := os.Stat(filepath.Join(pubDir, rel)); err != nil {
			t.Fatalf("expected published file %s missing: %v", rel, err)
		}
	}

	// Verify K9: original source files completely untouched.
	hashesAfter, mtimesAfter := snapshotDirState(t, inbox)
	for p, before := range hashesBefore {
		if hashesAfter[p] != before || !mtimesAfter[p].Equal(mtimesBefore[p]) {
			t.Fatalf("source file %s modified during tidy", p)
		}
	}

	// Verify SQLite ledger: 1 confirmed release + 1 digital item.
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewLedgerService(db)
	stats, err := svc.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalItems != 1 || stats.DigitalItems != 1 || stats.PendingConfirmationReleases != 0 {
		t.Fatalf("unexpected ledger stats (want 1 digital confirmed): %+v", stats)
	}

	// Re-running tidy on unchanged inbox must skip already-processed album cleanly.
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage, "--db", dbPath, "--lookup",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitOK {
		t.Fatalf("re-run tidy exit=%d err=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "无需重复处理") {
		t.Fatalf("expected idempotent skip message, got:\n%s", stdout.String())
	}

	// Staging inside library must be rejected.
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", filepath.Join(lib, ".stage"),
	}, strings.NewReader(""), &stdout, &stderr); code != ExitValidation {
		t.Fatalf("staging-inside-library exit=%d, want %d", code, ExitValidation)
	}

	// Verify non-interactive --yes without --confirm-hash is rejected (ExitUsage=2).
	stdout.Reset()
	stderr.Reset()
	if code := RunTidy([]string{
		"--dir", inbox, "--library-root", lib, "--staging-root", stage, "--yes",
	}, strings.NewReader(""), &stdout, &stderr); code != ExitUsage {
		t.Fatalf("--yes without --confirm-hash exit=%d, want %d", code, ExitUsage)
	}

	// Ensure unused import guard stays clean.
	_ = core.KindDigital
}
