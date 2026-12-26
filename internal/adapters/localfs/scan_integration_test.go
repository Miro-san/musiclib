package localfs_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/musiclib/internal/adapters/ffprobe"
	"example.com/musiclib/internal/adapters/localfs"
	"example.com/musiclib/internal/core"
)

// TestScanRealAlbumFixture is the R-001 acceptance check against the isolated,
// read-only test album. It skips when the fixture or ffprobe is unavailable.
func TestScanRealAlbumFixture(t *testing.T) {
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe not available here: %v", err)
	}
	dir := os.Getenv("MUSICLIB_TEST_ALBUM")
	if dir == "" {
		t.Skip("MUSICLIB_TEST_ALBUM not set; skipping real-fixture scan acceptance test")
	}
	first := filepath.Join(dir, "01. 雨 (Intro).m4a")
	if _, statErr := os.Stat(first); statErr != nil {
		t.Fatalf("MUSICLIB_TEST_ALBUM is set but fixture is missing (%v)", statErr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read fixture dir: %v", err)
	}
	hashesBefore := map[string]string{}
	modTimesBefore := map[string]time.Time{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		h, herr := sha256File(p)
		if herr != nil {
			t.Fatalf("hash fixture %s: %v", e.Name(), herr)
		}
		info, ierr := e.Info()
		if ierr != nil {
			t.Fatalf("stat fixture %s: %v", e.Name(), ierr)
		}
		hashesBefore[p] = h
		modTimesBefore[p] = info.ModTime()
	}

	got, err := localfs.ScanAlbum(context.Background(), dir, prober)
	if err != nil {
		t.Fatalf("ScanAlbum: %v", err)
	}
	if len(got.Tracks) != 11 {
		t.Fatalf("tracks = %d, want 11", len(got.Tracks))
	}
	if len(got.Covers) != 1 || got.Covers[0] != "cover.jpg" {
		t.Fatalf("covers = %v, want [cover.jpg]", got.Covers)
	}
	hasZip := false
	for _, s := range got.Skipped {
		if filepath.Ext(s.FileName) == ".zip" {
			hasZip = true
		}
	}
	if !hasZip {
		t.Fatalf("lyrics zip not reported in Skipped: %v", got.Skipped)
	}
	t0 := got.Tracks[0]
	if t0.FileName != "01. 雨 (Intro).m4a" {
		t.Fatalf("first track = %q", t0.FileName)
	}
	if t0.ProbeError != "" {
		t.Fatalf("first track probe error: %s", t0.ProbeError)
	}
	want := core.Tags{Title: "雨 (Intro)", Artist: "宋冬野", Album: "再想想", Date: "2026-06-29", Track: "1", TrackTotal: "11"}
	if t0.Tags.Title != want.Title || t0.Tags.Artist != want.Artist || t0.Tags.Album != want.Album ||
		t0.Tags.Date != want.Date || t0.Tags.Track != want.Track || t0.Tags.TrackTotal != want.TrackTotal {
		t.Fatalf("first track tags = %+v, want first-batch %+v", t0.Tags, want)
	}
	if len(t0.MissingFields) != 0 {
		t.Fatalf("first track missing fields = %v, want none", t0.MissingFields)
	}
	if t0.DurationSeconds <= 0 {
		t.Fatalf("first track duration = %v, want > 0", t0.DurationSeconds)
	}
	for _, tr := range got.Tracks {
		if tr.ProbeError != "" {
			t.Fatalf("track %q probe error: %s", tr.FileName, tr.ProbeError)
		}
		if len(tr.MissingFields) != 0 {
			t.Fatalf("track %q missing fields: %v", tr.FileName, tr.MissingFields)
		}
	}

	// Every fixture file must be byte-identical and keep its mtime afterwards.
	for p, before := range hashesBefore {
		after, herr := sha256File(p)
		if herr != nil {
			t.Fatalf("rehash fixture %s: %v", p, herr)
		}
		if before != after {
			t.Fatalf("fixture %s changed during scan: %s != %s", p, before, after)
		}
		info, ierr := os.Stat(p)
		if ierr != nil {
			t.Fatalf("restat fixture %s: %v", p, ierr)
		}
		if !info.ModTime().Equal(modTimesBefore[p]) {
			t.Fatalf("fixture %s mtime changed during scan: %v -> %v", p, modTimesBefore[p], info.ModTime())
		}
	}
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
