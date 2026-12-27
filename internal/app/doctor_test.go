package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

var (
	reSHA256Hex = regexp.MustCompile(`[0-9a-fA-F]{64}`)
	reUUIDv4    = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
)

func genSyntheticAudio(t *testing.T, ffmpegBin, out string, meta map[string]string) {
	t.Helper()
	args := []string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.3"}
	for k, v := range meta {
		args = append(args, "-metadata", k+"="+v)
	}
	args = append(args, out)
	cmd := exec.Command(ffmpegBin, args...)
	if outBytes, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate %s: %v: %s", out, err, outBytes)
	}
}

func snapshotDirState(t *testing.T, root string) (map[string]string, map[string]time.Time) {
	t.Helper()
	hashes := map[string]string{}
	mtimes := map[string]time.Time{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		f, oerr := os.Open(p)
		if oerr != nil {
			t.Fatalf("open %s: %v", p, oerr)
		}
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		info, _ := d.Info()
		hashes[p] = hex.EncodeToString(h.Sum(nil))
		mtimes[p] = info.ModTime()
		return nil
	})
	return hashes, mtimes
}

func TestRunDoctorReadOnlySyntheticSuite(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	root := t.TempDir()

	// Root clutter (.DS_Store).
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Album A: healthy track with colon in filename, missing tracktotal, dual cover, .lrc, lyrics zip.
	albA := filepath.Join(root, "Album A")
	if err := os.MkdirAll(albA, 0o755); err != nil {
		t.Fatal(err)
	}
	genSyntheticAudio(t, runner.Binary(), filepath.Join(albA, "01 - 10_30.flac"), map[string]string{
		"title": "10:30", "artist": "测试歌手", "album": "测试专辑", "album_artist": "测试歌手", "date": "2026", "track": "1",
	})
	_ = os.WriteFile(filepath.Join(albA, "folder.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9}, 0o644)
	_ = os.WriteFile(filepath.Join(albA, "large_cover.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x04, 0x00, 0x00, 0xFF, 0xD9}, 0o644)
	_ = os.WriteFile(filepath.Join(albA, "01 - 10_30.lrc"), []byte("[00:00.00]hello"), 0o644)
	_ = os.WriteFile(filepath.Join(albA, "lyrics.zip"), []byte("PK"), 0o644)
	_ = os.WriteFile(filepath.Join(albA, "notes.txt"), []byte("misc"), 0o644)

	hashesBefore, mtimesBefore := snapshotDirState(t, root)

	// Default Chinese report: exit 0, zero hashes, zero UUIDs.
	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{root}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunDoctor exit=%d stderr=%s", code, stderr.String())
	}
	text := stdout.String()
	if reSHA256Hex.MatchString(text) {
		t.Fatalf("default doctor output leaked SHA-256 hash:\n%s", text)
	}
	if reUUIDv4.MatchString(text) {
		t.Fatalf("default doctor output leaked UUID v4:\n%s", text)
	}
	if !bytes.Contains([]byte(text), []byte("01 - 10_30.lrc")) || !bytes.Contains([]byte(text), []byte("Booklet/")) || !bytes.Contains([]byte(text), []byte("large_cover.jpg")) {
		t.Fatalf("expected .lrc, Booklet/ and H-004 dual-cover findings:\n%s", text)
	}

	// --strict returns ExitNeedsReview (3) because notes.txt is needs_decision.
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--strict", root}, &stdout, &stderr); code != ExitNeedsReview {
		t.Fatalf("RunDoctor --strict exit=%d, want %d", code, ExitNeedsReview)
	}

	// --json emits valid doctor/v1 JSON.
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--json", "--dir", root}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("RunDoctor --json exit=%d stderr=%s", code, stderr.String())
	}
	var rep hygiene.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid doctor/v1 JSON: %v\n%s", err, stdout.String())
	}
	if rep.SchemaVersion != hygiene.SchemaVersion || rep.Summary.Albums != 1 || rep.Summary.Tracks != 1 {
		t.Fatalf("unexpected report summary: %+v", rep.Summary)
	}

	// Verify K9: all files byte-identical and mtime untouched.
	hashesAfter, mtimesAfter := snapshotDirState(t, root)
	for p, before := range hashesBefore {
		if hashesAfter[p] != before {
			t.Fatalf("file %s modified during read-only doctor", p)
		}
		if !mtimesAfter[p].Equal(mtimesBefore[p]) {
			t.Fatalf("file %s mtime changed during read-only doctor", p)
		}
	}

	// Bad extension (fake FLAC) -> ExitValidation (4).
	badDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badDir, "fake.flac"), []byte("not flac"), 0o644)
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{badDir}, &stdout, &stderr); code != ExitValidation {
		t.Fatalf("RunDoctor fake.flac exit=%d, want %d (out=%s err=%s)", code, ExitValidation, stdout.String(), stderr.String())
	}

	// Usage error -> ExitUsage (2).
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor(nil, &stdout, &stderr); code != ExitUsage {
		t.Fatalf("RunDoctor(nil) exit=%d, want %d", code, ExitUsage)
	}

	// Trailing non-standard QMCI/APETAGEX on valid FLAC -> ExitOK (0) with H-010, no H-101.
	trailDir := t.TempDir()
	cleanFLAC := filepath.Join(trailDir, "01.flac")
	genSyntheticAudio(t, runner.Binary(), cleanFLAC, map[string]string{
		"title": "OK", "artist": "A", "album": "B", "album_artist": "A", "date": "2026", "track": "1/1",
	})
	rawBytes, err := os.ReadFile(cleanFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cleanFLAC, append(rawBytes, []byte(" QMCI QQMusic APETAGEX")...), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--json", trailDir}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("RunDoctor(trailing) exit=%d, want %d (out=%s err=%s)", code, ExitOK, stdout.String(), stderr.String())
	}
	var trailRep hygiene.Report
	if err := json.Unmarshal(stdout.Bytes(), &trailRep); err != nil {
		t.Fatalf("unmarshal trail report: %v", err)
	}
	if trailRep.Summary.Errors != 0 {
		t.Fatalf("trailing FLAC produced errors: %+v", trailRep.Albums[0].Findings)
	}
	foundH010 := false
	for _, f := range trailRep.Albums[0].Findings {
		if f.RuleID == hygiene.RuleFLACTrailingData {
			foundH010 = true
		}
	}
	if !foundH010 {
		t.Fatalf("expected H-010 in findings: %+v", trailRep.Albums[0].Findings)
	}

	// Real mid-frame corruption in FLAC (corrupt near the end of audio frames,
	// past the 8KB FLAC metadata PADDING block) -> ExitValidation (4) with H-101.
	corruptDir := t.TempDir()
	corruptFLAC := filepath.Join(corruptDir, "01.flac")
	genSyntheticAudio(t, runner.Binary(), corruptFLAC, map[string]string{
		"title": "Bad", "artist": "A", "album": "B", "album_artist": "A", "date": "2026", "track": "1/1",
	})
	corruptBytes, err := os.ReadFile(corruptFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if len(corruptBytes) < 100 {
		t.Fatalf("synthetic flac unexpectedly small: %d", len(corruptBytes))
	}
	pos := len(corruptBytes) - 64
	if pos < 0 {
		pos = 0
	}
	for i := pos; i < pos+32 && i < len(corruptBytes); i++ {
		corruptBytes[i] ^= 0xFF
	}
	if err := os.WriteFile(corruptFLAC, corruptBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{corruptDir}, &stdout, &stderr); code != ExitValidation {
		t.Fatalf("RunDoctor(corrupt) exit=%d, want %d (out=%s err=%s)", code, ExitValidation, stdout.String(), stderr.String())
	}
}
