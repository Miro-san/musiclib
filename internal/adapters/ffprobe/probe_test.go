package ffprobe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestParseProbeOutput(t *testing.T) {
	data := []byte(`{
	  "format": {
	    "duration": "245.123456",
	    "tags": {"title": "雨 (Intro)", "artist": "宋冬野", "album": "再想想", "date": "2026-06-29", "track": "1/11"}
	  }
	}`)
	res, err := parseProbeOutput(data)
	if err != nil {
		t.Fatalf("parseProbeOutput: %v", err)
	}
	if res.DurationSeconds != 245.123456 {
		t.Fatalf("duration = %v", res.DurationSeconds)
	}
	if len(res.RawTags) != 5 || res.RawTags["title"] != "雨 (Intro)" || res.RawTags["track"] != "1/11" {
		t.Fatalf("raw tags = %v", res.RawTags)
	}
}

func TestParseProbeOutputEmptyAndInvalid(t *testing.T) {
	res, err := parseProbeOutput([]byte(`{"format":{}}`))
	if err != nil {
		t.Fatalf("empty format should parse: %v", err)
	}
	if res.RawTags == nil || len(res.RawTags) != 0 || res.DurationSeconds != 0 {
		t.Fatalf("empty format result = %+v", res)
	}
	res, err = parseProbeOutput([]byte(`{"format":{"duration":"not-a-number"}}`))
	if err != nil {
		t.Fatalf("bad duration should not fail parse: %v", err)
	}
	if res.DurationSeconds != 0 {
		t.Fatalf("bad duration = %v, want 0", res.DurationSeconds)
	}
	if _, err := parseProbeOutput([]byte(`not json`)); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestNewMissingBinaryIsActionable(t *testing.T) {
	_, err := New(filepath.Join(t.TempDir(), "definitely-not-ffprobe"))
	if err == nil {
		t.Fatal("New succeeded with missing binary")
	}
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
	for _, want := range []string{"install FFmpeg/ffprobe", EnvBinary} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q should contain %q", err.Error(), want)
		}
	}
}

func TestProbeRealAlbumFirstTrack(t *testing.T) {
	prober, err := NewDefault()
	if err != nil {
		t.Skipf("ffprobe not available here: %v", err)
	}
	dir := os.Getenv("MUSICLIB_TEST_ALBUM")
	if dir == "" {
		t.Skip("MUSICLIB_TEST_ALBUM not set; skipping real-fixture probe test")
	}
	path := filepath.Join(dir, "01. 雨 (Intro).m4a")
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("MUSICLIB_TEST_ALBUM is set but fixture is missing (%v)", statErr)
	}
	res, err := prober.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if res.RawTags["title"] != "雨 (Intro)" || res.RawTags["album"] != "再想想" ||
		res.RawTags["artist"] != "宋冬野" || res.RawTags["track"] != "1/11" || res.RawTags["date"] != "2026-06-29" {
		t.Fatalf("unexpected tags: %v", res.RawTags)
	}
	if res.DurationSeconds <= 0 {
		t.Fatalf("duration = %v, want > 0", res.DurationSeconds)
	}
}

// writeFakeProbe writes a tiny executable shell script to act as ffprobe.
func writeFakeProbe(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-ffprobe")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake probe: %v", err)
	}
	return path
}

func TestProbeStderrIsBoundedAndUTF8Safe(t *testing.T) {
	// Prints far more than the cap in both ASCII and multi-byte Chinese, then
	// exits non-zero. The error must stay bounded, valid UTF-8 and single-line
	// enough to read in an email/CLI.
	long := strings.Repeat("中文错误信息", 200)
	fake := writeFakeProbe(t, `printf '%s' '`+long+`' >&2; exit 1`)
	p, err := New(fake)
	if err != nil {
		t.Fatalf("New(fake): %v", err)
	}
	_, err = p.Probe(context.Background(), "/some/album/01 - 歌.m4a")
	if err == nil {
		t.Fatal("Probe succeeded despite non-zero exit")
	}
	msg := err.Error()
	if !utf8.ValidString(msg) {
		t.Fatal("error message is not valid UTF-8 (rune cut went wrong)")
	}
	// The Chinese excerpt is 300 runes + ellipsis, not more.
	runes := []rune(msg)
	if len(runes) > 420 {
		t.Fatalf("error message too long: %d runes", len(runes))
	}
	if !strings.Contains(msg, "…") {
		t.Fatalf("truncated stderr should end with an ellipsis: %q", msg[len(msg)-40:])
	}
}

func TestProbeContextCanceledReportsContextError(t *testing.T) {
	fake := writeFakeProbe(t, `sleep 5`)
	p, err := New(fake)
	if err != nil {
		t.Fatalf("New(fake): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = p.Probe(ctx, "/some/album/01.m4a")
	if err == nil {
		t.Fatal("Probe succeeded despite cancelled context")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context error wrapped", err)
	}
	if strings.Contains(err.Error(), "signal: killed") && !strings.Contains(err.Error(), "context") {
		t.Fatalf("error should mention context cancellation, got %q", err.Error())
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Probe took %v after context deadline", elapsed)
	}

	// Already-cancelled context returns promptly without running the child.
	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	start = time.Now()
	if _, err := p.Probe(canceled, "/some/album/01.m4a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("pre-canceled Probe took %v", elapsed)
	}
}

func TestProbeRejectsDashLeadingPathAsOption(t *testing.T) {
	fake := writeFakeProbe(t, `echo "$@" > "$0.args"; printf '{"format":{"duration":"1.5","tags":{"title":"ok"}}}'`)
	p, err := New(fake)
	if err != nil {
		t.Fatalf("New(fake): %v", err)
	}
	res, err := p.Probe(context.Background(), "-weird-name.m4a")
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if res.RawTags["title"] != "ok" {
		t.Fatalf("raw tags = %v", res.RawTags)
	}
	args, err := os.ReadFile(fake + ".args")
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	if !strings.Contains(string(args), "./-weird-name.m4a") {
		t.Fatalf("path was not prefixed with ./ : %q", string(args))
	}
}

func TestParseProbeOutputStreamTagsFallback(t *testing.T) {
	data := []byte(`{
	  "format": {
	    "duration": "180.5",
	    "tags": {
	      "TITLE": "Format Title",
	      "lyrics-eng": "   "
	    }
	  },
	  "streams": [
	    {
	      "tags": {
	        "title": "Stream Title Should Not Override",
	        "©lyr": "[00:01.00]Stream synced line",
	        "LYRICS-ENG": "Fallback English lyrics"
	      }
	    },
	    {
	      "tags": {
	        "©lyr": "Second stream should not override first",
	        "lyrics": "Extra stream lyrics"
	      }
	    }
	  ]
	}`)
	res, err := parseProbeOutput(data)
	if err != nil {
		t.Fatalf("parseProbeOutput: %v", err)
	}
	if res.DurationSeconds != 180.5 {
		t.Fatalf("duration = %v, want 180.5", res.DurationSeconds)
	}
	if res.RawTags["TITLE"] != "Format Title" {
		t.Fatalf("format title overwritten: %+v", res.RawTags)
	}
	if _, hasLower := res.RawTags["title"]; hasLower {
		t.Fatalf("stream tag should not shadow non-empty format tag case-insensitively: %+v", res.RawTags)
	}
	if res.RawTags["©lyr"] != "[00:01.00]Stream synced line" {
		t.Fatalf("expected stream ©lyr from first stream, got %+v", res.RawTags)
	}
	if res.RawTags["LYRICS-ENG"] != "Fallback English lyrics" {
		t.Fatalf("expected empty format tag to fall back to stream tag, got %+v", res.RawTags)
	}
	if res.RawTags["lyrics"] != "Extra stream lyrics" {
		t.Fatalf("expected stream-only lyrics tag from second stream, got %+v", res.RawTags)
	}
}
