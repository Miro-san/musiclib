package lookup

import (
	"context"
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
	// DefaultCoverFetchTimeout is the per-request HTTP timeout for cover downloads.
	DefaultCoverFetchTimeout = 15 * time.Second
	// MaxCoverFetchBytes is the hard upper bound (20 MiB) for downloaded cover bytes.
	MaxCoverFetchBytes = 20 << 20
	maxCoverRedirects  = 5
)

var (
	// ErrCoverURLRejected is returned when a cover URL or redirect target fails
	// the HTTPS / domain allowlist / private-IP SSRF guardrails.
	ErrCoverURLRejected = errors.New("lookup: cover URL rejected by SSRF allowlist")
	// ErrCoverTooLarge is returned when a cover response exceeds the byte limit.
	ErrCoverTooLarge = errors.New("lookup: cover image exceeds size limit")
)

var cgnatPrefix = func() *net.IPNet {
	_, n, err := net.ParseCIDR("100.64.0.0/10")
	if err != nil {
		panic(err)
	}
	return n
}()

// IsAllowedCoverHost reports whether host is on the strict cover download allowlist:
//   - Apple / iTunes: *.mzstatic.com
//   - Cover Art Archive / Internet Archive: coverartarchive.org, archive.org, *.archive.org
//   - Discogs: i.discogs.com
func IsAllowedCoverHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || strings.HasPrefix(h, ".") {
		return false
	}
	if h == "coverartarchive.org" || h == "archive.org" || h == "i.discogs.com" {
		return true
	}
	if strings.HasSuffix(h, ".mzstatic.com") && len(h) > len(".mzstatic.com") {
		return true
	}
	if strings.HasSuffix(h, ".archive.org") && len(h) > len(".archive.org") {
		return true
	}
	return false
}

// ValidateCoverURL enforces HTTPS, no userinfo, standard port (empty or 443),
// and membership in the strict cover host allowlist.
func ValidateCoverURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty URL", ErrCoverURLRejected)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: parse error: %v", ErrCoverURLRejected, err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("%w: scheme %q is not https", ErrCoverURLRejected, u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: userinfo in cover URL is forbidden", ErrCoverURLRejected)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrCoverURLRejected)
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("%w: non-443 port %q is forbidden", ErrCoverURLRejected, port)
	}
	if !IsAllowedCoverHost(host) {
		return nil, fmt.Errorf("%w: host %q is not allowlisted", ErrCoverURLRejected, host)
	}
	return u, nil
}

func isForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || !ip.IsGlobalUnicast() {
		return true
	}
	if cgnatPrefix.Contains(ip) {
		return true
	}
	return false
}

func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid address %q: %v", ErrCoverURLRejected, addr, err)
		}
		if ip := net.ParseIP(host); ip != nil {
			if isForbiddenIP(ip) {
				return nil, fmt.Errorf("%w: forbidden target IP %s", ErrCoverURLRejected, ip)
			}
			return dialer.DialContext(ctx, network, addr)
		}
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("lookup: resolve %q: %w", host, err)
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%w: no addresses resolved for %q", ErrCoverURLRejected, host)
		}
		// Reject the entire host if any resolved address is non-public.
		for _, a := range addrs {
			if isForbiddenIP(a.IP) {
				return nil, fmt.Errorf("%w: host %q resolved to forbidden IP %s", ErrCoverURLRejected, host, a.IP)
			}
		}
		var lastErr error
		for _, a := range addrs {
			target := net.JoinHostPort(a.IP.String(), port)
			conn, derr := dialer.DialContext(ctx, network, target)
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		return nil, lastErr
	}
}

// CoverFetchOptions configures a CoverFetcher.
type CoverFetchOptions struct {
	HTTPClient *http.Client
	Timeout    time.Duration
	MaxBytes   int64
	Offline    bool
}

// CoverFetchResult holds raw bytes fetched from an allowlisted cover source.
type CoverFetchResult struct {
	Data        []byte
	FinalURL    string
	ContentType string
	StatusCode  int
}

// CoverFetcher downloads raw cover image bytes safely using standard-library
// net/http with strict HTTPS, domain allowlist, redirect validation, and
// non-public IP blocking. Image decoding and dominant-color analysis live in
// the caller layer to respect adapter import boundaries.
type CoverFetcher struct {
	httpClient *http.Client
	maxBytes   int64
	offline    bool
}

// NewCoverFetcher builds a CoverFetcher with SSRF guardrails enforced on every
// request and redirect hop. When opts.HTTPClient is provided (for instance in
// unit tests with an in-process TLS server), its transport is reused while
// CheckRedirect and Timeout guardrails are still enforced.
func NewCoverFetcher(opts CoverFetchOptions) *CoverFetcher {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultCoverFetchTimeout
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxCoverFetchBytes
	}

	var hc http.Client
	if opts.HTTPClient != nil {
		hc = *opts.HTTPClient
		if hc.Timeout <= 0 {
			hc.Timeout = timeout
		}
	} else {
		dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
		hc = http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				DialContext:           safeDialContext(dialer),
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: timeout,
				MaxIdleConns:          10,
				IdleConnTimeout:       30 * time.Second,
			},
		}
	}

	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxCoverRedirects {
			return fmt.Errorf("%w: too many redirects (limit %d)", ErrCoverURLRejected, maxCoverRedirects)
		}
		if _, err := ValidateCoverURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	}

	return &CoverFetcher{
		httpClient: &hc,
		maxBytes:   maxBytes,
		offline:    opts.Offline,
	}
}

// Fetch downloads raw cover bytes from rawURL after validating SSRF guardrails.
// In offline mode it returns ErrOfflineOrUnavailable without issuing any request.
func (f *CoverFetcher) Fetch(ctx context.Context, rawURL string) (CoverFetchResult, error) {
	if f.offline {
		return CoverFetchResult{}, ErrOfflineOrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return CoverFetchResult{}, fmt.Errorf("%w: %w", ErrOfflineOrUnavailable, err)
	}
	u, err := ValidateCoverURL(rawURL)
	if err != nil {
		return CoverFetchResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return CoverFetchResult{}, fmt.Errorf("%w: build request: %v", ErrCoverURLRejected, err)
	}
	req.Header.Set("User-Agent", lookupUserAgent)
	req.Header.Set("Accept", "image/jpeg, image/png, image/*;q=0.8")

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return CoverFetchResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return CoverFetchResult{}, fmt.Errorf("lookup: cover HTTP %d from %s", resp.StatusCode, u.Host)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return CoverFetchResult{}, fmt.Errorf("lookup: read cover body: %w", err)
	}
	if int64(len(data)) > f.maxBytes {
		return CoverFetchResult{}, fmt.Errorf("%w: exceeded %d bytes", ErrCoverTooLarge, f.maxBytes)
	}
	if len(data) == 0 {
		return CoverFetchResult{}, fmt.Errorf("lookup: empty cover body from %s", u.Host)
	}

	finalURL := u.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return CoverFetchResult{
		Data:        data,
		FinalURL:    finalURL,
		ContentType: resp.Header.Get("Content-Type"),
		StatusCode:  resp.StatusCode,
	}, nil
}
