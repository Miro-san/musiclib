package localfs_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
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

// TestProposalFromRealAlbumFixture is the R-002 end-to-end acceptance check:
// scan (read-only) -> hash (read-only) -> proposal against a fresh empty
// catalog (read-only), repeated twice for determinism. Fixture files and the
// catalog database must be unchanged afterwards.
func TestProposalFromRealAlbumFixture(t *testing.T) {
	ctx := context.Background()
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe not available here: %v", err)
	}
	dir := os.Getenv("MUSICLIB_TEST_ALBUM")
	if dir == "" {
		t.Skip("MUSICLIB_TEST_ALBUM not set; skipping real-fixture proposal acceptance test")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "01. 雨 (Intro).m4a")); statErr != nil {
		t.Fatalf("MUSICLIB_TEST_ALBUM is set but fixture is missing (%v)", statErr)
	}

	// Snapshot every fixture file (hash + mtime) before the flow, including
	// the lyrics zip that is not a proposal source.
	entriesBefore, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read fixture dir: %v", err)
	}
	allHashes := map[string]string{}
	allModTimes := map[string]time.Time{}
	for _, e := range entriesBefore {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		h, herr := sha256File(p)
		if herr != nil {
			t.Fatalf("hash fixture %s: %v", e.Name(), herr)
		}
		fi2, ierr := e.Info()
		if ierr != nil {
			t.Fatalf("stat fixture %s: %v", e.Name(), ierr)
		}
		allHashes[p] = h
		allModTimes[p] = fi2.ModTime()
	}

	album, err := localfs.ScanAlbum(ctx, dir, prober)
	if err != nil {
		t.Fatalf("ScanAlbum: %v", err)
	}
	hashes, err := localfs.HashAlbumFiles(album)
	if err != nil {
		t.Fatalf("HashAlbumFiles: %v", err)
	}
	if len(hashes) != 12 { // 11 audio + cover.jpg
		t.Fatalf("hashes = %d, want 12", len(hashes))
	}

	dbPath := filepath.Join(t.TempDir(), "musiclib.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	catalog := storage.NewCatalog(db)

	catalogTables := []string{
		"artist_aliases", "artists", "collection_items", "display_preference_history",
		"display_preferences", "external_identities", "idempotency_keys",
		"identity_decisions", "ledger_decisions", "release_artists", "releases", "schema_migrations", "source_metadata",
	}
	countRows := func() map[string]int {
		out := map[string]int{}
		for _, tbl := range catalogTables {
			var n int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&n); err != nil {
				t.Fatalf("count %s: %v", tbl, err)
			}
			out[tbl] = n
		}
		return out
	}
	rowsBefore := countRows()

	in := archive.ProposalInput{
		Album:       album,
		FileHashes:  hashes,
		ArchiveRoot: "/home/superbrick/music-samples/archive-out",
		Options:     archive.DefaultNamingOptions(),
	}
	p1, err := archive.BuildProposal(ctx, in, catalog)
	if err != nil {
		_ = db.Close()
		t.Fatalf("BuildProposal #1: %v", err)
	}
	p2, err := archive.BuildProposal(ctx, in, catalog)
	if err != nil {
		_ = db.Close()
		t.Fatalf("BuildProposal #2: %v", err)
	}
	rowsAfter := countRows()
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	for _, tbl := range catalogTables {
		if rowsAfter[tbl] != rowsBefore[tbl] {
			t.Fatalf("catalog table %s was modified by proposal generation: %d -> %d", tbl, rowsBefore[tbl], rowsAfter[tbl])
		}
	}

	if len(p1.Tracks) != 11 {
		t.Fatalf("proposal tracks = %d, want 11", len(p1.Tracks))
	}
	if p1.Status != archive.ProposalReady {
		t.Fatalf("proposal status = %q, want ready_for_approval (fixture tags are complete)", p1.Status)
	}
	if p1.Identity.Status != archive.StatusNewCandidate || p1.Identity.Artist.Status != archive.StatusNewCandidate {
		t.Fatalf("identity status = %+v (empty catalog must give new_candidate)", p1.Identity)
	}
	if len(p1.Conflicts) != 0 || len(p1.PendingQuestions) != 0 {
		t.Fatalf("unexpected conflicts/questions: %+v / %+v", p1.Conflicts, p1.PendingQuestions)
	}
	if len(p1.Sources) != 12 {
		t.Fatalf("sources = %d, want 12 (11 audio + 1 cover)", len(p1.Sources))
	}
	if p1.Tracks[0].TargetPath != "宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a" {
		t.Fatalf("track0 target = %q", p1.Tracks[0].TargetPath)
	}
	if p1.Tracks[2].TargetPath != "宋冬野/2026 - 再想想/03 - 謝謝你.m4a" {
		t.Fatalf("track2 target = %q", p1.Tracks[2].TargetPath)
	}
	if p1.Tracks[9].TargetPath != "宋冬野/2026 - 再想想/10 - 再想想.m4a" {
		t.Fatalf("track9 target = %q", p1.Tracks[9].TargetPath)
	}
	for _, tr := range p1.Tracks {
		if tr.Status != archive.StatusNewCandidate {
			t.Fatalf("track %s status = %q, want new_candidate", tr.FileName, tr.Status)
		}
		if len(tr.PendingQuestions) != 0 {
			t.Fatalf("track %s questions = %v", tr.FileName, tr.PendingQuestions)
		}
	}
	// Each track is bound to its own source bytes.
	for _, tr := range p1.Tracks {
		if tr.SourceSHA256 != hashes[filepath.Join(dir, tr.FileName)] {
			t.Fatalf("track %s sha mismatch", tr.FileName)
		}
	}

	// Deterministic across runs.
	if p1.RequestHash != p2.RequestHash || p1.ProposalID != p2.ProposalID {
		t.Fatalf("non-deterministic proposal: %s vs %s", p1.RequestHash, p2.RequestHash)
	}
	j1, err := json.Marshal(p1)
	if err != nil {
		t.Fatalf("marshal p1: %v", err)
	}
	j2, err := json.Marshal(p2)
	if err != nil {
		t.Fatalf("marshal p2: %v", err)
	}
	if string(j1) != string(j2) {
		t.Fatal("proposal JSON differs across identical runs")
	}

	// The whole scan+hash+proposal flow left every fixture file (including
	// the lyrics zip) byte-identical with an unchanged mtime.
	for p, want := range allHashes {
		h, herr := sha256File(p)
		if herr != nil {
			t.Fatalf("rehash %s: %v", p, herr)
		}
		if h != want {
			t.Fatalf("fixture %s changed during proposal flow", p)
		}
		fi2, ierr := os.Stat(p)
		if ierr != nil {
			t.Fatalf("restat %s: %v", p, ierr)
		}
		if !fi2.ModTime().Equal(allModTimes[p]) {
			t.Fatalf("fixture %s mtime changed during proposal flow: %v -> %v", p, allModTimes[p], fi2.ModTime())
		}
	}
}
