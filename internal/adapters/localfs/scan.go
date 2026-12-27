// Package localfs scans a single local album directory read-only. It never
// writes, moves, renames or deletes files and never follows symbolic links.
package localfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

var audioExts = map[string]bool{
	".m4a":  true,
	".flac": true,
	".mp3":  true,
	".wav":  true,
	".ogg":  true,
	".opus": true,
	".aac":  true,
	".ape":  true,
	".wma":  true,
	".alac": true,
}

var coverNames = map[string]bool{
	"cover.jpg":   true,
	"cover.jpeg":  true,
	"cover.png":   true,
	"folder.jpg":  true,
	"folder.jpeg": true,
	"folder.png":  true,
}

// ScanAlbum scans dir (non-recursive, read-only) and returns an
// AlbumCandidate. Audio files are probed with prober; per-file probe failures
// are recorded on the track (ProbeError) so they stay visible instead of
// aborting the whole scan or guessing values. Symbols links and
// subdirectories are reported in Skipped and never followed.
func ScanAlbum(ctx context.Context, dir string, prober core.TagProber) (core.AlbumCandidate, error) {
	if strings.TrimSpace(dir) == "" {
		return core.AlbumCandidate{}, errors.New("localfs: scan directory is empty")
	}
	if prober == nil {
		return core.AlbumCandidate{}, errors.New("localfs: tag prober is nil")
	}
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return core.AlbumCandidate{}, fmt.Errorf("localfs: directory %q does not exist; check the path and try again", dir)
	case err != nil:
		return core.AlbumCandidate{}, fmt.Errorf("localfs: inspect directory %q: %w", dir, err)
	case info.Mode()&os.ModeSymlink != 0:
		return core.AlbumCandidate{}, fmt.Errorf("localfs: %q is a symbolic link; pass the real directory path instead", dir)
	case !info.IsDir():
		return core.AlbumCandidate{}, fmt.Errorf("localfs: %q is not a directory; choose an album folder", dir)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return core.AlbumCandidate{}, fmt.Errorf("localfs: read directory %q: %w", dir, err)
	}

	out := core.AlbumCandidate{Dir: dir}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return core.AlbumCandidate{}, fmt.Errorf("localfs: scan canceled: %w", err)
		}
		name := entry.Name()
		full := filepath.Join(dir, name)
		if entry.Type()&os.ModeSymlink != 0 {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "symbolic link not followed"})
			continue
		}
		if entry.IsDir() {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "directory (scan is non-recursive)"})
			continue
		}
		if !entry.Type().IsRegular() {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "not a regular file"})
			continue
		}
		if coverNames[strings.ToLower(name)] {
			out.Covers = append(out.Covers, name)
			if fi, ierr := entry.Info(); ierr == nil {
				if out.CoverSizes == nil {
					out.CoverSizes = map[string]int64{}
				}
				out.CoverSizes[name] = fi.Size()
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !audioExts[ext] {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "not an audio or cover file"})
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "cannot read file info: " + err.Error()})
			continue
		}
		// Re-check right before probing: if the entry was swapped for a
		// symbolic link or non-regular file after ReadDir, do not hand it to
		// the prober (which would follow a link).
		if li, lerr := os.Lstat(full); lerr != nil || li.Mode()&os.ModeSymlink != 0 || !li.Mode().IsRegular() {
			out.Skipped = append(out.Skipped, core.SkippedFile{FileName: name, Reason: "changed during scan (no longer a regular file); skipped"})
			continue
		}
		cand := core.TrackCandidate{
			FileName:  name,
			Path:      full,
			Ext:       ext,
			SizeBytes: fi.Size(),
		}
		res, probeErr := prober.Probe(ctx, full)
		// A cancellation during Probe must surface as a cancellation error,
		// never as a per-track ProbeError with a normal return (PR #5 P2).
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.AlbumCandidate{}, fmt.Errorf("localfs: scan canceled during probe of %q: %w", name, ctxErr)
		}
		if probeErr != nil {
			cand.ProbeError = probeErr.Error()
			cand.Tags = core.Tags{}
			cand.RawTags = map[string]string{}
			cand.MissingFields = core.MissingFirstBatch(cand.Tags)
		} else {
			cand.DurationSeconds = res.DurationSeconds
			cand.RawTags = res.RawTags
			if cand.RawTags == nil {
				cand.RawTags = map[string]string{}
			}
			cand.Tags = core.NormalizeTags(cand.RawTags)
			cand.MissingFields = core.MissingFirstBatch(cand.Tags)
		}
		out.Tracks = append(out.Tracks, cand)
	}
	sort.SliceStable(out.Tracks, func(i, j int) bool {
		return strings.ToLower(out.Tracks[i].FileName) < strings.ToLower(out.Tracks[j].FileName)
	})
	sort.Strings(out.Covers)
	return out, nil
}
