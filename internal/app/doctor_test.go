package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/lookup"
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

	// Fake lossless with 16 kHz brick-wall cutoff -> ExitOK (0), --strict ExitNeedsReview (3), H-108 warning.
	fakeDir := t.TempDir()
	fakeWAV := filepath.Join(fakeDir, "src.wav")
	fakeFLAC := filepath.Join(fakeDir, "01.flac")
	sr := 44100
	n := sr * 2
	wavBuf := make([]byte, 44+n*2)
	copy(wavBuf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wavBuf[4:8], uint32(36+n*2))
	copy(wavBuf[8:12], "WAVE")
	copy(wavBuf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wavBuf[16:20], 16)
	binary.LittleEndian.PutUint16(wavBuf[20:22], 1)
	binary.LittleEndian.PutUint16(wavBuf[22:24], 1)
	binary.LittleEndian.PutUint32(wavBuf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(wavBuf[28:32], uint32(sr*2))
	binary.LittleEndian.PutUint16(wavBuf[32:34], 2)
	binary.LittleEndian.PutUint16(wavBuf[34:36], 16)
	copy(wavBuf[36:40], "data")
	binary.LittleEndian.PutUint32(wavBuf[40:44], uint32(n*2))
	freqs := []float64{1000, 3000, 5000, 10000, 14500, 15000, 15500}
	for i := 0; i < n; i++ {
		var s float64
		ts := float64(i) / float64(sr)
		for _, f := range freqs {
			s += (0.5 / float64(len(freqs))) * math.Sin(2*math.Pi*f*ts)
		}
		binary.LittleEndian.PutUint16(wavBuf[44+2*i:], uint16(int16(s*32767.0)))
	}
	if err := os.WriteFile(fakeWAV, wavBuf, 0o644); err != nil {
		t.Fatal(err)
	}
	enc := exec.Command(runner.Binary(), "-nostdin", "-loglevel", "error", "-i", fakeWAV,
		"-metadata", "title=Fake", "-metadata", "artist=A", "-metadata", "album=B",
		"-metadata", "album_artist=A", "-metadata", "date=2026", "-metadata", "track=1/1", "-c:a", "flac", fakeFLAC)
	if out, err := enc.CombinedOutput(); err != nil {
		t.Fatalf("encode fake flac: %v: %s", err, out)
	}
	_ = os.Remove(fakeWAV)

	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--json", fakeDir}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("RunDoctor(fake lossless) exit=%d, want %d (err=%s)", code, ExitOK, stderr.String())
	}
	var fakeRep hygiene.Report
	if err := json.Unmarshal(stdout.Bytes(), &fakeRep); err != nil {
		t.Fatalf("unmarshal fake lossless report: %v", err)
	}
	foundH108 := false
	for _, f := range fakeRep.Albums[0].Findings {
		if f.RuleID == hygiene.RuleSuspectQuality {
			foundH108 = true
		}
	}
	if !foundH108 {
		t.Fatalf("expected H-108 finding for fake lossless: %+v", fakeRep.Albums[0].Findings)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--strict", fakeDir}, &stdout, &stderr); code != ExitNeedsReview {
		t.Fatalf("RunDoctor(--strict fake lossless) exit=%d, want %d", code, ExitNeedsReview)
	}
}

type docRoundTripFunc func(*http.Request) (*http.Response, error)

func (f docRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRunDoctorLookupSuccessAndOfflineFailClosed(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	dir := t.TempDir()
	genSyntheticAudio(t, runner.Binary(), filepath.Join(dir, "01.flac"), map[string]string{
		"title": "她说", "artist": "林俊杰", "album": "她说", "track": "1/1",
	})

	rtOK := docRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"resultCount": 1,
				"results": [{
					"wrapperType": "collection",
					"collectionId": 987654,
					"collectionName": "她说",
					"artistName": "林俊杰",
					"releaseDate": "2010-12-08T08:00:00Z",
					"trackCount": 14,
					"country": "TWN"
				}]
			}`)),
		}, nil
	})

	origFactory := newLookupClient
	defer func() { newLookupClient = origFactory }()
	cacheDir := t.TempDir()
	newLookupClient = func(cd string) (albumLookupClient, error) {
		return lookup.NewAppleClient(lookup.Options{
			BaseURL:     "https://apple.test",
			CacheDir:    cacheDir,
			HTTPClient:  &http.Client{Transport: rtOK},
			MinInterval: -1,
			RetryBase:   -1,
		})
	}

	var stdout, stderr bytes.Buffer
	if code := RunDoctor([]string{"--lookup", "--skip-decode", "--skip-quality", dir}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("RunDoctor --lookup exit=%d stderr=%s", code, stderr.String())
	}
	out := stdout.String()
	if reSHA256Hex.MatchString(out) || reUUIDv4.MatchString(out) {
		t.Fatalf("lookup text output leaked hash/UUID:\n%s", out)
	}
	if !strings.Contains(out, "建议值：专辑艺人=林俊杰  年份=2010") || !strings.Contains(out, "本地 1 首 vs Apple 参考 14 首") {
		t.Fatalf("lookup suggestions missing from output:\n%s", out)
	}

	// JSON output carries lookup payload.
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--lookup", "--json", "--skip-decode", "--skip-quality", dir}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("RunDoctor --lookup --json exit=%d stderr=%s", code, stderr.String())
	}
	var rep hygiene.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal lookup json: %v", err)
	}
	if rep.Albums[0].Lookup == nil || rep.Albums[0].Lookup.ReleaseYear != 2010 || !rep.Albums[0].Lookup.FromCache {
		t.Fatalf("unexpected lookup field in json: %+v", rep.Albums[0].Lookup)
	}

	// Offline fail-closed (DECISIONS #20): network error -> ExitRuntime (5) + LOOKUP_OFFLINE.
	rtOffline := docRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, io.EOF
	})
	newLookupClient = func(cd string) (albumLookupClient, error) {
		return lookup.NewAppleClient(lookup.Options{
			BaseURL:     "https://apple.test",
			CacheDir:    t.TempDir(),
			MinInterval: -1,
			RetryBase:   time.Millisecond,
			MaxRetries:  1,
			HTTPClient:  &http.Client{Transport: rtOffline},
		})
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--lookup", "--skip-decode", "--skip-quality", dir}, &stdout, &stderr); code != ExitRuntime {
		t.Fatalf("offline lookup exit=%d, want %d (err=%s)", code, ExitRuntime, stderr.String())
	}
	if !strings.Contains(stderr.String(), "LOOKUP_OFFLINE") {
		t.Fatalf("expected LOOKUP_OFFLINE error code, got stderr=%q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{"--lookup", "--json", "--skip-decode", "--skip-quality", dir}, &stdout, &stderr); code != ExitRuntime {
		t.Fatalf("offline lookup --json exit=%d, want %d", code, ExitRuntime)
	}
	if !strings.Contains(stderr.String(), `"code": "LOOKUP_OFFLINE"`) {
		t.Fatalf("expected JSON LOOKUP_OFFLINE, got stderr=%q", stderr.String())
	}
}

func TestRunDoctorTidiedTwoLevelAndMultiDiscLibrary(t *testing.T) {
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	lib := t.TempDir()
	albDir := filepath.Join(lib, "Artist", "2020 - MultiDisc")
	disc1 := filepath.Join(albDir, "Disc 01")
	disc2 := filepath.Join(albDir, "Disc 02")
	booklet := filepath.Join(albDir, "Booklet")
	for _, d := range []string{disc1, disc2, booklet} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	genSyntheticAudio(t, runner.Binary(), filepath.Join(disc1, "01 - A.flac"), map[string]string{
		"title": "A", "artist": "Artist", "album": "MultiDisc", "album_artist": "Artist",
		"date": "2020", "track": "1", "TRACKTOTAL": "1", "disc": "1", "DISCTOTAL": "2",
	})
	_ = os.WriteFile(filepath.Join(disc1, "01 - A.lrc"), []byte("[00:00.00]A"), 0o644)
	genSyntheticAudio(t, runner.Binary(), filepath.Join(disc2, "01 - B.flac"), map[string]string{
		"title": "B", "artist": "Artist", "album": "MultiDisc", "album_artist": "Artist",
		"date": "2020", "track": "1", "TRACKTOTAL": "1", "disc": "2", "DISCTOTAL": "2",
	})
	_ = os.WriteFile(filepath.Join(albDir, "cover.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9}, 0o644)
	_ = os.WriteFile(filepath.Join(booklet, "scan.pdf"), []byte("%PDF-1.4"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "tidy-manifest.json"), []byte(`{"schema_version":"tidy-manifest/v1"}`), 0o644)

	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{"--strict", lib}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("doctor --strict on tidied library exit=%d, want 0\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 张专辑，2 首音频") || !strings.Contains(stdout.String(), "全部健康") {
		t.Fatalf("unexpected doctor summary:\n%s", stdout.String())
	}

	// Symlink inside Booklet/ must still fail closed with H-107 (ExitValidation).
	if err := os.Symlink("/etc/hosts", filepath.Join(booklet, "escape.pdf")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDoctor([]string{lib}, &stdout, &stderr); code != ExitValidation {
		t.Fatalf("doctor with symlink in Booklet exit=%d, want %d\nout=%s\nerr=%s", code, ExitValidation, stdout.String(), stderr.String())
	}
}

func TestRunDoctorRealFixtureEnv(t *testing.T) {
	dir := os.Getenv("MUSICLIB_TEST_ALBUM")
	if dir == "" {
		t.Skip("MUSICLIB_TEST_ALBUM not set; skipping real-fixture doctor test")
	}
	hashesBefore, mtimesBefore := snapshotDirState(t, dir)
	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{"--json", dir}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("doctor on real fixture exit=%d stderr=%s", code, stderr.String())
	}
	var rep hygiene.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if rep.Summary.Errors != 0 || rep.Summary.Albums != 1 || rep.Summary.Tracks == 0 {
		t.Fatalf("unexpected real fixture doctor summary: %+v", rep.Summary)
	}
	hashesAfter, mtimesAfter := snapshotDirState(t, dir)
	for p, before := range hashesBefore {
		if hashesAfter[p] != before || !mtimesAfter[p].Equal(mtimesBefore[p]) {
			t.Fatalf("K9 violation: real fixture %s changed during doctor", p)
		}
	}
}
