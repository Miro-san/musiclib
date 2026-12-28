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
	defaultMusicBrainzBaseURL = "https://musicbrainz.org"
	defaultMBMinInterval      = 1100 * time.Millisecond
	musicBrainzUserAgent      = "MusicLib/0.1 (+https://github.com/Miro-san/musiclib)"
)

// MusicBrainzClient queries the public MusicBrainz WS/2 release search API
// read-only with strict >= 1.1s rate limiting and standalone local caching.
type MusicBrainzClient struct {
	baseURL    string
	httpClient *http.Client
	cache      *fileCache
	limiter    *rateLimiter
	retryBase  time.Duration
	maxRetries int
	now        func() time.Time
}

// NewMusicBrainzClient builds a MusicBrainzClient with standalone file cache.
func NewMusicBrainzClient(opts Options) (*MusicBrainzClient, error) {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultMusicBrainzBaseURL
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
		minInterval = defaultMBMinInterval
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
	return &MusicBrainzClient{
		baseURL:    base,
		httpClient: hc,
		cache:      &fileCache{dir: cacheDir, ttl: ttl, now: nowFn},
		limiter:    &rateLimiter{minInterval: minInterval},
		retryBase:  retryBase,
		maxRetries: maxRetries,
		now:        nowFn,
	}, nil
}

// LookupAlbum searches MusicBrainz releases read-only for q. Any network,
// timeout, or HTTP 429/5xx failure after retries wraps ErrOfflineOrUnavailable
// so callers fail closed (DECISIONS #20).
func (c *MusicBrainzClient) LookupAlbum(ctx context.Context, q Query) (Result, error) {
	queries := buildMBQueries(q.Album, q.Artist)
	if len(queries) == 0 {
		return Result{Provider: ProviderMusicBrainz, Status: StatusNotFound, FetchedAt: c.now().UTC()}, nil
	}
	var lastAmbiguous *Result
	for _, lucene := range queries {
		u := c.baseURL + "/ws/2/release/?query=" + url.QueryEscape(lucene) + "&fmt=json&limit=10"
		raw, fetchedAt, payloadHash, fromCache, err := c.fetchCached(ctx, u)
		if err != nil {
			return Result{}, err
		}
		cands, err := parseMusicBrainzResponse(raw)
		if err != nil {
			return Result{}, fmt.Errorf("lookup: parse musicbrainz response: %w", err)
		}
		if len(cands) == 0 {
			continue
		}
		res := buildMBResult(cands, q, fetchedAt, fromCache, payloadHash)
		if res.Status == StatusUnique {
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
	return Result{Provider: ProviderMusicBrainz, Status: StatusNotFound, FetchedAt: c.now().UTC()}, nil
}

func (c *MusicBrainzClient) fetchCached(ctx context.Context, rawURL string) (body []byte, fetchedAt time.Time, payloadHash string, fromCache bool, err error) {
	if e, ok := c.cache.get(ProviderMusicBrainz, rawURL); ok {
		return e.RawBody, e.FetchedAt, e.PayloadSHA256, true, nil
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
		req.Header.Set("User-Agent", musicBrainzUserAgent)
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
		hash, _ := c.cache.put(ProviderMusicBrainz, rawURL, data, now)
		return data, now, hash, false, nil
	}
	return nil, time.Time{}, "", false, fmt.Errorf("%w: %v", ErrOfflineOrUnavailable, lastErr)
}

func escapeLucenePhrase(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return r.Replace(strings.TrimSpace(s))
}

func buildMBQueries(album, artist string) []string {
	a := strings.TrimSpace(album)
	ar := strings.TrimSpace(artist)
	if a == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(title string) {
		title = strings.TrimSpace(title)
		if title == "" {
			return
		}
		q := `release:"` + escapeLucenePhrase(title) + `"`
		if ar != "" {
			q += ` AND artist:"` + escapeLucenePhrase(ar) + `"`
		}
		if !seen[q] {
			seen[q] = true
			out = append(out, q)
		}
	}
	add(a)
	if short := simplifyTitle(a); short != a {
		add(short)
	}
	return out
}

type mbSearchResponse struct {
	Releases []struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Date         string `json:"date"`
		Country      string `json:"country"`
		TrackCount   int    `json:"track-count"`
		ArtistCredit []struct {
			Name   string `json:"name"`
			Artist struct {
				Name string `json:"name"`
			} `json:"artist"`
			JoinPhrase string `json:"joinphrase"`
		} `json:"artist-credit"`
		Media []struct {
			TrackCount int `json:"track-count"`
		} `json:"media"`
	} `json:"releases"`
}

func parseMusicBrainzResponse(raw []byte) ([]AlbumCandidate, error) {
	var parsed mbSearchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]AlbumCandidate, 0, len(parsed.Releases))
	for _, r := range parsed.Releases {
		if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Title) == "" {
			continue
		}
		var artistBuf strings.Builder
		for _, ac := range r.ArtistCredit {
			name := strings.TrimSpace(ac.Name)
			if name == "" {
				name = strings.TrimSpace(ac.Artist.Name)
			}
			artistBuf.WriteString(name)
			artistBuf.WriteString(ac.JoinPhrase)
		}
		trackCount := 0
		for _, m := range r.Media {
			trackCount += m.TrackCount
		}
		if trackCount == 0 {
			trackCount = r.TrackCount
		}
		year := 0
		if len(r.Date) >= 4 {
			if y, err := strconv.Atoi(r.Date[:4]); err == nil && y >= 1900 && y <= 2100 {
				year = y
			}
		}
		out = append(out, AlbumCandidate{
			Provider:       ProviderMusicBrainz,
			MBID:           strings.TrimSpace(r.ID),
			CollectionName: strings.TrimSpace(r.Title),
			ArtistName:     strings.TrimSpace(artistBuf.String()),
			ReleaseDate:    strings.TrimSpace(r.Date),
			ReleaseYear:    year,
			TrackCount:     trackCount,
			Country:        strings.ToLower(strings.TrimSpace(r.Country)),
			CollectionURL:  "https://musicbrainz.org/release/" + strings.TrimSpace(r.ID),
		})
	}
	return out, nil
}

func buildMBResult(cands []AlbumCandidate, q Query, fetchedAt time.Time, fromCache bool, payloadHash string) Result {
	type scored struct {
		c AlbumCandidate
		s int
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		if strings.TrimSpace(q.Artist) != "" && !artistMatches(c.ArtistName, q.Artist) {
			continue
		}
		list = append(list, scored{c: c, s: scoreCandidate(c, q)})
	}
	if len(list) == 0 {
		return Result{
			Provider:      ProviderMusicBrainz,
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
		// Prefer earlier original release year when scores tie.
		if list[i].c.ReleaseYear > 0 && list[j].c.ReleaseYear > 0 && list[i].c.ReleaseYear != list[j].c.ReleaseYear {
			return list[i].c.ReleaseYear < list[j].c.ReleaseYear
		}
		return list[i].c.MBID < list[j].c.MBID
	})

	minAccept := 45
	if q.Artist == "" {
		minAccept = 25
	}
	if list[0].s < minAccept {
		return Result{
			Provider:      ProviderMusicBrainz,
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
		Provider      string `json:"provider"`
		MBID          string `json:"mbid"`
		Title         string `json:"title"`
		Artist        string `json:"artist"`
		Date          string `json:"date,omitempty"`
		ReleaseYear   int    `json:"release_year,omitempty"`
		TrackCount    int    `json:"track_count"`
		Country       string `json:"country,omitempty"`
		FetchedAt     string `json:"fetched_at"`
		PayloadSHA256 string `json:"payload_sha256,omitempty"`
	}{
		Provider:      ProviderMusicBrainz,
		MBID:          best.MBID,
		Title:         best.CollectionName,
		Artist:        best.ArtistName,
		Date:          best.ReleaseDate,
		ReleaseYear:   best.ReleaseYear,
		TrackCount:    best.TrackCount,
		Country:       best.Country,
		FetchedAt:     fetchedAt.UTC().Format(time.RFC3339),
		PayloadSHA256: payloadHash,
	})
	return Result{
		Provider:      ProviderMusicBrainz,
		Status:        status,
		Best:          &best,
		Candidates:    ties,
		FetchedAt:     fetchedAt,
		FromCache:     fromCache,
		PayloadSHA256: payloadHash,
		EvidenceJSON:  string(evBytes),
	}
}
