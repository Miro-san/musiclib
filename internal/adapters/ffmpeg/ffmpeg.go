// Package ffmpeg wraps read-only ffmpeg/flac CLI capabilities: decode
// verification, decoded-PCM SHA-256 hashing, optional flac -t testing and
// tool version preflight. It never remuxes or edits audio tags.
package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

// EnvBinary optionally overrides the ffmpeg executable path.
const EnvBinary = "MUSICLIB_FFMPEG"

var (
	// ErrUnavailable is returned when ffmpeg cannot be located.
	ErrUnavailable = errors.New("ffmpeg unavailable")
	// ErrFLACUnavailable is returned when the optional flac binary is missing.
	ErrFLACUnavailable = errors.New("flac unavailable")
)

// Runner invokes ffmpeg read-only.
type Runner struct {
	bin string
}

// New locates ffmpeg using bin, then $MUSICLIB_FFMPEG, then "ffmpeg" on PATH.
func New(bin string) (*Runner, error) {
	candidate := strings.TrimSpace(bin)
	if candidate == "" {
		candidate = strings.TrimSpace(os.Getenv(EnvBinary))
	}
	if candidate == "" {
		candidate = "ffmpeg"
	}
	resolved, err := exec.LookPath(candidate)
	if err != nil {
		return nil, fmt.Errorf("%w: %q not found (%v); install ffmpeg or set %s", ErrUnavailable, candidate, err, EnvBinary)
	}
	return &Runner{bin: resolved}, nil
}

// NewDefault locates ffmpeg from $MUSICLIB_FFMPEG or PATH.
func NewDefault() (*Runner, error) { return New("") }

// Binary returns the resolved ffmpeg executable path.
func (r *Runner) Binary() string { return r.bin }

// Version executes "ffmpeg -version" and returns the version token (e.g. "9.0.1").
func (r *Runner) Version(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, r.bin, "-version")
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ffmpeg -version failed: %w", err)
	}
	return parseVersionOutput(string(out)), nil
}

func safeArg(path string) string {
	if strings.HasPrefix(path, "-") {
		return "./" + path
	}
	return path
}

// DecodeCheck decodes the audio stream to null to detect container/stream
// corruption without writing any output file.
func (r *Runner) DecodeCheck(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("ffmpeg decode canceled for %q: %w", path, err)
	}
	cmd := exec.CommandContext(ctx, r.bin,
		"-v", "error",
		"-nostdin",
		"-i", safeArg(path),
		"-map", "0:a",
		"-f", "null",
		"-",
	)
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("ffmpeg decode canceled for %q: %w", path, ctxErr)
		}
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg == "" {
			return fmt.Errorf("ffmpeg decode failed for %q: %w", path, err)
		}
		return fmt.Errorf("ffmpeg decode failed for %q: %w: %s", path, err, msg)
	}
	if msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300); msg != "" {
		return fmt.Errorf("ffmpeg decode errors for %q: %s", path, msg)
	}
	return nil
}

// PCMHash computes the lowercase hex SHA-256 hash of the decoded audio PCM
// stream via "ffmpeg -v error -nostdin -i {file} -map 0:a -f hash -".
func (r *Runner) PCMHash(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("ffmpeg pcm hash canceled for %q: %w", path, err)
	}
	cmd := exec.CommandContext(ctx, r.bin,
		"-v", "error",
		"-nostdin",
		"-i", safeArg(path),
		"-map", "0:a",
		"-f", "hash",
		"-",
	)
	var stdout bytes.Buffer
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("ffmpeg pcm hash canceled for %q: %w", path, ctxErr)
		}
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg != "" {
			return "", fmt.Errorf("ffmpeg pcm hash failed for %q: %w: %s", path, err, msg)
		}
		return "", fmt.Errorf("ffmpeg pcm hash failed for %q: %w", path, err)
	}
	hash, err := parsePCMHashOutput(stdout.String())
	if err != nil {
		return "", fmt.Errorf("ffmpeg pcm hash for %q: %w", path, err)
	}
	return hash, nil
}

// FLACRawMD5 decodes a FLAC audio stream into raw little-endian PCM matching
// bitsPerSample and computes its lowercase 32-hex MD5 for direct comparison
// against the FLAC STREAMINFO MD5 signature.
//
// Note: stderr warnings (such as non-standard trailing bytes after the last
// audio frame) are intentionally ignored here ONLY when ffmpeg exits 0 and
// emits a valid MD5 line; callers MUST verify exact equality with the non-zero
// STREAMINFO MD5 before treating the audio stream as bit-perfect.
func (r *Runner) FLACRawMD5(ctx context.Context, path string, bitsPerSample int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("ffmpeg flac md5 canceled for %q: %w", path, err)
	}
	var codec string
	switch bitsPerSample {
	case 8:
		codec = "pcm_s8"
	case 16:
		codec = "pcm_s16le"
	case 24:
		codec = "pcm_s24le"
	case 32:
		codec = "pcm_s32le"
	default:
		return "", fmt.Errorf("unsupported flac bits_per_sample: %d", bitsPerSample)
	}
	cmd := exec.CommandContext(ctx, r.bin,
		"-v", "error",
		"-nostdin",
		"-i", safeArg(path),
		"-map", "0:a",
		"-f", "md5",
		"-c:a", codec,
		"-",
	)
	var stdout bytes.Buffer
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("ffmpeg flac md5 canceled for %q: %w", path, ctxErr)
		}
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg != "" {
			return "", fmt.Errorf("ffmpeg flac md5 failed for %q: %w: %s", path, err, msg)
		}
		return "", fmt.Errorf("ffmpeg flac md5 failed for %q: %w", path, err)
	}
	md5Hex, err := parseMD5HashOutput(stdout.String())
	if err != nil {
		return "", fmt.Errorf("ffmpeg flac md5 for %q: %w", path, err)
	}
	return md5Hex, nil
}

// CheckFLAC runs "flac -t --silent {file}" when the flac binary is installed.
// Missing flac returns ErrFLACUnavailable so read-only callers can skip it.
func CheckFLAC(ctx context.Context, path string) error {
	flacBin, err := exec.LookPath("flac")
	if err != nil {
		return ErrFLACUnavailable
	}
	cmd := exec.CommandContext(ctx, flacBin, "-t", "--silent", safeArg(path))
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Run(); err != nil {
		msg := truncateRunes(strings.ToValidUTF8(strings.TrimSpace(stderr.buf.String()), "\uFFFD"), 300)
		if msg != "" {
			return fmt.Errorf("flac -t failed for %q: %w: %s", path, err, msg)
		}
		return fmt.Errorf("flac -t failed for %q: %w", path, err)
	}
	return nil
}

// Preflight collects installed external tool versions (reporting "missing"
// when an optional tool is absent) for doctor/v1 reports and request hashing.
func Preflight(ctx context.Context, ffprobeBin, ffmpegBin string) map[string]string {
	versions := map[string]string{
		"rawmeta":        "builtin/v1",
		"ffprobe":        probeBinaryVersion(ctx, ffprobeBin, "-version"),
		"ffmpeg":         probeBinaryVersion(ctx, ffmpegBin, "-version"),
		"metaflac":       probeBinaryVersion(ctx, "metaflac", "--version"),
		"flac":           probeBinaryVersion(ctx, "flac", "--version"),
		"atomic_parsley": probeBinaryVersion(ctx, "AtomicParsley", "--version"),
	}
	return versions
}

func probeBinaryVersion(ctx context.Context, bin, flag string) string {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		return "missing"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return "missing"
	}
	cmd := exec.CommandContext(ctx, resolved, flag)
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.CombinedOutput()
	if err != nil && len(bytes.TrimSpace(out)) == 0 {
		return "unknown"
	}
	return parseVersionOutput(string(out))
}

func looksLikeVersionToken(tok string) bool {
	if len(tok) == 0 {
		return false
	}
	if tok[0] >= '0' && tok[0] <= '9' {
		return true
	}
	return len(tok) >= 2 && (tok[0] == 'v' || tok[0] == 'V') && tok[1] >= '0' && tok[1] <= '9'
}

func parseVersionOutput(out string) string {
	line := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	if line == "" {
		return "unknown"
	}
	fields := strings.Fields(line)
	for i := 0; i < len(fields)-1; i++ {
		if strings.EqualFold(strings.TrimSuffix(fields[i], ":"), "version") && looksLikeVersionToken(fields[i+1]) {
			return fields[i+1]
		}
	}
	if len(fields) >= 2 && len(fields[1]) >= 2 && (fields[1][0] == 'v' || fields[1][0] == 'V') && fields[1][1] >= '0' && fields[1][1] <= '9' {
		return fields[1]
	}
	return strings.Join(fields, " ")
}

func parsePCMHashOutput(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "SHA256=") {
			h := strings.ToLower(strings.TrimPrefix(line, "SHA256="))
			if len(h) == 64 {
				return h, nil
			}
		}
	}
	return "", fmt.Errorf("unexpected hash output %q", strings.TrimSpace(out))
}

func parseMD5HashOutput(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "MD5=") {
			h := strings.ToLower(strings.TrimPrefix(line, "MD5="))
			if len(h) == 32 {
				return h, nil
			}
		}
	}
	return "", fmt.Errorf("unexpected md5 output %q", strings.TrimSpace(out))
}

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

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}
