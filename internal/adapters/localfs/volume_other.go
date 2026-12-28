//go:build !darwin && !linux

package localfs

import "fmt"

// CheckSameVolumeAndDisjoint fails closed on platforms without Unix device checks.
func CheckSameVolumeAndDisjoint(stagingRoot, archiveRoot string) error {
	return fmt.Errorf("%w: volume check unsupported on this platform (%q vs %q)", ErrAtomicMoveUnsupported, stagingRoot, archiveRoot)
}

// DirPhysicalIdentity captures filesystem-level identity evidence for a
// directory so backup registration can reject same-path aliases.
type DirPhysicalIdentity struct {
	RealPath string            `json:"real_path,omitempty"`
	DevID    string            `json:"dev_id,omitempty"`
	DirIno   string            `json:"dir_ino,omitempty"`
	FileIDs  map[string]string `json:"file_ids,omitempty"`
}

// InspectDirPhysicalIdentity records the symlink-resolved path on non-Unix platforms.
func InspectDirPhysicalIdentity(dir string) (DirPhysicalIdentity, error) {
	realPath, err := resolveArchiveRoot(dir)
	if err != nil {
		return DirPhysicalIdentity{}, err
	}
	return DirPhysicalIdentity{RealPath: realPath}, nil
}
