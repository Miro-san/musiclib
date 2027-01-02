// Package ffprobe reads local media metadata with the external ffprobe tool.
// It is strictly read-only: ffprobe never writes, moves or deletes files, and
// is not used as a tag writer (Q-D).
package ffprobe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Miro-san/musiclib/internal/core"
)

// EnvBinary is the environment variable that can point at the ffprobe binary
// when it is not on PATH.
const EnvBinary = "MUSICLIB_FFPROBE"

// ErrUnavailable marks the "ffprobe binary not found" condition so callers can
// present an installation/configuration hint instead of a crash.
var ErrUnavailable = errors.New("ffprobe unavailable")

// Prober implements core.TagProber using the ffprobe CLI.
type Prober struct {
	bin string
}

// New locates ffprobe. An empty bin uses $MUSICLIB_FFPROBE when set, otherwise
// "ffprobe" from PATH. A missing binary returns an error wrapping
// ErrUnavailable with an actionable message.
func New(bin string) (*Prober, error) {
	candidate := strings.TrimSpace(bin)
	if candidate == "" {
		candidate = strings.TrimSpace(envOrEmpty(EnvBinary))
	}
	if candidate == "" {
		candidate = "ffprobe"
	}
	resolved, err := exec.LookPath(candidate)
	if err != nil {
		return nil, fmt.Errorf("%w: %q not found (%v); install FFmpeg/ffprobe or set %s to its full path",
			ErrUnavailable, candidate, err, EnvBinary)
	}
	return &Prober{bin: resolved}, nil
}

// NewDefault is New(""): $MUSICLIB_FFPROBE or "ffprobe" from PATH.
func NewDefault() (*Prober, error) { return New("") }

// Binary reports the resolved ffprobe path (useful for diagnostics).
func (p *Prober) Binary() string { return p.bin }

// Version executes "ffprobe -version" read-only and returns the parsed version
// token from the first line (e.g. "9.0.1").
func (p *Prober) Version(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, p.bin, "-version")
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ffprobe -version failed: %w", err)
	}
	return parseVersionLine(string(out)), nil
}

func parseVersionLine(out string) string {
	line := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	fields := strings.Fields(line)
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "version" {
			return fields[i+1]
		}
	}
	if line == "" {
		return "unknown"
	}
	return line
}

// AudioStreamInfo holds basic properties of the first audio stream.
type AudioStreamInfo struct {
	CodecName       string
	SampleRate      int
	Channels        int
	BitsPerSample   int
	DurationSeconds float64
	DurationSamples int64
}

// ProbeAudioStream inspects the first audio stream read-only to retrieve codec,
// sample rate, bit depth (preferring bits_per_raw_sample over bits_per_sample)
// and duration.
func (p *Prober) ProbeAudioStream(ctx context.Context, path string) (AudioStreamInfo, error) {
	if err := ctx.Err(); err != nil {
		return AudioStreamInfo{}, fmt.Errorf("ffprobe stream canceled for %q: %w", path, err)
	}
	arg := path
	if strings.HasPrefix(arg, "-") {
		arg = "./" + arg
	}
	cmd := exec.CommandContext(ctx, p.bin,
		"-v", "error",
		"-select_streams", "a:0",
		"-print_format", "json",
		"-show_entries", "stream=codec_name,sample_rate,channels,bits_per_raw_sample,bits_per_sample,duration_ts,time_base:format=duration",
		arg,
	)
	var stdout bytes.Buffer
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return AudioStreamInfo{}, fmt.Errorf("ffprobe stream canceled for %q: %w", path, ctxErr)
		}
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg != "" {
			return AudioStreamInfo{}, fmt.Errorf("ffprobe stream failed for %q: %w: %s", path, err, msg)
		}
		return AudioStreamInfo{}, fmt.Errorf("ffprobe stream failed for %q: %w", path, err)
	}
	var out struct {
		Streams []struct {
			CodecName        string `json:"codec_name"`
			SampleRate       string `json:"sample_rate"`
			Channels         int    `json:"channels"`
			BitsPerRawSample string `json:"bits_per_raw_sample"`
			BitsPerSample    int    `json:"bits_per_sample"`
			DurationTS       int64  `json:"duration_ts"`
			TimeBase         string `json:"time_base"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return AudioStreamInfo{}, fmt.Errorf("parse ffprobe stream JSON: %w", err)
	}
	var info AudioStreamInfo
	if len(out.Streams) > 0 {
		s := out.Streams[0]
		info.CodecName = strings.ToLower(strings.TrimSpace(s.CodecName))
		if sr, err := strconv.Atoi(strings.TrimSpace(s.SampleRate)); err == nil && sr > 0 {
			info.SampleRate = sr
		}
		if s.Channels > 0 {
			info.Channels = s.Channels
		} else {
			info.Channels = 1
		}
		if rawBps, err := strconv.Atoi(strings.TrimSpace(s.BitsPerRawSample)); err == nil && rawBps > 0 {
			info.BitsPerSample = rawBps
		} else if s.BitsPerSample > 0 {
			info.BitsPerSample = s.BitsPerSample
		}
		if s.DurationTS > 0 && info.SampleRate > 0 && strings.TrimSpace(s.TimeBase) == fmt.Sprintf("1/%d", info.SampleRate) {
			info.DurationSamples = s.DurationTS
		}
	}
	if d := strings.TrimSpace(out.Format.Duration); d != "" {
		if v, err := strconv.ParseFloat(d, 64); err == nil && v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
			info.DurationSeconds = v
		}
	}
	return info, nil
}

// Probe runs ffprobe read-only on path and returns its format tags and
// duration. Errors include a short, UTF-8-safe stderr excerpt to stay
// diagnosable; a cancelled context is reported as ctx.Err().
func (p *Prober) Probe(ctx context.Context, path string) (core.TagProbeResult, error) {
	if err := ctx.Err(); err != nil {
		return core.TagProbeResult{}, fmt.Errorf("ffprobe canceled for %q: %w", path, err)
	}
	arg := path
	if strings.HasPrefix(arg, "-") {
		arg = "./" + arg // a path must never be parsed as an option
	}
	cmd := exec.CommandContext(ctx, p.bin,
		"-v", "error",
		"-print_format", "json",
		"-show_entries", "format=duration:format_tags:stream_tags",
		arg,
	)
	var stdout bytes.Buffer
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	// If a killed child leaves grandchildren holding the output pipes open,
	// do not wait for them: abort pipe copying shortly after cancellation.
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.TagProbeResult{}, fmt.Errorf("ffprobe canceled for %q: %w", path, ctxErr)
		}
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg == "" {
			return core.TagProbeResult{}, fmt.Errorf("ffprobe failed for %q: %w", path, err)
		}
		return core.TagProbeResult{}, fmt.Errorf("ffprobe failed for %q: %w: %s", path, err, msg)
	}
	return parseProbeOutput(stdout.Bytes())
}

// cappedBuffer keeps at most limit bytes and silently discards the rest, so a
// noisy child process cannot grow memory or the error message without bound.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if rem := c.limit - c.buf.Len(); rem > 0 {
		if len(p) > rem {
			c.buf.Write(p[:rem])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

// truncateRunes shortens s to max runes (never splitting a multi-byte rune).
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

type probeJSON struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		Tags map[string]string `json:"tags"`
	} `json:"streams"`
}

func parseProbeOutput(data []byte) (core.TagProbeResult, error) {
	var out probeJSON
	if err := json.Unmarshal(data, &out); err != nil {
		return core.TagProbeResult{}, fmt.Errorf("parse ffprobe JSON: %w", err)
	}
	res := core.TagProbeResult{RawTags: map[string]string{}}
	populated := make(map[string]bool)
	for k, v := range out.Format.Tags {
		res.RawTags[k] = v
		if strings.TrimSpace(v) != "" {
			populated[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	for _, stream := range out.Streams {
		if len(stream.Tags) == 0 {
			continue
		}
		keys := make([]string, 0, len(stream.Tags))
		for k := range stream.Tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := stream.Tags[k]
			if strings.TrimSpace(v) == "" {
				continue
			}
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" || populated[lk] {
				continue
			}
			res.RawTags[k] = v
			populated[lk] = true
		}
	}
	if d := strings.TrimSpace(out.Format.Duration); d != "" {
		v, err := strconv.ParseFloat(d, 64)
		if err == nil && v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
			res.DurationSeconds = v
		}
	}
	return res, nil
}

func envOrEmpty(key string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return ""
}
