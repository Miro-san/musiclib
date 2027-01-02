package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const (
	defaultServerLogMaxBytes    int64 = 10 << 20 // 10 MiB per file
	defaultServerLogMaxBackups        = 5
	defaultSlowRequestThreshold       = 300 * time.Millisecond
)

// RotatingFileWriter writes bytes to a log file and rotates by size using only
// the Go standard library. When rotating, file.log becomes file.log.1, older
// files shift up, and backups beyond maxBackups are deleted.
type RotatingFileWriter struct {
	path       string
	maxBytes   int64
	maxBackups int

	mu   sync.Mutex
	file *os.File
	size int64
}

// NewRotatingFileWriter ensures the parent directory exists, opens path for
// appending, and verifies it is a writable regular file (fail-fast).
func NewRotatingFileWriter(path string, maxBytes int64, maxBackups int) (*RotatingFileWriter, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, errors.New("log file path is empty")
	}
	if strings.ContainsRune(p, 0) {
		return nil, errors.New("log file path contains NUL byte")
	}
	if maxBytes <= 0 {
		maxBytes = defaultServerLogMaxBytes
	}
	if maxBackups <= 0 {
		maxBackups = defaultServerLogMaxBackups
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log directory %q: %w", dir, err)
	}
	if info, err := os.Stat(p); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("log path %q exists and is not a regular file", p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file %q: %w", p, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat log file %q: %w", p, err)
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("log path %q is not a regular file", p)
	}
	return &RotatingFileWriter{
		path:       p,
		maxBytes:   maxBytes,
		maxBackups: maxBackups,
		file:       f,
		size:       info.Size(),
	}, nil
}

// Write appends p to the active log file, rotating first if writing p would
// exceed maxBytes (and the current file is non-empty).
func (w *RotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, errors.New("log writer is closed")
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingFileWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	// Remove the oldest retained backup if present.
	oldest := fmt.Sprintf("%s.%d", w.path, w.maxBackups)
	if err := os.Remove(oldest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove oldest log backup %q: %w", oldest, err)
	}
	// Shift .(i-1) -> .i
	for i := w.maxBackups; i >= 2; i-- {
		src := fmt.Sprintf("%s.%d", w.path, i-1)
		dst := fmt.Sprintf("%s.%d", w.path, i)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("rotate log backup %q -> %q: %w", src, dst, err)
		}
	}
	// Move active log -> .1
	first := w.path + ".1"
	if err := os.Rename(w.path, first); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("rotate active log %q -> %q: %w", w.path, first, err)
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("reopen rotated log file %q: %w", w.path, err)
	}
	w.file = f
	w.size = 0
	return nil
}

// Close closes the underlying log file.
func (w *RotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// ServerLogEntry is one JSON Lines record written to logs/server.log.
type ServerLogEntry struct {
	Time       string `json:"time"`
	Level      string `json:"level"` // warn | error
	Event      string `json:"event"` // http_error | slow_request | panic | post_intake_*
	Method     string `json:"method"`
	Path       string `json:"path"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	ErrorCode  string `json:"error_code,omitempty"`
	ReleaseID  string `json:"release_id,omitempty"`
	ArtistID   string `json:"artist_id,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Panic      string `json:"panic,omitempty"`
	Stack      string `json:"stack,omitempty"`
}

// LogBackgroundEvent writes a structured diagnostic entry for asynchronous
// background work (such as the post-intake enrichment worker). Safe on nil receiver.
func (l *ServerLogger) LogBackgroundEvent(level, event, releaseID, artistID, code, detail string, dur time.Duration) {
	if l == nil || l.out == nil {
		return
	}
	if dur < 0 {
		dur = 0
	}
	l.logEntry(ServerLogEntry{
		Level:      level,
		Event:      event,
		DurationMS: dur.Milliseconds(),
		ErrorCode:  code,
		ReleaseID:  releaseID,
		ArtistID:   artistID,
		Detail:     detail,
	})
}

// ServerLogger writes structured JSON Lines diagnostics for 4xx/5xx responses,
// slow requests (> slowThreshold), and recovered handler panics.
type ServerLogger struct {
	out           io.Writer
	slowThreshold time.Duration
	now           func() time.Time
	mu            sync.Mutex
}

// NewServerLogger constructs a ServerLogger. When out is nil, entries are
// discarded while panic recovery in Wrap remains active.
func NewServerLogger(out io.Writer, slowThreshold time.Duration) *ServerLogger {
	if slowThreshold <= 0 {
		slowThreshold = defaultSlowRequestThreshold
	}
	return &ServerLogger{
		out:           out,
		slowThreshold: slowThreshold,
		now:           time.Now,
	}
}

func (l *ServerLogger) logEntry(e ServerLogEntry) {
	if l == nil || l.out == nil {
		return
	}
	if e.Time == "" {
		nowFn := l.now
		if nowFn == nil {
			nowFn = time.Now
		}
		e.Time = nowFn().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	b = append(b, '\n')
	l.mu.Lock()
	_, _ = l.out.Write(b)
	l.mu.Unlock()
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status         int
	wroteHeader    bool
	errorCode      string
	clientCanceled bool
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCaptureWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func findStatusCaptureWriter(w http.ResponseWriter) *statusCaptureWriter {
	for w != nil {
		if cw, ok := w.(*statusCaptureWriter); ok {
			return cw
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
	return nil
}

func setResponseErrorCode(w http.ResponseWriter, code string) {
	if cw := findStatusCaptureWriter(w); cw != nil && code != "" {
		cw.errorCode = code
	}
}

func markResponseClientCanceled(w http.ResponseWriter) {
	if cw := findStatusCaptureWriter(w); cw != nil {
		cw.clientCanceled = true
	}
}

// Wrap installs panic recovery and structured diagnostic logging around next.
// Panic recovery is always active even when l is nil.
func (l *ServerLogger) Wrap(next http.Handler) http.Handler {
	threshold := defaultSlowRequestThreshold
	if l != nil && l.slowThreshold > 0 {
		threshold = l.slowThreshold
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if l != nil && l.now != nil {
			start = l.now()
		}
		cw := &statusCaptureWriter{ResponseWriter: w}
		defer func() {
			rec := recover()
			nowFn := time.Now
			if l != nil && l.now != nil {
				nowFn = l.now
			}
			dur := nowFn().Sub(start)
			if dur < 0 {
				dur = 0
			}
			if rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				stack := string(debug.Stack())
				if !cw.wroteHeader {
					setResponseErrorCode(cw, "PANIC")
					writeHTTPError(cw, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", "")
				}
				status := cw.status
				if status == 0 {
					status = http.StatusInternalServerError
				}
				l.logEntry(ServerLogEntry{
					Time:       nowFn().UTC().Format(time.RFC3339Nano),
					Level:      "error",
					Event:      "panic",
					Method:     r.Method,
					Path:       r.URL.Path,
					Status:     status,
					DurationMS: dur.Milliseconds(),
					ErrorCode:  "PANIC",
					Panic:      fmt.Sprint(rec),
					Stack:      stack,
				})
				return
			}
			if l == nil || l.out == nil {
				return
			}
			// Never log client-initiated cancellation as a server 500 error.
			if cw.clientCanceled || (errors.Is(r.Context().Err(), context.Canceled) && cw.status >= 500) {
				return
			}
			status := cw.status
			if status >= 400 {
				level := "warn"
				if status >= 500 {
					level = "error"
				}
				l.logEntry(ServerLogEntry{
					Time:       nowFn().UTC().Format(time.RFC3339Nano),
					Level:      level,
					Event:      "http_error",
					Method:     r.Method,
					Path:       r.URL.Path,
					Status:     status,
					DurationMS: dur.Milliseconds(),
					ErrorCode:  cw.errorCode,
				})
				return
			}
			if dur > threshold {
				l.logEntry(ServerLogEntry{
					Time:       nowFn().UTC().Format(time.RFC3339Nano),
					Level:      "warn",
					Event:      "slow_request",
					Method:     r.Method,
					Path:       r.URL.Path,
					Status:     status,
					DurationMS: dur.Milliseconds(),
				})
			}
		}()
		next.ServeHTTP(cw, r)
	})
}

// resolveServerLogFile returns the effective log file path ("" means disabled).
// Explicit --log-file overrides data-dir default; value "off" (case-insensitive)
// explicitly disables file logging.
func resolveServerLogFile(explicitLogFile string, layout DataDirLayout, hasDataDir bool) string {
	trimmed := strings.TrimSpace(explicitLogFile)
	if strings.EqualFold(trimmed, "off") {
		return ""
	}
	if trimmed != "" {
		return trimmed
	}
	if hasDataDir {
		return layout.ServerLog
	}
	return ""
}
