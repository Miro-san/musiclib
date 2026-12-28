//go:build !linux && !darwin

package localfs

func renameDirNoReplace(src, dst string) error {
	return ErrAtomicPublishUnsupported
}
