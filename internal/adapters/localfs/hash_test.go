package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestHashFileMatchesSHA256AndIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.bin")
	content := []byte("hello musiclib")
	if err := os.WriteFile(p, content, 0o444); err != nil {
		t.Fatalf("write: %v", err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat before: %v", err)
	}
	want := sha256.Sum256(content)
	got, err := HashFile(p)
	if err != nil {
		t.Fatalf("HashFile: %v", err)
	}
	if got != hex.EncodeToString(want[:]) {
		t.Fatalf("hash = %s, want %x", got, want)
	}
	after, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	if after.Mode().Perm() != 0o444 || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("file metadata changed by hashing: mode %o mod %v -> %v", after.Mode().Perm(), before.ModTime(), after.ModTime())
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != string(content) {
		t.Fatalf("content changed by hashing: %q err=%v", data, err)
	}
	if _, err := HashFile(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file hashed without error")
	}
}

func TestHashAlbumFilesCoversTracksAndErrors(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "01.m4a")
	cover := filepath.Join(dir, "cover.jpg")
	if err := os.WriteFile(audio, []byte("audio"), 0o444); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	if err := os.WriteFile(cover, []byte("jpg"), 0o444); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	cand := core.AlbumCandidate{
		Dir:    dir,
		Covers: []string{"cover.jpg"},
		Tracks: []core.TrackCandidate{{FileName: "01.m4a", Path: audio}},
	}
	hashes, err := HashAlbumFiles(cand)
	if err != nil {
		t.Fatalf("HashAlbumFiles: %v", err)
	}
	if len(hashes) != 2 || hashes[audio] == "" || hashes[cover] == "" {
		t.Fatalf("hashes = %v", hashes)
	}
	cand.Tracks = append(cand.Tracks, core.TrackCandidate{FileName: "missing.m4a", Path: filepath.Join(dir, "missing.m4a")})
	if _, err := HashAlbumFiles(cand); err == nil {
		t.Fatal("HashAlbumFiles succeeded with missing track")
	}
}
