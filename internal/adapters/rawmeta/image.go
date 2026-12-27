package rawmeta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// ErrUnsupportedImage is returned when image bytes are neither JPEG nor PNG.
var ErrUnsupportedImage = errors.New("rawmeta: unsupported image format")

// InspectImageFile reads an external cover image read-only and returns its
// dimensions, size, JPEG progression flag and chroma pixel format.
func InspectImageFile(path string) (EmbeddedCover, error) {
	st, err := os.Stat(path)
	if err != nil {
		return EmbeddedCover{}, fmt.Errorf("rawmeta: stat image %q: %w", path, err)
	}
	if st.Size() > maxMetadataRead {
		return EmbeddedCover{SizeBytes: st.Size()}, fmt.Errorf("rawmeta: image %q size %d exceeds limit", path, st.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return EmbeddedCover{}, fmt.Errorf("rawmeta: read image %q: %w", path, err)
	}
	cov, err := InspectImageBytes(data)
	cov.SizeBytes = st.Size()
	return cov, err
}

// InspectImageBytes inspects raw PNG or JPEG bytes without decoding pixels.
func InspectImageBytes(data []byte) (EmbeddedCover, error) {
	cov := EmbeddedCover{SizeBytes: int64(len(data))}
	if len(data) >= 24 &&
		data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A {
		cov.MIMEType = "image/png"
		cov.Width = int(binary.BigEndian.Uint32(data[16:20]))
		cov.Height = int(binary.BigEndian.Uint32(data[20:24]))
		return cov, nil
	}
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		cov.MIMEType = "image/jpeg"
		parseJPEGHeader(data, &cov)
		return cov, nil
	}
	return cov, ErrUnsupportedImage
}

// parseJPEGHeader walks JPEG markers, handling fill bytes and standalone
// markers cleanly, and reads dimensions, baseline/progressive mode and YCbCr
// chroma subsampling (yuvj444p / yuvj422p / yuvj420p) from the SOF marker.
func parseJPEGHeader(data []byte, cov *EmbeddedCover) {
	i := 2
	n := len(data)
	for i < n {
		// Skip non-marker bytes until 0xFF.
		if data[i] != 0xFF {
			i++
			continue
		}
		// Skip 0xFF fill bytes.
		for i < n && data[i] == 0xFF {
			i++
		}
		if i >= n {
			return
		}
		marker := data[i]
		i++
		// Standalone markers without length field.
		if marker == 0x00 || marker == 0x01 || marker == 0xD8 || marker == 0xD9 || (marker >= 0xD0 && marker <= 0xD7) {
			if marker == 0xD9 {
				return
			}
			continue
		}
		if i+2 > n {
			return
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > n {
			return
		}
		seg := data[i+2 : i+segLen]
		// SOF markers: C0 (Baseline), C1 (Extended sequential), C2 (Progressive).
		if marker == 0xC0 || marker == 0xC1 || marker == 0xC2 {
			if marker == 0xC2 {
				cov.Progressive = true
			}
			if len(seg) >= 6 {
				cov.Height = int(binary.BigEndian.Uint16(seg[1:3]))
				cov.Width = int(binary.BigEndian.Uint16(seg[3:5]))
				numComp := int(seg[5])
				if numComp == 3 && len(seg) >= 6+3*numComp {
					h1 := seg[6+1] >> 4
					v1 := seg[6+1] & 0x0F
					h2 := seg[6+4] >> 4
					v2 := seg[6+4] & 0x0F
					h3 := seg[6+7] >> 4
					v3 := seg[6+7] & 0x0F
					if h2 == 1 && v2 == 1 && h3 == 1 && v3 == 1 {
						switch {
						case h1 == 1 && v1 == 1:
							cov.PixelFormat = "yuvj444p"
						case h1 == 2 && v1 == 1:
							cov.PixelFormat = "yuvj422p"
						case h1 == 2 && v1 == 2:
							cov.PixelFormat = "yuvj420p"
						}
					}
				}
			}
			return
		}
		// Stop at Start of Scan (entropy data follows).
		if marker == 0xDA {
			return
		}
		i += segLen
	}
}
