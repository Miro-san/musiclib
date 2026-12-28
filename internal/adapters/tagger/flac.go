package tagger

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// StripFLACTrailingData remuxes a staged FLAC copy with the official flac CLI
// to discard non-standard trailing bytes/watermarks (H-010). Callers MUST only
// invoke this after verifying decoded raw PCM MD5 matches a non-zero
// STREAMINFO MD5 bit-for-bit.
func StripFLACTrailingData(ctx context.Context, copyPath string, opts Options) error {
	flacBin, err := resolveBinary(opts.FLACBin, "flac")
	if err != nil {
		return err
	}
	dir := filepath.Dir(copyPath)
	tmpFile, err := os.CreateTemp(dir, ".musiclib-strip-*.flac")
	if err != nil {
		return fmt.Errorf("tagger: create temp flac in %q: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	// Re-encode losslessly with --force --verify from the staged copy.
	cmd := exec.CommandContext(ctx, flacBin, "--silent", "--verify", "--force", "--preserve-modtime", "-o", tmpPath, copyPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tagger: flac strip failed for %q: %w: %s", copyPath, err, strings.TrimSpace(stderr.String()))
	}
	if err := os.Rename(tmpPath, copyPath); err != nil {
		return fmt.Errorf("tagger: replace staged flac %q: %w", copyPath, err)
	}
	cleanup = false
	return nil
}

// WriteFLAC updates only the whitelisted Vorbis Comment keys present in patch
// and optionally replaces the embedded PICTURE block on a staged FLAC copy.
// It never calls --remove-all-tags, so all other comments (ISRC, LYRICS,
// ReplayGain, custom tags) remain intact.
func WriteFLAC(ctx context.Context, copyPath string, patch TagPatch, embeddedCoverJPEG []byte, opts Options) error {
	if patch.IsEmpty() && len(embeddedCoverJPEG) == 0 {
		return nil
	}
	metaflacBin, err := resolveBinary(opts.MetaflacBin, "metaflac")
	if err != nil {
		return err
	}

	var args []string
	setKey := func(key, val string) {
		args = append(args, "--remove-tag="+key, "--set-tag="+key+"="+val)
	}
	if patch.Title != nil {
		setKey("TITLE", *patch.Title)
	}
	if patch.Artist != nil {
		setKey("ARTIST", *patch.Artist)
	}
	if patch.AlbumArtist != nil {
		setKey("ALBUMARTIST", *patch.AlbumArtist)
	}
	if patch.Album != nil {
		setKey("ALBUM", *patch.Album)
	}
	if patch.Date != nil {
		setKey("DATE", *patch.Date)
	}
	if patch.TrackNumber != nil {
		setKey("TRACKNUMBER", strconv.Itoa(*patch.TrackNumber))
	}
	if patch.TrackTotal != nil {
		setKey("TRACKTOTAL", strconv.Itoa(*patch.TrackTotal))
	}
	if patch.DiscNumber != nil {
		setKey("DISCNUMBER", strconv.Itoa(*patch.DiscNumber))
	}
	if patch.DiscTotal != nil {
		setKey("DISCTOTAL", strconv.Itoa(*patch.DiscTotal))
	}
	if patch.Compilation != nil {
		val := "0"
		if *patch.Compilation {
			val = "1"
		}
		setKey("COMPILATION", val)
	}

	// metaflac forbids mixing major operations (--remove) with shorthand
	// operations (--remove-tag / --set-tag / --import-picture-from).
	if len(embeddedCoverJPEG) > 0 {
		rmCmd := exec.CommandContext(ctx, metaflacBin, "--remove", "--block-type=PICTURE", "--dont-use-padding", copyPath)
		var rmStderr bytes.Buffer
		rmCmd.Stderr = &rmStderr
		if err := rmCmd.Run(); err != nil {
			return fmt.Errorf("tagger: metaflac remove picture failed for %q: %w: %s", copyPath, err, strings.TrimSpace(rmStderr.String()))
		}
	}

	var coverTmp string
	if len(embeddedCoverJPEG) > 0 {
		f, err := os.CreateTemp(filepath.Dir(copyPath), ".musiclib-cover-*.jpg")
		if err != nil {
			return fmt.Errorf("tagger: create temp cover: %w", err)
		}
		coverTmp = f.Name()
		defer os.Remove(coverTmp)
		if _, err := f.Write(embeddedCoverJPEG); err != nil {
			_ = f.Close()
			return fmt.Errorf("tagger: write temp cover: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("tagger: close temp cover: %w", err)
		}
		args = append(args, "--import-picture-from="+coverTmp)
	}

	if len(args) == 0 {
		return nil
	}
	args = append(args, copyPath)
	cmd := exec.CommandContext(ctx, metaflacBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tagger: metaflac failed for %q: %w: %s", copyPath, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
