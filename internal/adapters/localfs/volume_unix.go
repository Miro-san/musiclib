//go:build darwin || linux

package localfs

import (
	"fmt"

	"golang.org/x/sys/unix"
)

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
