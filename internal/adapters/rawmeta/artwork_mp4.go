package rawmeta

import (
	"crypto/sha256"
	"os"
)

// Only ordinary, self-contained, non-fragmented M4A is editable. Walk complete
// box boundaries rather than searching media bytes for plausible atom names.
func (a *Artwork) readMP4Art(f *os.File) error {
	size := a.AudioEnd
	a.AudioEnd = 0
	moov := false
	var visit func(int64, int64, string, []int64) error
	visit = func(start, end int64, parent string, path []int64) error {
		for pos := start; pos < end; {
			var h [16]byte
			if end-pos < 8 || len(path) > 10 {
				return invalidArt
			}
			if _, err := f.ReadAt(h[:8], pos); err != nil {
				return err
			}
			n := int64(be.Uint32(h[:]))
			name := string(h[4:8])
			header := int64(8)
			if n == 1 && parent == "" && name == "mdat" {
				if _, err := f.ReadAt(h[8:], pos+8); err != nil {
					return err
				}
				n = int64(be.Uint64(h[8:]))
				header = 16
			}
			if n < header || n > end-pos {
				return invalidArt
			}
			switch {
			case parent == "covr":
				if name != "data" || n <= 16 {
					return invalidArt
				}
				b, err := a.read(f, pos, n)
				if err != nil {
					return err
				}
				mime := map[uint32]string{13: "image/jpeg", 14: "image/png"}[be.Uint32(b[8:])]
				p := Picture{Offset: pos, Raw: b, Data: b[16:], MIME: mime, Description: b[12:16]}
				if err := checkImage(p); err != nil {
					return err
				}
				a.Pictures = append(a.Pictures, p)
			case name == "mdat" && parent == "":
				if a.AudioEnd != 0 {
					return invalidArt
				}
				a.AudioStart = pos + header
				a.AudioEnd = pos + n
			case name == "moof" || name == "mvex" || name == "sidx" || name == "mfra" || name == "iloc" || name == "saio" || name == "cmov":
				return invalidArt
			case name == "stco" || name == "co64":
				if parent != "stbl" || n < 16 || n > 64<<20 || len(a.ChunkTables) > 1024 {
					return invalidArt
				}
				a.ChunkTables = append(a.ChunkTables, pos)
			case name == "----" && parent == "ilst":
				b, err := a.read(f, pos, n)
				if err != nil {
					return err
				}
				a.Special = append(a.Special, sha256.Sum256(b))
			case name == "moov" || name == "trak" || name == "mdia" || name == "minf" || name == "stbl" || name == "udta" || name == "meta" || name == "ilst" || name == "covr":
				if name == "moov" {
					if moov || parent != "" {
						return invalidArt
					}
					moov = true
				}
				if name == "meta" {
					header += 4
					if n < header {
						return invalidArt
					}
				}
				next := append(path, pos)
				if name == "covr" {
					if parent != "ilst" || a.Ancestors != nil || n == 8 {
						return invalidArt
					}
					a.Ancestors = append([]int64(nil), next...)
				}
				if err := visit(pos+header, pos+n, name, next); err != nil {
					return err
				}
			}
			pos += n
		}
		return nil
	}
	if err := visit(0, size, "", nil); err != nil {
		return err
	}
	if !moov || a.AudioEnd == 0 {
		return invalidArt
	}
	return nil
}
