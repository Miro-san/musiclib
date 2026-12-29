package rawmeta

import (
	"errors"
	"math/bits"
	"os"
)

// FLACEnd locates the end of the last native frame in a bounded window.
// Markers can occur in audio too. Require the declared sample count, both
// CRCs and an exact subframe boundary (RFC 9639 §9), never trim on a string.
func (a *Artwork) FLACEnd(path string) (int64, error) {
	s := a.StreamInfo
	if len(s) != 34 {
		return 0, invalidArt
	}
	total := be.Uint64(s[10:]) & 0xfffffffff
	if total == 0 {
		return 0, errors.New("unknown FLAC sample count")
	}
	maxSize := int64(be.Uint32(s[6:]) & 0xffffff)
	if maxSize == 0 {
		maxSize = 0xffffff
	}
	start := max(a.AudioStart, a.AudioEnd-maxSize-(64<<10))
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	tail := make([]byte, a.AudioEnd-start)
	if _, err = f.ReadAt(tail, start); err != nil {
		return 0, err
	}
	var end int64
	for i, b := range tail {
		if b != 0xff {
			continue
		}
		n := lastFrameSize(tail[i:], s, total)
		if n <= 0 || int64(n) > maxSize || len(tail)-i-n > 64<<10 {
			continue
		}
		if end != 0 {
			return 0, errors.New("ambiguous final FLAC frame")
		}
		end = start + int64(i+n)
	}
	if end == 0 {
		return 0, errors.New("cannot prove final FLAC frame boundary")
	}
	return end, nil
}

// crcZero checks the header (CRC-8) or the complete frame (CRC-16)
// including its stored checksum. Both FLAC CRCs start with all bits zero.
func crcZero(data []byte, width uint, poly uint32) bool {
	var v uint32
	for _, b := range data {
		v ^= uint32(b) << (width - 8)
		for range 8 {
			v <<= 1
			if v&(1<<width) != 0 {
				v ^= poly
			}
		}
	}
	return v&((1<<width)-1) == 0
}

func lastFrameSize(b, s []byte, total uint64) int {
	if len(b) < 12 || b[1]&0xfe != 0xf8 || b[3]&1 != 0 || b[2]&15 == 15 {
		return 0
	}
	// UTF-8-style encoded frame number (fixed blocks) or sample offset.
	n := bits.LeadingZeros8(^b[4])
	if n == 1 || n > 7 {
		return 0
	}
	number := uint64(b[4] & (0x7f >> n))
	pos := 5
	for j := 1; j < n; j++ {
		if b[pos]&0xc0 != 0x80 {
			return 0
		}
		number = number<<6 | uint64(b[pos]&63)
		pos++
	}
	if b[1]&1 == 0 {
		number *= uint64(be.Uint16(s[2:]))
	}
	if pos+5 > len(b) {
		return 0
	}
	code := int(b[2] >> 4)
	var count int
	switch code {
	case 0:
		return 0
	case 1:
		count = 192
	case 2, 3, 4, 5:
		count = 576 << (code - 2)
	case 6:
		count = int(b[pos]) + 1
		pos++
	case 7:
		count = int(be.Uint16(b[pos:])) + 1
		pos += 2
	default:
		count = 256 << (code - 8)
	}
	if number+uint64(count) != total {
		return 0
	}
	switch b[2] & 15 {
	case 12:
		pos++
	case 13, 14:
		pos += 2
	}
	pos++
	if !crcZero(b[:pos], 8, 0x07) {
		return 0
	}
	assignment := int(b[3] >> 4)
	channels := assignment + 1
	if assignment > 10 {
		return 0
	}
	if assignment >= 8 {
		channels = 2
	}
	if channels != int(s[12]>>1&7)+1 {
		return 0
	}
	r := frameBits{data: b, bit: pos * 8}
	for ch := 0; ch < channels; ch++ {
		depth := int(be.Uint16(s[12:])>>4&31) + 1
		if (assignment == 8 || assignment == 10) && ch == 1 || assignment == 9 && ch == 0 {
			depth++
		}
		if !r.subframe(count, depth) {
			return 0
		}
	}
	if r.read((-r.bit)&7) != 0 {
		return 0
	}
	size := r.bit/8 + 2
	if r.bad || size > len(b) || !crcZero(b[:size], 16, 0x8005) {
		return 0
	}
	return size
}

type frameBits struct {
	data []byte
	bit  int
	bad  bool
}

func (r *frameBits) read(n int) int {
	if r.bad || n < 0 || r.bit+n > len(r.data)*8 {
		r.bad = true
		return 0
	}
	v := 0
	for range n {
		v = v<<1 | int(r.data[r.bit/8]>>(7-r.bit%8)&1)
		r.bit++
	}
	return v
}
func (r *frameBits) unary() int {
	start := r.bit
	for !r.bad && r.read(1) == 0 {
	}
	return r.bit - start - 1
}
func (r *frameBits) subframe(count, depth int) bool {
	if r.read(1) != 0 {
		return false
	}
	kind := r.read(6)
	if r.read(1) != 0 {
		depth -= r.unary() + 1
	}
	if depth <= 0 || r.bad {
		return false
	}
	var order int
	switch {
	case kind == 0:
		r.bit += depth
		return true
	case kind == 1:
		r.bit += depth * count
		return true
	case kind >= 8 && kind <= 12:
		order = kind - 8
	case kind >= 32:
		order = kind - 31
	default:
		return false
	}
	if order > count {
		return false
	}
	r.bit += order * depth
	if kind >= 32 {
		precision := r.read(4) + 1
		if precision == 16 {
			return false
		}
		r.bit += 5 + precision*order
	}
	width := 4 + r.read(2)
	partitions := 1 << r.read(4)
	if width > 5 || count%partitions != 0 || count/partitions < order {
		return false
	}
	for j := 0; j < partitions; j++ {
		n := count / partitions
		if j == 0 {
			n -= order
		}
		rice := r.read(width)
		if rice == (1<<width)-1 {
			raw := r.read(5)
			r.bit += raw * n
			continue
		}
		for range n {
			r.unary()
			if r.bad {
				return false
			}
			r.bit += rice
		}
	}
	return !r.bad
}
