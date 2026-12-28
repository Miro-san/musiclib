package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/storage"
)

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8((x * 200) / w), G: uint8((y * 200) / h), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func snapshotDirHashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, _ := filepath.Rel(dir, p)
		h, err := localfs.HashFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = h
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTidyEndToEndFLACAndMP4AndResumeAndB2Backup(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	if _, err := exec.LookPath("metaflac"); err != nil {
		t.Skip("metaflac unavailable")
	}
	if _, err := exec.LookPath("flac"); err != nil {
		t.Skip("flac unavailable")
	}
	if _, err := exec.LookPath("AtomicParsley"); err != nil {
		t.Skip("AtomicParsley unavailable")
	}

	tmp := t.TempDir()
	inbox := filepath.Join(tmp, "inbox")
	flacSrc := filepath.Join(inbox, "flac-album")
	m4aSrc := filepath.Join(inbox, "m4a-album")
	archRoot := filepath.Join(tmp, "library")
	stageRoot := filepath.Join(tmp, "staging")
	backupRoot := filepath.Join(tmp, "cold-backup")
	for _, d := range []string{flacSrc, m4aSrc, archRoot, stageRoot, backupRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Build FLAC album with custom ISRC, QMCI trailing data, missing tracktotal,
	// duplicate external covers, matching .lrc, .pdf booklet, and .DS_Store.
	flacFile := filepath.Join(flacSrc, "track1.flac")
	genFLAC := exec.Command(runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-ar", "44100", "-sample_fmt", "s16",
		"-metadata", "TITLE=Morning",
		"-metadata", "ARTIST=SingerA",
		"-metadata", "ALBUM=Dawn",
		"-metadata", "ALBUMARTIST=SingerA",
		"-metadata", "DATE=2025",
		"-metadata", "TRACKNUMBER=1",
		"-metadata", "ISRC=CN-E2E-0001",
		flacFile,
	)
	if out, err := genFLAC.CombinedOutput(); err != nil {
		t.Fatalf("synth flac: %v: %s", err, out)
	}
	f, err := os.OpenFile(flacFile, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("QMCI\x00\x00\x00\x08WATERMRK")); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	if err := os.WriteFile(filepath.Join(flacSrc, "track1.lrc"), []byte("[00:00.00]Morning\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flacSrc, "liner.pdf"), []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flacSrc, ".DS_Store"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flacSrc, "cover.jpg"), makeTestJPEG(t, 400, 400), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flacSrc, "large_cover.jpg"), makeTestJPEG(t, 900, 900), 0o644); err != nil {
		t.Fatal(err)
	}

	// Build ALAC M4A album with custom rDNS atom, oversized embedded cover, missing tracktotal.
	m4aFile := filepath.Join(m4aSrc, "song.m4a")
	genM4A := exec.Command(runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=523:duration=0.4",
		"-ar", "44100", "-c:a", "alac",
		"-metadata", "title=Night",
		"-metadata", "artist=SingerB",
		"-metadata", "album=Midnight",
		"-metadata", "album_artist=SingerB",
		"-metadata", "date=2024",
		"-metadata", "track=1",
		m4aFile,
	)
	if out, err := genM4A.CombinedOutput(); err != nil {
		t.Fatalf("synth m4a: %v: %s", err, out)
	}
	bigCovPath := filepath.Join(tmp, "big.jpg")
	if err := os.WriteFile(bigCovPath, makeTestJPEG(t, 1000, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	inj := exec.Command("AtomicParsley", m4aFile, "--overWrite",
		"--rDNSatom", "CN-M4A-0002", "name=isrc", "domain=com.apple.iTunes",
		"--artwork", bigCovPath)
	if out, err := inj.CombinedOutput(); err != nil {
		t.Fatalf("inject m4a atom/artwork: %v: %s", err, out)
	}

	// Snapshot original source hashes to prove K9 (zero source mutation).
	origFlacSnap := snapshotDirHashes(t, flacSrc)
	origM4ASnap := snapshotDirHashes(t, m4aSrc)

	dbPath := filepath.Join(tmp, "ledger.db")
	processedIdx := filepath.Join(tmp, "processed.jsonl")
	var out, errBuf bytes.Buffer
	if code := RunInit([]string{"--db", dbPath}, &out, &errBuf); code != ExitOK {
		t.Fatalf("init db failed: %s", errBuf.String())
	}

	// 1. Plan & apply FLAC album with explicit --claim.
	flacPlanPath := filepath.Join(tmp, "flac-plan.json")
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"plan", "--dir", flacSrc, "--archive-root", archRoot, "--archive-root-id", "nas",
		"--staging-root", stageRoot, "--processed-index", processedIdx,
		"--claim", "--kind", "digital", "--skip-quality", "--out", flacPlanPath, "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("tidy plan flac failed (%d): %s%s", code, out.String(), errBuf.String())
	}
	var flacPlan tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &flacPlan); err != nil {
		t.Fatal(err)
	}
	if flacPlan.Status != tidy.PlanStatusReady {
		t.Fatalf("flac plan not ready: %+v", flacPlan.Albums[0])
	}

	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"apply", "--plan", flacPlanPath, "--approve", "--confirm-hash", flacPlan.RequestHash,
		"--db", dbPath, "--processed-index", processedIdx,
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("tidy apply flac failed (%d): %s%s", code, out.String(), errBuf.String())
	}

	// Verify landed FLAC album layout, clean doctor, preserved source.
	landedFLACDir := filepath.Join(archRoot, "SingerA", "2025 - Dawn")
	for _, rel := range []string{"01 - Morning.flac", "01 - Morning.lrc", "cover.jpg", "Booklet/liner.pdf", "tidy-manifest.json"} {
		if _, err := os.Stat(filepath.Join(landedFLACDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing landed file %s: %v", rel, err)
		}
	}
	out.Reset()
	errBuf.Reset()
	if code := RunDoctor([]string{"--strict", "--skip-quality", landedFLACDir}, &out, &errBuf); code != ExitOK {
		t.Fatalf("doctor --strict failed on cleaned FLAC album (%d):\n%s\n%s", code, out.String(), errBuf.String())
	}
	if code := RunTidy([]string{
		"apply", "--plan", flacPlanPath, "--approve", "--confirm-hash", flacPlan.RequestHash, "--db", dbPath,
	}, &out, &errBuf); code != ExitValidation {
		t.Fatalf("expected ExitValidation when target already exists, got %d", code)
	}

	// Re-plan on same untouched source -> already_processed.
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"plan", "--dir", flacSrc, "--archive-root", archRoot, "--archive-root-id", "nas", "--processed-index", processedIdx,
		"--skip-quality", "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("re-plan flac failed: %s", errBuf.String())
	}
	var rePlan tidy.TidyPlan
	_ = json.Unmarshal(out.Bytes(), &rePlan)
	if rePlan.Status != tidy.PlanStatusNoOp || rePlan.Albums[0].Status != tidy.AlbumStatusAlreadyProcessed {
		t.Fatalf("expected already_processed, got %s/%s", rePlan.Status, rePlan.Albums[0].Status)
	}

	// 2. Plan & apply ALAC M4A album (custom atom preserved + cover extracted & resized).
	m4aPlanPath := filepath.Join(tmp, "m4a-plan.json")
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"plan", "--dir", m4aSrc, "--archive-root", archRoot, "--archive-root-id", "nas",
		"--staging-root", stageRoot, "--skip-quality", "--out", m4aPlanPath, "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("tidy plan m4a failed (%d): %s%s", code, out.String(), errBuf.String())
	}
	var m4aPlan tidy.TidyPlan
	_ = json.Unmarshal(out.Bytes(), &m4aPlan)
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"apply", "--plan", m4aPlanPath, "--approve", "--confirm-hash", m4aPlan.RequestHash,
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("tidy apply m4a failed (%d): %s%s", code, out.String(), errBuf.String())
	}
	landedM4A := filepath.Join(archRoot, "SingerB", "2024 - Midnight", "01 - Night.m4a")
	m4aRM, err := rawmeta.ReadFile(landedM4A)
	if err != nil {
		t.Fatal(err)
	}
	if m4aRM.TrackNumber != 1 || m4aRM.TrackTotal != 1 || len(m4aRM.CustomAtoms) == 0 || m4aRM.EmbeddedCovers[0].Width != 800 {
		t.Fatalf("unexpected cleaned M4A metadata: %+v", m4aRM)
	}

	// 3. Prove original source directories are byte-for-byte untouched (K9).
	afterFlacSnap := snapshotDirHashes(t, flacSrc)
	afterM4ASnap := snapshotDirHashes(t, m4aSrc)
	if len(afterFlacSnap) != len(origFlacSnap) || len(afterM4ASnap) != len(origM4ASnap) {
		t.Fatalf("source directory file count changed!")
	}
	for k, v := range origFlacSnap {
		if afterFlacSnap[k] != v {
			t.Fatalf("source FLAC file %q mutated!", k)
		}
	}
	for k, v := range origM4ASnap {
		if afterM4ASnap[k] != v {
			t.Fatalf("source M4A file %q mutated!", k)
		}
	}

	// 4. Simulate crash after atomic_commit and verify `tidy resume` replays idempotently (no duplicate items!).
	fakeWAL := filepath.Join(tmp, "crash.jsonl")
	walEntry, _ := json.Marshal(tidy.WALEntry{
		Timestamp: "2026-12-28T00:00:00Z", RequestHash: flacPlan.RequestHash, AlbumIndex: 0,
		Step: "atomic_commit", Phase: "done",
		AlbumFingerprint: flacPlan.Albums[0].AlbumFingerprint, CollectionIntent: flacPlan.CollectionIntent,
		TargetDir: landedFLACDir, TargetRelDir: "SingerA/2025 - Dawn", ArchiveRootID: "nas",
	})
	if err := os.WriteFile(fakeWAL, append(walEntry, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{"resume", "--wal", fakeWAL, "--db", dbPath}, &out, &errBuf); code != ExitOK {
		t.Fatalf("tidy resume failed (%d): %s%s", code, out.String(), errBuf.String())
	}

	ctx := context.Background()
	db, err := storage.OpenNoMigrate(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stats, err := NewLedgerService(db).Stats(ctx)
	if err != nil || stats.TotalItems != 1 || stats.DigitalItems != 1 || stats.PendingConfirmationReleases != 1 {
		t.Fatalf("unexpected ledger stats after tidy + resume: %+v err=%v", stats, err)
	}

	// 5. Verify B2 asset status transitions single_copy_only -> verified_backed_up.
	out.Reset()
	errBuf.Reset()
	if code := RunAsset([]string{"status", "--db", dbPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset status failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"single_copy_only"`) {
		t.Fatalf("expected single_copy_only after tidy, got:\n%s", out.String())
	}
	var statusResp struct {
		Items []struct {
			FileSets []struct {
				CopyID string `json:"digital_copy_id"`
			} `json:"file_sets"`
		} `json:"items"`
	}
	_ = json.Unmarshal(out.Bytes(), &statusResp)
	copyID := statusResp.Items[0].FileSets[0].CopyID

	// Copy landed FLAC album to cold-backup and register verified backup.
	coldAlbum := filepath.Join(backupRoot, "SingerA", "2025 - Dawn")
	if err := exec.Command("cp", "-R", landedFLACDir, filepath.Join(backupRoot, "SingerA", "2025 - Dawn")).Run(); err != nil {
		// Create parent first if cp -R complains.
		_ = os.MkdirAll(filepath.Dir(coldAlbum), 0o755)
		if err2 := exec.Command("cp", "-R", landedFLACDir, coldAlbum).Run(); err2 != nil {
			t.Fatalf("cp backup: %v", err2)
		}
	}
	if code := RunAsset([]string{"location", "add", "--db", dbPath, "--root-id", "cold", "--name", "Cold HDD", "--kind", "backup"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("add cold loc: %s", errBuf.String())
	}
	if code := RunAsset([]string{"backup-register", "--db", dbPath, "--copy", copyID, "--root-id", "cold", "--dir", coldAlbum, "--rel-dir", "SingerA/2025 - Dawn"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("backup-register failed: %s", errBuf.String())
	}
	out.Reset()
	if code := RunAsset([]string{"status", "--db", dbPath, "--json"}, &out, &errBuf); code != ExitOK {
		t.Fatalf("asset status 2 failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"verified_backed_up"`) {
		t.Fatalf("expected verified_backed_up after cold backup register, got:\n%s", out.String())
	}
	// Verify K9: m4a album (no --claim) did NOT create any collection_item!
	if stats.TotalItems != 1 {
		t.Fatalf("expected only 1 claimed item (FLAC), got %d", stats.TotalItems)
	}
}

func TestTidyClaimRequiresDBAndReusesUniqueArtist(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	if _, err := exec.LookPath("metaflac"); err != nil {
		t.Skip("metaflac unavailable")
	}
	if _, err := exec.LookPath("flac"); err != nil {
		t.Skip("flac unavailable")
	}

	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	arch := filepath.Join(tmp, "lib")
	stage := filepath.Join(tmp, "stage")
	for _, d := range []string{src, arch, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gen := exec.Command(runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.3",
		"-ar", "44100", "-sample_fmt", "s16",
		"-metadata", "TITLE=Song",
		"-metadata", "ARTIST=ReuseMe",
		"-metadata", "ALBUM=UniqueAlb",
		"-metadata", "ALBUMARTIST=ReuseMe",
		"-metadata", "DATE=2025",
		"-metadata", "TRACKNUMBER=1",
		"-metadata", "TRACKTOTAL=1",
		filepath.Join(src, "01.flac"),
	)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("synth flac: %v: %s", err, out)
	}

	dbPath := filepath.Join(tmp, "ledger.db")
	ctx := context.Background()
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	existingArt, err := NewLedgerService(db).CreateArtist(ctx, CreateArtistRequest{CanonicalName: "ReuseMe"})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	planPath := filepath.Join(tmp, "plan.json")
	var out, errBuf bytes.Buffer
	if code := RunTidy([]string{
		"plan", "--dir", src, "--archive-root", arch, "--staging-root", stage,
		"--claim", "--kind", "digital", "--skip-quality", "--out", planPath, "--json",
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("plan failed (%d): %s", code, errBuf.String())
	}
	var plan tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}

	// Missing --db when plan has --claim must fail closed with ExitUsage.
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"apply", "--plan", planPath, "--approve", "--confirm-hash", plan.RequestHash,
	}, &out, &errBuf); code != ExitUsage {
		t.Fatalf("expected ExitUsage when --db omitted for claim intent, got %d (err=%s)", code, errBuf.String())
	}

	// Passing --db must reuse the single exact matching artist without creating a duplicate.
	out.Reset()
	errBuf.Reset()
	if code := RunTidy([]string{
		"apply", "--plan", planPath, "--approve", "--confirm-hash", plan.RequestHash, "--db", dbPath,
	}, &out, &errBuf); code != ExitOK {
		t.Fatalf("apply with --db failed (%d): %s%s", code, out.String(), errBuf.String())
	}

	db2, err := storage.OpenNoMigrate(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	artists, err := NewLedgerService(db2).FindArtists(ctx, "ReuseMe")
	if err != nil {
		t.Fatal(err)
	}
	if len(artists) != 1 || artists[0].ID != existingArt.Value.ID {
		t.Fatalf("expected unique artist %s to be reused, got %+v", existingArt.Value.ID, artists)
	}
}
