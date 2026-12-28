//go:build !darwin && !linux

package localfs

import "fmt"

func atomicMoveNoReplace(srcDir, dstDir string) error {
	return fmt.Errorf("%w: %q -> %q", ErrAtomicMoveUnsupported, srcDir, dstDir)
}
