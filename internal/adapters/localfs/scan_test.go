package localfs

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

type fakeProber struct {
	results map[string]core.TagProbeResult
	errs    map[string]error
	calls   []string
}

func (f *fakeProber) Probe(_ context.Context, path string) (core.TagProbeResult, error) {
	f.calls = append(f.calls, filepath.Base(path))
	if err, ok := f.errs[path]; ok {
		return core.TagProbeResult{}, err
	}
	if res, ok := f.results[path]; ok {
		return res, nil
	}
	return core.TagProbeResult{}, nil
}

func writeFile(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestScanAlbumSynthetic(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01 - A.m4a")
	p2 := filepath.Join(dir, "02 - B.MP3")
	writeFile(t, p1, "audio-one")
	writeFile(t, p2, "audio-two")
	writeFile(t, filepath.Join(dir, "cover.jpg"), "jpg")
	writeFile(t, filepath.Join(dir, "lyrics.zip"), "zip")
	if err := os.Mkdir(filepath.Join(dir, "extra"), 0o755); err != nil {
		t.Fatalf("mkdir extra: %v", err)
	}
	hasSymlink := true
	if err := os.Symlink("01 - A.m4a", filepath.Join(dir, "link.m4a")); err != nil {
		hasSymlink = false // filesystem without symlink support: continue without this sub-check
	}

	prober := &fakeProber{results: map[string]core.TagProbeResult{
		p1: {DurationSeconds: 123.4, RawTags: map[string]string{
			"title": "A", "artist": "X", "album": "Y", "track": "1/2", "date": "2020-01-01",
		}},
		p2: {RawTags: map[string]string{"title": "B", "artist": "X", "track": "2", "date": "2020-01-01"}},
	}}
	got, err := ScanAlbum(context.Background(), dir, prober)
	if err != nil {
		t.Fatalf("ScanAlbum: %v", err)
	}
	if got.Dir != dir {
		t.Fatalf("Dir = %q, want %q", got.Dir, dir)
	}
	if !reflect.DeepEqual(got.Covers, []string{"cover.jpg"}) {
		t.Fatalf("Covers = %v, want [cover.jpg]", got.Covers)
	}
	if len(got.Tracks) != 2 {
		t.Fatalf("Tracks = %d, want 2", len(got.Tracks))
	}
	if got.Tracks[0].FileName != "01 - A.m4a" || got.Tracks[1].FileName != "02 - B.MP3" {
		t.Fatalf("track order = [%s, %s], want deterministic name order", got.Tracks[0].FileName, got.Tracks[1].FileName)
	}
	tr := got.Tracks[0]
	if tr.Tags.Title != "A" || tr.Tags.Track != "1" || tr.Tags.TrackTotal != "2" || tr.Tags.Album != "Y" {
		t.Fatalf("track0 tags = %+v", tr.Tags)
	}
	if tr.DurationSeconds != 123.4 || tr.Ext != ".m4a" || tr.SizeBytes != int64(len("audio-one")) {
		t.Fatalf("track0 meta = dur %v ext %q size %d", tr.DurationSeconds, tr.Ext, tr.SizeBytes)
	}
	if len(tr.MissingFields) != 0 {
		t.Fatalf("track0 missing = %v, want none", tr.MissingFields)
	}
	if !reflect.DeepEqual(got.Tracks[1].MissingFields, []core.TagField{core.TagAlbum}) {
		t.Fatalf("track1 missing = %v, want [album]", got.Tracks[1].MissingFields)
	}
	// Skipped entries, deterministically sorted by directory order.
	reasons := map[string]string{}
	for _, s := range got.Skipped {
		reasons[s.FileName] = s.Reason
	}
	for _, wantName := range []string{"lyrics.zip", "extra"} {
		if reasons[wantName] == "" {
			t.Fatalf("Skipped missing %q: %v", wantName, got.Skipped)
		}
	}
	if hasSymlink {
		if reasons["link.m4a"] != "symbolic link not followed" {
			t.Fatalf("symlink reason = %q (skipped=%v)", reasons["link.m4a"], got.Skipped)
		}
	}
	// Prober was only asked about real audio files, never about cover/zip/dir/symlink.
	wantCalls := []string{"01 - A.m4a", "02 - B.MP3"}
	if !reflect.DeepEqual(prober.calls, wantCalls) {
		t.Fatalf("prober calls = %v, want %v", prober.calls, wantCalls)
	}
}

func TestScanAlbumProbeFailureIsRecordedNotFatal(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "01 - bad.m4a")
	writeFile(t, bad, "not really audio")
	prober := &fakeProber{errs: map[string]error{bad: errors.New("ffprobe failed: invalid data")}}

	got, err := ScanAlbum(context.Background(), dir, prober)
	if err != nil {
		t.Fatalf("ScanAlbum should not fail on per-file probe error: %v", err)
	}
	if len(got.Tracks) != 1 {
		t.Fatalf("Tracks = %d, want 1", len(got.Tracks))
	}
	tr := got.Tracks[0]
	if tr.ProbeError == "" || !strings.Contains(tr.ProbeError, "invalid data") {
		t.Fatalf("ProbeError = %q, want propagated error text", tr.ProbeError)
	}
	if len(tr.MissingFields) != len(core.TagFieldsFirstBatch) {
		t.Fatalf("MissingFields = %v, want all first-batch fields", tr.MissingFields)
	}
}

func TestScanAlbumRejectsBadInputs(t *testing.T) {
	prober := &fakeProber{}
	if _, err := ScanAlbum(context.Background(), "", prober); err == nil {
		t.Fatal("empty dir accepted")
	}
	if _, err := ScanAlbum(context.Background(), filepath.Join(t.TempDir(), "nope"), prober); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing dir error = %v", err)
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	writeFile(t, file, "x")
	if _, err := ScanAlbum(context.Background(), file, prober); err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("file-as-dir error = %v", err)
	}
	if _, err := ScanAlbum(context.Background(), t.TempDir(), nil); err == nil {
		t.Fatal("nil prober accepted")
	}
}

func TestScanAlbumReadOnlyLeavesSourceUntouched(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "01 - song.flac")
	writeFile(t, audio, "original bytes")
	if err := os.Chmod(audio, 0o444); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	beforeInfo, err := os.Stat(audio)
	if err != nil {
		t.Fatalf("stat before: %v", err)
	}
	beforeMod := beforeInfo.ModTime()
	before := sha256.Sum256([]byte("original bytes"))
	prober := &fakeProber{results: map[string]core.TagProbeResult{audio: {RawTags: map[string]string{"title": "song"}}}}
	if _, err := ScanAlbum(context.Background(), dir, prober); err != nil {
		t.Fatalf("ScanAlbum: %v", err)
	}
	data, err := os.ReadFile(audio)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if sha256.Sum256(data) != before {
		t.Fatal("audio file content changed during scan")
	}
	afterInfo, err := os.Stat(audio)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	if afterInfo.Mode().Perm() != 0o444 {
		t.Fatalf("mode changed to %o, want 0444", afterInfo.Mode().Perm())
	}
	if !afterInfo.ModTime().Equal(beforeMod) {
		t.Fatalf("mtime changed during scan: %v -> %v", beforeMod, afterInfo.ModTime())
	}
}

func TestScanAlbumRejectsSymlinkRoot(t *testing.T) {
	real := t.TempDir()
	linkParent := t.TempDir()
	link := filepath.Join(linkParent, "album-link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unsupported here: %v", err)
	}
	_, err := ScanAlbum(context.Background(), link, &fakeProber{})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("symlink root error = %v, want clear rejection", err)
	}
}

func TestScanAlbumCanceledContextReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "01 - a.m4a"), "a")
	writeFile(t, filepath.Join(dir, "02 - b.m4a"), "b")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ScanAlbum(ctx, dir, &fakeProber{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled scan error = %v, want context.Canceled", err)
	}
}

// cancelingProber cancels the context while probing (simulating a user cancel
// or timeout that arrives during ffprobe execution).
type cancelingProber struct {
	cancel context.CancelFunc
	err    error
	calls  int
}

func (c *cancelingProber) Probe(_ context.Context, _ string) (core.TagProbeResult, error) {
	c.calls++
	c.cancel()
	return core.TagProbeResult{}, c.err
}

func TestScanAlbumCancelDuringProbeReturnsContextError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "01 - a.m4a"), "a")
	writeFile(t, filepath.Join(dir, "02 - b.m4a"), "b")

	ctx, cancel := context.WithCancel(context.Background())
	p := &cancelingProber{cancel: cancel, err: errors.New("signal: killed")}
	_, err := ScanAlbum(ctx, dir, p)
	if err == nil {
		t.Fatal("ScanAlbum returned nil after context was canceled during Probe")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled wrapped", err)
	}
	if p.calls != 1 {
		t.Fatalf("prober calls = %d, want 1 (stop immediately after cancellation)", p.calls)
	}

	// Even if the prober reports a nil error, a canceled context must abort.
	ctx2, cancel2 := context.WithCancel(context.Background())
	p2 := &cancelingProber{cancel: cancel2, err: nil}
	if _, err := ScanAlbum(ctx2, dir, p2); !errors.Is(err, context.Canceled) {
		t.Fatalf("nil probe error with canceled ctx: err = %v, want context.Canceled", err)
	}
}
