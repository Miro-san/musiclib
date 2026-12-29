package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// EnvTranslateBaseURL optionally overrides the OpenAI-compatible base URL.
	EnvTranslateBaseURL = "MUSICLIB_TRANSLATE_BASE_URL"
	// EnvTranslateAPIKey provides the bearer token (never stored in cache or logs).
	EnvTranslateAPIKey = "MUSICLIB_TRANSLATE_API_KEY"
	// EnvTranslateModel selects the chat completion model.
	EnvTranslateModel = "MUSICLIB_TRANSLATE_MODEL"

	defaultTranslateBaseURL = "https://api.openai.com/v1"
	defaultTranslateTimeout = 60 * time.Second
)

// ErrTranslateConfigInvalid indicates missing/invalid translation configuration
// (e.g. missing API key when online or missing model name).
var ErrTranslateConfigInvalid = errors.New("lookup: invalid translation configuration")

// TranslateOptions configures the OpenAI-compatible lyric translation client.
type TranslateOptions struct {
	BaseURL    string
	APIKey     string
	Model      string
	CacheDir   string
	CacheTTL   time.Duration
	HTTPClient *http.Client
	Offline    bool
	MaxRetries int
	RetryBase  time.Duration
	Now        func() time.Time
}

// TranslateRequest asks the adapter to translate pure lyric lines (no LRC timestamps).
type TranslateRequest struct {
	TargetLang string
	SourceLang string
	SourceHash string
	Lines      []string
}

// TranslateResult returns translated lyric lines strictly matching input line count.
type TranslateResult struct {
	Lines     []string `json:"lines"`
	Model     string   `json:"model"`
	FromCache bool     `json:"from_cache"`
}

// TranslateClient calls an OpenAI-compatible /chat/completions endpoint using
// standard library net/http with standalone file caching.
type TranslateClient struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
	cache      *fileCache
	offline    bool
	maxRetries int
	retryBase  time.Duration
	now        func() time.Time
}

// NewTranslateClient validates configuration and builds a translation client.
// When Offline is false, both APIKey and Model must be non-empty.
func NewTranslateClient(opts TranslateOptions) (*TranslateClient, error) {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = defaultTranslateBaseURL
	}
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("%w: invalid base URL", ErrTranslateConfigInvalid)
	}

	model := strings.TrimSpace(opts.Model)
	apiKey := strings.TrimSpace(opts.APIKey)
	if model == "" {
		return nil, fmt.Errorf("%w: %s is required", ErrTranslateConfigInvalid, EnvTranslateModel)
	}
	if !opts.Offline && apiKey == "" {
		return nil, fmt.Errorf("%w: %s is required (or pass --offline to use cached translations only)", ErrTranslateConfigInvalid, EnvTranslateAPIKey)
	}

	dir := strings.TrimSpace(opts.CacheDir)
	if dir == "" {
		dir, err = defaultCacheDir()
		if err != nil {
			return nil, err
		}
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	retryBase := opts.RetryBase
	if retryBase == 0 {
		retryBase = defaultRetryBase
	}
	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	hc := http.Client{Timeout: defaultTranslateTimeout}
	if opts.HTTPClient != nil {
		hc = *opts.HTTPClient
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &TranslateClient{
		baseURL:    base,
		apiKey:     apiKey,
		model:      model,
		httpClient: &hc,
		cache:      &fileCache{dir: dir, ttl: opts.CacheTTL, now: now},
		offline:    opts.Offline,
		maxRetries: maxRetries,
		retryBase:  max(retryBase, 0),
		now:        now,
	}, nil
}

// Model returns the configured model identifier.
func (c *TranslateClient) Model() string { return c.model }

type chatCompletionRequest struct {
	Model          string        `json:"model"`
	Temperature    float64       `json:"temperature"`
	ResponseFormat *responseFmt  `json:"response_format,omitempty"`
	Messages       []chatMessage `json:"messages"`
}

type responseFmt struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type translateLinesPayload struct {
	Lines []string `json:"lines"`
}

// TranslateLines translates req.Lines into req.TargetLang and strictly enforces
// len(result.Lines) == len(req.Lines). Mismatched line counts fail closed and
// are never cached.
func (c *TranslateClient) TranslateLines(ctx context.Context, req TranslateRequest) (TranslateResult, error) {
	if err := ctx.Err(); err != nil {
		return TranslateResult{}, fmt.Errorf("%w: %w", ErrOfflineOrUnavailable, err)
	}
	targetLang := strings.TrimSpace(req.TargetLang)
	sourceHash := strings.TrimSpace(req.SourceHash)
	if targetLang == "" || sourceHash == "" || len(req.Lines) == 0 {
		return TranslateResult{}, fmt.Errorf("lookup: target_lang, source_hash, and non-empty lines are required")
	}

	cacheKey := targetLang + "\x00" + c.model + "\x00" + sourceHash
	if e, ok := c.cache.get(ProviderOpenAICompat, cacheKey); ok {
		var cached translateLinesPayload
		if err := json.Unmarshal(e.RawBody, &cached); err != nil || len(cached.Lines) != len(req.Lines) {
			return TranslateResult{}, fmt.Errorf("%w: invalid cached translation payload", ErrOfflineOrUnavailable)
		}
		return TranslateResult{Lines: cached.Lines, Model: c.model, FromCache: true}, nil
	}
	if c.offline {
		return TranslateResult{}, ErrOfflineOrUnavailable
	}

	userPayload, err := json.Marshal(struct {
		TargetLang string   `json:"target_lang"`
		SourceLang string   `json:"source_lang,omitempty"`
		Lines      []string `json:"lines"`
	}{
		TargetLang: targetLang,
		SourceLang: strings.TrimSpace(req.SourceLang),
		Lines:      req.Lines,
	})
	if err != nil {
		return TranslateResult{}, err
	}

	bodyBytes, err := json.Marshal(chatCompletionRequest{
		Model:          c.model,
		Temperature:    0.1,
		ResponseFormat: &responseFmt{Type: "json_object"},
		Messages: []chatMessage{
			{
				Role: "system",
				Content: "You are a song lyric translator. Translate each element of the JSON array \"lines\" into the requested \"target_lang\". " +
					"Return ONLY a JSON object of the form {\"lines\": [\"...\"]} with the exact same number of elements and exact same order. " +
					"Do not merge lines, split lines, add commentary, or add timestamps.",
			},
			{
				Role:    "user",
				Content: string(userPayload),
			},
		},
	})
	if err != nil {
		return TranslateResult{}, err
	}

	raw, err := c.postChatCompletions(ctx, bodyBytes)
	if err != nil {
		return TranslateResult{}, fmt.Errorf("%w: translate: %w", ErrOfflineOrUnavailable, err)
	}

	lines, err := parseTranslationResponse(raw, len(req.Lines))
	if err != nil {
		return TranslateResult{}, err
	}

	canonical, err := json.Marshal(translateLinesPayload{Lines: lines})
	if err == nil {
		_, _ = c.cache.put(ProviderOpenAICompat, cacheKey, canonical, c.now().UTC())
	}
	return TranslateResult{Lines: lines, Model: c.model, FromCache: false}, nil
}

func (c *TranslateClient) postChatCompletions(ctx context.Context, body []byte) ([]byte, error) {
	endpoint := c.baseURL + "/chat/completions"
	delay := c.retryBase
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", lookupUserAgent)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		if c.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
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

func parseTranslationResponse(raw []byte, wantLen int) ([]string, error) {
	var resp chatCompletionResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("lookup: invalid translation JSON response: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("lookup: translation response returned no choices")
	}
	content := stripJSONCodeFence(strings.TrimSpace(resp.Choices[0].Message.Content))
	var payload translateLinesPayload
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		return nil, fmt.Errorf("lookup: invalid translation lines JSON: %w", err)
	}
	if len(payload.Lines) != wantLen {
		return nil, fmt.Errorf("lookup: translation line count mismatch (got %d, want %d)", len(payload.Lines), wantLen)
	}
	return payload.Lines, nil
}

func stripJSONCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[idx+1:]
	}
	if strings.HasSuffix(s, "```") {
		s = strings.TrimSuffix(s, "```")
	}
	return strings.TrimSpace(s)
}
