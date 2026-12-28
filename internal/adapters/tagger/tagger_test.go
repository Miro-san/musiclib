package tagger

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }
func boolPtr(b bool) *bool    { return &b }

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / w),
				G: uint8((y * 255) / h),
				B: 160,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func requireMediaTools(t *testing.T) (*ffmpeg.Runner, *ffprobe.Prober) {
	t.Helper()
	r, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	p, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
	}
	return r, p
}

func TestNormalizeEmbeddedCover(t *testing.T) {
	big := makeJPEG(t, 1200, 900)
	out, changed, err := NormalizeEmbeddedCover(big, 800)
	if err != nil {
		t.Fatalf("NormalizeEmbeddedCover: %v", err)
	}
	if !changed {
		t.Fatal("expected oversized cover to be resized")
	}
	info, err := rawmeta.InspectImageBytes(out)
	if err != nil {
		t.Fatalf("inspect resized cover: %v", err)
	}
	if info.Width != 800 || info.Height != 600 || info.Progressive {
		t.Fatalf("unexpected resized cover info: %+v", info)
	}
	// Calling again on the already-normalized baseline JPEG should be a no-op.
	out2, changed2, err := NormalizeEmbeddedCover(out, 800)
	if err != nil || changed2 || !bytes.Equal(out2, out) {
		t.Fatalf("expected no-op on baseline 800x600 JPEG, changed=%v err=%v", changed2, err)
	}
}

func TestWriteFLACAndStripTrailingData(t *testing.T) {
	if _, err := exec.LookPath("metaflac"); err != nil {
		t.Skip("metaflac unavailable")
	}
	if _, err := exec.LookPath("flac"); err != nil {
		t.Skip("flac unavailable")
	}
	runner, prober := requireMediaTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "01.flac")

	cmd := exec.CommandContext(ctx, runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-ar", "44100", "-sample_fmt", "s16",
		"-metadata", "TITLE=Original",
		"-metadata", "ARTIST=TestArtist",
		"-metadata", "ALBUM=TestAlbum",
		"-metadata", "TRACKNUMBER=1",
		"-metadata", "ISRC=CN-TEST-0001",
		path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synth flac failed: %v: %s", err, out)
	}

	origPCM, err := runner.PCMHash(ctx, path)
	if err != nil {
		t.Fatalf("orig PCMHash: %v", err)
	}
	origRM, err := rawmeta.ReadFile(path)
	if err != nil {
		t.Fatalf("orig rawmeta: %v", err)
	}

	// Append fake QMCI trailing bytes (H-010 simulation).
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("QMCI\x00\x00\x00\x08TESTDATA")); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	if err := StripFLACTrailingData(ctx, path, Options{}); err != nil {
		t.Fatalf("StripFLACTrailingData: %v", err)
	}
	cover, _, err := NormalizeEmbeddedCover(makeJPEG(t, 1000, 1000), 800)
	if err != nil {
		t.Fatal(err)
	}
	patch := TagPatch{
		AlbumArtist: strPtr("TestAlbumArtist"),
		Date:        strPtr("2025"),
		TrackTotal:  intPtr(10),
	}
	if err := WriteFLAC(ctx, path, patch, cover, Options{}); err != nil {
		t.Fatalf("WriteFLAC: %v", err)
	}

	// Verify PCM hash, STREAMINFO MD5, flac -t, custom ISRC, and resized cover.
	afterPCM, err := runner.PCMHash(ctx, path)
	if err != nil || afterPCM != origPCM {
		t.Fatalf("PCM mismatch: before=%s after=%s err=%v", origPCM, afterPCM, err)
	}
	if err := ffmpeg.CheckFLAC(ctx, path); err != nil {
		t.Fatalf("flac -t after strip+tag failed: %v", err)
	}
	afterRM, err := rawmeta.ReadFile(path)
	if err != nil {
		t.Fatalf("after rawmeta: %v", err)
	}
	if afterRM.StreamInfoMD5 != origRM.StreamInfoMD5 {
		t.Fatalf("STREAMINFO MD5 changed: before=%s after=%s", origRM.StreamInfoMD5, afterRM.StreamInfoMD5)
	}
	if afterRM.TrailingTag != "" {
		t.Fatalf("trailing tag still present: %q", afterRM.TrailingTag)
	}
	if afterRM.TrackNumber != 1 || afterRM.TrackTotal != 10 {
		t.Fatalf("track atom = %d/%d, want 1/10", afterRM.TrackNumber, afterRM.TrackTotal)
	}
	if len(afterRM.EmbeddedCovers) != 1 || afterRM.EmbeddedCovers[0].Width != 800 {
		t.Fatalf("unexpected embedded covers: %+v", afterRM.EmbeddedCovers)
	}
	pr, err := prober.Probe(ctx, path)
	if err != nil {
		t.Fatalf("probe after write: %v", err)
	}
	if pr.RawTags["ISRC"] != "CN-TEST-0001" && pr.RawTags["isrc"] != "CN-TEST-0001" {
		t.Fatalf("custom ISRC tag lost: %+v", pr.RawTags)
	}
	if afterRM.VorbisComments["ALBUMARTIST"] != "TestAlbumArtist" || afterRM.VorbisComments["DATE"] != "2025" {
		t.Fatalf("vorbis comments missing patch: %+v", afterRM.VorbisComments)
	}
}

func TestWriteMP4PreservesCustomAtomsAndPCM(t *testing.T) {
	if _, err := exec.LookPath("AtomicParsley"); err != nil {
		t.Skip("AtomicParsley unavailable")
	}
	runner, _ := requireMediaTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "01.m4a")

	cmd := exec.CommandContext(ctx, runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-ar", "44100", "-c:a", "alac",
		"-metadata", "title=M4ATrack",
		"-metadata", "artist=M4AArtist",
		"-metadata", "album=M4AAlbum",
		"-metadata", "track=1",
		path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synth alac m4a failed: %v: %s", err, out)
	}
	// Inject a custom rDNS atom simulating Apple Music isrc/upc preservation.
	inj := exec.CommandContext(ctx, "AtomicParsley", path, "--overWrite",
		"--rDNSatom", "CN-M4A-9999", "name=isrc", "domain=com.apple.iTunes")
	if out, err := inj.CombinedOutput(); err != nil {
		t.Fatalf("inject custom rDNS atom failed: %v: %s", err, out)
	}

	origPCM, err := runner.PCMHash(ctx, path)
	if err != nil {
		t.Fatalf("orig PCMHash: %v", err)
	}
	origRM, err := rawmeta.ReadFile(path)
	if err != nil {
		t.Fatalf("orig rawmeta: %v", err)
	}
	if len(origRM.CustomAtoms) == 0 {
		t.Fatalf("expected custom atom in fixture before WriteMP4, got %+v", origRM)
	}

	cover, _, err := NormalizeEmbeddedCover(makeJPEG(t, 960, 960), 800)
	if err != nil {
		t.Fatal(err)
	}
	patch := TagPatch{
		AlbumArtist: strPtr("Various Artists"),
		Date:        strPtr("2024"),
		TrackTotal:  intPtr(8),
		Compilation: boolPtr(true),
	}
	if err := WriteMP4(ctx, path, patch, cover, Options{}); err != nil {
		t.Fatalf("WriteMP4: %v", err)
	}

	afterPCM, err := runner.PCMHash(ctx, path)
	if err != nil || afterPCM != origPCM {
		t.Fatalf("PCM mismatch after WriteMP4: before=%s after=%s err=%v", origPCM, afterPCM, err)
	}
	afterRM, err := rawmeta.ReadFile(path)
	if err != nil {
		t.Fatalf("after rawmeta: %v", err)
	}
	if afterRM.TrackNumber != 1 || afterRM.TrackTotal != 8 {
		t.Fatalf("trkn after WriteMP4 = %d/%d, want 1/8", afterRM.TrackNumber, afterRM.TrackTotal)
	}
	if !afterRM.Compilation {
		t.Fatalf("expected compilation=true after WriteMP4")
	}
	if len(afterRM.EmbeddedCovers) != 1 || afterRM.EmbeddedCovers[0].Width != 800 {
		t.Fatalf("unexpected embedded covers after WriteMP4: %+v", afterRM.EmbeddedCovers)
	}
	atomSet := map[string]bool{}
	for _, a := range afterRM.CustomAtoms {
		atomSet[a] = true
	}
	for _, a := range origRM.CustomAtoms {
		if !atomSet[a] {
			t.Fatalf("custom atom %q lost after WriteMP4! before=%v after=%v", a, origRM.CustomAtoms, afterRM.CustomAtoms)
		}
	}
}

func TestWriteMP3PreservesAudioPCM(t *testing.T) {
	runner, prober := requireMediaTools(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "01.mp3")

	cmd := exec.CommandContext(ctx, runner.Binary(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-ar", "44100", "-c:a", "libmp3lame", "-b:a", "128k",
		"-metadata", "title=MP3Track",
		"-metadata", "artist=MP3Artist",
		"-metadata", "album=MP3Album",
		"-metadata", "track=2",
		path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synth mp3 failed: %v: %s", err, out)
	}

	origPCM, err := runner.PCMHash(ctx, path)
	if err != nil {
		t.Fatalf("orig PCMHash: %v", err)
	}
	cover, _, err := NormalizeEmbeddedCover(makeJPEG(t, 600, 600), 800)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteMP3(path, TagPatch{
		AlbumArtist: strPtr("MP3AlbumArtist"),
		TrackTotal:  intPtr(12),
		Date:        strPtr("2023"),
	}, cover); err != nil {
		t.Fatalf("WriteMP3: %v", err)
	}
	afterPCM, err := runner.PCMHash(ctx, path)
	if err != nil || afterPCM != origPCM {
		t.Fatalf("MP3 PCM mismatch: before=%s after=%s err=%v", origPCM, afterPCM, err)
	}
	afterRM, err := rawmeta.ReadFile(path)
	if err != nil {
		t.Fatalf("after rawmeta: %v", err)
	}
	if afterRM.TrackNumber != 2 || afterRM.TrackTotal != 12 {
		t.Fatalf("TRCK = %d/%d, want 2/12", afterRM.TrackNumber, afterRM.TrackTotal)
	}
	if len(afterRM.EmbeddedCovers) != 1 || afterRM.EmbeddedCovers[0].Width != 600 {
		t.Fatalf("APIC mismatch: %+v", afterRM.EmbeddedCovers)
	}
	pr, err := prober.Probe(ctx, path)
	if err != nil {
		t.Fatalf("probe after mp3 write: %v", err)
	}
	if pr.RawTags["album_artist"] != "MP3AlbumArtist" && pr.RawTags["ALBUM_ARTIST"] != "MP3AlbumArtist" {
		t.Fatalf("missing album_artist after WriteMP3: %+v", pr.RawTags)
	}
}
