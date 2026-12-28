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
// to discard non-standard leading ID3v2 / trailing bytes/watermarks (H-010).
// Callers MUST only invoke this after verifying decoded raw PCM MD5 matches
// a non-zero STREAMINFO MD5 bit-for-bit.
func StripFLACTrailingData(ctx context.Context, copyPath string, opts Options) error {
	flacBin, err := resolveBinary(opts.FLACBin, "flac")
	if err != nil {
		return err
	}
	dir := filepath.Dir(copyPath)
	srcPath := copyPath
	var leadingTmp string
	if stripped, ok, serr := stripLeadingID3v2Temp(copyPath, dir); serr != nil {
		return serr
	} else if ok {
		leadingTmp = stripped
		srcPath = stripped
		defer os.Remove(leadingTmp)
	}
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
	cmd := exec.CommandContext(ctx, flacBin, "--silent", "--verify", "--force", "--preserve-modtime", "-o", tmpPath, srcPath)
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

func stripLeadingID3v2Temp(path, dir string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, fmt.Errorf("tagger: read flac %q: %w", path, err)
	}
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return "", false, nil
	}
	id3Size := 10 + int(decodeSyncsafe(data[6:10]))
	if data[5]&0x10 != 0 {
		id3Size += 10
	}
	if id3Size <= 0 || id3Size+4 > len(data) || string(data[id3Size:id3Size+4]) != "fLaC" {
		return "", false, nil
	}
	f, err := os.CreateTemp(dir, ".musiclib-noid3-*.flac")
	if err != nil {
		return "", false, fmt.Errorf("tagger: create temp no-id3 flac: %w", err)
	}
	tmpPath := f.Name()
	if _, err := f.Write(data[id3Size:]); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", false, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, err
	}
	return tmpPath, true, nil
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
	seenDel := map[string]bool{}
	for _, k := range patch.DeleteKeys {
		uk := strings.ToUpper(strings.TrimSpace(k))
		if uk == "" || seenDel[uk] {
			continue
		}
		seenDel[uk] = true
		args = append(args, "--remove-tag="+uk)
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
