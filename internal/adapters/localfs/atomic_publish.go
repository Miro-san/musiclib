package localfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

var (
	// ErrPublishTargetExists is returned when the destination album directory
	// already exists. Atomic publishing never overwrites existing data.
	ErrPublishTargetExists = errors.New("localfs: destination album directory already exists")
	// ErrAtomicPublishUnsupported is returned when the OS or filesystem does
	// not support non-replacing atomic directory rename (fail-closed; never
	// falls back to per-file link/remove or overwriting os.Rename).
	ErrAtomicPublishUnsupported = errors.New("localfs: atomic non-replacing directory rename is unsupported here")
	// ErrStagingInsideLibrary is returned when staging and archive roots overlap.
	ErrStagingInsideLibrary = errors.New("localfs: staging root must be outside the archive/library root")
	// ErrStagingCrossDevice is returned when staging and archive roots live on
	// different filesystems/volumes.
	ErrStagingCrossDevice = errors.New("localfs: staging root and archive root must be on the same volume")
)

// ValidateStagingRoot enforces FILE-STANDARD.md §7:
//  1. archiveRoot must already exist as a directory (never auto-created);
//  2. stagingRoot and archiveRoot must not be nested inside each other (so
//     players like Navidrome never scan staged partial albums);
//  3. both paths must reside on the same filesystem/device so directory-level
//     atomic rename succeeds.
func ValidateStagingRoot(archiveRoot, stagingRoot string) error {
	realArchive, err := resolveArchiveRoot(archiveRoot)
	if err != nil {
		return err
	}
	if strings.TrimSpace(stagingRoot) == "" {
		return errors.New("localfs: staging root is empty")
	}
	absStage, err := filepath.Abs(stagingRoot)
	if err != nil {
		return fmt.Errorf("localfs: resolve staging root %q: %w", stagingRoot, err)
	}
	absStage = filepath.Clean(absStage)

	// Resolve existing path or its existing parent (if stagingRoot is created on demand).
	realStage := absStage
	checkDevPath := ""
	if r, rerr := filepath.EvalSymlinks(absStage); rerr == nil {
		realStage = filepath.Clean(r)
		checkDevPath = realStage
	} else {
		parent := filepath.Dir(absStage)
		rp, perr := filepath.EvalSymlinks(parent)
		if perr != nil {
			return fmt.Errorf("localfs: staging root parent %q is not accessible: %w", parent, perr)
		}
		realStage = filepath.Join(filepath.Clean(rp), filepath.Base(absStage))
		checkDevPath = filepath.Clean(rp)
	}

	if realStage == realArchive || withinRoot(realArchive, realStage) || withinRoot(realStage, realArchive) {
		return fmt.Errorf("%w (archive=%q, staging=%q)", ErrStagingInsideLibrary, realArchive, realStage)
	}

	var archStat, stageStat unix.Stat_t
	if err := unix.Stat(realArchive, &archStat); err != nil {
		return fmt.Errorf("localfs: stat archive root %q: %w", realArchive, err)
	}
	if err := unix.Stat(checkDevPath, &stageStat); err != nil {
		return fmt.Errorf("localfs: stat staging root %q: %w", checkDevPath, err)
	}
	if archStat.Dev != stageStat.Dev {
		return fmt.Errorf("%w (archive dev=%d, staging dev=%d)", ErrStagingCrossDevice, archStat.Dev, stageStat.Dev)
	}
	return nil
}

// PublishAlbumDir moves a fully staged, verified album directory into its
// final destination in ONE atomic, non-replacing directory rename operation
// (Linux RENAME_NOREPLACE / macOS RENAME_EXCL). Unsupported platforms or
// filesystems fail closed instead of falling back to per-file moves.
func PublishAlbumDir(stageAlbumDir, destAlbumDir string) error {
	if strings.TrimSpace(stageAlbumDir) == "" || strings.TrimSpace(destAlbumDir) == "" {
		return errors.New("localfs: publish directory path is empty")
	}
	info, err := os.Stat(stageAlbumDir)
	if err != nil {
		return fmt.Errorf("localfs: inspect staged album %q: %w", stageAlbumDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("localfs: staged album %q is not a directory", stageAlbumDir)
	}
	if _, err := os.Lstat(destAlbumDir); err == nil {
		return fmt.Errorf("%w: %s", ErrPublishTargetExists, destAlbumDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("localfs: inspect destination %q: %w", destAlbumDir, err)
	}
	parent := filepath.Dir(destAlbumDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("localfs: create artist parent dir %q: %w", parent, err)
	}
	err = renameDirNoReplace(stageAlbumDir, destAlbumDir)
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
		return fmt.Errorf("%w: %s", ErrPublishTargetExists, destAlbumDir)
	case errors.Is(err, unix.EXDEV), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EOPNOTSUPP), errors.Is(err, unix.EINVAL):
		return fmt.Errorf("%w (%v): %s -> %s", ErrAtomicPublishUnsupported, err, stageAlbumDir, destAlbumDir)
	default:
		return fmt.Errorf("localfs: atomic publish %q -> %q: %w", stageAlbumDir, destAlbumDir, err)
	}
}
