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

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

// WriteMP4 updates only the whitelisted iTunes/MP4 atoms present in patch and
// optionally replaces embedded artwork on a staged M4A/ALAC copy using
// AtomicParsley. It never uses "ffmpeg -c copy" because ffmpeg drops custom
// atoms (isrc, releasetime, sort_*, upc).
func WriteMP4(ctx context.Context, copyPath string, patch TagPatch, embeddedCoverJPEG []byte, opts Options) error {
	if patch.IsEmpty() && len(embeddedCoverJPEG) == 0 {
		return nil
	}
	if len(embeddedCoverJPEG) > 0 {
		a, err := rawmeta.ReadArtwork(copyPath)
		if err != nil {
			return err
		}
		if len(a.Pictures) > 0 {
			if err = replaceMP4Picture(copyPath, a, embeddedCoverJPEG); err != nil {
				return err
			}
			if patch.IsEmpty() {
				return nil
			}
			embeddedCoverJPEG = nil
		}
	}
	apBin, err := resolveBinary(opts.AtomicParsleyBin, "AtomicParsley")
	if err != nil {
		return err
	}
	absPath, err := filepath.Abs(copyPath)
	if err != nil {
		return fmt.Errorf("tagger: abs path %q: %w", copyPath, err)
	}

	args := []string{absPath, "--overWrite"}
	if patch.Title != nil {
		args = append(args, "--title", *patch.Title)
	}
	if patch.Artist != nil {
		args = append(args, "--artist", *patch.Artist)
	}
	if patch.AlbumArtist != nil {
		args = append(args, "--albumArtist", *patch.AlbumArtist)
	}
	if patch.Album != nil {
		args = append(args, "--album", *patch.Album)
	}
	if patch.Date != nil {
		args = append(args, "--year", *patch.Date)
	}

	// Preserve existing trkn/disk half when only one side of the integer pair is patched.
	if patch.TrackNumber != nil || patch.TrackTotal != nil || patch.DiscNumber != nil || patch.DiscTotal != nil {
		cur, _ := rawmeta.ReadFile(absPath)
		if patch.TrackNumber != nil || patch.TrackTotal != nil {
			tn := cur.TrackNumber
			tt := cur.TrackTotal
			if patch.TrackNumber != nil {
				tn = *patch.TrackNumber
			}
			if patch.TrackTotal != nil {
				tt = *patch.TrackTotal
			}
			if tn > 0 && tt > 0 {
				args = append(args, "--tracknum", fmt.Sprintf("%d/%d", tn, tt))
			} else if tn > 0 {
				args = append(args, "--tracknum", strconv.Itoa(tn))
			}
		}
		if patch.DiscNumber != nil || patch.DiscTotal != nil {
			dn := cur.DiscNumber
			dt := cur.DiscTotal
			if patch.DiscNumber != nil {
				dn = *patch.DiscNumber
			}
			if patch.DiscTotal != nil {
				dt = *patch.DiscTotal
			}
			if dn > 0 && dt > 0 {
				args = append(args, "--disk", fmt.Sprintf("%d/%d", dn, dt))
			} else if dn > 0 {
				args = append(args, "--disk", strconv.Itoa(dn))
			}
		}
	}

	if patch.Compilation != nil {
		val := "false"
		if *patch.Compilation {
			val = "true"
		}
		args = append(args, "--compilation", val)
	}
	seenDel := map[string]bool{}
	for _, k := range patch.DeleteKeys {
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
	for _, atom := range patch.DeletePrivacyAtoms {
		switch atom {
		case "apID", "ownr", "purd", "xid ":
			args = append(args, "--manualAtomRemove", "moov.udta.meta.ilst."+atom)
		}
	}

	if len(embeddedCoverJPEG) > 0 {
		f, err := os.CreateTemp(filepath.Dir(absPath), ".musiclib-cover-*.jpg")
		if err != nil {
			return fmt.Errorf("tagger: create temp cover: %w", err)
		}
		coverTmp := f.Name()
		defer os.Remove(coverTmp)
		if _, err := f.Write(embeddedCoverJPEG); err != nil {
			_ = f.Close()
			return fmt.Errorf("tagger: write temp cover: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("tagger: close temp cover: %w", err)
		}
		args = append(args, "--artwork", coverTmp)
	}

	cmd := exec.CommandContext(ctx, apBin, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tagger: AtomicParsley failed for %q: %w: %s", copyPath, err, strings.TrimSpace(out.String()))
	}
	return nil
}
