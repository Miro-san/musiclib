package tidy

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

const metallicaCueSample = "REM GENRE \"Thrash Metal\"\r\n" +
	"REM DATE 1986\r\n" +
	"REM DISCID 5D0CE608\r\n" +
	"REM COMMENT \"ExactAudioCopy v1.0b1\"\r\n" +
	"PERFORMER \"Metallica\"\r\n" +
	"TITLE \"Master Of Puppets (GZS-1133, 24k DCC Gold Disc)\"\r\n" +
	"FILE \"Metallica - Master Of Puppets (GZS-1133, 24k DCC Gold Disc).flac\" WAVE\r\n" +
	"  TRACK 01 AUDIO\r\n" +
	"    TITLE \"Battery\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 00:00:00\r\n" +
	"    INDEX 01 00:00:32\r\n" +
	"  TRACK 02 AUDIO\r\n" +
	"    TITLE \"Master Of Puppets\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 05:11:00\r\n" +
	"    INDEX 01 05:14:47\r\n" +
	"  TRACK 03 AUDIO\r\n" +
	"    TITLE \"The Thing That Should Not Be\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 13:49:45\r\n" +
	"    INDEX 01 13:52:72\r\n" +
	"  TRACK 04 AUDIO\r\n" +
	"    TITLE \"Welcome Home {Sanitarium}\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 20:27:45\r\n" +
	"    INDEX 01 20:31:60\r\n" +
	"  TRACK 05 AUDIO\r\n" +
	"    TITLE \"Disposable Heroes\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 26:58:10\r\n" +
	"    INDEX 01 27:01:52\r\n" +
	"  TRACK 06 AUDIO\r\n" +
	"    TITLE \"Leper Messiah\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 35:17:17\r\n" +
	"    INDEX 01 35:19:30\r\n" +
	"  TRACK 07 AUDIO\r\n" +
	"    TITLE \"Orion\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 40:59:47\r\n" +
	"    INDEX 01 41:03:20\r\n" +
	"  TRACK 08 AUDIO\r\n" +
	"    TITLE \"Damage, Inc.\"\r\n" +
	"    PERFORMER \"Metallica\"\r\n" +
	"    INDEX 00 49:28:47\r\n" +
	"    INDEX 01 49:32:20\r\n"

func TestParseCUEAndComputeRangesMetallicaSchemeA(t *testing.T) {
	sheet, err := ParseCUE([]byte(metallicaCueSample))
	if err != nil {
		t.Fatalf("ParseCUE: %v", err)
	}
	if sheet.Performer != "Metallica" || sheet.Date != "1986" || sheet.Genre != "Thrash Metal" {
		t.Fatalf("unexpected sheet header: %+v", sheet)
	}
	if sheet.Title != "Master Of Puppets (GZS-1133, 24k DCC Gold Disc)" {
		t.Fatalf("title = %q", sheet.Title)
	}
	if len(sheet.Files) != 1 || len(sheet.Files[0].Tracks) != 8 {
		t.Fatalf("files/tracks = %d / %d", len(sheet.Files), len(sheet.Files[0].Tracks))
	}

	const totalSamples int64 = 145629960
	fname := sheet.Files[0].FileName
	slices, err := ComputeTrackSampleRanges(sheet, map[string]int64{fname: totalSamples}, map[string]int{fname: 44100})
	if err != nil {
		t.Fatalf("ComputeTrackSampleRanges: %v", err)
	}
	if len(slices) != 8 {
		t.Fatalf("slices = %d, want 8", len(slices))
	}
	if slices[0].StartSample != 0 {
		t.Fatalf("track 1 StartSample = %d, want 0", slices[0].StartSample)
	}
	wantT2 := int64((5*60+14)*75+47) * 588
	if slices[0].EndSample != wantT2 || slices[1].StartSample != wantT2 {
		t.Fatalf("track 1/2 boundary = %d/%d, want %d", slices[0].EndSample, slices[1].StartSample, wantT2)
	}
	if slices[7].EndSample != totalSamples {
		t.Fatalf("track 8 EndSample = %d, want %d", slices[7].EndSample, totalSamples)
	}
	var sum int64
	for _, sl := range slices {
		sum += sl.EndSample - sl.StartSample
	}
	if sum != totalSamples {
		t.Fatalf("sum(samples) = %d, want %d", sum, totalSamples)
	}
}

func TestParseCUEEncodingsAndMultiFile(t *testing.T) {
	bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte(metallicaCueSample)...)
	if _, err := ParseCUE(bom); err != nil {
		t.Fatalf("UTF-8 BOM failed: %v", err)
	}

	u16 := utf16.Encode([]rune(metallicaCueSample))
	le := make([]byte, 2+len(u16)*2)
	le[0], le[1] = 0xFF, 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(le[2+i*2:], v)
	}
	if sh, err := ParseCUE(le); err != nil || len(sh.Files[0].Tracks) != 8 {
		t.Fatalf("UTF-16 LE failed: %v", err)
	}

	cp1252 := []byte("PERFORMER \"Artist\"\nTITLE \"Caf\xe9\"\nFILE \"a.flac\" WAVE\n  TRACK 01 AUDIO\n    TITLE \"Caf\xe9\"\n    INDEX 01 00:00:00\n")
	sh, err := ParseCUE(cp1252)
	if err != nil {
		t.Fatalf("CP1252 failed: %v", err)
	}
	if sh.Title != "Café" || sh.Files[0].Tracks[0].Title != "Café" {
		t.Fatalf("CP1252 title = %q / %q", sh.Title, sh.Files[0].Tracks[0].Title)
	}

	multi := `
PERFORMER "Band"
TITLE "Double"
FILE "sideA.flac" WAVE
  TRACK 01 AUDIO
    TITLE "A1"
    INDEX 01 00:00:00
FILE "sideB.flac" WAVE
  TRACK 02 AUDIO
    TITLE "B1"
    INDEX 01 00:00:00
`
	msh, err := ParseCUE([]byte(multi))
	if err != nil {
		t.Fatalf("multi-FILE failed: %v", err)
	}
	slices, err := ComputeTrackSampleRanges(
		msh,
		map[string]int64{"sideA.flac": 44100, "sideB.flac": 88200},
		map[string]int{"sideA.flac": 44100, "sideB.flac": 44100},
	)
	if err != nil || len(slices) != 2 || slices[0].TrackTotal != 2 || slices[1].EndSample != 88200 {
		t.Fatalf("multi-FILE slices = (%+v, %v)", slices, err)
	}

	if _, err := ParseCUE([]byte("PERFORMER \"X\"\nFILE \"a.flac\" WAVE\n  TRACK 01 AUDIO\n    TITLE \"NoIdx\"\n")); err == nil || !strings.Contains(err.Error(), "INDEX 01") {
		t.Fatalf("expected missing INDEX 01 error, got %v", err)
	}
	if _, err := ResolveCUEAudioFileName("../escape.flac", []string{"a.flac"}); err == nil {
		t.Fatal("expected traversal error")
	}
	if got, err := ResolveCUEAudioFileName("album.wav", []string{"album.flac"}); err != nil || got != "album.flac" {
		t.Fatalf("stem fallback = (%q, %v)", got, err)
	}
}
