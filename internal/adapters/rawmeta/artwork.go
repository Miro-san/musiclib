package rawmeta

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Artwork is a strict edit-time view. The diagnostic reader remains tolerant.
// Offsets refer to the original file. Raw includes the container block header.
type Picture struct {
	Offset                 int64
	Raw, Data, Description []byte
	Type                   uint32
	MIME                   string
}
type Artwork struct {
	Pictures             []Picture
	ID3Frames            [][]byte
	ID3Version           byte
	FLACStart, LastBlock int64
	StreamInfo           []byte
	AudioStart, AudioEnd int64
	Ancestors            []int64 // MP4 sizes along the path to covr
	ChunkTables          []int64
	Special              [][32]byte
	budget               int64
}

var invalidArt = errors.New("unsupported or malformed artwork container")
var be = binary.BigEndian

func (a *Artwork) read(f *os.File, pos, n int64) ([]byte, error) {
	if n < 0 || n > a.budget {
		return nil, invalidArt
	}
	a.budget -= n
	buf := make([]byte, n)
	_, err := f.ReadAt(buf, pos)
	return buf, err
}

func ReadArtwork(path string) (*Artwork, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	a := &Artwork{budget: maxMetadataRead, AudioEnd: st.Size()}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		err = a.readFLACArt(f)
	case ".mp3":
		err = a.readID3Art(f)
	case ".mp4", ".m4a", ".alac":
		err = a.readMP4Art(f)
	default:
		err = invalidArt
	}
	if err != nil {
		return nil, fmt.Errorf("artwork %q: %w", path, err)
	}
	if a.AudioStart >= a.AudioEnd {
		return nil, invalidArt
	}
	return a, nil
}

// Primary refuses to infer a front from the order of typed pictures.
// MP4 data atoms have no front/back role; the first is the display image.
func (a *Artwork) Primary() (int, error) {
	if len(a.Pictures) == 0 {
		return -1, ErrNoEmbeddedCover
	}
	if len(a.Pictures) == 1 || len(a.Ancestors) > 0 {
		return 0, nil
	}
	idx := -1
	for i, p := range a.Pictures {
		if p.Type == 3 {
			if idx >= 0 {
				return -1, errors.New("multiple front covers")
			}
			idx = i
		}
	}
	if idx < 0 {
		return -1, errors.New("no unique front cover")
	}
	return idx, nil
}

func ExtractPrimaryCover(path string) ([]byte, error) {
	a, err := ReadArtwork(path)
	if err != nil {
		return nil, err
	}
	i, err := a.Primary()
	if err != nil {
		return nil, err
	}
	return a.Pictures[i].Data, nil
}

// AudioDigest hashes compressed audio, never buffering a whole track.
func (a *Artwork) AudioDigest(path string) ([32]byte, error) {
	var out [32]byte
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.CopyN(h, io.NewSectionReader(f, a.AudioStart, a.AudioEnd-a.AudioStart), a.AudioEnd-a.AudioStart)
	h.Sum(out[:0])
	return out, err
}

func (a *Artwork) Verify(after *Artwork, jpg []byte) error {
	i := -1
	if len(jpg) > 0 {
		if len(a.Pictures) == 0 {
			if len(after.Pictures) != 1 || !bytes.Equal(after.Pictures[0].Data, jpg) {
				return invalidArt
			}
			return nil
		}
		var err error
		i, err = a.Primary()
		if err != nil {
			return err
		}
	}
	if len(a.Pictures) != len(after.Pictures) {
		return errors.New("picture count changed")
	}
	for n, before := range a.Pictures {
		p := after.Pictures[n]
		if n == i {
			if p.Type != before.Type || !bytes.Equal(p.Description, before.Description) || p.MIME != "image/jpeg" || !bytes.Equal(p.Data, jpg) {
				return fmt.Errorf("front cover %d failed readback", n)
			}
		} else if !bytes.Equal(before.Raw, p.Raw) {
			return fmt.Errorf("picture block %d changed", n)
		}
	}
	return nil
}

func syncSize(b []byte) (int64, error) {
	if be.Uint32(b)&0x80808080 != 0 {
		return 0, invalidArt
	}
	return int64(syncsafeUint32(b)), nil
}

func (a *Artwork) readFLACArt(f *os.File) error {
	var h [10]byte
	if _, err := f.ReadAt(h[:], 0); err != nil {
		return err
	}
	if string(h[:3]) == "ID3" {
		n, err := syncSize(h[6:])
		if err != nil || h[3] < 2 || h[3] > 4 {
			return invalidArt
		}
		a.FLACStart = 10 + n
		if h[5]&16 != 0 {
			var footer [10]byte
			if _, err := f.ReadAt(footer[:], a.FLACStart); err != nil || h[3] != 4 || string(footer[:3]) != "3DI" || !bytes.Equal(footer[3:], h[3:]) {
				return invalidArt
			}
			a.FLACStart += 10
		}
		if _, err := f.ReadAt(h[:4], a.FLACStart); err != nil {
			return err
		}
	}
	if string(h[:4]) != "fLaC" {
		return invalidArt
	}
	blocks := 0
	for pos := a.FLACStart + 4; ; {
		blocks++
		if blocks > 65536 {
			return invalidArt
		}
		if _, err := f.ReadAt(h[:4], pos); err != nil {
			return err
		}
		typ := h[0] & 127
		length := int64(be.Uint32(h[:4])&0xffffff) + 4
		if (a.StreamInfo == nil) != (typ == 0) || typ == 127 || pos+length > a.AudioEnd {
			return invalidArt
		}
		block, err := a.read(f, pos, length)
		if err != nil {
			return err
		}
		switch typ {
		case 0:
			if length != 38 {
				return invalidArt
			}
			a.StreamInfo = block[4:]
		case 1, 4: // padding and editable Vorbis comments
		case 6:
			p, err := flacArt(block, pos)
			if err != nil {
				return err
			}
			a.Pictures = append(a.Pictures, p)
		default:
			a.Special = append(a.Special, sha256.Sum256(block[1:]))
		}
		if h[0]&128 != 0 {
			a.LastBlock = pos
			a.AudioStart = pos + length
			return nil
		}
		pos += length
	}
}

func flacArt(b []byte, pos int64) (Picture, error) {
	p := Picture{Offset: pos, Raw: b}
	if len(b) < 36 {
		return p, invalidArt
	}
	p.Type = be.Uint32(b[4:])
	m := 12 + int(be.Uint32(b[8:]))
	if m <= 12 || m > len(b)-24 || p.Type > 20 {
		return p, invalidArt
	}
	p.MIME = string(b[12:m])
	d := m + 4 + int(be.Uint32(b[m:]))
	if d > len(b)-20 {
		return p, invalidArt
	}
	p.Description = b[m+4 : d]
	p.Data = b[d+20:]
	if !utf8.Valid(p.Description) || int(be.Uint32(b[d+16:])) != len(p.Data) {
		return p, invalidArt
	}
	return p, checkImage(p)
}

func checkImage(p Picture) error {
	info, err := InspectImageBytes(p.Data)
	if info.MIMEType == "image/jpeg" && !bytes.HasSuffix(p.Data, []byte{0xff, 0xd9}) ||
		info.MIMEType == "image/png" && !bytes.HasSuffix(p.Data, []byte("IEND\xaeB\x60\x82")) {
		return invalidArt
	}
	if err != nil || info.Width <= 0 || info.Height <= 0 || !strings.EqualFold(p.MIME, info.MIMEType) {
		return invalidArt
	}
	return nil
}

func (a *Artwork) readID3Art(f *os.File) error {
	var h [10]byte
	if _, err := f.ReadAt(h[:], 0); err != nil {
		return err
	}
	if string(h[:3]) != "ID3" {
		if h[0] != 0xff || h[1]&0xe0 != 0xe0 {
			return invalidArt
		}
		a.ID3Version = 4
		return nil
	}
	v := h[3]
	a.ID3Version = v
	n, err := syncSize(h[6:])
	if err != nil || (v != 3 && v != 4) || h[4] != 0 || h[5] != 0 || 10+n >= a.AudioEnd {
		return invalidArt
	}
	a.AudioStart = 10 + n
	body, err := a.read(f, 10, n)
	if err != nil {
		return err
	}
	for len(body) > 0 {
		if body[0] == 0 {
			if len(bytes.Trim(body, "\x00")) != 0 {
				return invalidArt
			}
			break
		}
		if len(body) < 10 || body[9] != 0 || (v == 3 && body[8]&0x1f != 0) || (v == 4 && body[8]&0x8f != 0) || len(a.ID3Frames) >= 65536 {
			return invalidArt
		}
		for _, c := range body[:4] {
			if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return invalidArt
			}
		}
		size := int64(be.Uint32(body[4:]))
		if v == 4 {
			size, err = syncSize(body[4:])
		}
		if err != nil || size <= 0 || size+10 > int64(len(body)) {
			return invalidArt
		}
		frame := body[:10+size]
		a.ID3Frames = append(a.ID3Frames, frame)
		if string(frame[:4]) == "APIC" {
			if frame[8] != 0 {
				return invalidArt
			}
			p, err := id3Art(frame, a.AudioStart-int64(len(body)))
			if err != nil {
				return err
			}
			a.Pictures = append(a.Pictures, p)
		}
		body = body[len(frame):]
	}
	return nil
}

func id3Art(b []byte, pos int64) (Picture, error) {
	p := Picture{Offset: pos, Raw: b}
	enc := b[10]
	end := bytes.IndexByte(b[11:], 0) + 11
	if enc > 3 || end <= 11 || end+2 >= len(b) || b[end+1] > 20 {
		return p, invalidArt
	}
	p.MIME = string(b[11:end])
	p.Type = uint32(b[end+1])
	step := 1
	if enc == 1 || enc == 2 {
		step = 2
	}
	for j := end + 2; j+step < len(b); j += step {
		if b[j] == 0 && (step == 1 || b[j+1] == 0) {
			p.Description = b[end+2 : j+step]
			p.Data = b[j+step:]
			return p, checkImage(p)
		}
	}
	return p, invalidArt
}
