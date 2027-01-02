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
	if got := parseVersionOutput("AtomicParsley version:   (utf8)\n"); got != "AtomicParsley version: (utf8)" {
		t.Fatalf("parseVersionOutput(AtomicParsley empty) = %q", got)
	}
	if got := parseVersionOutput("AtomicParsley version: 20240608.083822.1ed9031 (utf8)\n"); got != "20240608.083822.1ed9031" {
		t.Fatalf("parseVersionOutput(AtomicParsley dated) = %q", got)
	}
	if got := parseVersionOutput("flac 1.5.0\n"); got != "flac 1.5.0" {
		t.Fatalf("parseVersionOutput(flac) = %q", got)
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

	// Trailing non-standard tag keeps raw PCM MD5 identical.
	origMD5, err := r.FLACRawMD5(ctx, good, 16)
	if err != nil || len(origMD5) != 32 {
		t.Fatalf("FLACRawMD5(good) = (%q, %v)", origMD5, err)
	}
	raw, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	trailing := filepath.Join(dir, "trailing.flac")
	if err := os.WriteFile(trailing, append(raw, []byte(" QMCI QQMusic APETAGEX dummy")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.DecodeCheck(ctx, trailing); err == nil {
		t.Fatal("DecodeCheck(trailing) expected stderr error")
	}
	trailMD5, err := r.FLACRawMD5(ctx, trailing, 16)
	if err != nil || trailMD5 != origMD5 {
		t.Fatalf("FLACRawMD5(trailing) = (%q, %v), want %q", trailMD5, err, origMD5)
	}
}

func TestSplitToFLACBitPerfectConcatenatedPCM(t *testing.T) {
	r, err := NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "whole.flac")
	gen := exec.Command(r.Binary(), "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2:sample_rate=44100",
		"-ac", "2", "-c:a", "flac", "-sample_fmt", "s16", src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate whole flac: %v: %s", err, out)
	}

	ctx := context.Background()
	srcHash, srcSamples, _, err := r.RawPCMHashAndSamples(ctx, []string{src}, 16, 2)
	if err != nil {
		t.Fatalf("source RawPCMHashAndSamples: %v", err)
	}
	if srcSamples != 88200 {
		t.Fatalf("srcSamples = %d, want 88200", srcSamples)
	}

	bounds := [][2]int64{{0, 18816}, {18816, 55000}, {55000, srcSamples}}
	var parts []string
	for i, b := range bounds {
		dst := filepath.Join(dir, "part_"+string(rune('1'+i))+".flac")
		if err := r.SplitToFLAC(ctx, src, dst, b[0], b[1], 16); err != nil {
			t.Fatalf("SplitToFLAC part %d: %v", i+1, err)
		}
		parts = append(parts, dst)
	}

	gotHash, gotTotal, perFile, err := r.RawPCMHashAndSamples(ctx, parts, 16, 2)
	if err != nil {
		t.Fatalf("parts RawPCMHashAndSamples: %v", err)
	}
	if gotTotal != srcSamples {
		t.Fatalf("total samples = %d, want %d", gotTotal, srcSamples)
	}
	if gotHash != srcHash {
		t.Fatalf("concatenated PCM SHA-256 mismatch: got %s want %s", gotHash, srcHash)
	}
	for i, b := range bounds {
		want := b[1] - b[0]
		if perFile[i] != want {
			t.Fatalf("part %d samples = %d, want %d", i+1, perFile[i], want)
		}
	}
}
