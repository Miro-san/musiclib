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
		"-show_entries", "format=duration:format_tags",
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
}

func parseProbeOutput(data []byte) (core.TagProbeResult, error) {
	var out probeJSON
	if err := json.Unmarshal(data, &out); err != nil {
		return core.TagProbeResult{}, fmt.Errorf("parse ffprobe JSON: %w", err)
	}
	res := core.TagProbeResult{RawTags: map[string]string{}}
	for k, v := range out.Format.Tags {
		res.RawTags[k] = v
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
