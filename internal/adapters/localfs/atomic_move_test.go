package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeNFC(t *testing.T) {
	// NFD "e" + combining acute accent vs NFC "é".
	nfd := "e\u0301"
	nfc := "\u00e9"
	if nfd == nfc {
		t.Fatal("fixture strings should differ")
	}
	if got := NormalizeNFC(nfd); got != nfc {
		t.Fatalf("NormalizeNFC(NFD) = %x, want %x", []byte(got), []byte(nfc))
	}
	if got := NormalizeNFC("周杰伦"); got != "周杰伦" {
		t.Fatalf("NormalizeNFC(CJK) = %q, want 周杰伦", got)
	}
}

func TestCopyFileExclusiveAndAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	payload := []byte("hello musiclib lossless copy")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst.bin")
	n, sha, err := CopyFileExclusive(src, dst)
	if err != nil {
		t.Fatalf("CopyFileExclusive: %v", err)
	}
	sum := sha256.Sum256(payload)
	if n != int64(len(payload)) || sha != hex.EncodeToString(sum[:]) {
		t.Fatalf("got (n=%d, sha=%s), want (n=%d, sha=%s)", n, sha, len(payload), hex.EncodeToString(sum[:]))
	}
	// Copying onto an existing destination must fail with ErrTargetExists.
	if _, _, err := CopyFileExclusive(src, dst); !errors.Is(err, ErrTargetExists) {
		t.Fatalf("expected ErrTargetExists, got %v", err)
	}
	// WriteFileAtomic writes and replaces internal metadata files cleanly.
	meta := filepath.Join(dir, "meta.json")
	if err := WriteFileAtomic(meta, []byte(`{"v":1}`)); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	if err := WriteFileAtomic(meta, []byte(`{"v":2}`)); err != nil {
		t.Fatalf("WriteFileAtomic overwrite: %v", err)
	}
	got, err := os.ReadFile(meta)
	if err != nil || string(got) != `{"v":2}` {
		t.Fatalf("meta content = %q, err=%v", got, err)
	}
	// AppendLineSynced adds newline if missing and preserves order.
	wal := filepath.Join(dir, "wal.jsonl")
	if err := AppendLineSynced(wal, []byte(`{"step":1}`)); err != nil {
		t.Fatalf("AppendLineSynced 1: %v", err)
	}
	if err := AppendLineSynced(wal, []byte("{\"step\":2}\n")); err != nil {
		t.Fatalf("AppendLineSynced 2: %v", err)
	}
	walData, err := os.ReadFile(wal)
	if err != nil || string(walData) != "{\"step\":1}\n{\"step\":2}\n" {
		t.Fatalf("wal = %q, err=%v", walData, err)
	}
}

func TestCheckSameVolumeAndDisjoint(t *testing.T) {
	base := t.TempDir()
	stage := filepath.Join(base, "staging")
	arch := filepath.Join(base, "archive")
	nested := filepath.Join(arch, "sub")
	for _, d := range []string{stage, arch, nested} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckSameVolumeAndDisjoint(stage, arch); err != nil {
		t.Fatalf("expected sibling dirs on same volume to pass: %v", err)
	}
	if err := CheckSameVolumeAndDisjoint(arch, arch); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap error for identical dirs, got %v", err)
	}
	if err := CheckSameVolumeAndDisjoint(nested, arch); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap error for nested staging dir, got %v", err)
	}
	if err := CheckSameVolumeAndDisjoint(arch, nested); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap error for nested archive dir, got %v", err)
	}
}

func TestAtomicMoveNoReplace(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "stage-album")
	dst := filepath.Join(base, "lib-album")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "01.flac"), []byte("new-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := AtomicMoveNoReplace(src, dst); err != nil {
		t.Fatalf("AtomicMoveNoReplace into new dst failed: %v", err)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected src to be gone after move, got err=%v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "01.flac"))
	if err != nil || string(data) != "new-data" {
		t.Fatalf("dst file = %q, err=%v", data, err)
	}

	// Moving a second directory onto the existing dst must fail with ErrTargetExists
	// and leave both source and destination intact.
	src2 := filepath.Join(base, "stage-album-2")
	if err := os.MkdirAll(src2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src2, "01.flac"), []byte("should-not-replace"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AtomicMoveNoReplace(src2, dst); !errors.Is(err, ErrTargetExists) {
		t.Fatalf("expected ErrTargetExists, got %v", err)
	}
	dstAfter, err := os.ReadFile(filepath.Join(dst, "01.flac"))
	if err != nil || string(dstAfter) != "new-data" {
		t.Fatalf("existing dst was modified: %q err=%v", dstAfter, err)
	}
	src2After, err := os.ReadFile(filepath.Join(src2, "01.flac"))
	if err != nil || string(src2After) != "should-not-replace" {
		t.Fatalf("src2 should remain intact: %q err=%v", src2After, err)
	}
}
