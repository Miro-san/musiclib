package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Evidence is one unchanged response, not a confirmation or an instruction to write.
type Evidence struct {
	Provider      string          `json:"provider"`
	URL           string          `json:"url"`
	FetchedAt     time.Time       `json:"fetched_at"`
	PayloadSHA256 string          `json:"payload_sha256"`
	FromCache     bool            `json:"from_cache"`
	RawJSON       json.RawMessage `json:"raw_json"`
}

type sourceClient struct {
	provider, baseURL, token string
	httpClient               *http.Client
	cache                    *fileCache
	limiter                  *rateLimiter
	interval, retryBase      time.Duration
	maxRetries               int
	now                      func() time.Time
	offline                  bool
}

func newSource(o Options, provider, base string, limiter *rateLimiter) (*sourceClient, error) {
	if custom := strings.TrimSpace(o.BaseURL); custom != "" {
		base = strings.TrimRight(custom, "/")
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("lookup: invalid base URL")
	}
	dir := strings.TrimSpace(o.CacheDir)
	if dir == "" {
		dir, err = defaultCacheDir()
		if err != nil {
			return nil, err
		}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.RetryBase == 0 {
		o.RetryBase = defaultRetryBase
	}
	if o.MaxRetries <= 0 {
		o.MaxRetries = defaultMaxRetries
	}
	hc := http.Client{Timeout: defaultHTTPTimeout}
	if o.HTTPClient != nil {
		hc = *o.HTTPClient
	}
	// Redirects would bypass pacing and might forward credentials.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &sourceClient{
		provider: provider, baseURL: base, httpClient: &hc,
		cache:   &fileCache{dir: dir, ttl: o.CacheTTL, now: o.Now},
		limiter: limiter, interval: o.MinInterval,
		retryBase: max(o.RetryBase, 0), maxRetries: o.MaxRetries,
		now: o.Now, offline: o.Offline,
	}, nil
}

// Parse before caching. No error bodies, malformed pages or credentials in evidence.
func (c *sourceClient) fetch(ctx context.Context, endpoint string, decode func([]byte) error) (Evidence, error) {
	if err := ctx.Err(); err != nil {
		return Evidence{}, fmt.Errorf("%w: %w", ErrOfflineOrUnavailable, err)
	}
	ev := Evidence{Provider: c.provider, URL: endpoint}
	if e, ok := c.cache.get(c.provider, endpoint); ok {
		if err := decode(e.RawBody); err != nil {
			return Evidence{}, fmt.Errorf("%w: invalid cached response: %w", ErrOfflineOrUnavailable, err)
		}
		ev.RawJSON, ev.FetchedAt, ev.PayloadSHA256, ev.FromCache = e.RawBody, e.FetchedAt, e.PayloadSHA256, true
		return ev, nil
	}
	if c.offline {
		return Evidence{}, ErrOfflineOrUnavailable
	}
	raw, err := c.request(ctx, endpoint)
	if err != nil {
		return Evidence{}, fmt.Errorf("%w: %s: %w", ErrOfflineOrUnavailable, c.provider, err)
	}
	if err := decode(raw); err != nil {
		return Evidence{}, fmt.Errorf("%w: invalid %s response: %w", ErrOfflineOrUnavailable, c.provider, err)
	}
	ev.RawJSON, ev.FetchedAt = raw, c.now().UTC()
	ev.PayloadSHA256, _ = c.cache.put(c.provider, endpoint, raw, ev.FetchedAt)
	return ev, nil
}

func (c *sourceClient) request(ctx context.Context, endpoint string) ([]byte, error) {
	delay := c.retryBase
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", lookupUserAgent)
		req.Header.Set("Accept", "application/json")
		if c.token != "" {
			req.Header.Set("Authorization", "Discogs token="+c.token)
		}
		if err := c.limiter.waitInterval(ctx, c.interval); err != nil {
			return nil, err
		}
		resp, err := c.httpClient.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				var data []byte
				data, err = io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
				resp.Body.Close()
				if len(data) > maxResponseBytes {
					return nil, fmt.Errorf("response exceeded %d bytes", maxResponseBytes)
				}
				if err == nil {
					return data, nil
				}
			} else {
				resp.Body.Close()
				err = fmt.Errorf("HTTP %d", resp.StatusCode)
				if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
					return nil, err
				}
				if resp.StatusCode == http.StatusTooManyRequests ||
					resp.StatusCode == http.StatusServiceUnavailable ||
					resp.Header.Get("Retry-After") != "" {
					c.limiter.coolDown(max(delay, retryAfter(resp.Header.Get("Retry-After"), c.now())))
				}
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt >= c.maxRetries {
			return nil, err
		}
		if err := sleepWithContext(ctx, delay); err != nil {
			return nil, err
		}
		delay = 2 * min(delay, 30*time.Second)
	}
}

func retryAfter(s string, now time.Time) time.Duration {
	if secs, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32); err == nil {
		return time.Duration(secs) * time.Second
	}
	if until, err := http.ParseTime(s); err == nil {
		return until.Sub(now)
	}
	return 0
}
