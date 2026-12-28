package rawmeta

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func mp4MakeBox(typ string, payload []byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(8+len(payload)))
	buf.WriteString(typ)
	buf.Write(payload)
	return buf.Bytes()
}

func makeMinimalJPEG(sofMarker byte, w, h uint16, h1v1 byte) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8})
	// Padding + standalone APP0 marker.
	buf.Write([]byte{0xFF, 0xFF, 0xE0, 0x00, 0x04, 0x00, 0x00})
	// SOF segment: 8-bit precision, height, width, 3 components.
	var sof bytes.Buffer
	sof.WriteByte(8)
	_ = binary.Write(&sof, binary.BigEndian, h)
	_ = binary.Write(&sof, binary.BigEndian, w)
	sof.WriteByte(3)
	sof.Write([]byte{1, h1v1, 0}) // Y
	sof.Write([]byte{2, 0x11, 1}) // Cb
	sof.Write([]byte{3, 0x11, 1}) // Cr
	buf.Write([]byte{0xFF, sofMarker})
	_ = binary.Write(&buf, binary.BigEndian, uint16(2+sof.Len()))
	buf.Write(sof.Bytes())
	buf.Write([]byte{0xFF, 0xD9})
	return buf.Bytes()
}

func makeMinimalPNG(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.WriteString("IHDR")
	_ = binary.Write(&buf, binary.BigEndian, w)
	_ = binary.Write(&buf, binary.BigEndian, h)
	buf.Write([]byte{8, 2, 0, 0, 0})
	buf.Write([]byte{0, 0, 0, 0}) // CRC placeholder
	return buf.Bytes()
}

func TestReadMP4AtomsAndCover(t *testing.T) {
	trknData := make([]byte, 16)
	binary.BigEndian.PutUint16(trknData[8:10], 0)
	binary.BigEndian.PutUint16(trknData[10:12], 11)
	binary.BigEndian.PutUint16(trknData[12:14], 0)
	binary.BigEndian.PutUint16(trknData[14:16], 0)

	diskData := make([]byte, 14)
	binary.BigEndian.PutUint16(diskData[8:10], 0)
	binary.BigEndian.PutUint16(diskData[10:12], 1)
	binary.BigEndian.PutUint16(diskData[12:14], 0)

	covrData := append(make([]byte, 8), makeMinimalJPEG(0xC2, 1200, 1200, 0x11)...)
	customMean := append(make([]byte, 4), []byte("com.apple.iTunes")...)
	customName := append(make([]byte, 4), []byte("ISRC")...)
	customAtom := mp4MakeBox("----", append(mp4MakeBox("mean", customMean), mp4MakeBox("name", customName)...))

	ilst := mp4MakeBox("ilst", bytes.Join([][]byte{
		mp4MakeBox("trkn", mp4MakeBox("data", trknData)),
		mp4MakeBox("disk", mp4MakeBox("data", diskData)),
		mp4MakeBox("covr", mp4MakeBox("data", covrData)),
		customAtom,
	}, nil))
	metaPayload := append(make([]byte, 4), ilst...)
	moov := mp4MakeBox("moov", mp4MakeBox("udta", mp4MakeBox("meta", metaPayload)))
	ftyp := mp4MakeBox("ftyp", []byte("M4A \x00\x00\x00\x00M4A mp42"))

	p := filepath.Join(t.TempDir(), "track11.m4a")
	if err := os.WriteFile(p, append(ftyp, moov...), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !info.HasTrackAtom || info.TrackNumber != 11 || info.TrackTotal != 0 {
		t.Fatalf("track atom = (%v, %d, %d), want (true, 11, 0)", info.HasTrackAtom, info.TrackNumber, info.TrackTotal)
	}
	if !info.HasDiscAtom || info.DiscNumber != 1 || info.DiscTotal != 0 {
		t.Fatalf("disc atom = (%v, %d, %d), want (true, 1, 0)", info.HasDiscAtom, info.DiscNumber, info.DiscTotal)
	}
	if info.RawDetail != "mp4 atom trkn=[0,11,0,0], disk=[0,1,0]" {
		t.Fatalf("RawDetail = %q", info.RawDetail)
	}
	if len(info.CustomAtoms) != 1 || info.CustomAtoms[0] != "----:com.apple.iTunes:ISRC" {
		t.Fatalf("CustomAtoms = %v", info.CustomAtoms)
	}
	if len(info.EmbeddedCovers) != 1 {
		t.Fatalf("EmbeddedCovers len = %d", len(info.EmbeddedCovers))
	}
	c := info.EmbeddedCovers[0]
	if c.Width != 1200 || c.Height != 1200 || !c.Progressive || c.PixelFormat != "yuvj444p" {
		t.Fatalf("cover = %+v, want 1200x1200 progressive yuvj444p", c)
	}
}

func TestReadFLACStreamInfoVorbisAndPicture(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("fLaC")

	// Block 0: STREAMINFO (34 bytes).
	si := make([]byte, 34)
	si[13] = 0xF0 // 16-bit per sample (((0&1)<<4)|(0xF)) + 1 = 16
	wantMD5, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	copy(si[18:34], wantMD5)
	buf.Write([]byte{0x00, 0x00, 0x00, 34})
	buf.Write(si)

	// Block 4: VORBIS_COMMENT.
	var vc bytes.Buffer
	_ = binary.Write(&vc, binary.LittleEndian, uint32(4))
	vc.WriteString("test")
	entries := []string{"TRACKNUMBER=3", "TRACKTOTAL=10", "DISCNUMBER=1/2", "COMPILATION=1"}
	_ = binary.Write(&vc, binary.LittleEndian, uint32(len(entries)))
	for _, e := range entries {
		_ = binary.Write(&vc, binary.LittleEndian, uint32(len(e)))
		vc.WriteString(e)
	}
	buf.Write([]byte{0x04, byte(vc.Len() >> 16), byte(vc.Len() >> 8), byte(vc.Len())})
	buf.Write(vc.Bytes())

	// Block 6 (last): PICTURE with PNG.
	png := makeMinimalPNG(600, 600)
	var pic bytes.Buffer
	_ = binary.Write(&pic, binary.BigEndian, uint32(3))
	_ = binary.Write(&pic, binary.BigEndian, uint32(9))
	pic.WriteString("image/png")
	_ = binary.Write(&pic, binary.BigEndian, uint32(0))
	_ = binary.Write(&pic, binary.BigEndian, uint32(600))
	_ = binary.Write(&pic, binary.BigEndian, uint32(600))
	_ = binary.Write(&pic, binary.BigEndian, uint32(24))
	_ = binary.Write(&pic, binary.BigEndian, uint32(0))
	_ = binary.Write(&pic, binary.BigEndian, uint32(len(png)))
	pic.Write(png)
	buf.Write([]byte{0x86, byte(pic.Len() >> 16), byte(pic.Len() >> 8), byte(pic.Len())})
	buf.Write(pic.Bytes())
	// Append non-standard trailing watermark/tag marker.
	buf.WriteString(" QMCI QQMusic APETAGEX")

	p := filepath.Join(t.TempDir(), "03.flac")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if info.StreamInfoMD5 != "00112233445566778899aabbccddeeff" {
		t.Fatalf("StreamInfoMD5 = %q", info.StreamInfoMD5)
	}
	if info.BitsPerSample != 16 {
		t.Fatalf("BitsPerSample = %d, want 16", info.BitsPerSample)
	}
	if info.TrailingTag != "QMCI/APETAGEX" {
		t.Fatalf("TrailingTag = %q, want QMCI/APETAGEX", info.TrailingTag)
	}
	if !info.HasTrackAtom || info.TrackNumber != 3 || info.TrackTotal != 10 {
		t.Fatalf("track = (%v, %d, %d)", info.HasTrackAtom, info.TrackNumber, info.TrackTotal)
	}
	if !info.HasDiscAtom || info.DiscNumber != 1 || info.DiscTotal != 2 || !info.Compilation {
		t.Fatalf("disc/comp = (%v, %d, %d, %v)", info.HasDiscAtom, info.DiscNumber, info.DiscTotal, info.Compilation)
	}
	if len(info.EmbeddedCovers) != 1 || info.EmbeddedCovers[0].Width != 600 || info.EmbeddedCovers[0].MIMEType != "image/png" {
		t.Fatalf("covers = %+v", info.EmbeddedCovers)
	}
}

func TestReadMP3ID3v2AndFormatMismatch(t *testing.T) {
	makeFrame := func(id, text string) []byte {
		payload := append([]byte{3}, []byte(text)...)
		var b bytes.Buffer
		b.WriteString(id)
		b.Write([]byte{0, 0, 0, byte(len(payload)), 0, 0})
		b.Write(payload)
		return b.Bytes()
	}
	frames := append(makeFrame("TRCK", "2/9"), makeFrame("TPOS", "1/1")...)
	var id3 bytes.Buffer
	id3.WriteString("ID3")
	id3.Write([]byte{4, 0, 0, 0, 0, 0, byte(len(frames))})
	id3.Write(frames)
	mp3Path := filepath.Join(t.TempDir(), "02.mp3")
	if err := os.WriteFile(mp3Path, id3.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ReadFile(mp3Path)
	if err != nil {
		t.Fatalf("ReadFile mp3: %v", err)
	}
	if info.TrackNumber != 2 || info.TrackTotal != 9 || info.DiscNumber != 1 || info.DiscTotal != 1 {
		t.Fatalf("mp3 info = %+v", info)
	}

	fakePath := filepath.Join(t.TempDir(), "fake.flac")
	if err := os.WriteFile(fakePath, []byte("definitely not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(fakePath); !errors.Is(err, ErrFormatMismatch) {
		t.Fatalf("err = %v, want ErrFormatMismatch", err)
	}

	// Verify baseline yuvj420p JPEG detection.
	cov, err := InspectImageBytes(makeMinimalJPEG(0xC0, 800, 800, 0x22))
	if err != nil {
		t.Fatalf("InspectImageBytes: %v", err)
	}
	if cov.Progressive || cov.PixelFormat != "yuvj420p" || cov.Width != 800 {
		t.Fatalf("baseline cov = %+v", cov)
	}
}

func TestReadFLACLeadingID3v2LargeTrailingAndMP4PrivacyAtoms(t *testing.T) {
	// 1. FLAC with prepended ID3v2 header + >512B trailing APETAGEX/QMCI/LYRICS3.
	var flac bytes.Buffer
	flac.WriteString("fLaC")
	si := make([]byte, 34)
	si[13] = 0xF0 // 16-bit
	wantMD5, _ := hex.DecodeString("aabbccddeeff00112233445566778899")
	copy(si[18:34], wantMD5)
	flac.Write([]byte{0x00, 0x00, 0x00, 34})
	flac.Write(si)

	var vc bytes.Buffer
	_ = binary.Write(&vc, binary.LittleEndian, uint32(4))
	vc.WriteString("test")
	_ = binary.Write(&vc, binary.LittleEndian, uint32(1))
	entry := "TITLE=LeadingID3"
	_ = binary.Write(&vc, binary.LittleEndian, uint32(len(entry)))
	vc.WriteString(entry)
	flac.Write([]byte{0x84, byte(vc.Len() >> 16), byte(vc.Len() >> 8), byte(vc.Len())})
	flac.Write(vc.Bytes())
	// Put markers >512 bytes before EOF so old 256B window would have missed them.
	flac.WriteString("APETAGEX QMCI LYRICSBEGIN ")
	flac.Write(bytes.Repeat([]byte{0x00}, 1024))

	payload := []byte("TIT2\x00\x00\x00\x02\x00\x00\x03X")
	var id3 bytes.Buffer
	id3.WriteString("ID3")
	id3.Write([]byte{4, 0, 0, 0, 0, 0, byte(len(payload))})
	id3.Write(payload)

	flacPath := filepath.Join(t.TempDir(), "leading.flac")
	if err := os.WriteFile(flacPath, append(id3.Bytes(), flac.Bytes()...), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ReadFile(flacPath)
	if err != nil {
		t.Fatalf("ReadFile leading flac: %v", err)
	}
	if info.Container != "flac" || info.LeadingTag != "ID3v2" {
		t.Fatalf("leading info = (%q, %q), want (flac, ID3v2)", info.Container, info.LeadingTag)
	}
	if info.StreamInfoMD5 != "aabbccddeeff00112233445566778899" {
		t.Fatalf("StreamInfoMD5 = %q", info.StreamInfoMD5)
	}
	if info.VorbisComments["TITLE"] != "LeadingID3" {
		t.Fatalf("VorbisComments = %+v", info.VorbisComments)
	}
	if info.TrailingTag != "QMCI/APETAGEX/LYRICS3" {
		t.Fatalf("TrailingTag = %q, want QMCI/APETAGEX/LYRICS3", info.TrailingTag)
	}

	// 2. MP4 with apID and ownr buyer PII atoms (must report names only).
	piiData := append(make([]byte, 8), []byte("secret@example.com")...)
	ilst := mp4MakeBox("ilst", bytes.Join([][]byte{
		mp4MakeBox("ownr", mp4MakeBox("data", piiData)),
		mp4MakeBox("apID", mp4MakeBox("data", piiData)),
	}, nil))
	metaPayload := append(make([]byte, 4), ilst...)
	moov := mp4MakeBox("moov", mp4MakeBox("udta", mp4MakeBox("meta", metaPayload)))
	ftyp := mp4MakeBox("ftyp", []byte("M4A \x00\x00\x00\x00M4A mp42"))
	m4aPath := filepath.Join(t.TempDir(), "pii.m4a")
	if err := os.WriteFile(m4aPath, append(ftyp, moov...), 0o644); err != nil {
		t.Fatal(err)
	}
	minfo, err := ReadFile(m4aPath)
	if err != nil {
		t.Fatalf("ReadFile pii m4a: %v", err)
	}
	if len(minfo.PrivacyAtoms) != 2 || minfo.PrivacyAtoms[0] != "apID" || minfo.PrivacyAtoms[1] != "ownr" {
		t.Fatalf("PrivacyAtoms = %v, want [apID ownr]", minfo.PrivacyAtoms)
	}
}
