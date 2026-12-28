package rawmeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func makeTinyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractFirstCoverFLACAndMP3(t *testing.T) {
	dir := t.TempDir()
	jpg := makeTinyJPEG(t, 12, 10)

	// Build minimal FLAC with PICTURE metadata block.
	var pic bytes.Buffer
	_ = binary.Write(&pic, binary.BigEndian, uint32(3))
	mime := "image/jpeg"
	_ = binary.Write(&pic, binary.BigEndian, uint32(len(mime)))
	pic.WriteString(mime)
	_ = binary.Write(&pic, binary.BigEndian, uint32(0)) // desc len
	_ = binary.Write(&pic, binary.BigEndian, uint32(12))
	_ = binary.Write(&pic, binary.BigEndian, uint32(10))
	_ = binary.Write(&pic, binary.BigEndian, uint32(24))
	_ = binary.Write(&pic, binary.BigEndian, uint32(0))
	_ = binary.Write(&pic, binary.BigEndian, uint32(len(jpg)))
	pic.Write(jpg)

	var flac bytes.Buffer
	flac.WriteString("fLaC")
	pb := pic.Bytes()
	flac.Write([]byte{0x80 | 6, byte(len(pb) >> 16), byte(len(pb) >> 8), byte(len(pb))})
	flac.Write(pb)
	flacPath := filepath.Join(dir, "a.flac")
	if err := os.WriteFile(flacPath, flac.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, gotMime, err := ExtractFirstCover(flacPath)
	if err != nil {
		t.Fatalf("ExtractFirstCover(flac): %v", err)
	}
	if gotMime != "image/jpeg" || !bytes.Equal(got, jpg) {
		t.Fatalf("flac cover mismatch: mime=%s len=%d want=%d", gotMime, len(got), len(jpg))
	}

	// Build minimal MP3 with ID3v2.4 APIC frame.
	var apic bytes.Buffer
	apic.WriteByte(3) // UTF-8
	apic.WriteString("image/jpeg\x00")
	apic.WriteByte(3) // Front cover
	apic.WriteByte(0) // empty description
	apic.Write(jpg)
	ap := apic.Bytes()
	encSyncsafe := func(n int) []byte {
		return []byte{byte((n >> 21) & 0x7f), byte((n >> 14) & 0x7f), byte((n >> 7) & 0x7f), byte(n & 0x7f)}
	}
	var mp3 bytes.Buffer
	mp3.WriteString("ID3\x04\x00\x00")
	mp3.Write(encSyncsafe(10 + len(ap)))
	mp3.WriteString("APIC")
	mp3.Write(encSyncsafe(len(ap)))
	mp3.Write([]byte{0, 0})
	mp3.Write(ap)
	mp3.Write([]byte{0xFF, 0xFB, 0x90, 0x00})
	mp3Path := filepath.Join(dir, "b.mp3")
	if err := os.WriteFile(mp3Path, mp3.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, gotMime, err = ExtractFirstCover(mp3Path)
	if err != nil {
		t.Fatalf("ExtractFirstCover(mp3): %v", err)
	}
	if gotMime != "image/jpeg" || !bytes.Equal(got, jpg) {
		t.Fatalf("mp3 cover mismatch: mime=%s len=%d want=%d", gotMime, len(got), len(jpg))
	}

	// File without cover returns ErrNoEmbeddedCover.
	noCov := filepath.Join(dir, "empty.flac")
	if err := os.WriteFile(noCov, []byte("fLaC\x80\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ExtractFirstCover(noCov); !errors.Is(err, ErrNoEmbeddedCover) {
		t.Fatalf("expected ErrNoEmbeddedCover, got %v", err)
	}
}
