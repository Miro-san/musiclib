package metaedit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

func TestFLACEditAndTrailingCleanPreservesPCMAndMD5(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	flacBin, err := exec.LookPath("flac")
	if err != nil {
		t.Skip("flac unavailable")
	}
	metaflacBin, err := exec.LookPath("metaflac")
	if err != nil {
		t.Skip("metaflac unavailable")
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "src.flac")
	cmd := exec.Command(ff.Binary(), "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-metadata", "title=Hello", "-metadata", "artist=Tester", "-metadata", "album=Test",
		"-metadata", "track=1", "-c:a", "flac", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gen flac: %v: %s", err, out)
	}

	ctx := context.Background()
	pcmBefore, err := ff.PCMHash(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	rmBefore, err := rawmeta.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	// Copy and edit tags via metaflac.
	copyPath := filepath.Join(dir, "copy.flac")
	if err := CopyFileExclusive(src, copyPath); err != nil {
		t.Fatal(err)
	}
	if err := ApplyFLACEdits(ctx, metaflacBin, copyPath, TagEdits{TrackTotal: "1", Disc: "1", DiscTotal: "1"}, ""); err != nil {
		t.Fatal(err)
	}
	pcmAfter, err := ff.PCMHash(ctx, copyPath)
	if err != nil || pcmAfter != pcmBefore {
		t.Fatalf("PCM mismatch after metaflac edit: %q vs %q (%v)", pcmAfter, pcmBefore, err)
	}
	rmAfter, err := rawmeta.ReadFile(copyPath)
	if err != nil || rmAfter.StreamInfoMD5 != rmBefore.StreamInfoMD5 || rmAfter.TrackTotal != 1 {
		t.Fatalf("rawmeta after edit mismatch: %+v vs %+v (%v)", rmAfter, rmBefore, err)
	}

	// Append trailing QMCI/APETAGEX and clean it.
	raw, _ := os.ReadFile(src)
	dirty := filepath.Join(dir, "dirty.flac")
	_ = os.WriteFile(dirty, append(raw, []byte(" QMCI QQMusic APETAGEX")...), 0o644)
	cleaned := filepath.Join(dir, "cleaned.flac")
	if err := CleanFLACTrailingData(ctx, ff.Binary(), flacBin, metaflacBin, dirty, cleaned, 16); err != nil {
		t.Fatalf("CleanFLACTrailingData: %v", err)
	}
	if err := ffmpeg.CheckFLAC(ctx, cleaned); err != nil {
		t.Fatalf("cleaned flac -t failed: %v", err)
	}
	if err := ff.DecodeCheck(ctx, cleaned); err != nil {
		t.Fatalf("cleaned ffmpeg decode failed: %v", err)
	}
	rmClean, err := rawmeta.ReadFile(cleaned)
	if err != nil || rmClean.StreamInfoMD5 != rmBefore.StreamInfoMD5 {
		t.Fatalf("cleaned STREAMINFO MD5 mismatch: %q vs %q (%v)", rmClean.StreamInfoMD5, rmBefore.StreamInfoMD5, err)
	}
}
