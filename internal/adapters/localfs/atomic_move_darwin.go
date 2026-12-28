//go:build darwin

package localfs

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func atomicMoveNoReplace(srcDir, dstDir string) error {
	err := unix.RenamexNp(srcDir, dstDir, unix.RENAME_EXCL)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTEMPTY) {
		return fmt.Errorf("%w: %q", ErrTargetExists, dstDir)
	}
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return fmt.Errorf("%w: %v", ErrAtomicMoveUnsupported, err)
	}
	if errors.Is(err, unix.EXDEV) {
		return fmt.Errorf("%w: %q -> %q", ErrCrossVolume, srcDir, dstDir)
	}
	return fmt.Errorf("localfs: atomic move %q -> %q: %w", srcDir, dstDir, err)
}
