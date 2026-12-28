package localfs

import "errors"

var (
	// ErrTargetExists means the destination path already exists and will not be overwritten.
	ErrTargetExists = errors.New("localfs: target already exists")
	// ErrAtomicMoveUnsupported means the OS/filesystem lacks atomic no-replace directory rename.
	ErrAtomicMoveUnsupported = errors.New("localfs: atomic no-replace move is not supported on this platform/filesystem")
	// ErrCrossVolume means staging and archive roots are on different filesystems/volumes.
	ErrCrossVolume = errors.New("localfs: staging and archive roots must be on the same volume")
)

// AtomicMoveNoReplace atomically moves srcDir to dstDir without ever
// replacing an existing destination. Unsupported platforms/filesystems fail
// closed with ErrAtomicMoveUnsupported (never falling back to os.Rename).
func AtomicMoveNoReplace(srcDir, dstDir string) error {
	return atomicMoveNoReplace(srcDir, dstDir)
}
