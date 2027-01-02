package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

func sha256FileHex(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func makeSyntheticCueAlbum(t *testing.T, albumDir string) (srcFLAC string, cuePath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(albumDir, "scans"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcFLAC = filepath.Join(albumDir, "Demo Artist - Suite (24-48).flac")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2:sample_rate=44100",
		"-ac", "2", "-sample_fmt", "s16", "-c:a", "flac",
		"-metadata", "date=1986",
		srcFLAC).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg create whole-disc flac: %v %s", err, b)
	}

	// Track 1 has a 15-frame (0.2s) pregap absorbed into Track 1 (Scheme A: starts at sample 0).
	cueContent := fmt.Sprintf(`REM GENRE Thrash Metal
REM DATE 1986
PERFORMER "Demo Artist"
TITLE "Suite (24/48)"
FILE "%s" WAVE
  TRACK 01 AUDIO
    TITLE "Opening"
    PERFORMER "Demo Artist"
    INDEX 00 00:00:00
    INDEX 01 00:00:15
  TRACK 02 AUDIO
    TITLE "Middle"
    PERFORMER "Demo Artist"
    INDEX 01 00:00:60
  TRACK 03 AUDIO
    TITLE "Finale"
    PERFORMER "Demo Artist"
    INDEX 01 00:01:30
`, filepath.Base(srcFLAC))
	cuePath = filepath.Join(albumDir, "Demo Artist - Suite.cue")
	if err := os.WriteFile(cuePath, []byte(cueContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// External cover > 800px to verify normalization + embedding on split tracks.
	writeEmbedTestJPEG(t, filepath.Join(albumDir, "front.jpg"), 1000, 1000, color.RGBA{R: 120, G: 40, B: 60, A: 255})
	if err := os.WriteFile(filepath.Join(albumDir, "info.txt"), []byte("release notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeEmbedTestJPEG(t, filepath.Join(albumDir, "scans", "scan1.jpg"), 300, 300, color.RGBA{R: 200, G: 190, B: 170, A: 255})
	return srcFLAC, cuePath
}

func TestTidyCueSplitAndAlbumTitleClean(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "metaflac"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	tmp := t.TempDir()
	albumDir := filepath.Join(tmp, "inbox", "DemoCue")
	libDir := filepath.Join(tmp, "library")
	stageDir := filepath.Join(tmp, "staging")
	for _, d := range []string{libDir, stageDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srcFLAC, _ := makeSyntheticCueAlbum(t, albumDir)
	origFLACSHA := sha256FileHex(t, srcFLAC)

	// 1. Without --split-cue: H-105 blocks the whole-disc CUE image.
	var out, errs bytes.Buffer
	code := RunTidy([]string{"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir, "--json"}, &out, &errs)
	if code != ExitNeedsReview {
		t.Fatalf("expected ExitNeedsReview (%d) without --split-cue, got %d stderr=%s stdout=%s", ExitNeedsReview, code, errs.String(), out.String())
	}
	var pBlocked tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pBlocked); err != nil {
		t.Fatalf("unmarshal blocked plan: %v", err)
	}
	if pBlocked.Status != tidy.PlanStatusBlocked {
		t.Fatalf("expected blocked status without --split-cue, got %s", pBlocked.Status)
	}
	hasH105 := false
	for _, b := range pBlocked.Albums[0].PendingDecisions {
		if strings.Contains(b, hygiene.RuleSingleFileImage) {
			hasH105 = true
		}
	}
	if !hasH105 {
		t.Fatalf("expected H-105 pending decision without --split-cue, got blockers=%+v pending=%+v", pBlocked.Albums[0].Blockers, pBlocked.Albums[0].PendingDecisions)
	}

	// 2. With --split-cue --orphan-policy booklet: plan succeeds, cleans (24/48) -> "Suite".
	out.Reset()
	errs.Reset()
	planPath := filepath.Join(tmp, "cue-plan.json")
	code = RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir,
		"--split-cue", "--orphan-policy", "booklet", "--out", planPath, "--json",
	}, &out, &errs)
	if code != ExitOK {
		t.Fatalf("plan --split-cue failed (%d): stderr=%s stdout=%s", code, errs.String(), out.String())
	}
	var pSplit tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pSplit); err != nil {
		t.Fatalf("unmarshal split plan: %v", err)
	}
	if pSplit.Status != tidy.PlanStatusReady || !pSplit.Overrides.SplitCUE {
		t.Fatalf("unexpected split plan status=%s overrides=%+v", pSplit.Status, pSplit.Overrides)
	}
	ap := pSplit.Albums[0]
	if ap.RawAlbumTitle != "Suite (24/48)" || ap.AlbumTitle != "Suite" {
		t.Fatalf("expected spec suffix clean Suite (24/48) -> Suite, got raw=%q clean=%q", ap.RawAlbumTitle, ap.AlbumTitle)
	}
	if ap.CueSplit == nil || len(ap.Tracks) != 3 {
		t.Fatalf("expected 3 cue split tracks, got cueSplit=%v tracks=%d", ap.CueSplit != nil, len(ap.Tracks))
	}
	if ap.Tracks[0].StartSample != 0 {
		t.Fatalf("expected Scheme A Track 1 StartSample=0, got %d", ap.Tracks[0].StartSample)
	}
	if pSplit.RequestHash == pBlocked.RequestHash {
		t.Fatal("expected request_hash to differ when --split-cue is set")
	}

	// 3. Apply plan (runs Gate 1 bit-perfect concat PCM SHA-256 + flac -t + Gate 4 doctor rescan).
	out.Reset()
	errs.Reset()
	walPath := filepath.Join(tmp, "cue.wal")
	if code = RunTidy([]string{"apply", "--plan", planPath, "--approve", "--confirm-hash", pSplit.RequestHash, "--wal", walPath}, &out, &errs); code != ExitOK {
		t.Fatalf("apply --split-cue failed (%d): stderr=%s stdout=%s", code, errs.String(), out.String())
	}

	// Verify output directory layout, embedded covers, booklet files, and source immutability.
	albumOutDir := filepath.Join(libDir, ap.TargetAlbumRelDir)
	splitPaths := make([]string, 0, len(ap.Tracks))
	for _, tr := range ap.Tracks {
		dst := filepath.Join(albumOutDir, filepath.FromSlash(tr.TargetRelPath))
		splitPaths = append(splitPaths, dst)
		cov, err := rawmeta.ExtractPrimaryCover(dst)
		if err != nil {
			t.Fatalf("expected embedded cover in %s: %v", dst, err)
		}
		info, err := rawmeta.InspectImageBytes(cov)
		if err != nil {
			t.Fatalf("inspect cover in %s: %v", dst, err)
		}
		if info.MIMEType != "image/jpeg" || info.Progressive || max(info.Width, info.Height) > 800 {
			t.Fatalf("unexpected embedded cover spec in %s: %+v", dst, info)
		}
	}
	for _, rel := range []string{
		"cover.jpg",
		filepath.Join("Booklet", "info.txt"),
		filepath.Join("Booklet", "Demo Artist - Suite.cue"),
		filepath.Join("Booklet", "scans", "scan1.jpg"),
		"tidy-manifest.json",
	} {
		if _, err := os.Stat(filepath.Join(albumOutDir, rel)); err != nil {
			t.Fatalf("expected archived file %s: %v", rel, err)
		}
	}

	// Re-verify concatenated PCM SHA-256 directly from archived library output.
	prober, err := ffprobe.New("")
	if err != nil {
		t.Fatal(err)
	}
	runner, err := ffmpeg.New("")
	if err != nil {
		t.Fatal(err)
	}
	sInfo, err := prober.ProbeAudioStream(t.Context(), srcFLAC)
	if err != nil {
		t.Fatal(err)
	}
	srcPCM, srcSamples, _, err := runner.RawPCMHashAndSamples(t.Context(), []string{srcFLAC}, sInfo.BitsPerSample, sInfo.Channels)
	if err != nil {
		t.Fatal(err)
	}
	dstPCM, dstSamples, _, err := runner.RawPCMHashAndSamples(t.Context(), splitPaths, sInfo.BitsPerSample, sInfo.Channels)
	if err != nil {
		t.Fatal(err)
	}
	if dstSamples != srcSamples || dstPCM != srcPCM {
		t.Fatalf("bit-perfect mismatch: src=(%d,%s) dst=(%d,%s)", srcSamples, srcPCM, dstSamples, dstPCM)
	}
	if afterSHA := sha256FileHex(t, srcFLAC); afterSHA != origFLACSHA {
		t.Fatalf("source inbox FLAC was modified! before=%s after=%s", origFLACSHA, afterSHA)
	}

	// 4. Explicit --album override must NOT be spec-suffix stripped.
	out.Reset()
	errs.Reset()
	code = RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir,
		"--split-cue", "--orphan-policy", "booklet", "--album", "My Title (24/48)", "--json",
	}, &out, &errs)
	if code != ExitOK {
		t.Fatalf("plan with explicit --album failed (%d): stderr=%s stdout=%s", code, errs.String(), out.String())
	}
	var pOverride tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pOverride); err != nil {
		t.Fatalf("unmarshal override plan: %v", err)
	}
	if pOverride.Albums[0].AlbumTitle != "My Title (24/48)" || pOverride.Albums[0].RawAlbumTitle != "" {
		t.Fatalf("expected explicit --album preserved verbatim, got title=%q raw=%q",
			pOverride.Albums[0].AlbumTitle, pOverride.Albums[0].RawAlbumTitle)
	}
}

func TestTidyBookletSubdirSymlinkBlocked(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "metaflac"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	tmp := t.TempDir()
	albumDir := filepath.Join(tmp, "inbox", "SymlinkCue")
	libDir := filepath.Join(tmp, "library")
	stageDir := filepath.Join(tmp, "staging")
	for _, d := range []string{libDir, stageDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makeSyntheticCueAlbum(t, albumDir)
	outsideFile := filepath.Join(tmp, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(albumDir, "scans", "evil.txt")); err != nil {
		t.Fatal(err)
	}

	var out, errs bytes.Buffer
	code := RunTidy([]string{
		"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir,
		"--split-cue", "--orphan-policy", "booklet", "--json",
	}, &out, &errs)
	if code != ExitNeedsReview {
		t.Fatalf("expected ExitNeedsReview on symlink inside scans/, got %d stderr=%s stdout=%s", code, errs.String(), out.String())
	}
	var p tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		t.Fatalf("unmarshal plan: %v", err)
	}
	hasH107 := false
	for _, b := range p.Albums[0].Blockers {
		if strings.Contains(b, hygiene.RuleUnsafeOrCollide) {
			hasH107 = true
		}
	}
	if !hasH107 {
		t.Fatalf("expected H-107 blocker for symlink inside scans/, got %+v", p.Albums[0].Blockers)
	}
}
