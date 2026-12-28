//go:build !darwin && !linux

package localfs

import "fmt"

// CheckSameVolumeAndDisjoint fails closed on platforms without Unix device checks.
func CheckSameVolumeAndDisjoint(stagingRoot, archiveRoot string) error {
	return fmt.Errorf("%w: volume check unsupported on this platform (%q vs %q)", ErrAtomicMoveUnsupported, stagingRoot, archiveRoot)
}
