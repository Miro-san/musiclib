package rawmeta

import (
	"bytes"
	"testing"
)

func TestStrictPrimary(t *testing.T) {
	for _, types := range [][]uint32{{4, 5}, {3, 3}, {4, 3, 3}} {
		a := &Artwork{}
		for _, kind := range types {
			a.Pictures = append(a.Pictures, Picture{Type: kind})
		}
		if _, err := a.Primary(); err == nil {
			t.Errorf("guessed a front in %v", types)
		}
	}
	a := &Artwork{Pictures: []Picture{{Type: 4, Raw: []byte("back")}, {Type: 3, Description: []byte("jacket")}}}
	b := &Artwork{Pictures: []Picture{{Type: 4, Raw: []byte("BACK")}, {Type: 3, Description: []byte("jacket"), MIME: "image/jpeg", Data: []byte("new")}}}
	if a.Verify(b, []byte("new")) == nil {
		t.Fatal("changed back accepted")
	}
	b.Pictures[0].Raw = bytes.Clone(a.Pictures[0].Raw)
	if a.Verify(b, []byte("old")) == nil {
		t.Fatal("wrong target contents accepted")
	}
	if err := a.Verify(b, []byte("new")); err != nil {
		t.Fatal(err)
	}
}

func TestRejectTruncatedFinalFrame(t *testing.T) {
	s := make([]byte, 34)
	for _, in := range [][]byte{bytes.Repeat([]byte{0xff}, 32), {0xff, 0xf8, 0x7e, 0x08, 0xfe, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0, 0}} {
		for i := range len(in) + 1 {
			if lastFrameSize(in[:i], s, 1) != 0 {
				t.Fatal("invalid final frame accepted")
			}
		}
	}
}
