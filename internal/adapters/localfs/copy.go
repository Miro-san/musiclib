package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CopyFileExclusive streams src (read-only) to a brand-new dst created with
// O_EXCL, fsyncs dst before returning, and computes the lowercase hex SHA-256
// digest during copy. Existing destination files are never overwritten.
func CopyFileExclusive(src, dst string) (sizeBytes int64, sha256Hex string, err error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, "", fmt.Errorf("localfs: open source %q: %w", src, err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, "", fmt.Errorf("%w: %q", ErrTargetExists, dst)
		}
		return 0, "", fmt.Errorf("localfs: create destination %q: %w", dst, err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = out.Close()
			_ = os.Remove(dst)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	if err != nil {
		return 0, "", fmt.Errorf("localfs: copy %q -> %q: %w", src, dst, err)
	}
	if err := out.Sync(); err != nil {
		return 0, "", fmt.Errorf("localfs: sync %q: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		return 0, "", fmt.Errorf("localfs: close %q: %w", dst, err)
	}
	cleanup = false
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// WriteFileAtomic writes data to a temporary file in the same directory as
// path, fsyncs it, atomically renames it into place, and syncs the parent
// directory. It is intended only for internal metadata files such as
// tidy-manifest.json and MUST NOT be used to overwrite existing archive albums.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".musiclib-tmp-*")
	if err != nil {
		return fmt.Errorf("localfs: create temp file in %q: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("localfs: write temp file %q: %w", tmpPath, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("localfs: chmod temp file %q: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("localfs: sync temp file %q: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("localfs: close temp file %q: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("localfs: rename %q -> %q: %w", tmpPath, path, err)
	}
	cleanup = false
	return SyncDir(dir)
}

// AppendLineSynced appends line (adding a trailing '\n' if absent) to path and
// calls fsync so WAL JSONL and processed-fingerprint records survive crashes.
func AppendLineSynced(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("localfs: open append %q: %w", path, err)
	}
	buf := line
	if len(buf) == 0 || buf[len(buf)-1] != '\n' {
		buf = append(append([]byte(nil), line...), '\n')
	}
	if _, err := f.Write(buf); err != nil {
		_ = f.Close()
		return fmt.Errorf("localfs: append %q: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("localfs: sync append %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("localfs: close append %q: %w", path, err)
	}
	return nil
}

// SyncDir fsyncs a directory descriptor to persist rename/create entries.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("localfs: open dir for sync %q: %w", dir, err)
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return fmt.Errorf("localfs: sync dir %q: %w", dir, syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("localfs: close dir %q: %w", dir, closeErr)
	}
	return nil
}
