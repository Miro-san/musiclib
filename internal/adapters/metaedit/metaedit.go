// Package metaedit modifies audio metadata and embedded artwork STRICTLY on
// staged copies (never on original source files, K9). It uses format-native
// tools validated against real samples: metaflac + flac for FLAC, and
// AtomicParsley for M4A/ALAC. It NEVER remuxes audio tags via ffmpeg -c copy.
package metaedit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TagEdits holds optional tag values to apply to a staged copy. Empty fields
// leave the existing tag untouched. DeleteTags explicitly removes approved
// Tier-2 metadata junk keys (H-011), and DeletePrivacyAtoms removes optional
// MP4 buyer-PII atoms (H-109).
type TagEdits struct {
	Title              string
	Artist             string
	Album              string
	AlbumArtist        string
	Year               string
	Track              string
	TrackTotal         string
	Disc               string
	DiscTotal          string
	Compilation        bool
	DeleteTags         []string
	DeletePrivacyAtoms []string
}

// HasAny reports whether at least one tag edit or deletion should be applied.
func (e TagEdits) HasAny() bool {
	return e.Title != "" || e.Artist != "" || e.Album != "" || e.AlbumArtist != "" ||
		e.Year != "" || e.Track != "" || e.TrackTotal != "" || e.Disc != "" ||
		e.DiscTotal != "" || e.Compilation || len(e.DeleteTags) > 0 || len(e.DeletePrivacyAtoms) > 0
}

func safeArg(p string) string {
	if strings.HasPrefix(p, "-") {
		return "./" + p
	}
	return p
}

// CopyFileExclusive copies src to a NEW file dst (O_CREATE|O_EXCL) and fsyncs.
func CopyFileExclusive(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("metaedit: mkdir %q: %w", filepath.Dir(dst), err)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("metaedit: open src %q: %w", src, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("metaedit: create dst %q: %w", dst, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(dst)
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("metaedit: copy %q -> %q: %w", src, dst, err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("metaedit: fsync %q: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("metaedit: close %q: %w", dst, err)
	}
	cleanup = false
	return nil
}

// ExtractCoverToJPEG extracts the first embedded artwork stream from srcAudio
// at native resolution as JPEG to dstJPG.
func ExtractCoverToJPEG(ctx context.Context, ffmpegBin, srcAudio, dstJPG string) error {
	if err := os.MkdirAll(filepath.Dir(dstJPG), 0o755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-y", "-v", "error", "-nostdin",
		"-i", safeArg(srcAudio),
		"-an", "-vcodec", "mjpeg", "-q:v", "2",
		safeArg(dstJPG),
	)
	return runCapped(cmd, "extract cover")
}

// ResizeCoverBaselineJPEG converts src (external image or audio with embedded
// artwork) into a Baseline yuvj420p JPEG bounded to maxPx on the longest side.
func ResizeCoverBaselineJPEG(ctx context.Context, ffmpegBin, src, dstJPG string, maxPx int) error {
	if maxPx <= 0 {
		maxPx = 800
	}
	if err := os.MkdirAll(filepath.Dir(dstJPG), 0o755); err != nil {
		return err
	}
	scale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", maxPx, maxPx)
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-y", "-v", "error", "-nostdin",
		"-i", safeArg(src),
		"-an", "-vcodec", "mjpeg",
		"-vf", scale,
		"-pix_fmt", "yuvj420p",
		"-q:v", "3",
		safeArg(dstJPG),
	)
	return runCapped(cmd, "resize cover")
}

// CleanFLACTrailingData removes non-standard trailing bytes/watermarks (H-010)
// without removing any tags. Callers needing combined H-010 + H-011 cleanup
// should call CleanFLACContainer.
func CleanFLACTrailingData(ctx context.Context, ffmpegBin, flacBin, metaflacBin, srcFLAC, dstFLAC string, bitsPerSample int) error {
	return CleanFLACContainer(ctx, ffmpegBin, flacBin, metaflacBin, srcFLAC, dstFLAC, bitsPerSample, nil)
}

// CleanFLACContainer removes non-standard leading/trailing container garbage
// (H-010, e.g. leading ID3v2 or trailing QQ Music QMCI/APETAGEX/ID3v1/LYRICS3)
// by re-encoding verified lossless PCM via flac --verify, restoring all Vorbis
// comments and embedded pictures via metaflac, and then removing any approved
// deleteTags (H-011) safely via metaflac --remove-tag (multiline-safe).
// srcFLAC is only read; dstFLAC must not exist.
func CleanFLACContainer(ctx context.Context, ffmpegBin, flacBin, metaflacBin, srcFLAC, dstFLAC string, bitsPerSample int, deleteTags []string) error {
	if _, err := os.Lstat(dstFLAC); err == nil {
		return fmt.Errorf("metaedit: destination already exists: %s", dstFLAC)
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(dstFLAC), ".flac-clean-*")
	if err != nil {
		return fmt.Errorf("metaedit: create clean temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tagsFile := filepath.Join(tmpDir, "tags.txt")
	picFile := filepath.Join(tmpDir, "pic.bin")
	wavFile := filepath.Join(tmpDir, "audio.wav")

	if err := runCapped(exec.CommandContext(ctx, metaflacBin, "--export-tags-to="+tagsFile, safeArg(srcFLAC)), "metaflac export tags"); err != nil {
		return err
	}
	hasPic := false
	if err := runCapped(exec.CommandContext(ctx, metaflacBin, "--export-picture-to="+picFile, safeArg(srcFLAC)), "metaflac export picture"); err == nil {
		if st, serr := os.Stat(picFile); serr == nil && st.Size() > 0 {
			hasPic = true
		}
	}

	pcmCodec := "pcm_s16le"
	switch bitsPerSample {
	case 8:
		pcmCodec = "pcm_s8"
	case 16:
		pcmCodec = "pcm_s16le"
	case 24:
		pcmCodec = "pcm_s24le"
	case 32:
		pcmCodec = "pcm_s32le"
	}
	// Note: ffmpeg exits 0 on trailing QQ bytes while emitting complete verified PCM.
	cmdDec := exec.CommandContext(ctx, ffmpegBin,
		"-v", "error", "-nostdin",
		"-i", safeArg(srcFLAC),
		"-map", "0:a", "-c:a", pcmCodec,
		safeArg(wavFile),
	)
	cmdDec.WaitDelay = 500 * time.Millisecond
	if err := cmdDec.Run(); err != nil {
		return fmt.Errorf("metaedit: decode flac for cleaning failed: %w", err)
	}

	if err := runCapped(exec.CommandContext(ctx, flacBin, "--silent", "--verify", "--best", "-o", safeArg(dstFLAC), safeArg(wavFile)), "flac encode clean"); err != nil {
		return err
	}
	if st, serr := os.Stat(tagsFile); serr == nil && st.Size() > 0 {
		if err := runCapped(exec.CommandContext(ctx, metaflacBin, "--import-tags-from="+tagsFile, safeArg(dstFLAC)), "metaflac import tags"); err != nil {
			return err
		}
	}
	if len(deleteTags) > 0 {
		var delArgs []string
		seen := map[string]bool{}
		for _, k := range deleteTags {
			uk := strings.ToUpper(strings.TrimSpace(k))
			if uk == "" || seen[uk] {
				continue
			}
			seen[uk] = true
			delArgs = append(delArgs, "--remove-tag="+uk)
		}
		if len(delArgs) > 0 {
			delArgs = append(delArgs, safeArg(dstFLAC))
			if err := runCapped(exec.CommandContext(ctx, metaflacBin, delArgs...), "metaflac remove junk tags"); err != nil {
				return err
			}
		}
	}
	if hasPic {
		if err := runCapped(exec.CommandContext(ctx, metaflacBin, "--import-picture-from="+picFile, safeArg(dstFLAC)), "metaflac import picture"); err != nil {
			return err
		}
	}
	return nil
}

// ApplyFLACEdits writes TagEdits and optional replacement artwork in-place on
// a staged FLAC copy using metaflac (preserving STREAMINFO MD5 and all other tags).
func ApplyFLACEdits(ctx context.Context, metaflacBin, stagedFLAC string, edits TagEdits, newCoverJPG string) error {
	var args []string
	setTag := func(key, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		args = append(args, "--remove-tag="+key, "--set-tag="+key+"="+val)
	}
	setTag("TITLE", edits.Title)
	setTag("ARTIST", edits.Artist)
	setTag("ALBUM", edits.Album)
	setTag("ALBUMARTIST", edits.AlbumArtist)
	setTag("DATE", edits.Year)
	setTag("TRACKNUMBER", edits.Track)
	setTag("TRACKTOTAL", edits.TrackTotal)
	setTag("DISCNUMBER", edits.Disc)
	setTag("DISCTOTAL", edits.DiscTotal)
	if edits.Compilation {
		setTag("COMPILATION", "1")
	}
	seenDel := map[string]bool{}
	for _, k := range edits.DeleteTags {
		uk := strings.ToUpper(strings.TrimSpace(k))
		if uk == "" || seenDel[uk] {
			continue
		}
		seenDel[uk] = true
		args = append(args, "--remove-tag="+uk)
	}
	if newCoverJPG != "" {
		args = append(args, "--remove", "--block-type=PICTURE", "--import-picture-from="+newCoverJPG)
	}
	if len(args) == 0 {
		return nil
	}
	args = append(args, safeArg(stagedFLAC))
	return runCapped(exec.CommandContext(ctx, metaflacBin, args...), "metaflac edit")
}

// ApplyM4AEdits writes TagEdits and optional replacement artwork in-place on a
// staged M4A/ALAC copy using AtomicParsley (preserving all custom ---- atoms).
func ApplyM4AEdits(ctx context.Context, atomicParsleyBin, stagedM4A string, edits TagEdits, newCoverJPG string) error {
	var args []string
	args = append(args, safeArg(stagedM4A))
	if v := strings.TrimSpace(edits.Title); v != "" {
		args = append(args, "--title", v)
	}
	if v := strings.TrimSpace(edits.Artist); v != "" {
		args = append(args, "--artist", v)
	}
	if v := strings.TrimSpace(edits.Album); v != "" {
		args = append(args, "--album", v)
	}
	if v := strings.TrimSpace(edits.AlbumArtist); v != "" {
		args = append(args, "--albumArtist", v)
	}
	if v := strings.TrimSpace(edits.Year); v != "" {
		args = append(args, "--year", v)
	}
	if edits.Track != "" || edits.TrackTotal != "" {
		tn := strings.TrimSpace(edits.Track)
		tt := strings.TrimSpace(edits.TrackTotal)
		if tn != "" && tt != "" {
			args = append(args, "--tracknum", tn+"/"+tt)
		} else if tn != "" {
			args = append(args, "--tracknum", tn)
		}
	}
	if edits.Disc != "" || edits.DiscTotal != "" {
		dn := strings.TrimSpace(edits.Disc)
		dt := strings.TrimSpace(edits.DiscTotal)
		if dn == "" {
			dn = "1"
		}
		if dt != "" {
			args = append(args, "--disk", dn+"/"+dt)
		} else {
			args = append(args, "--disk", dn)
		}
	}
	if edits.Compilation {
		args = append(args, "--compilation", "true")
	}
	seenDel := map[string]bool{}
	for _, k := range edits.DeleteTags {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || seenDel[lk] {
			continue
		}
		seenDel[lk] = true
		switch lk {
		case "comment":
			args = append(args, "--comment", "")
		case "description":
			args = append(args, "--description", "")
		case "copyright":
			args = append(args, "--copyright", "")
		case "encodedby", "encoded_by", "tool":
			args = append(args, "--encodingTool", "")
		default:
			if strings.HasPrefix(k, "----:") {
				parts := strings.SplitN(k, ":", 3)
				if len(parts) == 3 && parts[1] != "" && parts[2] != "" {
					args = append(args, "--rDNSatom", "", "name="+parts[2], "domain="+parts[1])
				}
			}
		}
	}
	for _, atom := range edits.DeletePrivacyAtoms {
		switch atom {
		case "apID", "ownr", "purd", "xid ":
			args = append(args, "--manualAtomRemove", "moov.udta.meta.ilst."+atom)
		}
	}
	if newCoverJPG != "" {
		args = append(args, "--artwork", "REMOVE_ALL", "--artwork", newCoverJPG)
	}
	if len(args) == 1 {
		return nil
	}
	args = append(args, "--overWrite")
	return runCapped(exec.CommandContext(ctx, atomicParsleyBin, args...), "AtomicParsley edit")
}

// ParseBitsOrDefault returns bitsPerSample if valid, else 16.
func ParseBitsOrDefault(b int) int {
	switch b {
	case 8, 16, 24, 32:
		return b
	default:
		return 16
	}
}

// FormatCountPair formats "N/Total" or "N".
func FormatCountPair(n, total int) string {
	if n <= 0 {
		return ""
	}
	if total > 0 {
		return strconv.Itoa(n) + "/" + strconv.Itoa(total)
	}
	return strconv.Itoa(n)
}

func runCapped(cmd *exec.Cmd, label string) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		msg := strings.ToValidUTF8(strings.TrimSpace(stderr.String()), "\uFFFD")
		if utf8.RuneCountInString(msg) > 300 {
			r := []rune(msg)
			msg = string(r[:300]) + "…"
		}
		if msg != "" {
			return fmt.Errorf("metaedit: %s failed: %w: %s", label, err, msg)
		}
		return fmt.Errorf("metaedit: %s failed: %w", label, err)
	}
	return nil
}
