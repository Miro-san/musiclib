package ffmpeg

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func makeMultiToneWAV16(t *testing.T, path string, sr int, durationSec float64, freqs []float64) {
	t.Helper()
	n := int(float64(sr) * durationSec)
	dataSize := n * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sr*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	amp := 0.5 / float64(len(freqs))
	for i := 0; i < n; i++ {
		var s float64
		ts := float64(i) / float64(sr)
		for _, f := range freqs {
			s += amp * math.Sin(2*math.Pi*f*ts)
		}
		binary.LittleEndian.PutUint16(buf[44+2*i:], uint16(int16(s*32767.0)))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeStereoWAV24(t *testing.T, path string, sr int, durationSec float64, freqs []float64, zeroLSB bool) {
	t.Helper()
	n := int(float64(sr) * durationSec)
	const channels = 2
	dataSize := n * channels * 3
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sr*channels*3))
	binary.LittleEndian.PutUint16(buf[32:34], channels*3)
	binary.LittleEndian.PutUint16(buf[34:36], 24)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	amp := 0.5 / float64(len(freqs))
	for i := 0; i < n; i++ {
		var sL, sR float64
		ts := float64(i) / float64(sr)
		for _, f := range freqs {
			sL += amp * math.Sin(2*math.Pi*f*ts)
			sR += amp * math.Cos(2*math.Pi*f*ts) // distinct L/R so (L+R)/2 would corrupt LSB if -ac 1 were used
		}
		for c, s := range []float64{sL, sR} {
			v := int32(s * 8388607.0)
			if zeroLSB {
				v &^= 0xFF
			}
			off := 44 + (i*channels+c)*3
			buf[off] = byte(v)
			buf[off+1] = byte(v >> 8)
			buf[off+2] = byte(v >> 16)
		}
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

func encodeFLACFromWAV(t *testing.T, ffmpegBin, wav, flac string) {
	t.Helper()
	cmd := exec.Command(ffmpegBin, "-nostdin", "-loglevel", "error", "-i", wav, "-c:a", "flac", flac)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("encode flac %s: %v: %s", flac, err, out)
	}
}

func TestAnalyzeQualityDetectsFakeAndAcceptsReal(t *testing.T) {
	r, err := NewDefault()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	ctx := context.Background()
	dir := t.TempDir()

	// 1. Full-bandwidth CD signal (up to 21 kHz) -> clean.
	fullFreqs := []float64{1000, 3000, 5000, 10000, 14500, 15200, 16000, 17000, 18000, 19000, 20000, 21000}
	wavFull := filepath.Join(dir, "full.wav")
	flacFull := filepath.Join(dir, "full.flac")
	makeMultiToneWAV16(t, wavFull, 44100, 2.0, fullFreqs)
	encodeFLACFromWAV(t, r.Binary(), wavFull, flacFull)
	qFull, err := r.AnalyzeQuality(ctx, flacFull, "flac", 44100, 1, 16, 2.0)
	if err != nil || qFull.SuspectFake {
		t.Fatalf("full-bandwidth falsely flagged: q=%+v err=%v", qFull, err)
	}

	// 2. Brick-wall cutoff at 16 kHz -> spectral_cutoff.
	cutFreqs := []float64{1000, 3000, 5000, 10000, 14500, 15000, 15500}
	wavCut := filepath.Join(dir, "cut16k.wav")
	flacCut := filepath.Join(dir, "cut16k.flac")
	makeMultiToneWAV16(t, wavCut, 44100, 2.0, cutFreqs)
	encodeFLACFromWAV(t, r.Binary(), wavCut, flacCut)
	qCut, err := r.AnalyzeQuality(ctx, flacCut, "flac", 44100, 1, 16, 2.0)
	if err != nil || !qCut.SuspectFake || qCut.SuspectReason != "spectral_cutoff" {
		t.Fatalf("cut16k not detected: q=%+v err=%v", qCut, err)
	}
	if qCut.CutoffHz < 15500 || qCut.CutoffHz > 17000 {
		t.Fatalf("cut16k cutoff_hz=%d out of [15500,17000]", qCut.CutoffHz)
	}

	// 3. Stereo zero-padded fake 24-bit (distinct L/R) -> zero_padded_24bit.
	// Regression test: previously ffmpeg "-ac 1" turned (L+R)/2 into non-zero LSB bytes.
	wavFake24 := filepath.Join(dir, "fake24_stereo.wav")
	makeStereoWAV24(t, wavFake24, 44100, 2.0, fullFreqs, true)
	qFake24, err := r.AnalyzeQuality(ctx, wavFake24, "pcm_s24le", 44100, 2, 24, 2.0)
	if err != nil || !qFake24.SuspectFake || qFake24.SuspectReason != "zero_padded_24bit" {
		t.Fatalf("stereo fake24 not detected: q=%+v err=%v", qFake24, err)
	}

	// 4. Stereo genuine 24-bit -> clean.
	wavReal24 := filepath.Join(dir, "real24_stereo.wav")
	makeStereoWAV24(t, wavReal24, 44100, 2.0, fullFreqs, false)
	qReal24, err := r.AnalyzeQuality(ctx, wavReal24, "pcm_s24le", 44100, 2, 24, 2.0)
	if err != nil || qReal24.SuspectFake {
		t.Fatalf("stereo real24 falsely flagged: q=%+v err=%v", qReal24, err)
	}

	// 5. Dual-window selector check for tracks > 50 s.
	ws := pickSampleWindows(180.0)
	if len(ws) != 2 || ws[0].durSec != 15.0 || ws[1].durSec != 15.0 || ws[0].startSec >= ws[1].startSec {
		t.Fatalf("pickSampleWindows(180) = %+v, want two 15s windows", ws)
	}
}
