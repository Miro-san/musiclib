//go:build darwin

package localfs

import "golang.org/x/sys/unix"

func renameDirNoReplace(src, dst string) error {
	return unix.RenamexNp(src, dst, unix.RENAME_EXCL)
}
