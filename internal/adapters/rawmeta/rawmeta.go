// Package rawmeta parses container metadata and embedded artwork read-only
// using only the Go standard library (zero external binaries, zero CGo). It
// fills gaps where ffprobe omits fields such as MP4 trkn/disk totals and reads
// FLAC STREAMINFO MD5 checksums directly from container bytes.
package rawmeta

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// maxMetadataRead bounds single atom/block reads so malformed files cannot
// trigger unbounded allocations.
const maxMetadataRead = 64 << 20 // 64 MiB

// ErrFormatMismatch is returned when a file's magic bytes do not match its
// audio extension (e.g. a text file renamed to .flac).
var ErrFormatMismatch = errors.New("rawmeta: file magic does not match extension")

// EmbeddedCover describes one embedded or external image's basic properties.
type EmbeddedCover struct {
	MIMEType    string `json:"mime_type,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	SizeBytes   int64  `json:"size_bytes"`
	Progressive bool   `json:"progressive,omitempty"`
	PixelFormat string `json:"pixel_format,omitempty"` // e.g. yuvj420p, yuvj422p, yuvj444p
}

// Info holds exact container-level metadata extracted read-only.
type Info struct {
	Container      string            `json:"container"` // "mp4" | "flac" | "mp3" | "wav" | "ogg" | "ape" | "other"
	HasTrackAtom   bool              `json:"has_track_atom"`
	TrackNumber    int               `json:"track_number,omitempty"`
	TrackTotal     int               `json:"track_total,omitempty"`
	HasDiscAtom    bool              `json:"has_disc_atom"`
	DiscNumber     int               `json:"disc_number,omitempty"`
	DiscTotal      int               `json:"disc_total,omitempty"`
	Compilation    bool              `json:"compilation,omitempty"`
	StreamInfoMD5  string            `json:"stream_info_md5,omitempty"` // FLAC 16-byte raw audio MD5 (hex)
	BitsPerSample  int               `json:"bits_per_sample,omitempty"` // FLAC STREAMINFO bits per sample
	LeadingTag     string            `json:"leading_tag,omitempty"`     // Non-standard prepended tag (e.g. ID3v2 on FLAC)
	TrailingTag    string            `json:"trailing_tag,omitempty"`    // Non-standard trailing markers (e.g. QMCI/APETAGEX/LYRICS3)
	VorbisComments map[string]string `json:"vorbis_comments,omitempty"`
	CustomAtoms    []string          `json:"custom_atoms,omitempty"`
	PrivacyAtoms   []string          `json:"privacy_atoms,omitempty"` // MP4 buyer-PII atom names only (values never stored)
	EmbeddedCovers []EmbeddedCover   `json:"embedded_covers,omitempty"`
	RawDetail      string            `json:"raw_detail,omitempty"`
}

// ReadFile opens path read-only, validates its magic header against the file
// extension, and extracts container metadata without modifying the file.
func ReadFile(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, fmt.Errorf("rawmeta: open %q: %w", path, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return Info{}, fmt.Errorf("rawmeta: stat %q: %w", path, err)
	}
	fileSize := st.Size()

	var header [16]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return Info{}, fmt.Errorf("rawmeta: read header %q: %w", path, err)
	}
	head := header[:n]
	ext := strings.ToLower(filepath.Ext(path))

	container, err := verifyMagic(ext, head)
	flacStart := int64(0)
	leadingTag := ""
	if err != nil && ext == ".flac" && len(head) >= 10 && string(head[:3]) == "ID3" {
		id3Size := int64(10) + int64(syncsafeUint32(head[6:10]))
		if head[5]&0x10 != 0 {
			id3Size += 10
		}
		if id3Size > 0 && id3Size+4 <= fileSize {
			if _, serr := f.Seek(id3Size, io.SeekStart); serr == nil {
				var sig [4]byte
				if _, rerr := io.ReadFull(f, sig[:]); rerr == nil && string(sig[:]) == "fLaC" {
					container = "flac"
					flacStart = id3Size
					leadingTag = "ID3v2"
					err = nil
				}
			}
		}
	}
	if err != nil {
		return Info{Container: container}, err
	}
	info := Info{Container: container, LeadingTag: leadingTag}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return info, fmt.Errorf("rawmeta: seek %q: %w", path, err)
	}

	switch container {
	case "mp4":
		if err := parseMP4(f, fileSize, &info); err != nil {
			return info, err
		}
	case "flac":
		if err := parseFLAC(f, flacStart, fileSize, &info); err != nil {
			return info, err
		}
	case "mp3":
		if err := parseID3v2(f, fileSize, &info); err != nil {
			return info, err
		}
	}
	return info, nil
}

func verifyMagic(ext string, head []byte) (string, error) {
	switch ext {
	case ".flac":
		if len(head) >= 4 && string(head[:4]) == "fLaC" {
			return "flac", nil
		}
		return "flac", fmt.Errorf("%w: expected fLaC header for %s", ErrFormatMismatch, ext)
	case ".m4a", ".mp4", ".alac":
		if len(head) >= 8 && string(head[4:8]) == "ftyp" {
			return "mp4", nil
		}
		return "mp4", fmt.Errorf("%w: expected MP4 ftyp box for %s", ErrFormatMismatch, ext)
	case ".mp3":
		if len(head) >= 3 && string(head[:3]) == "ID3" {
			return "mp3", nil
		}
		if len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0 {
			return "mp3", nil
		}
		return "mp3", fmt.Errorf("%w: expected ID3 or MPEG sync for %s", ErrFormatMismatch, ext)
	case ".wav":
		if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE" {
			return "wav", nil
		}
		return "wav", fmt.Errorf("%w: expected RIFF/WAVE header for %s", ErrFormatMismatch, ext)
	case ".ogg", ".opus":
		if len(head) >= 4 && string(head[:4]) == "OggS" {
			return "ogg", nil
		}
		return "ogg", fmt.Errorf("%w: expected OggS header for %s", ErrFormatMismatch, ext)
	case ".ape":
		if len(head) >= 4 && string(head[:4]) == "MAC " {
			return "ape", nil
		}
		return "ape", fmt.Errorf("%w: expected MAC header for %s", ErrFormatMismatch, ext)
	default:
		return "other", nil
	}
}

// --- MP4 / M4A / ALAC parser ---

type mp4Box struct {
	typ        string
	dataOffset int64
	endOffset  int64
}

func readMP4Boxes(rs io.ReadSeeker, start, end int64) ([]mp4Box, error) {
	var boxes []mp4Box
	pos := start
	var hdr [16]byte
	for pos+8 <= end {
		if _, err := rs.Seek(pos, io.SeekStart); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(rs, hdr[:8]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		size32 := uint64(binary.BigEndian.Uint32(hdr[0:4]))
		typ := string(hdr[4:8])
		hdrLen := int64(8)
		var size int64
		switch size32 {
		case 1:
			if pos+16 > end {
				return boxes, nil
			}
			if _, err := io.ReadFull(rs, hdr[8:16]); err != nil {
				return boxes, nil
			}
			sz := binary.BigEndian.Uint64(hdr[8:16])
			if sz < 16 || sz > uint64(end-pos) {
				return boxes, nil
			}
			size = int64(sz)
			hdrLen = 16
		case 0:
			size = end - pos
		default:
			if size32 < 8 || int64(size32) > end-pos {
				return boxes, nil
			}
			size = int64(size32)
		}
		boxEnd := pos + size
		if boxEnd <= pos || boxEnd > end {
			break
		}
		boxes = append(boxes, mp4Box{
			typ:        typ,
			dataOffset: pos + hdrLen,
			endOffset:  boxEnd,
		})
		pos = boxEnd
	}
	return boxes, nil
}

func readRangeCapped(rs io.ReadSeeker, start, end int64) ([]byte, error) {
	size := end - start
	if size <= 0 {
		return nil, nil
	}
	if size > maxMetadataRead {
		return nil, fmt.Errorf("rawmeta: metadata box size %d exceeds limit", size)
	}
	if _, err := rs.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(rs, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func parseMP4(rs io.ReadSeeker, fileSize int64, info *Info) error {
	top, err := readMP4Boxes(rs, 0, fileSize)
	if err != nil {
		return fmt.Errorf("rawmeta: scan mp4 boxes: %w", err)
	}
	var details []string
	atomSet := map[string]bool{}
	privacySet := map[string]bool{}
	for _, b := range top {
		if b.typ != "moov" {
			continue
		}
		moovChildren, err := readMP4Boxes(rs, b.dataOffset, b.endOffset)
		if err != nil {
			continue
		}
		for _, mc := range moovChildren {
			if mc.typ != "udta" {
				continue
			}
			udtaChildren, err := readMP4Boxes(rs, mc.dataOffset, mc.endOffset)
			if err != nil {
				continue
			}
			for _, uc := range udtaChildren {
				if uc.typ != "meta" {
					continue
				}
				metaStart := uc.dataOffset
				// meta is a fullbox (4 bytes version+flags); check if children start at +4.
				metaChildren, err := readMP4Boxes(rs, metaStart+4, uc.endOffset)
				if err != nil || len(metaChildren) == 0 {
					metaChildren, err = readMP4Boxes(rs, metaStart, uc.endOffset)
					if err != nil {
						continue
					}
				}
				for _, mec := range metaChildren {
					if mec.typ != "ilst" {
						continue
					}
					ilstChildren, err := readMP4Boxes(rs, mec.dataOffset, mec.endOffset)
					if err != nil {
						continue
					}
					for _, ic := range ilstChildren {
						parseMP4IlstItem(rs, ic, info, &details, atomSet, privacySet)
					}
				}
			}
		}
	}
	if len(atomSet) > 0 {
		for k := range atomSet {
			info.CustomAtoms = append(info.CustomAtoms, k)
		}
		sort.Strings(info.CustomAtoms)
	}
	if len(privacySet) > 0 {
		for k := range privacySet {
			info.PrivacyAtoms = append(info.PrivacyAtoms, k)
		}
		sort.Strings(info.PrivacyAtoms)
	}
	if len(details) > 0 {
		info.RawDetail = "mp4 atom " + strings.Join(details, ", ")
	}
	return nil
}

func parseMP4IlstItem(rs io.ReadSeeker, item mp4Box, info *Info, details *[]string, atomSet, privacySet map[string]bool) {
	children, err := readMP4Boxes(rs, item.dataOffset, item.endOffset)
	if err != nil {
		return
	}
	switch item.typ {
	case "trkn":
		for _, c := range children {
			if c.typ != "data" {
				continue
			}
			raw, err := readRangeCapped(rs, c.dataOffset, c.endOffset)
			if err != nil || len(raw) < 14 {
				continue
			}
			payload := raw[8:] // skip 4-byte type indicator + 4-byte locale
			if len(payload) < 6 {
				continue
			}
			w0 := binary.BigEndian.Uint16(payload[0:2])
			w1 := binary.BigEndian.Uint16(payload[2:4])
			w2 := binary.BigEndian.Uint16(payload[4:6])
			var w3 uint16
			if len(payload) >= 8 {
				w3 = binary.BigEndian.Uint16(payload[6:8])
			}
			info.HasTrackAtom = true
			info.TrackNumber = int(w1)
			info.TrackTotal = int(w2)
			*details = append(*details, fmt.Sprintf("trkn=[%d,%d,%d,%d]", w0, w1, w2, w3))
		}
	case "disk":
		for _, c := range children {
			if c.typ != "data" {
				continue
			}
			raw, err := readRangeCapped(rs, c.dataOffset, c.endOffset)
			if err != nil || len(raw) < 14 {
				continue
			}
			payload := raw[8:]
			if len(payload) < 6 {
				continue
			}
			w0 := binary.BigEndian.Uint16(payload[0:2])
			w1 := binary.BigEndian.Uint16(payload[2:4])
			w2 := binary.BigEndian.Uint16(payload[4:6])
			info.HasDiscAtom = true
			info.DiscNumber = int(w1)
			info.DiscTotal = int(w2)
			*details = append(*details, fmt.Sprintf("disk=[%d,%d,%d]", w0, w1, w2))
		}
	case "cpil":
		for _, c := range children {
			if c.typ != "data" {
				continue
			}
			raw, err := readRangeCapped(rs, c.dataOffset, c.endOffset)
			if err != nil || len(raw) < 9 {
				continue
			}
			if raw[8] != 0 {
				info.Compilation = true
			}
		}
	case "covr":
		for _, c := range children {
			if c.typ != "data" {
				continue
			}
			raw, err := readRangeCapped(rs, c.dataOffset, c.endOffset)
			if err != nil || len(raw) <= 8 {
				continue
			}
			img := raw[8:]
			cov, _ := InspectImageBytes(img)
			if cov.SizeBytes == 0 {
				cov.SizeBytes = int64(len(img))
			}
			info.EmbeddedCovers = append(info.EmbeddedCovers, cov)
		}
	case "apID", "ownr", "purd", "xid ":
		// Record buyer-PII atom names only; never read or retain personal values.
		privacySet[item.typ] = true
	case "----":
		var mean, name string
		for _, c := range children {
			raw, err := readRangeCapped(rs, c.dataOffset, c.endOffset)
			if err != nil || len(raw) <= 4 {
				continue
			}
			val := string(raw[4:]) // skip 4-byte fullbox version+flags
			switch c.typ {
			case "mean":
				mean = val
			case "name":
				name = val
			}
		}
		if mean != "" || name != "" {
			atomSet["----:"+mean+":"+name] = true
		}
	}
}

// --- FLAC parser ---

func parseFLAC(rs io.ReadSeeker, flacStart, fileSize int64, info *Info) error {
	pos := flacStart + 4
	if _, err := rs.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	var hdr [4]byte
	for pos+4 <= fileSize {
		if _, err := rs.Seek(pos, io.SeekStart); err != nil {
			return err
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
		switch blockType {
		case 0: // STREAMINFO
			if blockLen >= 34 {
				raw, err := readRangeCapped(rs, dataStart, dataStart+34)
				if err == nil && len(raw) == 34 {
					info.BitsPerSample = int(((raw[12]&1)<<4)|(raw[13]>>4)) + 1
					info.StreamInfoMD5 = hex.EncodeToString(raw[18:34])
				}
			}
		case 4: // VORBIS_COMMENT
			raw, err := readRangeCapped(rs, dataStart, dataEnd)
			if err == nil {
				parseVorbisComments(raw, info)
			}
		case 6: // PICTURE
			raw, err := readRangeCapped(rs, dataStart, dataEnd)
			if err == nil {
				if cov, ok := parseFLACPicture(raw); ok {
					info.EmbeddedCovers = append(info.EmbeddedCovers, cov)
				}
			}
		}
		pos = dataEnd
		if isLast {
			break
		}
	}
	info.TrailingTag = detectFLACTrailingTag(rs, fileSize)
	return nil
}

// detectFLACTrailingTag inspects the last 64 KiB of a FLAC file read-only
// for known non-standard appended tags or watermarks (e.g. QQ Music QMCI /
// APETAGEX / ID3v1 / LYRICS3).
func detectFLACTrailingTag(rs io.ReadSeeker, fileSize int64) string {
	tailLen := int64(64 << 10)
	if fileSize < tailLen {
		tailLen = fileSize
	}
	if tailLen <= 0 {
		return ""
	}
	tail, err := readRangeCapped(rs, fileSize-tailLen, fileSize)
	if err != nil {
		return ""
	}
	var markers []string
	if bytes.Contains(tail, []byte("QMCI")) || bytes.Contains(tail, []byte("QQMusic")) {
		markers = append(markers, "QMCI")
	}
	if bytes.Contains(tail, []byte("APETAGEX")) {
		markers = append(markers, "APETAGEX")
	}
	if len(tail) >= 128 && string(tail[len(tail)-128:len(tail)-125]) == "TAG" {
		markers = append(markers, "ID3v1")
	}
	if bytes.Contains(tail, []byte("LYRICSBEGIN")) || bytes.Contains(tail, []byte("LYRICS200")) {
		markers = append(markers, "LYRICS3")
	}
	return strings.Join(markers, "/")
}

func parseVorbisComments(data []byte, info *Info) {
	if len(data) < 8 {
		return
	}
	vendorLen := int(binary.LittleEndian.Uint32(data[0:4]))
	off := 4 + vendorLen
	if off+4 > len(data) || off < 0 {
		return
	}
	count := int(binary.LittleEndian.Uint32(data[off : off+4]))
	off += 4
	comments := map[string]string{}
	for i := 0; i < count; i++ {
		if off+4 > len(data) {
			break
		}
		l := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		if l < 0 || off+l > len(data) {
			break
		}
		entry := string(data[off : off+l])
		off += l
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToUpper(strings.TrimSpace(entry[:eq]))
		v := strings.TrimSpace(entry[eq+1:])
		if _, exists := comments[k]; !exists {
			comments[k] = v
		}
	}
	if len(comments) == 0 {
		return
	}
	info.VorbisComments = comments
	if v := comments["TRACKNUMBER"]; v != "" {
		n, tot := parsePair(v)
		if n > 0 {
			info.HasTrackAtom = true
			info.TrackNumber = n
		}
		if tot > 0 {
			info.TrackTotal = tot
		}
	}
	for _, k := range []string{"TRACKTOTAL", "TOTALTRACKS"} {
		if v := comments[k]; v != "" {
			if tot, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && tot > 0 {
				info.TrackTotal = tot
				info.HasTrackAtom = true
				break
			}
		}
	}
	if v := comments["DISCNUMBER"]; v != "" {
		n, tot := parsePair(v)
		if n > 0 {
			info.HasDiscAtom = true
			info.DiscNumber = n
		}
		if tot > 0 {
			info.DiscTotal = tot
		}
	}
	for _, k := range []string{"DISCTOTAL", "TOTALDISCS"} {
		if v := comments[k]; v != "" {
			if tot, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && tot > 0 {
				info.DiscTotal = tot
				info.HasDiscAtom = true
				break
			}
		}
	}
	if v := comments["COMPILATION"]; v == "1" || strings.EqualFold(v, "true") {
		info.Compilation = true
	}
}

func parseFLACPicture(data []byte) (EmbeddedCover, bool) {
	if len(data) < 32 {
		return EmbeddedCover{}, false
	}
	off := 4 // picture type
	mimeLen := int(binary.BigEndian.Uint32(data[off : off+4]))
	off += 4
	if mimeLen < 0 || off+mimeLen+4 > len(data) {
		return EmbeddedCover{}, false
	}
	mime := string(data[off : off+mimeLen])
	off += mimeLen
	descLen := int(binary.BigEndian.Uint32(data[off : off+4]))
	off += 4
	if descLen < 0 || off+descLen+20 > len(data) {
		return EmbeddedCover{}, false
	}
	off += descLen
	w := int(binary.BigEndian.Uint32(data[off : off+4]))
	h := int(binary.BigEndian.Uint32(data[off+4 : off+8]))
	off += 16 // width, height, depth, colors
	imgLen := int(binary.BigEndian.Uint32(data[off : off+4]))
	off += 4
	if imgLen < 0 || off+imgLen > len(data) {
		return EmbeddedCover{}, false
	}
	imgBytes := data[off : off+imgLen]
	cov, _ := InspectImageBytes(imgBytes)
	if cov.MIMEType == "" {
		cov.MIMEType = mime
	}
	if cov.Width == 0 {
		cov.Width = w
	}
	if cov.Height == 0 {
		cov.Height = h
	}
	cov.SizeBytes = int64(imgLen)
	return cov, true
}

// --- MP3 ID3v2 parser ---

func syncsafeUint32(b []byte) uint32 {
	return uint32(b[0]&0x7F)<<21 | uint32(b[1]&0x7F)<<14 | uint32(b[2]&0x7F)<<7 | uint32(b[3]&0x7F)
}

func parseID3v2(rs io.ReadSeeker, fileSize int64, info *Info) error {
	if fileSize < 10 {
		return nil
	}
	var hdr [10]byte
	if _, err := io.ReadFull(rs, hdr[:]); err != nil {
		return nil
	}
	if string(hdr[0:3]) != "ID3" {
		return nil
	}
	ver := hdr[3]
	if ver != 3 && ver != 4 {
		return nil
	}
	tagSize := int64(syncsafeUint32(hdr[6:10]))
	if tagSize <= 0 || 10+tagSize > fileSize {
		return nil
	}
	if tagSize > maxMetadataRead {
		return fmt.Errorf("rawmeta: id3v2 tag size %d exceeds limit", tagSize)
	}
	buf := make([]byte, tagSize)
	if _, err := io.ReadFull(rs, buf); err != nil {
		return nil
	}
	off := 0
	if hdr[5]&0x40 != 0 && len(buf) >= 4 {
		// Skip extended header.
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
		switch id {
		case "TRCK":
			txt := decodeID3Text(payload)
			n, tot := parsePair(txt)
			if n > 0 || tot > 0 {
				info.HasTrackAtom = true
				info.TrackNumber = n
				info.TrackTotal = tot
			}
		case "TPOS":
			txt := decodeID3Text(payload)
			n, tot := parsePair(txt)
			if n > 0 || tot > 0 {
				info.HasDiscAtom = true
				info.DiscNumber = n
				info.DiscTotal = tot
			}
		case "TCMP":
			if strings.TrimSpace(decodeID3Text(payload)) == "1" {
				info.Compilation = true
			}
		case "APIC":
			if cov, ok := parseID3APIC(payload); ok {
				info.EmbeddedCovers = append(info.EmbeddedCovers, cov)
			}
		}
	}
	return nil
}

func decodeID3Text(payload []byte) string {
	if len(payload) < 2 {
		return ""
	}
	enc := payload[0]
	rest := payload[1:]
	if enc == 0 || enc == 3 {
		rest = bytes.TrimRight(rest, "\x00")
		return strings.TrimSpace(string(rest))
	}
	// UTF-16 basic ASCII-friendly fallback: strip BOM and NUL padding.
	if len(rest) >= 2 && ((rest[0] == 0xFF && rest[1] == 0xFE) || (rest[0] == 0xFE && rest[1] == 0xFF)) {
		rest = rest[2:]
	}
	var out []byte
	for _, b := range rest {
		if b != 0 {
			out = append(out, b)
		}
	}
	return strings.TrimSpace(string(out))
}

func parseID3APIC(payload []byte) (EmbeddedCover, bool) {
	if len(payload) < 4 {
		return EmbeddedCover{}, false
	}
	enc := payload[0]
	rest := payload[1:]
	mimeEnd := bytes.IndexByte(rest, 0)
	if mimeEnd < 0 || mimeEnd+2 >= len(rest) {
		return EmbeddedCover{}, false
	}
	mime := string(rest[:mimeEnd])
	rest = rest[mimeEnd+2:] // skip NUL + picture type
	var img []byte
	if enc == 1 || enc == 2 {
		// UTF-16 NUL-terminated description (2-byte aligned).
		idx := -1
		for i := 0; i+1 < len(rest); i += 2 {
			if rest[i] == 0 && rest[i+1] == 0 {
				idx = i
				break
			}
		}
		if idx < 0 {
			return EmbeddedCover{}, false
		}
		img = rest[idx+2:]
	} else {
		idx := bytes.IndexByte(rest, 0)
		if idx < 0 {
			return EmbeddedCover{}, false
		}
		img = rest[idx+1:]
	}
	if len(img) == 0 {
		return EmbeddedCover{}, false
	}
	cov, _ := InspectImageBytes(img)
	if cov.MIMEType == "" {
		cov.MIMEType = mime
	}
	cov.SizeBytes = int64(len(img))
	return cov, true
}

func parsePair(v string) (num, total int) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, 0
	}
	parts := strings.SplitN(v, "/", 2)
	if n, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && n > 0 {
		num = n
	}
	if len(parts) == 2 {
		if t, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && t > 0 {
			total = t
		}
	}
	return num, total
}
