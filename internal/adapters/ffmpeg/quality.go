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
	qualitySingleWindow = 30.0 // seconds (short tracks)
	qualityDualWindow   = 15.0 // seconds per window (tracks > 50 s)
	qualityMinFrames    = 16
	qualitySilenceRMSDB = -45.0
)

// AudioQuality summarizes read-only lossless authenticity checks:
// brick-wall spectral cutoff (lossy-to-lossless transcode), upsampled Hi-Res
// (>22 kHz empty shelf), and zero-padded fake 24-bit depth.
type AudioQuality struct {
	Codec         string  `json:"codec"`
	SampleRate    int     `json:"sample_rate"`
	Channels      int     `json:"channels,omitempty"`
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

type sampleWindow struct {
	startSec float64
	durSec   float64
}

func pickSampleWindows(durationSeconds float64) []sampleWindow {
	if durationSeconds > 50.0 {
		w1 := durationSeconds * 0.25
		if w1+qualityDualWindow > durationSeconds {
			w1 = 0
		}
		w2 := durationSeconds * 0.65
		if w2+qualityDualWindow > durationSeconds {
			w2 = durationSeconds - qualityDualWindow
		}
		if w2 < 0 {
			w2 = 0
		}
		if math.Abs(w2-w1) >= 5.0 {
			return []sampleWindow{
				{startSec: w1, durSec: qualityDualWindow},
				{startSec: w2, durSec: qualityDualWindow},
			}
		}
	}
	dur := qualitySingleWindow
	if durationSeconds > 0 && durationSeconds < dur {
		dur = durationSeconds
	}
	return []sampleWindow{{startSec: 0, durSec: dur}}
}

// AnalyzeQuality decodes one or two representative slices read-only WITHOUT
// ffmpeg "-ac 1" downmixing (so native 24-bit per-channel LSB bytes remain
// untouched for exact zero-padded 24-bit detection). Channels are averaged to
// mono in Go solely for FFT spectral analysis.
//
// For tracks longer than 50 s, two 15 s windows (at 25% and 65%) are examined:
// if ANY valid active window shows healthy high-frequency content, the track
// is NOT flagged, preventing false positives on quiet classical/jazz passages.
func (r *Runner) AnalyzeQuality(ctx context.Context, path, codec string, sampleRate, channels, bitsPerSample int, durationSeconds float64) (AudioQuality, error) {
	if channels <= 0 {
		channels = 1
	}
	q := AudioQuality{
		Codec:         strings.ToLower(strings.TrimSpace(codec)),
		SampleRate:    sampleRate,
		Channels:      channels,
		BitsPerSample: bitsPerSample,
		Lossless:      isLosslessCodec(codec),
	}
	if !q.Lossless || sampleRate <= 0 {
		return q, nil
	}
	if err := ctx.Err(); err != nil {
		return q, fmt.Errorf("ffmpeg quality check canceled for %q: %w", path, err)
	}

	use24 := bitsPerSample == 24
	outCodec := "pcm_s16le"
	outFmt := "s16le"
	if use24 {
		outCodec = "pcm_s24le"
		outFmt = "s24le"
	}

	windows := pickSampleWindows(durationSeconds)
	totalNonSilent := 0
	totalNonZeroLSB := 0
	var windowResults []spectralResult

	for _, w := range windows {
		args := []string{"-v", "error", "-nostdin"}
		if w.startSec > 0 {
			args = append(args, "-ss", strconv.FormatFloat(w.startSec, 'f', 2, 64))
		}
		args = append(args,
			"-t", strconv.FormatFloat(w.durSec, 'f', 1, 64),
			"-i", safeArg(path),
			"-map", "0:a:0",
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
		mono, nonSilent, nonZeroLSB := decodeInterleavedToMono(raw, channels, use24)
		totalNonSilent += nonSilent
		totalNonZeroLSB += nonZeroLSB
		windowResults = append(windowResults, analyzeSpectrum(mono, sampleRate))
	}

	zeroPadded24 := use24 && totalNonSilent >= 1000 && totalNonZeroLSB == 0

	// Combine spectral windows: only flag if EVERY valid (sufficiently active)
	// window flags a cutoff/empty-shelf anomaly. If any valid window is clean,
	// pick the richest clean window.
	var specFinal spectralResult
	validCount := 0
	flaggedCount := 0
	var bestClean *spectralResult
	var leastSevereFlag *spectralResult
	for i := range windowResults {
		res := &windowResults[i]
		if !res.valid {
			if specFinal.detail == "" && res.detail != "" {
				specFinal.detail = res.detail
			}
			continue
		}
		validCount++
		if res.suspectReason == "" {
			if bestClean == nil || res.hiDB > bestClean.hiDB {
				bestClean = res
			}
		} else {
			flaggedCount++
			if leastSevereFlag == nil || res.dropDB < leastSevereFlag.dropDB {
				leastSevereFlag = res
			}
		}
	}
	switch {
	case bestClean != nil:
		specFinal = *bestClean
	case validCount > 0 && flaggedCount == validCount && leastSevereFlag != nil:
		specFinal = *leastSevereFlag
	}

	var notes []string
	if zeroPadded24 {
		notes = append(notes, fmt.Sprintf("zero_padded_24bit=true(ch=%d,samples=%d)", channels, totalNonSilent))
	}
	if len(windows) > 1 {
		notes = append(notes, fmt.Sprintf("windows=%d/%d", validCount, len(windows)))
	}
	if specFinal.detail != "" {
		notes = append(notes, specFinal.detail)
	}
	q.DetailTech = strings.Join(notes, " ")

	switch {
	case specFinal.suspectReason != "":
		q.SuspectFake = true
		q.SuspectReason = specFinal.suspectReason
		q.CutoffHz = specFinal.cutoffHz
		q.DropDB = specFinal.dropDB
	case zeroPadded24:
		q.SuspectFake = true
		q.SuspectReason = "zero_padded_24bit"
	}
	return q, nil
}

// decodeInterleavedToMono checks original per-channel 24-bit LSB bytes BEFORE
// averaging channels to mono for FFT. Removing ffmpeg's "-ac 1" avoids
// downmix rounding/averaging turning (L+R)/2 into non-zero 0x80 LSB bytes on
// stereo zero-padded 24-bit files.
func decodeInterleavedToMono(raw []byte, channels int, use24 bool) (mono []float64, nonSilent int, nonZeroLSB int) {
	if channels <= 0 {
		channels = 1
	}
	if use24 {
		frameBytes := channels * 3
		frames := len(raw) / frameBytes
		mono = make([]float64, frames)
		invCh := 1.0 / float64(channels)
		for f := 0; f < frames; f++ {
			base := f * frameBytes
			var sum float64
			for c := 0; c < channels; c++ {
				off := base + c*3
				b0 := raw[off]
				b1 := raw[off+1]
				b2 := raw[off+2]
				v := int32(uint32(b0) | uint32(b1)<<8 | uint32(b2)<<16)
				if v&0x00800000 != 0 {
					v |= ^0x00FFFFFF
				}
				if v > 256 || v < -256 {
					nonSilent++
					if b0 != 0 {
						nonZeroLSB++
					}
				}
				sum += float64(v) / 8388608.0
			}
			mono[f] = sum * invCh
		}
		return mono, nonSilent, nonZeroLSB
	}

	frameBytes := channels * 2
	frames := len(raw) / frameBytes
	mono = make([]float64, frames)
	invCh := 1.0 / float64(channels)
	for f := 0; f < frames; f++ {
		base := f * frameBytes
		var sum float64
		for c := 0; c < channels; c++ {
			off := base + c*2
			v := int16(binary.LittleEndian.Uint16(raw[off : off+2]))
			sum += float64(v) / 32768.0
		}
		mono[f] = sum * invCh
	}
	return mono, 0, 0
}

type spectralResult struct {
	valid         bool
	suspectReason string
	cutoffHz      int
	dropDB        float64
	hiDB          float64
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
	hiDB := bandDB(18000, math.Min(21500, nyquist-300))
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
			valid:         true,
			suspectReason: "spectral_cutoff",
			cutoffHz:      bestFC,
			dropDB:        math.Round(bestDrop*10) / 10,
			hiDB:          hiDB,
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
				valid:         true,
				suspectReason: "upsampled_hires",
				cutoffHz:      22050,
				dropDB:        math.Round(drop*10) / 10,
				hiDB:          hiDB,
				detail: fmt.Sprintf("frames=%d sr=%d mid=%.1fdB hi_below=%.1fdB hi_above=%.1fdB drop=%.1fdB",
					frames, sr, refMid, below, above, drop),
			}
		}
	}

	return spectralResult{
		valid:  true,
		hiDB:   hiDB,
		detail: fmt.Sprintf("frames=%d sr=%d mid=%.1fdB hi=%.1fdB", frames, sr, refMid, hiDB),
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
