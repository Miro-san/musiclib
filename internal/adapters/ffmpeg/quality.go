package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	qualityFFTSize      = 2048
	qualitySampleWindow = 30.0 // seconds
	qualityMinFrames    = 16
	qualitySilenceRMSDB = -45.0
)

// AudioQuality summarizes read-only lossless authenticity checks:
// brick-wall spectral cutoff (lossy-to-lossless transcode), upsampled Hi-Res
// (>22 kHz empty shelf), and zero-padded fake 24-bit depth.
type AudioQuality struct {
	Codec         string  `json:"codec"`
	SampleRate    int     `json:"sample_rate"`
	BitsPerSample int     `json:"bits_per_sample"`
	Lossless      bool    `json:"lossless"`
	SuspectFake   bool    `json:"suspect_fake"`
	SuspectReason string  `json:"suspect_reason,omitempty"` // "spectral_cutoff" | "upsampled_hires" | "zero_padded_24bit"
	CutoffHz      int     `json:"cutoff_hz,omitempty"`
	DropDB        float64 `json:"drop_db,omitempty"`
	DetailTech    string  `json:"detail_tech,omitempty"`
}

func isLosslessCodec(codec string) bool {
	c := strings.ToLower(strings.TrimSpace(codec))
	switch c {
	case "flac", "alac", "ape", "wavpack", "tta", "shn":
		return true
	}
	return strings.HasPrefix(c, "pcm_")
}

// AnalyzeQuality decodes a representative mono slice (up to 30 s) read-only and
// checks lossless authenticity using pure-Go FFT and 24-bit LSB inspection.
// Lossy codecs return Lossless: false without invoking ffmpeg.
func (r *Runner) AnalyzeQuality(ctx context.Context, path, codec string, sampleRate, bitsPerSample int, durationSeconds float64) (AudioQuality, error) {
	q := AudioQuality{
		Codec:         strings.ToLower(strings.TrimSpace(codec)),
		SampleRate:    sampleRate,
		BitsPerSample: bitsPerSample,
		Lossless:      isLosslessCodec(codec),
	}
	if !q.Lossless || sampleRate <= 0 {
		return q, nil
	}
	if err := ctx.Err(); err != nil {
		return q, fmt.Errorf("ffmpeg quality check canceled for %q: %w", path, err)
	}

	startSec := 0.0
	if durationSeconds > 45.0 {
		startSec = durationSeconds * 0.25
		if startSec > 35.0 {
			startSec = 35.0
		}
	}

	use24 := bitsPerSample == 24
	outCodec := "pcm_s16le"
	outFmt := "s16le"
	if use24 {
		outCodec = "pcm_s24le"
		outFmt = "s24le"
	}

	args := []string{"-v", "error", "-nostdin"}
	if startSec > 0 {
		args = append(args, "-ss", strconv.FormatFloat(startSec, 'f', 2, 64))
	}
	args = append(args,
		"-t", strconv.FormatFloat(qualitySampleWindow, 'f', 1, 64),
		"-i", safeArg(path),
		"-map", "0:a:0",
		"-ac", "1",
		"-c:a", outCodec,
		"-f", outFmt,
		"-",
	)

	cmd := exec.CommandContext(ctx, r.bin, args...)
	var stdout bytes.Buffer
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return q, fmt.Errorf("ffmpeg quality check canceled for %q: %w", path, ctxErr)
		}
		// Leave suspect=false when decoding fails; H-101 handles corrupt streams.
		return q, fmt.Errorf("ffmpeg quality decode failed for %q: %w", path, err)
	}

	raw := stdout.Bytes()
	var samples []float64
	zeroPadded24 := false
	if use24 {
		n := len(raw) / 3
		samples = make([]float64, n)
		nonSilent := 0
		nonZeroLSB := 0
		for i := 0; i < n; i++ {
			b0 := raw[3*i]
			b1 := raw[3*i+1]
			b2 := raw[3*i+2]
			v := int32(uint32(b0) | uint32(b1)<<8 | uint32(b2)<<16)
			if v&0x00800000 != 0 {
				v |= ^0x00FFFFFF
			}
			f := float64(v) / 8388608.0
			samples[i] = f
			if v > 256 || v < -256 {
				nonSilent++
				if b0 != 0 {
					nonZeroLSB++
				}
			}
		}
		if nonSilent >= 1000 && nonZeroLSB == 0 {
			zeroPadded24 = true
		}
	} else {
		n := len(raw) / 2
		samples = make([]float64, n)
		for i := 0; i < n; i++ {
			v := int16(binary.LittleEndian.Uint16(raw[2*i : 2*i+2]))
			samples[i] = float64(v) / 32768.0
		}
	}

	specRes := analyzeSpectrum(samples, sampleRate)
	var notes []string
	if zeroPadded24 {
		notes = append(notes, "zero_padded_24bit=true")
	}
	if specRes.detail != "" {
		notes = append(notes, specRes.detail)
	}
	q.DetailTech = strings.Join(notes, " ")

	switch {
	case specRes.suspectReason != "":
		q.SuspectFake = true
		q.SuspectReason = specRes.suspectReason
		q.CutoffHz = specRes.cutoffHz
		q.DropDB = specRes.dropDB
	case zeroPadded24:
		q.SuspectFake = true
		q.SuspectReason = "zero_padded_24bit"
	}
	return q, nil
}

type spectralResult struct {
	suspectReason string
	cutoffHz      int
	dropDB        float64
	detail        string
}

var qualityHann = func() []float64 {
	w := make([]float64, qualityFFTSize)
	for i := 0; i < qualityFFTSize; i++ {
		w[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(qualityFFTSize-1)))
	}
	return w
}()

func analyzeSpectrum(samples []float64, sr int) spectralResult {
	const N = qualityFFTSize
	if len(samples) < N || sr < 32000 {
		return spectralResult{}
	}
	acc := make([]float64, N/2)
	buf := make([]complex128, N)
	frames := 0
	step := N * 2
	if len(samples) < N*40 {
		step = N
	}
	for off := 0; off+N <= len(samples); off += step {
		var sumSq float64
		for i := 0; i < N; i++ {
			v := samples[off+i]
			sumSq += v * v
		}
		rmsDB := 10.0 * math.Log10(math.Max(sumSq/float64(N), 1e-18))
		if rmsDB < qualitySilenceRMSDB {
			continue
		}
		for i := 0; i < N; i++ {
			buf[i] = complex(samples[off+i]*qualityHann[i], 0)
		}
		fftInPlace(buf)
		for k := 1; k < N/2; k++ {
			re, im := real(buf[k]), imag(buf[k])
			acc[k] += re*re + im*im
		}
		frames++
	}
	if frames < qualityMinFrames {
		return spectralResult{detail: fmt.Sprintf("active_frames=%d(too_few)", frames)}
	}
	bandDB := func(fLo, fHi float64) float64 {
		kLo := int(fLo * float64(N) / float64(sr))
		kHi := int(fHi * float64(N) / float64(sr))
		if kLo < 1 {
			kLo = 1
		}
		if kHi >= N/2 {
			kHi = N/2 - 1
		}
		if kHi <= kLo {
			return -120.0
		}
		var sum float64
		for k := kLo; k <= kHi; k++ {
			sum += acc[k]
		}
		avg := sum / (float64(kHi-kLo+1) * float64(frames))
		return 10.0 * math.Log10(math.Max(avg, 1e-18))
	}

	refMid := bandDB(2000, 8000)
	if refMid < -45.0 {
		return spectralResult{detail: fmt.Sprintf("frames=%d mid=%.1fdB(low_energy)", frames, refMid)}
	}

	nyquist := float64(sr) / 2.0
	bestFC := 0
	bestDrop := 0.0
	var bestDetail string
	for fc := 15000.0; fc <= 20500.0 && fc+1500.0 < nyquist; fc += 500.0 {
		below := bandDB(fc-1500.0, fc-200.0)
		aboveHi := fc + 2000.0
		if aboveHi > nyquist-300.0 {
			aboveHi = nyquist - 300.0
		}
		above := bandDB(fc+300.0, aboveHi)
		floorAbove := bandDB(fc+500.0, nyquist-300.0)
		drop := below - above
		if below > -45.0 && drop >= 24.0 && (below-floorAbove) >= 22.0 && floorAbove <= -55.0 {
			if drop > bestDrop {
				bestDrop = drop
				bestFC = int(fc)
				bestDetail = fmt.Sprintf("frames=%d sr=%d mid=%.1fdB fc=%d below=%.1fdB above=%.1fdB floor=%.1fdB drop=%.1fdB",
					frames, sr, refMid, bestFC, below, above, floorAbove, drop)
			}
		}
	}
	if bestFC > 0 {
		return spectralResult{
			suspectReason: "spectral_cutoff",
			cutoffHz:      bestFC,
			dropDB:        math.Round(bestDrop*10) / 10,
			detail:        bestDetail,
		}
	}

	if sr >= 88200 {
		below := bandDB(17000, 20500)
		aboveHi := 35000.0
		if aboveHi > nyquist-1000.0 {
			aboveHi = nyquist - 1000.0
		}
		above := bandDB(23000, aboveHi)
		drop := below - above
		if below > -48.0 && drop >= 24.0 && above <= -60.0 {
			return spectralResult{
				suspectReason: "upsampled_hires",
				cutoffHz:      22050,
				dropDB:        math.Round(drop*10) / 10,
				detail: fmt.Sprintf("frames=%d sr=%d mid=%.1fdB hi_below=%.1fdB hi_above=%.1fdB drop=%.1fdB",
					frames, sr, refMid, below, above, drop),
			}
		}
	}

	return spectralResult{
		detail: fmt.Sprintf("frames=%d sr=%d mid=%.1fdB hi=%.1fdB", frames, sr, refMid, bandDB(18000, math.Min(21500, nyquist-300))),
	}
}

// fftInPlace computes an iterative radix-2 Cooley-Tukey FFT. len(a) must be a power of 2.
func fftInPlace(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		step := -2.0 * math.Pi / float64(size)
		wlen := complex(math.Cos(step), math.Sin(step))
		for i := 0; i < n; i += size {
			w := complex(1.0, 0.0)
			for j := 0; j < half; j++ {
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
				w *= wlen
			}
		}
	}
}
