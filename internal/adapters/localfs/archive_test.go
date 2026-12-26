package localfs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestListArchiveEntriesSortedAndMissingRoot(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"b/2.txt", "a/1.txt", "top.jpg"} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	got, err := ListArchiveEntries(root)
	if err != nil {
		t.Fatalf("ListArchiveEntries: %v", err)
	}
	want := []string{"a", "a/1.txt", "b", "b/2.txt", "top.jpg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	missing := filepath.Join(t.TempDir(), "no-such-root")
	if _, err := ListArchiveEntries(missing); !errors.Is(err, ErrArchiveRootMissing) {
		t.Fatalf("missing root error = %v, want ErrArchiveRootMissing", err)
	}
	if _, statErr := os.Stat(missing); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing root was created: %v", statErr)
	}
}

func TestCheckArchiveTargetsCaseInsensitiveAndClean(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "歌手", "2021 - 专辑", "01 - Song.m4a")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "B"), 0o755); err != nil {
		t.Fatalf("mkdir B: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "B", "new.m4a"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write B/new: %v", err)
	}

	targets := []string{
		"歌手/2021 - 专辑/01 - Song.m4a",    // exact existing file
		"歌手/2021 - 专辑/01 - song.M4A",    // only case differs
		"./歌手/2021 - 专辑/02 - other.m4a", // not existing (clean ./ makes it safe)
		"B",                             // existing directory name collides
	}
	conflicts, err := CheckArchiveTargets(root, targets)
	if err != nil {
		t.Fatalf("CheckArchiveTargets: %v", err)
	}
	want := []string{"B", "歌手/2021 - 专辑/01 - Song.m4a"}
	if !reflect.DeepEqual(conflicts, want) {
		t.Fatalf("conflicts = %v, want %v", conflicts, want)
	}

	clear, err := CheckArchiveTargets(root, []string{"歌手/2021 - 专辑/02 - other.m4a", "新目录/新文件.flac"})
	if err != nil {
		t.Fatalf("clean CheckArchiveTargets: %v", err)
	}
	if len(clear) != 0 {
		t.Fatalf("clean targets reported conflicts: %v", clear)
	}

	if _, err := CheckArchiveTargets(filepath.Join(t.TempDir(), "missing"), targets); !errors.Is(err, ErrArchiveRootMissing) {
		t.Fatalf("missing root error = %v", err)
	}
	fileRoot := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file root: %v", err)
	}
	if _, err := CheckArchiveTargets(fileRoot, targets); !errors.Is(err, ErrArchiveRootNotDir) {
		t.Fatalf("file root error = %v, want ErrArchiveRootNotDir", err)
	}
}

func TestArchiveSymlinkRootAndSymlinkSubdirAreDetected(t *testing.T) {
	realRoot := t.TempDir()
	existing := filepath.Join(realRoot, "歌手", "2021 - 专辑", "01 - Song.m4a")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	linkRoot := filepath.Join(t.TempDir(), "archive-link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatalf("symlink root: %v", err)
	}
	// Symlinked archive root must still detect the existing target.
	conflicts, err := CheckArchiveTargets(linkRoot, []string{"歌手/2021 - 专辑/01 - Song.m4a"})
	if err != nil {
		t.Fatalf("CheckArchiveTargets via symlink root: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0] != "歌手/2021 - 专辑/01 - Song.m4a" {
		t.Fatalf("conflicts via symlink root = %v", conflicts)
	}
	entries, err := ListArchiveEntries(linkRoot)
	if err != nil {
		t.Fatalf("ListArchiveEntries via symlink root: %v", err)
	}
	found := false
	for _, e := range entries {
		if e == "歌手/2021 - 专辑/01 - Song.m4a" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ListArchiveEntries via symlink root missed existing file: %v", entries)
	}

	// A symlinked subdirectory: ListArchiveEntries follows it only inside root,
	// and CheckArchiveTargets treats any target path crossing it as a conflict.
	subLinkRoot := t.TempDir()
	inside := filepath.Join(subLinkRoot, "real")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatalf("mkdir inside: %v", err)
	}
	if err := os.WriteFile(filepath.Join(inside, "track.m4a"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write inside: %v", err)
	}
	if err := os.Symlink(inside, filepath.Join(subLinkRoot, "alias")); err != nil {
		t.Fatalf("symlink subdir: %v", err)
	}
	subConflicts, err := CheckArchiveTargets(subLinkRoot, []string{"alias/track.m4a", "alias/new.m4a"})
	if err != nil {
		t.Fatalf("CheckArchiveTargets symlink subdir: %v", err)
	}
	if len(subConflicts) != 1 || subConflicts[0] != "alias" {
		t.Fatalf("symlink subdir conflicts = %v, want [alias]", subConflicts)
	}
	subEntries, err := ListArchiveEntries(subLinkRoot)
	if err != nil {
		t.Fatalf("ListArchiveEntries symlink subdir: %v", err)
	}
	wantSub := []string{"alias", "alias/track.m4a", "real", "real/track.m4a"}
	if !reflect.DeepEqual(subEntries, wantSub) {
		t.Fatalf("symlink subdir entries = %v, want %v", subEntries, wantSub)
	}
}

func TestCheckArchiveTargetsRejectsUnsafeAndPrefixFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "A"), []byte("file"), 0o644); err != nil {
		t.Fatalf("write ancestor file: %v", err)
	}
	conflicts, err := CheckArchiveTargets(root, []string{"A/B.m4a"})
	if err != nil {
		t.Fatalf("ancestor file check: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0] != "A" {
		t.Fatalf("ancestor file conflict = %v, want [A]", conflicts)
	}
	for _, bad := range []string{"../escape.m4a", "/abs/path.m4a", "a/../../b.m4a", "C:/x.m4a", ""} {
		if bad == "" {
			if _, err := CheckArchiveTargets(root, []string{bad}); err != nil {
				t.Fatalf("empty target should be skipped by adapter: %v", err)
			}
			continue
		}
		if _, err := CheckArchiveTargets(root, []string{bad}); err == nil {
			t.Fatalf("unsafe target %q accepted by CheckArchiveTargets", bad)
		}
	}
}
