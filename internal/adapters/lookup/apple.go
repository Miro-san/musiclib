package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAppleBaseURL = "https://itunes.apple.com"
	defaultHTTPTimeout  = 8 * time.Second
	maxResponseBytes    = 4 << 20 // 4 MiB
)

var defaultCountries = []string{"cn", "tw", "us"}

// DefaultCoverStorefronts defines the ordered iTunes storefront fallback chain
// used when calibrating missing or low-priority album covers.
var DefaultCoverStorefronts = []string{"us", "de", "jp", "gb"}

// Options configures a lookup client. Zero values select safe production defaults.
type Options struct {
	BaseURL     string
	CacheDir    string
	CacheTTL    time.Duration
	HTTPClient  *http.Client
	MinInterval time.Duration // Apple default 4s (<0 disables). Other providers enforce a minimum.
	Offline     bool          // Only serve fresh cache entries.
	RetryBase   time.Duration // default 1s; set < 0 to disable in tests
	MaxRetries  int           // default 2
	Now         func() time.Time
}

// AppleClient queries the public Apple Music / iTunes Search & Lookup API
// read-only with rate limiting and standalone local JSON caching.
type AppleClient struct {
	offline    bool
	baseURL    string
	httpClient *http.Client
	cache      *fileCache
	limiter    *rateLimiter
	retryBase  time.Duration
	maxRetries int
	now        func() time.Time
}

// NewAppleClient builds an AppleClient. If opts.CacheDir is empty, the
// standalone user cache directory ($MUSICLIB_LOOKUP_CACHE_DIR or
// os.UserCacheDir()/musiclib/lookup) is used.
func NewAppleClient(opts Options) (*AppleClient, error) {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultAppleBaseURL
	}
	cacheDir := strings.TrimSpace(opts.CacheDir)
	if cacheDir == "" {
		d, err := defaultCacheDir()
		if err != nil {
			return nil, err
		}
		cacheDir = d
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultHTTPTimeout}
	}
	minInterval := opts.MinInterval
	if minInterval == 0 {
		minInterval = defaultMinInterval
	} else if minInterval < 0 {
		minInterval = 0
	}
	retryBase := opts.RetryBase
	if retryBase == 0 {
		retryBase = defaultRetryBase
	} else if retryBase < 0 {
		retryBase = 0
	}
	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &AppleClient{
		offline:    opts.Offline,
		baseURL:    base,
		httpClient: hc,
		cache:      &fileCache{dir: cacheDir, ttl: ttl, now: nowFn},
		limiter:    &rateLimiter{minInterval: minInterval},
		retryBase:  retryBase,
		maxRetries: maxRetries,
		now:        nowFn,
	}, nil
}

// LookupAlbum queries Apple iTunes read-only for q. If an exact ITunesAlbumID
// is provided it tries /lookup first; otherwise it searches /search across
// countries in order until a strong match is found.
//
// Any network, timeout, HTTP 429/5xx failure after retries returns an error
// wrapping ErrOfflineOrUnavailable so callers fail closed (DECISIONS #20).
func (c *AppleClient) LookupAlbum(ctx context.Context, q Query) (Result, error) {
	countries := q.Countries
	if len(countries) == 0 && strings.TrimSpace(q.Country) != "" {
		countries = []string{strings.ToLower(strings.TrimSpace(q.Country))}
	}
	if len(countries) == 0 {
		countries = defaultCountries
	}

	// 1. Exact collection ID lookup when present in local tags (e.g. M4A itunesalbumid).
	if id := strings.TrimSpace(q.ITunesAlbumID); id != "" {
		for _, country := range countries {
			country = strings.ToLower(strings.TrimSpace(country))
			if country == "" {
				continue
			}
			u := c.baseURL + "/lookup?id=" + url.QueryEscape(id) + "&entity=album&country=" + url.QueryEscape(country)
			raw, fetchedAt, payloadHash, fromCache, err := c.fetchCached(ctx, u)
			if err != nil {
				return Result{}, err
			}
			cands, err := parseAppleResponse(raw, country)
			if err != nil {
				return Result{}, fmt.Errorf("lookup: parse apple response: %w", err)
			}
			if len(cands) > 0 {
				res := buildResult(cands, q, fetchedAt, fromCache, payloadHash)
				if res.Status != StatusNotFound {
					return res, nil
				}
			}
		}
	}

	// 2. Search by album + artist (with subtitle-trimmed fallback if needed).
	terms := buildSearchTerms(q.Album, q.Artist)
	if len(terms) == 0 {
		return Result{Provider: ProviderApple, Status: StatusNotFound, FetchedAt: c.now().UTC()}, nil
	}

	var lastAmbiguous *Result
	for _, term := range terms {
		for _, country := range countries {
			country = strings.ToLower(strings.TrimSpace(country))
			if country == "" {
				continue
			}
			u := c.baseURL + "/search?term=" + url.QueryEscape(term) + "&media=music&entity=album&limit=10&country=" + url.QueryEscape(country)
			raw, fetchedAt, payloadHash, fromCache, err := c.fetchCached(ctx, u)
			if err != nil {
				return Result{}, err
			}
			cands, err := parseAppleResponse(raw, country)
			if err != nil {
				return Result{}, fmt.Errorf("lookup: parse apple response: %w", err)
			}
			if len(cands) == 0 {
				continue
			}
			res := buildResult(cands, q, fetchedAt, fromCache, payloadHash)
			if res.Status == StatusUnique {
				return res, nil
			}
			if res.Status == StatusAmbiguous && lastAmbiguous == nil {
				cp := res
				lastAmbiguous = &cp
			}
		}
	}
	if lastAmbiguous != nil {
		return *lastAmbiguous, nil
	}
	return Result{Provider: ProviderApple, Status: StatusNotFound, FetchedAt: c.now().UTC()}, nil
}

// SearchAlbumStorefront searches a single iTunes storefront for album candidates
// using the shared file cache, rate limiter, and retry/backoff policy.
func (c *AppleClient) SearchAlbumStorefront(ctx context.Context, album, artist, country string) ([]AlbumCandidate, bool, error) {
	a := strings.TrimSpace(album)
	ar := strings.TrimSpace(artist)
	ct := strings.ToLower(strings.TrimSpace(country))
	if a == "" || ct == "" {
		return []AlbumCandidate{}, false, nil
	}
	term := a
	if ar != "" {
		term = a + " " + ar
	}
	u := c.baseURL + "/search?term=" + url.QueryEscape(term) + "&media=music&entity=album&limit=10&country=" + url.QueryEscape(ct)
	raw, _, _, fromCache, err := c.fetchCached(ctx, u)
	if err != nil {
		return nil, false, err
	}
	cands, err := parseAppleResponse(raw, ct)
	if err != nil {
		return nil, false, fmt.Errorf("lookup: parse apple response: %w", err)
	}
	return cands, fromCache, nil
}

// LookupAlbumAcrossStorefronts queries storefronts sequentially (defaulting to
// DefaultCoverStorefronts: us -> de -> jp -> gb) and returns on the first
// storefront yielding a StatusUnique match with non-empty ArtworkURL.
func (c *AppleClient) LookupAlbumAcrossStorefronts(ctx context.Context, q Query, storefronts ...string) (Result, error) {
	rawList := storefronts
	if len(rawList) == 0 {
		rawList = q.Countries
	}
	if len(rawList) == 0 && strings.TrimSpace(q.Country) != "" {
		rawList = []string{q.Country}
	}
	if len(rawList) == 0 {
		rawList = DefaultCoverStorefronts
	}
	seen := make(map[string]struct{}, len(rawList))
	ordered := make([]string, 0, len(rawList))
	for _, s := range rawList {
		ct := strings.ToLower(strings.TrimSpace(s))
		if ct == "" {
			continue
		}
		if _, dup := seen[ct]; dup {
			continue
		}
		seen[ct] = struct{}{}
		ordered = append(ordered, ct)
	}
	var lastAmbiguous *Result
	for _, ct := range ordered {
		cands, fromCache, err := c.SearchAlbumStorefront(ctx, q.Album, q.Artist, ct)
		if err != nil {
			return Result{}, err
		}
		if len(cands) == 0 {
			continue
		}
		res := buildResult(cands, q, c.now().UTC(), fromCache, "")
		if res.Status == StatusUnique && res.Best != nil && strings.TrimSpace(res.Best.ArtworkURL) != "" {
			return res, nil
		}
		if res.Status == StatusAmbiguous && lastAmbiguous == nil {
			cp := res
			lastAmbiguous = &cp
		}
	}
	if lastAmbiguous != nil {
		return *lastAmbiguous, nil
	}
	return Result{Provider: ProviderApple, Status: StatusNotFound, FetchedAt: c.now().UTC()}, nil
}

func (c *AppleClient) fetchCached(ctx context.Context, rawURL string) (body []byte, fetchedAt time.Time, payloadHash string, fromCache bool, err error) {
	if e, ok := c.cache.get(ProviderApple, rawURL); ok {
		return e.RawBody, e.FetchedAt, e.PayloadSHA256, true, nil
	}
	if c.offline {
		return nil, time.Time{}, "", false, ErrOfflineOrUnavailable
	}
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := c.retryBase * time.Duration(1<<(attempt-1))
			if serr := sleepWithContext(ctx, backoff); serr != nil {
				return nil, time.Time{}, "", false, fmt.Errorf("%w: %v", ErrOfflineOrUnavailable, serr)
			}
		}
		if werr := c.limiter.wait(ctx); werr != nil {
			return nil, time.Time{}, "", false, fmt.Errorf("%w: %v", ErrOfflineOrUnavailable, werr)
		}
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if rerr != nil {
			return nil, time.Time{}, "", false, fmt.Errorf("%w: %v", ErrOfflineOrUnavailable, rerr)
		}
		req.Header.Set("User-Agent", "MusicLib/dev (read-only lookup)")
		req.Header.Set("Accept", "application/json")

		resp, herr := c.httpClient.Do(req)
		if herr != nil {
			lastErr = herr
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if len(data) > maxResponseBytes {
			return nil, time.Time{}, "", false, fmt.Errorf("%w: response exceeded %d bytes", ErrOfflineOrUnavailable, maxResponseBytes)
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, time.Time{}, "", false, fmt.Errorf("%w: unexpected HTTP %d", ErrOfflineOrUnavailable, resp.StatusCode)
		}
		now := c.now().UTC()
		hash, _ := c.cache.put(ProviderApple, rawURL, data, now)
		return data, now, hash, false, nil
	}
	return nil, time.Time{}, "", false, fmt.Errorf("%w: %v", ErrOfflineOrUnavailable, lastErr)
}

type appleSearchResponse struct {
	ResultCount int `json:"resultCount"`
	Results     []struct {
		WrapperType       string `json:"wrapperType"`
		CollectionID      int64  `json:"collectionId"`
		CollectionName    string `json:"collectionName"`
		ArtistName        string `json:"artistName"`
		ReleaseDate       string `json:"releaseDate"`
		TrackCount        int    `json:"trackCount"`
		Country           string `json:"country"`
		CollectionViewURL string `json:"collectionViewUrl"`
		ArtworkURL100     string `json:"artworkUrl100"`
	} `json:"results"`
}

func parseAppleResponse(raw []byte, fallbackCountry string) ([]AlbumCandidate, error) {
	var parsed appleSearchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]AlbumCandidate, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		if r.WrapperType != "" && r.WrapperType != "collection" {
			continue
		}
		if r.CollectionID == 0 || strings.TrimSpace(r.CollectionName) == "" {
			continue
		}
		country := strings.ToLower(strings.TrimSpace(r.Country))
		if country == "" {
			country = fallbackCountry
		}
		year := 0
		if len(r.ReleaseDate) >= 4 {
			if y, err := strconv.Atoi(r.ReleaseDate[:4]); err == nil && y >= 1900 && y <= 2100 {
				year = y
			}
		}
		out = append(out, AlbumCandidate{
			Provider:       ProviderApple,
			CollectionID:   r.CollectionID,
			CollectionName: strings.TrimSpace(r.CollectionName),
			ArtistName:     strings.TrimSpace(r.ArtistName),
			ReleaseDate:    strings.TrimSpace(r.ReleaseDate),
			ReleaseYear:    year,
			TrackCount:     r.TrackCount,
			Country:        country,
			CollectionURL:  strings.TrimSpace(r.CollectionViewURL),
			ArtworkURL:     strings.TrimSpace(r.ArtworkURL100),
		})
	}
	return out, nil
}

func buildSearchTerms(album, artist string) []string {
	a := strings.TrimSpace(album)
	ar := strings.TrimSpace(artist)
	var terms []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		terms = append(terms, s)
	}
	if a != "" && ar != "" {
		add(a + " " + ar)
	}
	if a != "" {
		add(a)
	}
	// Fallback: strip trailing parenthetical / subtitle (e.g. "她说 概念自选集" -> "她说").
	short := simplifyTitle(a)
	if short != "" && short != a {
		if ar != "" {
			add(short + " " + ar)
		}
		add(short)
	}
	return terms
}

func simplifyTitle(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "(-（"); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	if i := strings.IndexByte(s, ' '); i > 0 {
		first := strings.TrimSpace(s[:i])
		if len([]rune(first)) >= 2 {
			return first
		}
	}
	return s
}

func normText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	repl := strings.NewReplacer(" ", "", "-", "", "—", "", "–", "", "(", "", ")", "", "（", "", "）", "", "：", "", ":", "", "·", "")
	return repl.Replace(s)
}

func scoreCandidate(c AlbumCandidate, q Query) int {
	score := 0
	if q.ITunesAlbumID != "" && strconv.FormatInt(c.CollectionID, 10) == strings.TrimSpace(q.ITunesAlbumID) {
		score += 100
	}
	qAlb := normText(q.Album)
	cAlb := normText(c.CollectionName)
	qShort := normText(simplifyTitle(q.Album))
	cShort := normText(simplifyTitle(c.CollectionName))
	switch {
	case qAlb != "" && cAlb == qAlb:
		score += 50
	case qShort != "" && cShort == qShort:
		score += 35
	case qAlb != "" && (strings.Contains(cAlb, qAlb) || strings.Contains(qAlb, cAlb)):
		score += 25
	case qShort != "" && (strings.Contains(cAlb, qShort) || strings.Contains(qShort, cShort)):
		score += 18
	}

	qArt := normText(q.Artist)
	cArt := normText(c.ArtistName)
	if qArt != "" && cArt != "" {
		switch {
		case cArt == qArt:
			score += 30
		case strings.Contains(cArt, qArt) || strings.Contains(qArt, cArt):
			score += 20
		}
	}
	if q.TrackCount > 0 && c.TrackCount > 0 {
		if c.TrackCount == q.TrackCount {
			score += 20
		} else if absInt(c.TrackCount-q.TrackCount) <= 1 {
			score += 10
		}
	}
	return score
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func artistMatches(candidateArtist, queryArtist string) bool {
	ca := normText(candidateArtist)
	qa := normText(queryArtist)
	if ca == "" || qa == "" {
		return false
	}
	if ca == qa || strings.Contains(ca, qa) || strings.Contains(qa, ca) {
		return true
	}
	// Handle multi-artist collaborations like "林俊杰 / A-Lin" or "林俊杰, 周杰伦".
	for _, sep := range []string{"/", ",", "，", "&", "、"} {
		if strings.Contains(queryArtist, sep) {
			for _, part := range strings.Split(queryArtist, sep) {
				p := normText(part)
				if p != "" && (ca == p || strings.Contains(ca, p) || strings.Contains(p, ca)) {
					return true
				}
			}
		}
	}
	return false
}

func buildResult(cands []AlbumCandidate, q Query, fetchedAt time.Time, fromCache bool, payloadHash string) Result {
	type scored struct {
		c AlbumCandidate
		s int
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		if strings.TrimSpace(q.Artist) != "" && q.ITunesAlbumID == "" && !artistMatches(c.ArtistName, q.Artist) {
			continue
		}
		list = append(list, scored{c: c, s: scoreCandidate(c, q)})
	}
	if len(list) == 0 {
		return Result{
			Provider:      ProviderApple,
			Status:        StatusNotFound,
			FetchedAt:     fetchedAt,
			FromCache:     fromCache,
			PayloadSHA256: payloadHash,
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].s != list[j].s {
			return list[i].s > list[j].s
		}
		if list[i].c.TrackCount != list[j].c.TrackCount {
			return list[i].c.TrackCount > list[j].c.TrackCount
		}
		return list[i].c.CollectionID < list[j].c.CollectionID
	})

	minAccept := 35
	if q.Artist == "" && q.Album != "" {
		minAccept = 18
	}
	if q.ITunesAlbumID != "" && list[0].s >= 100 {
		minAccept = 100
	}
	if list[0].s < minAccept {
		return Result{
			Provider:      ProviderApple,
			Status:        StatusNotFound,
			FetchedAt:     fetchedAt,
			FromCache:     fromCache,
			PayloadSHA256: payloadHash,
		}
	}

	topScore := list[0].s
	var ties []AlbumCandidate
	for _, item := range list {
		if item.s == topScore || (topScore-item.s <= 5 && item.s >= minAccept) {
			ties = append(ties, item.c)
			if len(ties) >= 5 {
				break
			}
		}
	}
	best := list[0].c
	status := StatusUnique
	if len(ties) > 1 {
		status = StatusAmbiguous
	}
	evBytes, _ := json.Marshal(struct {
		Provider       string `json:"provider"`
		CollectionID   int64  `json:"collection_id"`
		CollectionName string `json:"collection_name"`
		ArtistName     string `json:"artist_name"`
		ReleaseDate    string `json:"release_date,omitempty"`
		ReleaseYear    int    `json:"release_year,omitempty"`
		TrackCount     int    `json:"track_count"`
		Country        string `json:"country,omitempty"`
		FetchedAt      string `json:"fetched_at"`
		PayloadSHA256  string `json:"payload_sha256,omitempty"`
	}{
		Provider:       ProviderApple,
		CollectionID:   best.CollectionID,
		CollectionName: best.CollectionName,
		ArtistName:     best.ArtistName,
		ReleaseDate:    best.ReleaseDate,
		ReleaseYear:    best.ReleaseYear,
		TrackCount:     best.TrackCount,
		Country:        best.Country,
		FetchedAt:      fetchedAt.UTC().Format(time.RFC3339),
		PayloadSHA256:  payloadHash,
	})
	return Result{
		Provider:      ProviderApple,
		Status:        status,
		Best:          &best,
		Candidates:    ties,
		FetchedAt:     fetchedAt,
		FromCache:     fromCache,
		PayloadSHA256: payloadHash,
		EvidenceJSON:  string(evBytes),
	}
}
