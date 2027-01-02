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
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
	"github.com/Miro-san/musiclib/internal/adapters/tagger"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
)

func writeEmbedTestJPEG(t *testing.T, path string, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	if path != "" {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestTidyAutoEmbedExternalCoverPreservesExistingAndAudio(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "metaflac"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	tmp := t.TempDir()
	albumDir := filepath.Join(tmp, "inbox", "DemoAlbum")
	libDir := filepath.Join(tmp, "library")
	stageDir := filepath.Join(tmp, "staging")
	for _, d := range []string{albumDir, libDir, stageDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// External cover > 800px (must be normalized to <=800px Baseline JPEG when embedded).
	writeEmbedTestJPEG(t, filepath.Join(albumDir, "cover.jpg"), 1000, 1000, color.RGBA{R: 30, G: 90, B: 180, A: 255})

	// Track 1: coverless FLAC.
	t1Path := filepath.Join(albumDir, "01.flac")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-ar", "44100", "-ac", "2", "-c:a", "flac",
		"-metadata", "title=One", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=DemoAlbum", "-metadata", "date=2024", "-metadata", "track=1/3", "-metadata", "disc=1/1",
		t1Path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg t1: %v %s", err, b)
	}

	// Track 2: coverless MP3.
	t2Path := filepath.Join(albumDir, "02.mp3")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=523:duration=1",
		"-ar", "44100", "-ac", "2",
		"-metadata", "title=Two", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=DemoAlbum", "-metadata", "date=2024", "-metadata", "track=2/3", "-metadata", "disc=1/1",
		t2Path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg t2: %v %s", err, b)
	}

	// Track 3: FLAC that ALREADY has a small embedded Baseline JPEG cover (must NOT be overwritten).
	t3Path := filepath.Join(albumDir, "03.flac")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=659:duration=1",
		"-ar", "44100", "-ac", "2", "-c:a", "flac",
		"-metadata", "title=Three", "-metadata", "artist=Artist", "-metadata", "album_artist=Artist",
		"-metadata", "album=DemoAlbum", "-metadata", "date=2024", "-metadata", "track=3/3", "-metadata", "disc=1/1",
		t3Path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg t3: %v %s", err, b)
	}
	origSmallCover := writeEmbedTestJPEG(t, "", 400, 400, color.RGBA{R: 220, G: 60, B: 60, A: 255})
	if err := tagger.WriteFLAC(context.Background(), t3Path, tagger.TagPatch{}, origSmallCover, tagger.Options{}); err != nil {
		t.Fatalf("seed embedded cover on t3: %v", err)
	}

	// 1. Default plan (--embed-cover=true): only coverless tracks get EmbedExternalCover=true.
	planPath := filepath.Join(tmp, "plan-default.json")
	var out, errs bytes.Buffer
	if code := RunTidy([]string{"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir, "--out", planPath, "--json"}, &out, &errs); code != ExitOK {
		t.Fatalf("plan default failed (%d): %s", code, errs.String())
	}
	var pDefault tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pDefault); err != nil {
		t.Fatal(err)
	}
	if pDefault.Status != tidy.PlanStatusReady || pDefault.Overrides.NoEmbedCover {
		t.Fatalf("unexpected default plan: status=%s overrides=%+v", pDefault.Status, pDefault.Overrides)
	}
	embedBySrc := map[string]bool{}
	for _, tr := range pDefault.Albums[0].Tracks {
		embedBySrc[tr.SourceFileName] = tr.EmbedExternalCover
	}
	if !embedBySrc["01.flac"] || !embedBySrc["02.mp3"] || embedBySrc["03.flac"] {
		t.Fatalf("unexpected EmbedExternalCover map: %+v", embedBySrc)
	}

	// 2. Plan with --embed-cover=false: disables embedding and changes request_hash.
	out.Reset()
	errs.Reset()
	if code := RunTidy([]string{"plan", "--dir", albumDir, "--archive-root", libDir, "--staging-root", stageDir, "--embed-cover=false", "--json"}, &out, &errs); code != ExitOK {
		t.Fatalf("plan disabled failed (%d): %s", code, errs.String())
	}
	var pDisabled tidy.TidyPlan
	if err := json.Unmarshal(out.Bytes(), &pDisabled); err != nil {
		t.Fatal(err)
	}
	if !pDisabled.Overrides.NoEmbedCover {
		t.Fatalf("expected NoEmbedCover=true, got %+v", pDisabled.Overrides)
	}
	for _, tr := range pDisabled.Albums[0].Tracks {
		if tr.EmbedExternalCover {
			t.Fatalf("expected EmbedExternalCover=false on %s when disabled", tr.SourceFileName)
		}
	}
	if pDisabled.RequestHash == pDefault.RequestHash {
		t.Fatal("expected request_hash to differ when --embed-cover=false")
	}

	// 3. Apply default plan (runs Verify 5 gates including before.Verify + audio digest).
	out.Reset()
	errs.Reset()
	walPath := filepath.Join(tmp, "embed.wal")
	if code := RunTidy([]string{"apply", "--plan", planPath, "--approve", "--confirm-hash", pDefault.RequestHash, "--wal", walPath}, &out, &errs); code != ExitOK {
		t.Fatalf("apply failed (%d): %s\nstdout: %s", code, errs.String(), out.String())
	}

	// Verify coverless FLAC and MP3 now have <=800px Baseline JPEG embedded.
	albumOutDir := filepath.Join(libDir, pDefault.Albums[0].TargetAlbumRelDir)
	for _, tr := range pDefault.Albums[0].Tracks {
		dst := filepath.Join(albumOutDir, tr.TargetRelPath)
		cov, err := rawmeta.ExtractPrimaryCover(dst)
		if err != nil {
			t.Fatalf("expected embedded cover in %s: %v", dst, err)
		}
		info, err := rawmeta.InspectImageBytes(cov)
		if err != nil {
			t.Fatalf("inspect cover in %s: %v", dst, err)
		}
		if tr.SourceFileName == "03.flac" {
			if !bytes.Equal(cov, origSmallCover) {
				t.Fatalf("existing embedded cover on 03.flac was altered!")
			}
			continue
		}
		if info.MIMEType != "image/jpeg" || info.Progressive || max(info.Width, info.Height) > 800 {
			t.Fatalf("unexpected embedded cover spec in %s: %+v", dst, info)
		}
	}
}
