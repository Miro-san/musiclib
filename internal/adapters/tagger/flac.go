package tagger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/ffmpeg"
	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

// StageCleanFLAC copies the native FLAC interval directly into an exclusive
// staging file. The plan digest still covers both discarded wrappers.
func StageCleanFLAC(ctx context.Context, src, dst, want string) error {
	if len(want) != 64 {
		return fmt.Errorf("missing plan digest")
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if err = cleanFLAC(ctx, src, out, want); err != nil {
		os.Remove(dst)
	}
	return err
}

// StripFLACTrailingData is the staged-copy API for callers without a plan.
func StripFLACTrailingData(ctx context.Context, path string, _ Options) error {
	out, err := os.CreateTemp(filepath.Dir(path), ".musiclib-strip-*.flac")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if err = cleanFLAC(ctx, path, out, ""); err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}

func cleanFLAC(ctx context.Context, src string, out *os.File, want string) error {
	defer out.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	a, err := rawmeta.ReadArtwork(src)
	if err != nil {
		return err
	}
	end, err := a.FLACEnd(src)
	if err != nil {
		return err
	}
	if end == a.AudioEnd && a.FLACStart == 0 {
		return fmt.Errorf("no FLAC wrapper to strip")
	}
	md5 := fmt.Sprintf("%x", a.StreamInfo[18:])
	if md5 == "00000000000000000000000000000000" {
		return fmt.Errorf("missing FLAC STREAMINFO MD5")
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.CopyN(hash, f, a.FLACStart); err != nil {
		return err
	}
	if _, err = io.CopyN(io.MultiWriter(out, hash), f, end-a.FLACStart); err != nil {
		return err
	}
	if n, err := io.Copy(hash, f); err != nil || n != a.AudioEnd-end {
		return fmt.Errorf("FLAC source changed during staging")
	}
	if want != "" && !strings.EqualFold(fmt.Sprintf("%x", hash.Sum(nil)), want) {
		return fmt.Errorf("FLAC source digest changed")
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	runner, err := ffmpeg.NewDefault()
	if err != nil {
		return err
	}
	bits := int(big.Uint16(a.StreamInfo[12:])>>4&31) + 1
	got, err := runner.FLACRawMD5(ctx, out.Name(), bits)
	if err != nil {
		return err
	}
	if got != md5 {
		return fmt.Errorf("cleaned FLAC PCM does not match STREAMINFO MD5")
	}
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
	if len(embeddedCoverJPEG) > 0 {
		if err := replaceFLACPicture(copyPath, embeddedCoverJPEG); err != nil {
			return err
		}
		if patch.IsEmpty() {
			return nil
		}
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
