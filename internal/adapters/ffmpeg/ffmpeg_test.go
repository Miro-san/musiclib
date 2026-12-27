package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParsersAndPreflight(t *testing.T) {
	if got := parseVersionOutput("ffmpeg version 9.0.1 Copyright (c) 2000-2026\n"); got != "9.0.1" {
		t.Fatalf("parseVersionOutput = %q, want 9.0.1", got)
	}
	h, err := parsePCMHashOutput("SHA256=ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789\n")
	if err != nil || len(h) != 64 || h[0:6] != "abcdef" {
		t.Fatalf("parsePCMHashOutput = (%q, %v)", h, err)
	}
	if _, err := parsePCMHashOutput("garbage"); err == nil {
		t.Fatal("expected error for malformed hash output")
	}

	versions := Preflight(context.Background(), "nonexistent-ffprobe-xyz", "nonexistent-ffmpeg-xyz")
	if versions["rawmeta"] != "builtin/v1" || versions["ffprobe"] != "missing" || versions["ffmpeg"] != "missing" {
		t.Fatalf("Preflight = %+v", versions)
	}
}

func TestDecodeCheckAndPCMHashSynthetic(t *testing.T) {
	r, err := NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "tone.flac")
	gen := exec.Command(r.Binary(), "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.5", "-c:a", "flac", good)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate synthetic flac: %v: %s", err, out)
	}
	ctx := context.Background()
	if err := r.DecodeCheck(ctx, good); err != nil {
		t.Fatalf("DecodeCheck(good): %v", err)
	}
	h1, err := r.PCMHash(ctx, good)
	if err != nil {
		t.Fatalf("PCMHash #1: %v", err)
	}
	h2, err := r.PCMHash(ctx, good)
	if err != nil {
		t.Fatalf("PCMHash #2: %v", err)
	}
	if h1 != h2 || len(h1) != 64 {
		t.Fatalf("PCMHash mismatch or invalid: %q vs %q", h1, h2)
	}

	bad := filepath.Join(dir, "corrupt.flac")
	if err := os.WriteFile(bad, []byte("fLaCnotvalidframes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.DecodeCheck(ctx, bad); err == nil {
		t.Fatal("DecodeCheck(bad) succeeded, want error")
	}
}
