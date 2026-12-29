package tagger

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

var big = binary.BigEndian

// splice replaces exactly one interval of a staged copy. Fix offsets in the
// temporary file, then strictly reparse it before publishing the replacement.
func splice(path string, a *rawmeta.Artwork, start, old int64, replacement, jpg []byte, fix func(*os.File) error) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".musiclib-art-*"+filepath.Ext(path))
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = io.CopyN(tmp, src, start); err != nil {
		return err
	}
	if _, err = tmp.Write(replacement); err != nil {
		return err
	}
	if _, err = src.Seek(start+old, io.SeekStart); err != nil {
		return err
	}
	if _, err = io.CopyN(tmp, src, st.Size()-start-old); err != nil {
		return err
	}
	if fix != nil {
		if err = fix(tmp); err != nil {
			return err
		}
	}
	if err = tmp.Chmod(st.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	after, err := rawmeta.ReadArtwork(tmp.Name())
	if err != nil {
		return err
	}
	if err = a.Verify(after, jpg); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func replaceFLACPicture(path string, jpg []byte) error {
	a, err := rawmeta.ReadArtwork(path)
	if err != nil {
		return err
	}
	info, err := rawmeta.InspectImageBytes(jpg)
	if err != nil {
		return err
	}
	p := rawmeta.Picture{Offset: a.AudioStart, Type: 3}
	flags := byte(0x86)
	var fix func(*os.File) error
	if len(a.Pictures) > 0 {
		i, err := a.Primary()
		if err != nil {
			return err
		}
		p = a.Pictures[i]
		flags = p.Raw[0]
	} else {
		fix = func(f *os.File) error {
			var h [1]byte
			if _, err := f.ReadAt(h[:], a.LastBlock); err != nil {
				return err
			}
			h[0] &= 127
			_, err := f.WriteAt(h[:], a.LastBlock)
			return err
		}
	}
	b := make([]byte, 4)
	b = big.AppendUint32(b, p.Type)
	for _, v := range [][]byte{[]byte("image/jpeg"), p.Description} {
		b = big.AppendUint32(b, uint32(len(v)))
		b = append(b, v...)
	}
	for _, v := range []int{info.Width, info.Height, 24, 0, len(jpg)} {
		b = big.AppendUint32(b, uint32(v))
	}
	b = append(b, jpg...)
	if len(b)-4 > 0xffffff {
		return fmt.Errorf("FLAC picture too large")
	}
	big.PutUint32(b, uint32(len(b)-4))
	b[0] = flags
	return splice(path, a, p.Offset, int64(len(p.Raw)), b, jpg, fix)
}

func replaceMP4Picture(path string, a *rawmeta.Artwork, jpg []byte) error {
	p := a.Pictures[0]
	b := bytes.Clone(p.Raw[:16])
	b = append(b, jpg...)
	big.PutUint32(b, uint32(len(b)))
	big.PutUint32(b[8:], 13)
	delta := int64(len(b) - len(p.Raw))
	return splice(path, a, p.Offset, int64(len(p.Raw)), b, jpg, func(f *os.File) error {
		for _, off := range a.Ancestors {
			var h [4]byte
			if _, err := f.ReadAt(h[:], off); err != nil {
				return err
			}
			n := int64(big.Uint32(h[:])) + delta
			if n < 8 || n > math.MaxUint32 {
				return fmt.Errorf("invalid MP4 parent size")
			}
			big.PutUint32(h[:], uint32(n))
			if _, err := f.WriteAt(h[:], off); err != nil {
				return err
			}
		}
		if delta == 0 || a.AudioEnd <= p.Offset {
			return nil
		}
		if len(a.ChunkTables) == 0 {
			return fmt.Errorf("missing MP4 chunk offsets")
		}
		for _, off := range a.ChunkTables {
			if off > p.Offset {
				off += delta
			}
			if err := shiftChunks(f, off, a, delta); err != nil {
				return err
			}
		}
		return nil
	})
}

// A fast-start moov precedes mdat, so shrinking covr moves every media
// chunk. Refuse references outside the sole mdat or a stco overflow.
func shiftChunks(f *os.File, off int64, a *rawmeta.Artwork, delta int64) error {
	var h [16]byte
	if _, err := f.ReadAt(h[:], off); err != nil {
		return err
	}
	width := 4
	if string(h[4:8]) == "co64" {
		width = 8
	}
	n := int(big.Uint32(h[:])) - 16
	if big.Uint32(h[8:]) != 0 || n != int(big.Uint32(h[12:]))*width {
		return fmt.Errorf("invalid chunk table")
	}
	data := make([]byte, n)
	if _, err := f.ReadAt(data, off+16); err != nil {
		return err
	}
	for i := 0; i < n; i += width {
		v := int64(big.Uint32(data[i:]))
		if width == 8 {
			v = int64(big.Uint64(data[i:]))
		}
		if v < a.AudioStart || v >= a.AudioEnd {
			return fmt.Errorf("chunk outside mdat")
		}
		v += delta
		if width == 8 {
			big.PutUint64(data[i:], uint64(v))
		} else {
			if v > math.MaxUint32 {
				return fmt.Errorf("stco overflow")
			}
			big.PutUint32(data[i:], uint32(v))
		}
	}
	_, err := f.WriteAt(data, off+16)
	return err
}
