// Package intakequeue implements a read/ack HTTP client for the cloud
// pending-intake queue (CrateScout on EdgeOne). It uses only the Go standard
// library and never imports branches, storage, app, hygiene, or SQL packages.
package intakequeue

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// HeaderScoutToken carries the personal sync token on every queue request.
	HeaderScoutToken = "X-Scout-Token"
	// DefaultTimeout is the default HTTP timeout for queue requests.
	DefaultTimeout = 15 * time.Second
	// MaxResponseBytes is the hard response body limit (15 MiB).
	MaxResponseBytes int64 = 15 << 20
	// PendingPath is the GET endpoint returning pending intake items.
	PendingPath = "/api/v1/intake-queue/pending"
	// AckPath is the POST endpoint acknowledging committed/replayed keys.
	AckPath = "/api/v1/intake-queue/ack"

	maxRedirects   = 3
	queueUserAgent = "MusicLib/dev"
)

var (
	// ErrInvalidConfig indicates an invalid or missing queue URL or token.
	ErrInvalidConfig = errors.New("intakequeue: invalid config")
	// ErrUnauthorized indicates the cloud queue rejected X-Scout-Token (401/403).
	ErrUnauthorized = errors.New("intakequeue: unauthorized")
	// ErrUnavailable indicates a timeout, TLS failure, network error, or 5xx response.
	ErrUnavailable = errors.New("intakequeue: unavailable")
	// ErrResponseTooLarge indicates the queue response exceeded MaxResponseBytes.
	ErrResponseTooLarge = errors.New("intakequeue: response too large")
	// ErrInvalidResponse indicates an unexpected status code or malformed JSON body.
	ErrInvalidResponse = errors.New("intakequeue: invalid response")
)

// ClientOptions configures an intakequeue Client.
type ClientOptions struct {
	HTTPClient            *http.Client
	Timeout               time.Duration
	MaxBytes              int64
	AllowInsecureLoopback bool
}

// Client talks to the cloud intake queue over HTTPS (or loopback HTTP when
// AllowInsecureLoopback is explicitly enabled for local tests).
type Client struct {
	httpClient            *http.Client
	timeout               time.Duration
	maxBytes              int64
	allowInsecureLoopback bool
}

// PendingResponse holds the raw intake items returned by FetchPending so the
// caller can validate and process each item independently.
type PendingResponse struct {
	Items     []json.RawMessage `json:"items"`
	UpdatedAt string            `json:"updated_at,omitempty"`
}

// AckResult summarizes the cloud queue acknowledgement response.
type AckResult struct {
	Acked     int      `json:"acked"`
	AckedKeys []string `json:"acked_keys,omitempty"`
	Remaining *int     `json:"remaining,omitempty"`
}

// NewClient constructs a Client with safe timeout, size limit, and redirect
// rules (blocks cross-host redirects and HTTPS->HTTP downgrade). TLS
// certificate verification is never disabled.
func NewClient(opts ClientOptions) *Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxResponseBytes
	}

	var hc http.Client
	if opts.HTTPClient != nil {
		hc = *opts.HTTPClient
		if hc.Timeout <= 0 {
			hc.Timeout = timeout
		}
	} else {
		hc = http.Client{Timeout: timeout}
	}

	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: 云端队列重定向次数过多（超过 %d 次）", ErrInvalidResponse, maxRedirects)
		}
		orig := via[0].URL
		if !strings.EqualFold(req.URL.Host, orig.Host) {
			return fmt.Errorf("%w: 拒绝跨域名重定向到 %q，防止同步密钥泄露", ErrInvalidConfig, req.URL.Host)
		}
		if strings.EqualFold(orig.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("%w: 拒绝从 HTTPS 降级重定向到 %s", ErrInvalidConfig, req.URL.Scheme)
		}
		return nil
	}

	return &Client{
		httpClient:            &hc,
		timeout:               timeout,
		maxBytes:              maxBytes,
		allowInsecureLoopback: opts.AllowInsecureLoopback,
	}
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// ValidateBaseURL checks that rawURL is a valid HTTPS base URL (or loopback
// HTTP when allowInsecureLoopback is true). Query strings, fragments, and
// embedded userinfo are rejected.
func ValidateBaseURL(rawURL string, allowInsecureLoopback bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: 云端队列地址为空，请通过 --queue-url 或 MUSICLIB_INTAKE_QUEUE_URL 配置", ErrInvalidConfig)
	}
	if strings.ContainsRune(trimmed, 0) {
		return nil, fmt.Errorf("%w: 云端队列地址包含非法空字节", ErrInvalidConfig)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: 云端队列地址格式无效: %v", ErrInvalidConfig, err)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: 云端队列地址不允许包含用户名或密码", ErrInvalidConfig)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%w: 云端队列地址不应包含查询参数或片段（请填站点根地址）", ErrInvalidConfig)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: 云端队列地址缺少主机名", ErrInvalidConfig)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
	case "http":
		if !allowInsecureLoopback || !isLoopbackHost(host) {
			return nil, fmt.Errorf("%w: 云端队列地址必须使用 https://（当前为 %s://%s）", ErrInvalidConfig, scheme, host)
		}
	default:
		return nil, fmt.Errorf("%w: 云端队列地址仅支持 https:// 协议（当前为 %q）", ErrInvalidConfig, u.Scheme)
	}
	u.Scheme = scheme
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}

// ValidateToken validates the personal sync token without ever echoing it.
func ValidateToken(token string) (string, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return "", fmt.Errorf("%w: 云端队列同步密钥为空，请通过 --queue-token 或 MUSICLIB_INTAKE_QUEUE_TOKEN 配置", ErrInvalidConfig)
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", fmt.Errorf("%w: 云端队列同步密钥包含非法换行或空字节", ErrInvalidConfig)
	}
	return trimmed, nil
}

// FetchPending fetches pending intake items using strict HTTPS defaults.
func FetchPending(ctx context.Context, baseURL, token string) (PendingResponse, error) {
	return NewClient(ClientOptions{}).FetchPending(ctx, baseURL, token)
}

// Ack acknowledges committed/replayed idempotency keys using strict HTTPS defaults.
func Ack(ctx context.Context, baseURL, token string, keys []string) (AckResult, error) {
	return NewClient(ClientOptions{}).Ack(ctx, baseURL, token, keys)
}

func (c *Client) endpointURL(baseURL, suffix string) (string, error) {
	u, err := ValidateBaseURL(baseURL, c.allowInsecureLoopback)
	if err != nil {
		return "", err
	}
	out := *u
	out.Path = u.Path + suffix
	return out.String(), nil
}

func (c *Client) doRequest(ctx context.Context, method, fullURL, token string, body io.Reader, contentType string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: 请求云端队列超时（>%s），请检查网络连接后重试", ErrUnavailable, c.timeout)
		}
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, fmt.Errorf("%w: 构造云端队列请求失败: %v", ErrInvalidConfig, err)
	}
	req.Header.Set(HeaderScoutToken, token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", queueUserAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.classifyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	data, rerr := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if rerr != nil {
		if errors.Is(rerr, context.Canceled) {
			return nil, rerr
		}
		if errors.Is(rerr, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: 读取云端队列响应超时（>%s），请稍后重试", ErrUnavailable, c.timeout)
		}
		return nil, fmt.Errorf("%w: 读取云端队列响应失败: %v", ErrUnavailable, rerr)
	}
	if int64(len(data)) > c.maxBytes {
		return nil, fmt.Errorf("%w: 云端队列响应体超过上限（%d 字节）", ErrResponseTooLarge, c.maxBytes)
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return data, nil
	}
	return nil, classifyHTTPStatus(resp.StatusCode)
}

func (c *Client) classifyTransportError(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, ErrInvalidConfig) || errors.Is(err, ErrInvalidResponse) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: 连接云端队列超时（>%s），请检查网络或确认 EdgeOne 服务可用", ErrUnavailable, c.timeout)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%w: 连接云端队列超时（>%s），请检查网络或确认 EdgeOne 服务可用", ErrUnavailable, c.timeout)
	}
	var unknownAuth x509.UnknownAuthorityError
	var certInvalid x509.CertificateInvalidError
	var hostErr x509.HostnameError
	if errors.As(err, &unknownAuth) || errors.As(err, &certInvalid) || errors.As(err, &hostErr) {
		return fmt.Errorf("%w: HTTPS 证书校验失败，请检查系统根证书或队列域名配置: %v", ErrUnavailable, err)
	}
	return fmt.Errorf("%w: 无法连接云端队列: %v", ErrUnavailable, err)
}

func classifyHTTPStatus(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: 云端队列鉴权失败（HTTP %d），请检查 --queue-token / MUSICLIB_INTAKE_QUEUE_TOKEN 是否与 CrateScout 一致", ErrUnauthorized, status)
	case http.StatusNotFound:
		return fmt.Errorf("%w: 云端队列接口不存在（HTTP %d），请确认 --queue-url 指向 CrateScout 站点根地址", ErrInvalidResponse, status)
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return fmt.Errorf("%w: 云端队列服务暂不可用（HTTP %d），请稍后重试或检查云端 Blob/环境变量配置", ErrUnavailable, status)
	default:
		if status >= 500 {
			return fmt.Errorf("%w: 云端队列服务返回错误（HTTP %d），请稍后重试", ErrUnavailable, status)
		}
		return fmt.Errorf("%w: 云端队列返回异常状态码（HTTP %d）", ErrInvalidResponse, status)
	}
}

// FetchPending retrieves pending items from GET <baseURL>/api/v1/intake-queue/pending.
func (c *Client) FetchPending(ctx context.Context, baseURL, token string) (PendingResponse, error) {
	tok, err := ValidateToken(token)
	if err != nil {
		return PendingResponse{}, err
	}
	fullURL, err := c.endpointURL(baseURL, PendingPath)
	if err != nil {
		return PendingResponse{}, err
	}
	raw, err := c.doRequest(ctx, http.MethodGet, fullURL, tok, nil, "")
	if err != nil {
		return PendingResponse{}, err
	}
	return decodePendingResponse(raw)
}

func decodePendingResponse(raw []byte) (PendingResponse, error) {
	trimmed := bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 {
		return PendingResponse{Items: []json.RawMessage{}}, nil
	}
	switch trimmed[0] {
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return PendingResponse{}, fmt.Errorf("%w: 解析云端队列数组失败: %v", ErrInvalidResponse, err)
		}
		if items == nil {
			items = []json.RawMessage{}
		}
		return PendingResponse{Items: items}, nil
	case '{':
		var env struct {
			Items     []json.RawMessage `json:"items"`
			UpdatedAt string            `json:"updated_at"`
		}
		if err := json.Unmarshal(trimmed, &env); err != nil {
			return PendingResponse{}, fmt.Errorf("%w: 解析云端队列响应失败: %v", ErrInvalidResponse, err)
		}
		items := env.Items
		if items == nil {
			items = []json.RawMessage{}
		}
		return PendingResponse{
			Items:     items,
			UpdatedAt: strings.TrimSpace(env.UpdatedAt),
		}, nil
	default:
		return PendingResponse{}, fmt.Errorf("%w: 云端队列返回非 JSON 内容，请确认 --queue-url 指向正确的队列服务", ErrInvalidResponse)
	}
}

// Ack acknowledges committed or replayed idempotency keys via
// POST <baseURL>/api/v1/intake-queue/ack. Duplicate and empty keys are ignored.
// If no non-empty keys remain, Ack returns immediately without any HTTP call.
func (c *Client) Ack(ctx context.Context, baseURL, token string, keys []string) (AckResult, error) {
	cleanKeys := normalizeAckKeys(keys)
	if len(cleanKeys) == 0 {
		return AckResult{Acked: 0, AckedKeys: []string{}}, nil
	}
	tok, err := ValidateToken(token)
	if err != nil {
		return AckResult{}, err
	}
	fullURL, err := c.endpointURL(baseURL, AckPath)
	if err != nil {
		return AckResult{}, err
	}
	payload := struct {
		IdempotencyKeys []string `json:"idempotency_keys"`
		Keys            []string `json:"keys"`
	}{
		IdempotencyKeys: cleanKeys,
		Keys:            cleanKeys,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return AckResult{}, fmt.Errorf("%w: 序列化 ack 请求失败: %v", ErrInvalidConfig, err)
	}
	raw, err := c.doRequest(ctx, http.MethodPost, fullURL, tok, bytes.NewReader(body), "application/json")
	if err != nil {
		return AckResult{}, err
	}
	return decodeAckResult(raw, len(cleanKeys)), nil
}

func normalizeAckKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func decodeAckResult(raw []byte, fallbackCount int) AckResult {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return AckResult{Acked: fallbackCount}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return AckResult{Acked: fallbackCount}
	}

	var res AckResult
	hasAckedCount := false

	if v, ok := obj["acked"]; ok && len(bytes.TrimSpace(v)) > 0 && !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		vt := bytes.TrimSpace(v)
		switch vt[0] {
		case '[':
			var arr []string
			if err := json.Unmarshal(vt, &arr); err == nil {
				res.AckedKeys = arr
				res.Acked = len(arr)
				hasAckedCount = true
			}
		default:
			var n int
			if err := json.Unmarshal(vt, &n); err == nil {
				res.Acked = n
				hasAckedCount = true
			}
		}
	}
	if !hasAckedCount {
		for _, field := range []string{"acked_count", "removed"} {
			if v, ok := obj[field]; ok {
				var n int
				if err := json.Unmarshal(bytes.TrimSpace(v), &n); err == nil {
					res.Acked = n
					hasAckedCount = true
					break
				}
			}
		}
	}
	if len(res.AckedKeys) == 0 {
		if v, ok := obj["acked_keys"]; ok {
			var arr []string
			if err := json.Unmarshal(bytes.TrimSpace(v), &arr); err == nil {
				res.AckedKeys = arr
				if !hasAckedCount {
					res.Acked = len(arr)
					hasAckedCount = true
				}
			}
		}
	}
	if v, ok := obj["remaining"]; ok {
		var n int
		if err := json.Unmarshal(bytes.TrimSpace(v), &n); err == nil {
			res.Remaining = &n
		}
	}
	if !hasAckedCount {
		res.Acked = fallbackCount
	}
	return res
}
