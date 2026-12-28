package localfs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateStagingRootAndPublishAlbumDir(t *testing.T) {
	base := t.TempDir()
	lib := filepath.Join(base, "library")
	stage := filepath.Join(base, "staging")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}

	// Staging outside library on same volume -> allowed.
	if err := ValidateStagingRoot(lib, stage); err != nil {
		t.Fatalf("ValidateStagingRoot valid failed: %v", err)
	}
	// Staging inside library -> rejected.
	if err := ValidateStagingRoot(lib, filepath.Join(lib, ".musiclib-stage")); !errors.Is(err, ErrStagingInsideLibrary) {
		t.Fatalf("expected ErrStagingInsideLibrary, got %v", err)
	}
	// Library inside staging -> rejected.
	if err := ValidateStagingRoot(lib, base); !errors.Is(err, ErrStagingInsideLibrary) {
		t.Fatalf("expected ErrStagingInsideLibrary (parent), got %v", err)
	}

	// Atomic publish of complete album directory.
	stagedAlbum := filepath.Join(stage, "job1", "album0")
	if err := os.MkdirAll(stagedAlbum, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedAlbum, "01.flac"), []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	destAlbum := filepath.Join(lib, "Artist", "2026 - Album")
	if err := PublishAlbumDir(stagedAlbum, destAlbum); err != nil {
		t.Fatalf("PublishAlbumDir: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(destAlbum, "01.flac"))
	if err != nil || string(data) != "audio" {
		t.Fatalf("published file missing or corrupted: %q %v", data, err)
	}

	// Publishing to an existing destination must fail closed without overwriting.
	stagedDup := filepath.Join(stage, "job2", "album0")
	if err := os.MkdirAll(stagedDup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedDup, "01.flac"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PublishAlbumDir(stagedDup, destAlbum); !errors.Is(err, ErrPublishTargetExists) {
		t.Fatalf("expected ErrPublishTargetExists, got %v", err)
	}
	dataAfter, _ := os.ReadFile(filepath.Join(destAlbum, "01.flac"))
	if string(dataAfter) != "audio" {
		t.Fatalf("existing destination was modified: %q", dataAfter)
	}
}
