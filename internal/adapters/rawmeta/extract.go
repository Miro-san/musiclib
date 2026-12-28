package rawmeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoEmbeddedCover is returned when an audio container has no embedded image.
var ErrNoEmbeddedCover = errors.New("rawmeta: no embedded cover found")

// ExtractFirstCover extracts the raw bytes and MIME type of the first embedded
// cover image from a FLAC, MP4/M4A/ALAC or MP3 file strictly read-only.
func ExtractFirstCover(path string) (data []byte, mimeType string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("rawmeta: open %q: %w", path, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, "", fmt.Errorf("rawmeta: stat %q: %w", path, err)
	}
	fileSize := st.Size()

	var header [16]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, "", fmt.Errorf("rawmeta: read header %q: %w", path, err)
	}
	container, err := verifyMagic(strings.ToLower(filepath.Ext(path)), header[:n])
	if err != nil {
		return nil, "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}

	switch container {
	case "flac":
		return extractFLACCover(f, fileSize)
	case "mp4":
		return extractMP4Cover(f, fileSize)
	case "mp3":
		return extractMP3Cover(f, fileSize)
	default:
		return nil, "", ErrNoEmbeddedCover
	}
}

func extractFLACCover(rs io.ReadSeeker, fileSize int64) ([]byte, string, error) {
	if _, err := rs.Seek(4, io.SeekStart); err != nil {
		return nil, "", err
	}
	pos := int64(4)
	var hdr [4]byte
	for pos+4 <= fileSize {
		if _, err := rs.Seek(pos, io.SeekStart); err != nil {
			return nil, "", err
		}
		if _, err := io.ReadFull(rs, hdr[:]); err != nil {
			break
		}
		isLast := hdr[0]&0x80 != 0
		blockType := hdr[0] & 0x7F
		blockLen := int64(hdr[1])<<16 | int64(hdr[2])<<8 | int64(hdr[3])
		dataStart := pos + 4
		dataEnd := dataStart + blockLen
		if dataEnd > fileSize {
			break
		}
		if blockType == 6 {
			raw, err := readRangeCapped(rs, dataStart, dataEnd)
			if err == nil && len(raw) >= 32 {
				off := 4
				mimeLen := int(binary.BigEndian.Uint32(raw[off : off+4]))
				off += 4
				if mimeLen >= 0 && off+mimeLen+4 <= len(raw) {
					mime := string(raw[off : off+mimeLen])
					off += mimeLen
					descLen := int(binary.BigEndian.Uint32(raw[off : off+4]))
					off += 4
					if descLen >= 0 && off+descLen+20 <= len(raw) {
						off += descLen + 16
						imgLen := int(binary.BigEndian.Uint32(raw[off : off+4]))
						off += 4
						if imgLen > 0 && off+imgLen <= len(raw) {
							img := append([]byte(nil), raw[off:off+imgLen]...)
							if cov, _ := InspectImageBytes(img); cov.MIMEType != "" {
								mime = cov.MIMEType
							}
							return img, mime, nil
						}
					}
				}
			}
		}
		pos = dataEnd
		if isLast {
			break
		}
	}
	return nil, "", ErrNoEmbeddedCover
}

func extractMP4Cover(rs io.ReadSeeker, fileSize int64) ([]byte, string, error) {
	top, err := readMP4Boxes(rs, 0, fileSize)
	if err != nil {
		return nil, "", err
	}
	for _, b := range top {
		if b.typ != "moov" {
			continue
		}
		moovChildren, _ := readMP4Boxes(rs, b.dataOffset, b.endOffset)
		for _, mc := range moovChildren {
			if mc.typ != "udta" {
				continue
			}
			udtaChildren, _ := readMP4Boxes(rs, mc.dataOffset, mc.endOffset)
			for _, uc := range udtaChildren {
				if uc.typ != "meta" {
					continue
				}
				metaChildren, merr := readMP4Boxes(rs, uc.dataOffset+4, uc.endOffset)
				if merr != nil || len(metaChildren) == 0 {
					metaChildren, _ = readMP4Boxes(rs, uc.dataOffset, uc.endOffset)
				}
				for _, mec := range metaChildren {
					if mec.typ != "ilst" {
						continue
					}
					ilstChildren, _ := readMP4Boxes(rs, mec.dataOffset, mec.endOffset)
					for _, ic := range ilstChildren {
						if ic.typ != "covr" {
							continue
						}
						children, _ := readMP4Boxes(rs, ic.dataOffset, ic.endOffset)
						for _, c := range children {
							if c.typ != "data" {
								continue
							}
							raw, rerr := readRangeCapped(rs, c.dataOffset, c.endOffset)
							if rerr != nil || len(raw) <= 8 {
								continue
							}
							img := append([]byte(nil), raw[8:]...)
							mime := "image/jpeg"
							if cov, _ := InspectImageBytes(img); cov.MIMEType != "" {
								mime = cov.MIMEType
							}
							return img, mime, nil
						}
					}
				}
			}
		}
	}
	return nil, "", ErrNoEmbeddedCover
}

func extractMP3Cover(rs io.ReadSeeker, fileSize int64) ([]byte, string, error) {
	if fileSize < 10 {
		return nil, "", ErrNoEmbeddedCover
	}
	var hdr [10]byte
	if _, err := io.ReadFull(rs, hdr[:]); err != nil {
		return nil, "", ErrNoEmbeddedCover
	}
	if string(hdr[0:3]) != "ID3" {
		return nil, "", ErrNoEmbeddedCover
	}
	ver := hdr[3]
	if ver != 3 && ver != 4 {
		return nil, "", ErrNoEmbeddedCover
	}
	tagSize := int64(syncsafeUint32(hdr[6:10]))
	if tagSize <= 0 || 10+tagSize > fileSize || tagSize > maxMetadataRead {
		return nil, "", ErrNoEmbeddedCover
	}
	buf := make([]byte, tagSize)
	if _, err := io.ReadFull(rs, buf); err != nil {
		return nil, "", ErrNoEmbeddedCover
	}
	off := 0
	if hdr[5]&0x40 != 0 && len(buf) >= 4 {
		var extSize int
		if ver == 4 {
			extSize = int(syncsafeUint32(buf[0:4]))
		} else {
			extSize = int(binary.BigEndian.Uint32(buf[0:4])) + 4
		}
		if extSize > 0 && extSize <= len(buf) {
			off = extSize
		}
	}
	for off+10 <= len(buf) {
		id := string(buf[off : off+4])
		if id == "\x00\x00\x00\x00" {
			break
		}
		var sz int
		if ver == 4 {
			sz = int(syncsafeUint32(buf[off+4 : off+8]))
		} else {
			sz = int(binary.BigEndian.Uint32(buf[off+4 : off+8]))
		}
		off += 10
		if sz <= 0 || off+sz > len(buf) {
			break
		}
		payload := buf[off : off+sz]
		off += sz
		if id != "APIC" || len(payload) < 4 {
			continue
		}
		enc := payload[0]
		rest := payload[1:]
		mimeEnd := bytes.IndexByte(rest, 0)
		if mimeEnd < 0 || mimeEnd+2 >= len(rest) {
			continue
		}
		mime := string(rest[:mimeEnd])
		rest = rest[mimeEnd+2:]
		var img []byte
		if enc == 1 || enc == 2 {
			idx := -1
			for i := 0; i+1 < len(rest); i += 2 {
				if rest[i] == 0 && rest[i+1] == 0 {
					idx = i
					break
				}
			}
			if idx < 0 {
				continue
			}
			img = rest[idx+2:]
		} else {
			idx := bytes.IndexByte(rest, 0)
			if idx < 0 {
				continue
			}
			img = rest[idx+1:]
		}
		if len(img) > 0 {
			out := append([]byte(nil), img...)
			if cov, _ := InspectImageBytes(out); cov.MIMEType != "" {
				mime = cov.MIMEType
			}
			return out, mime, nil
		}
	}
	return nil, "", ErrNoEmbeddedCover
}
