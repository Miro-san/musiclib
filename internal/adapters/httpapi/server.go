package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"example.com/musiclib/internal/app"
)

// Gallery is the narrow read-only service interface consumed by the HTTP
// adapter (implemented by *app.GalleryService). The adapter holds no database
// handle and contains no business rules.
type Gallery interface {
	Health(ctx context.Context) (app.GalleryHealth, error)
	ListCollection(ctx context.Context, p app.ListCollectionParams) (app.GalleryListResult, error)
	GetItem(ctx context.Context, id string) (app.GalleryItemDetail, error)
	Stats(ctx context.Context) (app.GalleryStats, error)
}

// Config configures the read-only Gallery HTTP server.
type Config struct {
	// ListenAddr must be a loopback address ("127.0.0.1:<port>", "[::1]:<port>"
	// or "localhost:<port>"). Non-loopback addresses are refused (fail closed).
	ListenAddr string
	// WebDir optionally points at a built SPA directory (web/dist). Empty means
	// API-only mode. The directory is served statically on non-API paths.
	WebDir string
	// Gallery is the read-only application service.
	Gallery Gallery
	// Logger receives request lines (method, path, status, duration); errors
	// never include filesystem paths in HTTP responses.
	Logger io.Writer
}

const (
	apiRequestTimeout = 5 * time.Second
	maxURILength      = 2048
)

// validLoopbackHost reports whether host is one of the accepted loopback host
// literals for --listen.
func validLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// validateListenAddr enforces the loopback-only listening boundary and returns
// the port string (used for Host header validation).
func validateListenAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("监听地址 %q 格式非法（应为 127.0.0.1:<端口>）: %w", addr, err)
	}
	if host == "" || !validLoopbackHost(host) {
		return "", fmt.Errorf("只允许监听回环地址（127.0.0.1 / ::1 / localhost），拒绝 %q", addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("监听端口 %q 非法", port)
	}
	return port, nil
}

type server struct {
	gallery  Gallery
	port     string
	webDir   string
	webClean string
	logger   io.Writer
}

// NewServer validates cfg and builds the read-only HTTP handler.
func NewServer(cfg Config) (http.Handler, error) {
	if cfg.Gallery == nil {
		return nil, errors.New("httpapi: gallery service is required")
	}
	port, err := validateListenAddr(cfg.ListenAddr)
	if err != nil {
		return nil, err
	}
	s := &server{gallery: cfg.Gallery, port: port, logger: cfg.Logger}
	if s.logger == nil {
		s.logger = io.Discard
	}
	if cfg.WebDir != "" {
		info, err := os.Stat(cfg.WebDir)
		if err != nil {
			return nil, fmt.Errorf("前端目录 %q 不可用: %w", cfg.WebDir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("前端目录 %q 不是目录", cfg.WebDir)
		}
		abs, err := filepath.Abs(cfg.WebDir)
		if err != nil {
			return nil, fmt.Errorf("解析前端目录 %q: %w", cfg.WebDir, err)
		}
		s.webDir = abs
		s.webClean = filepath.Clean(abs)
	}
	return s, nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w}
	defer func() {
		if rec := recover(); rec != nil {
			fmt.Fprintf(s.logger, "panic serving %s %s: %v\n", r.Method, r.URL.Path, rec)
			if sw.status == 0 {
				writeError(sw, http.StatusInternalServerError, "INTERNAL", "服务器内部错误")
			}
		}
		fmt.Fprintf(s.logger, "%s %s %d %s\n", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Microsecond))
	}()
	setSecurityHeaders(sw.Header())

	if len(r.URL.RequestURI()) > maxURILength {
		writeError(sw, http.StatusBadRequest, "INVALID_ARGUMENT", "请求地址过长")
		return
	}
	if !s.validHost(r.Host) {
		writeError(sw, http.StatusBadRequest, "INVALID_HOST", "Host 头不匹配本机回环地址")
		return
	}
	// Same-origin requests may carry Origin (e.g. module scripts are fetched
	// in CORS mode); anything other than this exact origin is rejected: no CORS.
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != "http://"+r.Host {
		writeError(sw, http.StatusBadRequest, "INVALID_ORIGIN", "不接受跨站 Origin 请求（仅同源访问）")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		sw.Header().Set("Allow", "GET, HEAD")
		writeError(sw, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只读 Gallery 仅支持 GET / HEAD")
		return
	}

	switch {
	case r.URL.Path == "/api/v1/health":
		s.handleAPI(sw, r, func(ctx context.Context) (any, error) { return s.gallery.Health(ctx) })
	case r.URL.Path == "/api/v1/stats":
		s.handleAPI(sw, r, func(ctx context.Context) (any, error) { return s.gallery.Stats(ctx) })
	case r.URL.Path == "/api/v1/collection":
		s.handleList(sw, r)
	case strings.HasPrefix(r.URL.Path, "/api/v1/collection/"):
		s.handleDetail(sw, r)
	case r.URL.Path == "/api/v1" || strings.HasPrefix(r.URL.Path, "/api/"):
		writeError(sw, http.StatusNotFound, "NOT_FOUND", "接口不存在")
	default:
		s.handleStatic(sw, r)
	}
}

func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cache-Control", "no-store")
}

// validHost requires the Host header to be a loopback host literal with this
// server's exact port (defends against DNS rebinding).
func (s *server) validHost(hostHeader string) bool {
	host, port, err := net.SplitHostPort(hostHeader)
	if err != nil || port != s.port {
		return false
	}
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return true
	default:
		return false
	}
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	var body errorBody
	body.Error.Code = code
	body.Error.Message = message
	writeJSON(w, status, body)
}

// writeServiceError maps app sentinel errors to HTTP status codes without
// leaking internal details on 500.
func (s *server) writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrGalleryInvalidArgument):
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
	case errors.Is(err, app.ErrGalleryNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	default:
		fmt.Fprintf(s.logger, "gallery request error: %v\n", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "服务器内部错误")
	}
}

func (s *server) handleAPI(w http.ResponseWriter, r *http.Request, fn func(context.Context) (any, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), apiRequestTimeout)
	defer cancel()
	v, err := fn(ctx)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params := app.ListCollectionParams{Kind: q.Get("kind"), Page: 1, PageSize: app.GalleryDefaultPageSize}
	if raw := q.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "page 必须为正整数")
			return
		}
		params.Page = n
	}
	if raw := q.Get("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "page_size 必须为正整数")
			return
		}
		params.PageSize = n
	}
	s.handleAPI(w, r, func(ctx context.Context) (any, error) {
		return s.gallery.ListCollection(ctx, params)
	})
}

func (s *server) handleDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/collection/")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "接口不存在")
		return
	}
	s.handleAPI(w, r, func(ctx context.Context) (any, error) {
		return s.gallery.GetItem(ctx, id)
	})
}

// handleStatic serves the optional built SPA directory with an index.html
// fallback for client-side routes; without WebDir it returns a short hint.
func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.webDir == "" {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("MusicLib Gallery API 运行中。前端尚未托管：构建 web/ 后用 --web-dir web/dist 启动。\n"))
			return
		}
		writeError(w, http.StatusNotFound, "NOT_FOUND", "页面不存在")
		return
	}
	cleaned := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" {
		rel = "index.html"
	}
	if s.serveStaticFile(w, r, rel) {
		return
	}
	if path.Ext(rel) != "" {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		return
	}
	if !s.serveStaticFile(w, r, "index.html") {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "前端尚未构建（缺少 index.html）")
	}
}

func (s *server) serveStaticFile(w http.ResponseWriter, r *http.Request, rel string) bool {
	full := filepath.Join(s.webClean, filepath.FromSlash(rel))
	clean := filepath.Clean(full)
	if clean != s.webClean && !strings.HasPrefix(clean, s.webClean+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(clean)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(clean)
	if err != nil {
		return false
	}
	defer f.Close()
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}
