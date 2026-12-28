package tagger

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type id3Frame struct {
	id      string
	flags   [2]byte
	payload []byte
}

// WriteMP3 updates only the whitelisted ID3v2.4 frames present in patch and
// optionally replaces APIC on a staged MP3 copy using pure Go. All other
// frames and every MPEG audio byte are preserved verbatim.
func WriteMP3(copyPath string, patch TagPatch, embeddedCoverJPEG []byte) error {
	if patch.IsEmpty() && len(embeddedCoverJPEG) == 0 {
		return nil
	}
	raw, err := os.ReadFile(copyPath)
	if err != nil {
		return fmt.Errorf("tagger: read mp3 %q: %w", copyPath, err)
	}

	var frames []id3Frame
	audioStart := 0
	if len(raw) >= 10 && string(raw[:3]) == "ID3" {
		ver := raw[3]
		tagSize := int(decodeSyncsafe(raw[6:10]))
		if 10+tagSize <= len(raw) && (ver == 3 || ver == 4) {
			audioStart = 10 + tagSize
			body := raw[10:audioStart]
			off := 0
			if raw[5]&0x40 != 0 && len(body) >= 4 {
				extSize := int(decodeSyncsafe(body[0:4]))
				if ver == 3 {
					extSize = int(binary.BigEndian.Uint32(body[0:4])) + 4
				}
				if extSize > 0 && extSize <= len(body) {
					off = extSize
				}
			}
			for off+10 <= len(body) {
				id := string(body[off : off+4])
				if id == "\x00\x00\x00\x00" {
					break
				}
				var sz int
				if ver == 4 {
					sz = int(decodeSyncsafe(body[off+4 : off+8]))
				} else {
					sz = int(binary.BigEndian.Uint32(body[off+4 : off+8]))
				}
				flags := [2]byte{body[off+8], body[off+9]}
				off += 10
				if sz <= 0 || off+sz > len(body) {
					break
				}
				payload := append([]byte(nil), body[off:off+sz]...)
				frames = append(frames, id3Frame{id: id, flags: flags, payload: payload})
				off += sz
			}
		}
	}

	setText := func(id, val string) {
		p := make([]byte, 1+len(val))
		p[0] = 3 // UTF-8 (ID3v2.4)
		copy(p[1:], val)
		frames = append(filterOutFrame(frames, id), id3Frame{id: id, payload: p})
	}
	if patch.Title != nil {
		setText("TIT2", *patch.Title)
	}
	if patch.Artist != nil {
		setText("TPE1", *patch.Artist)
	}
	if patch.AlbumArtist != nil {
		setText("TPE2", *patch.AlbumArtist)
	}
	if patch.Album != nil {
		setText("TALB", *patch.Album)
	}
	if patch.Date != nil {
		setText("TDRC", *patch.Date)
	}
	if patch.TrackNumber != nil || patch.TrackTotal != nil {
		curN, curT := readID3Pair(frames, "TRCK")
		if patch.TrackNumber != nil {
			curN = *patch.TrackNumber
		}
		if patch.TrackTotal != nil {
			curT = *patch.TrackTotal
		}
		if curN > 0 && curT > 0 {
			setText("TRCK", fmt.Sprintf("%d/%d", curN, curT))
		} else if curN > 0 {
			setText("TRCK", strconv.Itoa(curN))
		}
	}
	if patch.DiscNumber != nil || patch.DiscTotal != nil {
		curN, curT := readID3Pair(frames, "TPOS")
		if patch.DiscNumber != nil {
			curN = *patch.DiscNumber
		}
		if patch.DiscTotal != nil {
			curT = *patch.DiscTotal
		}
		if curN > 0 && curT > 0 {
			setText("TPOS", fmt.Sprintf("%d/%d", curN, curT))
		} else if curN > 0 {
			setText("TPOS", strconv.Itoa(curN))
		}
	}
	if patch.Compilation != nil {
		val := "0"
		if *patch.Compilation {
			val = "1"
		}
		setText("TCMP", val)
	}
	for _, k := range patch.DeleteKeys {
		lk := strings.ToLower(strings.TrimSpace(k))
		switch lk {
		case "comment":
			frames = filterOutFrame(frames, "COMM")
		case "copyright":
			frames = filterOutFrame(frames, "TCOP")
		case "encodedby", "encoded_by":
			frames = filterOutFrame(frames, "TENC")
		}
		if lk != "" {
			frames = filterOutTXXX(frames, lk)
		}
	}
	if len(embeddedCoverJPEG) > 0 {
		var apic bytes.Buffer
		apic.WriteByte(3) // UTF-8
		apic.WriteString("image/jpeg\x00")
		apic.WriteByte(3) // Front cover
		apic.WriteByte(0) // Empty description
		apic.Write(embeddedCoverJPEG)
		frames = append(filterOutFrame(frames, "APIC"), id3Frame{id: "APIC", payload: apic.Bytes()})
	}

	var bodyBuf bytes.Buffer
	for _, fr := range frames {
		if len(fr.id) != 4 {
			continue
		}
		bodyBuf.WriteString(fr.id)
		bodyBuf.Write(encodeSyncsafe(len(fr.payload)))
		bodyBuf.Write(fr.flags[:])
		bodyBuf.Write(fr.payload)
	}
	bodyBytes := bodyBuf.Bytes()

	var out bytes.Buffer
	out.WriteString("ID3\x04\x00\x00")
	out.Write(encodeSyncsafe(len(bodyBytes)))
	out.Write(bodyBytes)
	out.Write(raw[audioStart:])

	dir := filepath.Dir(copyPath)
	tmp, err := os.CreateTemp(dir, ".musiclib-mp3-*")
	if err != nil {
		return fmt.Errorf("tagger: create temp mp3: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(out.Bytes()); err != nil {
		return fmt.Errorf("tagger: write temp mp3: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("tagger: chmod temp mp3: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("tagger: sync temp mp3: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("tagger: close temp mp3: %w", err)
	}
	if err := os.Rename(tmpPath, copyPath); err != nil {
		return fmt.Errorf("tagger: replace staged mp3 %q: %w", copyPath, err)
	}
	cleanup = false
	return nil
}

func filterOutFrame(frames []id3Frame, id string) []id3Frame {
	out := frames[:0]
	for _, fr := range frames {
		if fr.id != id {
			out = append(out, fr)
		}
	}
	return out
}

func filterOutTXXX(frames []id3Frame, keyLower string) []id3Frame {
	out := frames[:0]
	for _, fr := range frames {
		if fr.id == "TXXX" && len(fr.payload) >= 2 {
			body := fr.payload[1:]
			desc := body
			if idx := bytes.IndexByte(body, 0); idx >= 0 {
				desc = body[:idx]
			}
			if strings.EqualFold(strings.TrimSpace(string(desc)), keyLower) {
				continue
			}
		}
		out = append(out, fr)
	}
	return out
}

func readID3Pair(frames []id3Frame, id string) (n, total int) {
	for _, fr := range frames {
		if fr.id != id || len(fr.payload) < 2 {
			continue
		}
		txt := strings.TrimSpace(string(bytes.TrimRight(fr.payload[1:], "\x00")))
		parts := strings.SplitN(txt, "/", 2)
		if v, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && v > 0 {
			n = v
		}
		if len(parts) == 2 {
			if v, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && v > 0 {
				total = v
			}
		}
		return n, total
	}
	return 0, 0
}

func decodeSyncsafe(b []byte) uint32 {
	return uint32(b[0]&0x7F)<<21 | uint32(b[1]&0x7F)<<14 | uint32(b[2]&0x7F)<<7 | uint32(b[3]&0x7F)
}

func encodeSyncsafe(n int) []byte {
	return []byte{
		byte((n >> 21) & 0x7F),
		byte((n >> 14) & 0x7F),
		byte((n >> 7) & 0x7F),
		byte(n & 0x7F),
	}
}
