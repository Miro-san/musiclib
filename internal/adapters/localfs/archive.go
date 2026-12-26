package localfs

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"example.com/musiclib/internal/core"
)

var (
	// ErrArchiveRootMissing means the configured archive root does not exist.
	// It is never created automatically (D2 fail-closed).
	ErrArchiveRootMissing = errors.New("archive root does not exist")
	// ErrArchiveRootNotDir means the archive root path is not a directory.
	ErrArchiveRootNotDir = errors.New("archive root is not a directory")
)

// resolveArchiveRoot validates that root exists as a directory (following a
// symlink root, e.g. an archive mounted via a link) and returns the real
// symlink-resolved directory path. It is read-only and never creates root.
func resolveArchiveRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("archive root is empty")
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %q — create it explicitly before applying", ErrArchiveRootMissing, root)
		}
		return "", fmt.Errorf("inspect archive root %q: %w", root, err)
	}
	info, err := os.Stat(real)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("%w: %q — create it explicitly before applying", ErrArchiveRootMissing, root)
	case err != nil:
		return "", fmt.Errorf("inspect archive root %q: %w", root, err)
	case !info.IsDir():
		return "", fmt.Errorf("%w: %q", ErrArchiveRootNotDir, root)
	}
	return real, nil
}

func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ListArchiveEntries returns every entry (files and directories) currently
// under root as slash-separated relative paths, sorted. A symlinked root is
// resolved; symlinked subdirectories are followed only when they resolve
// inside the real root (cycle-safe). Links pointing outside the archive are
// listed as entries but not traversed. It is read-only and refuses a missing
// root with ErrArchiveRootMissing.
func ListArchiveEntries(root string) ([]string, error) {
	realRoot, err := resolveArchiveRoot(root)
	if err != nil {
		return nil, err
	}
	var out []string
	visited := map[string]bool{}
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil // vanished entry; ignore for preview
		}
		if visited[realDir] {
			return nil
		}
		visited[realDir] = true
		defer delete(visited, realDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			childRel := e.Name()
			if rel != "" {
				childRel = rel + "/" + e.Name()
			}
			out = append(out, childRel)
			childPath := filepath.Join(dir, e.Name())
			info, ierr := e.Info()
			if ierr != nil {
				return ierr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				resolved, rerr := filepath.EvalSymlinks(childPath)
				if rerr == nil && withinRoot(realRoot, resolved) {
					if tin, serr := os.Stat(resolved); serr == nil && tin.IsDir() {
						if err := walk(resolved, childRel); err != nil {
							return err
						}
					}
				}
				continue
			}
			if info.IsDir() {
				if err := walk(childPath, childRel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(realRoot, ""); err != nil {
		return nil, fmt.Errorf("localfs: list archive root %q: %w", root, err)
	}
	sort.Strings(out)
	return out, nil
}

// CheckArchiveTargets verifies, against the ACTUAL filesystem, that root
// exists as a directory and that no relative target already exists under it.
// Each target is validated as a safe relative path (no absolute path, no "..",
// no backslash) and resolved component by component:
//
//   - components are compared case-insensitively (core.CanonicalTargetPath),
//     so a target differing only by case from an existing entry conflicts;
//   - an existing file, directory or symlink at any target prefix conflicts
//     (a symlink prefix is never followed outside the archive root);
//   - a symlinked archive root is resolved first, so existing targets are
//     still detected.
//
// It never creates, moves or deletes anything. Conflicting existing relative
// paths are returned sorted (empty slice when clear). Unsafe targets return an
// error (never silently treated as clear).
func CheckArchiveTargets(root string, targets []string) ([]string, error) {
	realRoot, err := resolveArchiveRoot(root)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var conflicts []string
	for _, t := range targets {
		if strings.TrimSpace(t) == "" {
			continue
		}
		if err := core.ValidateRelativeTarget(t); err != nil {
			return nil, fmt.Errorf("localfs: 目标路径不安全 %q: %v", t, err)
		}
		cleaned := path.Clean(t)
		parts := strings.Split(cleaned, "/")
		cur := realRoot
		for i, part := range parts {
			entries, rerr := os.ReadDir(cur)
			if rerr != nil {
				if errors.Is(rerr, os.ErrNotExist) {
					break
				}
				return nil, fmt.Errorf("localfs: 读取归档目录 %q 失败: %w", cur, rerr)
			}
			wantCanon := core.CanonicalTargetPath(part)
			matchName := ""
			for _, e := range entries {
				if core.CanonicalTargetPath(e.Name()) == wantCanon {
					matchName = e.Name()
					break
				}
			}
			if matchName == "" {
				break // nothing exists at this prefix or deeper
			}
			candidate := filepath.Join(cur, matchName)
			linfo, lerr := os.Lstat(candidate)
			if lerr != nil {
				return nil, fmt.Errorf("localfs: 检查归档路径 %q 失败: %w", candidate, lerr)
			}
			isLast := i == len(parts)-1
			symlink := linfo.Mode()&os.ModeSymlink != 0
			if isLast || symlink || !linfo.IsDir() {
				rel, rerr := filepath.Rel(realRoot, candidate)
				if rerr != nil {
					return nil, rerr
				}
				r := filepath.ToSlash(rel)
				if !seen[r] {
					seen[r] = true
					conflicts = append(conflicts, r)
				}
				break
			}
			cur = candidate
		}
	}
	sort.Strings(conflicts)
	return conflicts, nil
}
