package core

import (
	"errors"
	"path"
	"path/filepath"
	"strings"
)

// ValidateRelativeTarget checks that a proposal target path is a safe
// relative path that can never escape the archive root: non-empty, no NUL or
// backslash, not absolute / no volume name, no ".." component and not empty
// after cleaning. Apply validation calls this before any filesystem check so
// a hand-edited proposal cannot redirect a target outside the archive root.
func ValidateRelativeTarget(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("目标路径为空")
	}
	if strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return errors.New("目标路径包含非法字符（NUL 或反斜杠）")
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || filepath.VolumeName(p) != "" {
		return errors.New("目标路径必须为相对路径")
	}
	parts := strings.Split(p, "/")
	if strings.Contains(parts[0], ":") {
		return errors.New("目标路径不得包含盘符")
	}
	for _, part := range parts {
		if part == ".." {
			return errors.New("目标路径不得包含 ..（禁止越出归档根目录）")
		}
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return errors.New("目标路径规范化后无效")
	}
	return nil
}
