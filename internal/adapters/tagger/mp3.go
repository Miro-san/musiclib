package tagger

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Miro-san/musiclib/internal/adapters/rawmeta"
)

type id3Frame struct {
	id      string
	flags   [2]byte
	payload []byte
}

// WriteMP3 updates only the whitelisted ID3v2.3/2.4 frames present in patch and
// optionally replaces APIC on a staged MP3 copy using pure Go. All other
// frames and every MPEG audio byte are preserved verbatim.
func WriteMP3(copyPath string, patch TagPatch, embeddedCoverJPEG []byte) error {
	if patch.IsEmpty() && len(embeddedCoverJPEG) == 0 {
		return nil
	}
	a, err := rawmeta.ReadArtwork(copyPath)
	if err != nil {
		return err
	}
	ver := a.ID3Version
	var frames []id3Frame
	for _, fr := range a.ID3Frames {
		frames = append(frames, id3Frame{string(fr[:4]), [2]byte(fr[8:10]), fr[10:]})
	}
	if len(embeddedCoverJPEG) > 0 {
		if len(a.Pictures) == 0 {
			apic := append([]byte("\x00image/jpeg\x00\x03\x00"), embeddedCoverJPEG...)
			frames = append(frames, id3Frame{id: "APIC", payload: apic})
		} else {
			target, err := a.Primary()
			if err != nil {
				return err
			}
			pic := a.Pictures[target]
			for i := range frames {
				if frames[i].id != "APIC" {
					continue
				}
				if target == 0 {
					payload := append([]byte{pic.Raw[10]}, "image/jpeg\x00"...)
					payload = append(payload, byte(pic.Type))
					payload = append(payload, pic.Description...)
					frames[i].payload = append(payload, embeddedCoverJPEG...)
					break
				}
				target--
			}
		}
	}
	setText := func(id, val string) {
		p := make([]byte, 1+len(val))
		p[0] = 3 // UTF-8 (ID3v2.4)
		copy(p[1:], val)
		if ver == 3 {
			p = []byte{1, 0xff, 0xfe}
			for _, c := range utf16.Encode([]rune(val)) {
				p = binary.LittleEndian.AppendUint16(p, c)
			}
		}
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
		if ver == 3 {
			setText("TYER", *patch.Date)
		} else {
			setText("TDRC", *patch.Date)
		}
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
	var bodyBuf bytes.Buffer
	for _, fr := range frames {
		if len(fr.id) != 4 {
			continue
		}
		bodyBuf.WriteString(fr.id)
		if ver == 3 {
			bodyBuf.Write(big.AppendUint32(nil, uint32(len(fr.payload))))
		} else {
			bodyBuf.Write(encodeSyncsafe(len(fr.payload)))
		}
		bodyBuf.Write(fr.flags[:])
		bodyBuf.Write(fr.payload)
	}
	bodyBytes := bodyBuf.Bytes()

	var out bytes.Buffer
	out.WriteString("ID3")
	out.Write([]byte{ver, 0, 0})
	out.Write(encodeSyncsafe(len(bodyBytes)))
	out.Write(bodyBytes)
	return splice(copyPath, a, 0, a.AudioStart, out.Bytes(), embeddedCoverJPEG, nil)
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
		b := fr.payload[1:]
		if fr.payload[0] == 1 || fr.payload[0] == 2 {
			b = bytes.ReplaceAll(b, []byte{0}, nil)
			b = bytes.TrimPrefix(bytes.TrimPrefix(b, []byte{0xff, 0xfe}), []byte{0xfe, 0xff})
		}
		txt := strings.TrimSpace(string(bytes.TrimRight(b, "\x00")))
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

func encodeSyncsafe(n int) []byte {
	return []byte{
		byte((n >> 21) & 0x7F),
		byte((n >> 14) & 0x7F),
		byte((n >> 7) & 0x7F),
		byte(n & 0x7F),
	}
}
