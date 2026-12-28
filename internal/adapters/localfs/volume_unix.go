//go:build darwin || linux

package localfs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// DirPhysicalIdentity captures filesystem-level identity evidence for a
// directory so backup registration can reject same-path, symlink, or hardlink
// aliases even when mounted under distinct logical root_id labels.
type DirPhysicalIdentity struct {
	RealPath string            `json:"real_path,omitempty"`
	DevID    string            `json:"dev_id,omitempty"`
	DirIno   string            `json:"dir_ino,omitempty"`
	FileIDs  map[string]string `json:"file_ids,omitempty"` // relPath -> "dev:ino"
}

// InspectDirPhysicalIdentity resolves real path, directory device/inode, and
// regular-file device:inode fingerprints inside dir (read-only, rejecting symlinks).
func InspectDirPhysicalIdentity(dir string) (DirPhysicalIdentity, error) {
	realPath, err := resolveArchiveRoot(dir)
	if err != nil {
		return DirPhysicalIdentity{}, err
	}
	var stDir unix.Stat_t
	if err := unix.Stat(realPath, &stDir); err != nil {
		return DirPhysicalIdentity{}, fmt.Errorf("localfs: stat directory %q: %w", realPath, err)
	}
	id := DirPhysicalIdentity{
		RealPath: realPath,
		DevID:    fmt.Sprintf("%d", stDir.Dev),
		DirIno:   fmt.Sprintf("%d", stDir.Ino),
		FileIDs:  map[string]string{},
	}
	err = filepath.WalkDir(realPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejected inside physical identity scan: %s", p)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(realPath, p)
		if err != nil {
			return err
		}
		var stFile unix.Stat_t
		if err := unix.Stat(p, &stFile); err != nil {
			return fmt.Errorf("localfs: stat file %q: %w", p, err)
		}
		id.FileIDs[filepath.ToSlash(rel)] = fmt.Sprintf("%d:%d", stFile.Dev, stFile.Ino)
		return nil
	})
	if err != nil {
		return DirPhysicalIdentity{}, err
	}
	return id, nil
}

// CheckSameVolumeAndDisjoint validates that stagingRoot and archiveRoot both
// exist as directories, are not equal or nested inside one another, and reside
// on the same filesystem device (required for atomic same-volume directory
// rename into the library).
func CheckSameVolumeAndDisjoint(stagingRoot, archiveRoot string) error {
	stageReal, err := resolveArchiveRoot(stagingRoot)
	if err != nil {
		return fmt.Errorf("staging root: %w", err)
	}
	archReal, err := resolveArchiveRoot(archiveRoot)
	if err != nil {
		return fmt.Errorf("archive root: %w", err)
	}
	if stageReal == archReal || withinRoot(archReal, stageReal) || withinRoot(stageReal, archReal) {
		return fmt.Errorf("localfs: staging root %q and archive root %q must not overlap", stagingRoot, archiveRoot)
	}
	var stStage, stArch unix.Stat_t
	if err := unix.Stat(stageReal, &stStage); err != nil {
		return fmt.Errorf("localfs: stat staging root %q: %w", stageReal, err)
	}
	if err := unix.Stat(archReal, &stArch); err != nil {
		return fmt.Errorf("localfs: stat archive root %q: %w", archReal, err)
	}
	if stStage.Dev != stArch.Dev {
		return fmt.Errorf("%w: staging dev=%d archive dev=%d", ErrCrossVolume, stStage.Dev, stArch.Dev)
	}
	return nil
}
