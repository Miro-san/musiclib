package metaedit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/ffprobe"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

func TestFLACEditAndTrailingCleanPreservesPCMAndMD5(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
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
		"-metadata", "track=1",
		"-metadata", "ISRC=TW123",
		"-metadata", "C=This Hi-res. music track is downloaded from Sony Select, and sales in mainland China only.",
		"-metadata", "QBZ:TID=123",
		"-c:a", "flac", src)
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

	// Append trailing QMCI/APETAGEX and clean container + H-011 junk tags together.
	raw, _ := os.ReadFile(src)
	dirty := filepath.Join(dir, "dirty.flac")
	_ = os.WriteFile(dirty, append(raw, []byte(" QMCI QQMusic APETAGEX")...), 0o644)
	cleaned := filepath.Join(dir, "cleaned.flac")
	if err := CleanFLACContainer(ctx, ff.Binary(), flacBin, metaflacBin, dirty, cleaned, 16, []string{"C", "QBZ:TID"}); err != nil {
		t.Fatalf("CleanFLACContainer: %v", err)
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
	if rmClean.TrailingTag != "" {
		t.Fatalf("trailing tag still present: %q", rmClean.TrailingTag)
	}
	pcmClean, err := ff.PCMHash(ctx, cleaned)
	if err != nil || pcmClean != pcmBefore {
		t.Fatalf("cleaned PCM mismatch: %q vs %q (%v)", pcmClean, pcmBefore, err)
	}
	pr, err := prober.Probe(ctx, cleaned)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasC := rmClean.VorbisComments["C"]; hasC {
		t.Fatalf("expected C tag deleted, still in %+v", rmClean.VorbisComments)
	}
	if _, hasQBZ := rmClean.VorbisComments["QBZ:TID"]; hasQBZ {
		t.Fatalf("expected QBZ:TID tag deleted, still in %+v", rmClean.VorbisComments)
	}
	if rmClean.VorbisComments["ISRC"] != "TW123" && pr.RawTags["ISRC"] != "TW123" {
		t.Fatalf("expected ISRC preserved, got vorbis=%+v probe=%+v", rmClean.VorbisComments, pr.RawTags)
	}
}

func TestM4ADeleteCommentPreservesPCMAndTags(t *testing.T) {
	ff, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	prober, err := ffprobe.NewDefault()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
	}
	apBin, err := exec.LookPath("AtomicParsley")
	if err != nil {
		t.Skip("AtomicParsley unavailable")
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "track.m4a")
	cmd := exec.Command(ff.Binary(), "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.4",
		"-metadata", "title=別", "-metadata", "artist=宋冬野", "-metadata", "album=再想想",
		"-metadata", "comment=AM JP Kick",
		"-c:a", "alac", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gen m4a: %v: %s", err, out)
	}

	ctx := context.Background()
	pcmBefore, err := ff.PCMHash(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, "staged.m4a")
	if err := CopyFileExclusive(src, staged); err != nil {
		t.Fatal(err)
	}
	if err := ApplyM4AEdits(ctx, apBin, staged, TagEdits{DeleteTags: []string{"comment"}}, ""); err != nil {
		t.Fatalf("ApplyM4AEdits delete comment: %v", err)
	}
	pcmAfter, err := ff.PCMHash(ctx, staged)
	if err != nil || pcmAfter != pcmBefore {
		t.Fatalf("M4A PCM mismatch after comment delete: %q vs %q (%v)", pcmAfter, pcmBefore, err)
	}
	pr, err := prober.Probe(ctx, staged)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := pr.RawTags["comment"]; ok && v != "" {
		t.Fatalf("expected comment deleted, got %q (all=%+v)", v, pr.RawTags)
	}
	if pr.RawTags["title"] != "別" || pr.RawTags["artist"] != "宋冬野" {
		t.Fatalf("expected title/artist preserved, got %+v", pr.RawTags)
	}
}
