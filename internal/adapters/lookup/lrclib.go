package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultLRCLIBBaseURL     = "https://lrclib.net"
	defaultLRCLIBMinInterval = 500 * time.Millisecond
	lrclibGetMaxDurationDiff = 3.0
	lrclibSrcMaxDurationDiff = 5.0
)

const (
	LRCLIBStatusMatched      = "matched"
	LRCLIBStatusInstrumental = "instrumental"
	LRCLIBStatusNotFound     = "not_found"
)

var lrclibLimit = &rateLimiter{minInterval: defaultLRCLIBMinInterval}

// LRCLIBQuery describes one track lookup request against LRCLIB.
type LRCLIBQuery struct {
	Artist      string
	Track       string
	Album       string
	DurationSec float64
}

// LRCLIBResult holds the normalized result of a track lyrics lookup.
type LRCLIBResult struct {
	Status       string  `json:"status"` // matched | instrumental | not_found
	TrackName    string  `json:"track_name,omitempty"`
	ArtistName   string  `json:"artist_name,omitempty"`
	AlbumName    string  `json:"album_name,omitempty"`
	DurationSec  float64 `json:"duration_sec,omitempty"`
	PlainLyrics  string  `json:"plain_lyrics,omitempty"`
	SyncedLyrics string  `json:"synced_lyrics,omitempty"`
	MatchMethod  string  `json:"match_method,omitempty"` // get | search
	FromCache    bool    `json:"from_cache"`
}

type lrclibRecord struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
	NotFound     bool    `json:"not_found,omitempty"`
}

// LRCLIBClient fetches original-language lyrics read-only from LRCLIB with
// rate limiting, 429/5xx backoff retries, and standalone file caching.
type LRCLIBClient struct {
	*sourceClient
}

// NewLRCLIBClient creates an LRCLIB client backed by the standalone lookup cache.
func NewLRCLIBClient(opts Options) (*LRCLIBClient, error) {
	c, err := newSource(opts, ProviderLRCLIB, defaultLRCLIBBaseURL, lrclibLimit)
	if err != nil {
		return nil, err
	}
	return &LRCLIBClient{sourceClient: c}, nil
}

// LookupTrackLyrics tries exact GET /api/get first (duration tolerance <= 3s),
// then falls back to GET /api/search after conservatively stripping edition
// suffixes (requiring matching artist and duration tolerance <= 5s).
func (c *LRCLIBClient) LookupTrackLyrics(ctx context.Context, q LRCLIBQuery) (LRCLIBResult, error) {
	artist := strings.TrimSpace(q.Artist)
	track := strings.TrimSpace(q.Track)
	album := strings.TrimSpace(q.Album)
	if track == "" || artist == "" {
		return LRCLIBResult{Status: LRCLIBStatusNotFound}, nil
	}

	// 1. Exact GET /api/get when album and duration are known.
	if album != "" && q.DurationSec > 0 {
		params := url.Values{
			"artist_name": {artist},
			"track_name":  {track},
			"album_name":  {album},
			"duration":    {strconv.Itoa(int(math.Round(q.DurationSec)))},
		}
		endpoint := c.baseURL + "/api/get?" + params.Encode()
		rec, fromCache, err := c.fetchLRCLIBGet(ctx, endpoint)
		if err != nil {
			return LRCLIBResult{}, err
		}
		if !rec.NotFound && rec.Duration > 0 && math.Abs(rec.Duration-q.DurationSec) <= lrclibGetMaxDurationDiff {
			if rec.Instrumental {
				return LRCLIBResult{
					Status:      LRCLIBStatusInstrumental,
					TrackName:   rec.TrackName,
					ArtistName:  rec.ArtistName,
					AlbumName:   rec.AlbumName,
					DurationSec: rec.Duration,
					MatchMethod: "get",
					FromCache:   fromCache,
				}, nil
			}
			plain := strings.TrimSpace(rec.PlainLyrics)
			synced := strings.TrimSpace(rec.SyncedLyrics)
			if synced != "" || plain != "" {
				return LRCLIBResult{
					Status:       LRCLIBStatusMatched,
					TrackName:    rec.TrackName,
					ArtistName:   rec.ArtistName,
					AlbumName:    rec.AlbumName,
					DurationSec:  rec.Duration,
					PlainLyrics:  plain,
					SyncedLyrics: synced,
					MatchMethod:  "get",
					FromCache:    fromCache,
				}, nil
			}
		}
	}

	// 2. Fallback GET /api/search with conservative edition-suffix stripping.
	cleanedTrack := StripTrackEditionSuffixes(track)
	if cleanedTrack == "" {
		cleanedTrack = track
	}
	params := url.Values{
		"track_name":  {cleanedTrack},
		"artist_name": {artist},
	}
	endpoint := c.baseURL + "/api/search?" + params.Encode()
	var records []lrclibRecord
	ev, err := c.fetch(ctx, endpoint, func(raw []byte) error {
		return json.Unmarshal(raw, &records)
	})
	if err != nil {
		return LRCLIBResult{}, err
	}
	return selectLRCLIBSearchCandidate(q, cleanedTrack, records, ev.FromCache), nil
}

// fetchLRCLIBGet treats HTTP 404 as a normal cacheable miss rather than ErrOfflineOrUnavailable.
func (c *LRCLIBClient) fetchLRCLIBGet(ctx context.Context, endpoint string) (lrclibRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return lrclibRecord{}, false, fmt.Errorf("%w: %w", ErrOfflineOrUnavailable, err)
	}
	if e, ok := c.cache.get(c.provider, endpoint); ok {
		var rec lrclibRecord
		if err := json.Unmarshal(e.RawBody, &rec); err != nil {
			return lrclibRecord{}, false, fmt.Errorf("%w: invalid cached lrclib response: %w", ErrOfflineOrUnavailable, err)
		}
		return rec, true, nil
	}
	if c.offline {
		return lrclibRecord{}, false, ErrOfflineOrUnavailable
	}

	raw, notFound, err := c.requestAllowNotFound(ctx, endpoint)
	if err != nil {
		return lrclibRecord{}, false, fmt.Errorf("%w: %s: %w", ErrOfflineOrUnavailable, c.provider, err)
	}
	if notFound {
		sentinel := []byte(`{"not_found":true}`)
		_, _ = c.cache.put(c.provider, endpoint, sentinel, c.now().UTC())
		return lrclibRecord{NotFound: true}, false, nil
	}
	var rec lrclibRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return lrclibRecord{}, false, fmt.Errorf("%w: invalid %s response: %w", ErrOfflineOrUnavailable, c.provider, err)
	}
	_, _ = c.cache.put(c.provider, endpoint, raw, c.now().UTC())
	return rec, false, nil
}

func (c *LRCLIBClient) requestAllowNotFound(ctx context.Context, endpoint string) ([]byte, bool, error) {
	delay := c.retryBase
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("User-Agent", lookupUserAgent)
		req.Header.Set("Accept", "application/json")
		if err := c.limiter.waitInterval(ctx, c.interval); err != nil {
			return nil, false, err
		}
		resp, err := c.httpClient.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusNotFound {
				resp.Body.Close()
				return nil, true, nil
			}
			if resp.StatusCode == http.StatusOK {
				var data []byte
				data, err = io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
				resp.Body.Close()
				if len(data) > maxResponseBytes {
					return nil, false, fmt.Errorf("response exceeded %d bytes", maxResponseBytes)
				}
				if err == nil {
					return data, false, nil
				}
			} else {
				resp.Body.Close()
				err = fmt.Errorf("HTTP %d", resp.StatusCode)
				if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
					return nil, false, err
				}
				if resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "" {
					c.limiter.coolDown(max(delay, retryAfter(resp.Header.Get("Retry-After"), c.now())))
				}
			}
		}
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if attempt >= c.maxRetries {
			return nil, false, err
		}
		if err := sleepWithContext(ctx, delay); err != nil {
			return nil, false, err
		}
		delay = 2 * min(delay, 30*time.Second)
	}
}

func selectLRCLIBSearchCandidate(q LRCLIBQuery, cleanedTrack string, records []lrclibRecord, fromCache bool) LRCLIBResult {
	origNorm := normText(q.Track)
	cleanNorm := normText(cleanedTrack)

	var best *lrclibRecord
	bestHasSynced := false
	bestDiff := math.MaxFloat64
	sawInstrumental := false
	var instRec lrclibRecord

	for i := range records {
		r := &records[i]
		if !artistMatches(r.ArtistName, q.Artist) {
			continue
		}
		rNorm := normText(r.TrackName)
		rCleanNorm := normText(StripTrackEditionSuffixes(r.TrackName))
		if rNorm != origNorm && rCleanNorm != cleanNorm && rNorm != cleanNorm {
			continue
		}
		diff := 0.0
		if q.DurationSec > 0 {
			if r.Duration <= 0 {
				continue
			}
			diff = math.Abs(r.Duration - q.DurationSec)
			if diff > lrclibSrcMaxDurationDiff {
				continue
			}
		}
		if r.Instrumental {
			if !sawInstrumental {
				sawInstrumental = true
				instRec = *r
			}
			continue
		}
		synced := strings.TrimSpace(r.SyncedLyrics)
		plain := strings.TrimSpace(r.PlainLyrics)
		if synced == "" && plain == "" {
			continue
		}
		hasSynced := synced != ""
		better := false
		switch {
		case best == nil:
			better = true
		case hasSynced != bestHasSynced:
			better = hasSynced
		case diff < bestDiff-1e-9:
			better = true
		case math.Abs(diff-bestDiff) <= 1e-9 && r.ID < best.ID:
			better = true
		}
		if better {
			best = r
			bestHasSynced = hasSynced
			bestDiff = diff
		}
	}

	if best != nil {
		return LRCLIBResult{
			Status:       LRCLIBStatusMatched,
			TrackName:    best.TrackName,
			ArtistName:   best.ArtistName,
			AlbumName:    best.AlbumName,
			DurationSec:  best.Duration,
			PlainLyrics:  strings.TrimSpace(best.PlainLyrics),
			SyncedLyrics: strings.TrimSpace(best.SyncedLyrics),
			MatchMethod:  "search",
			FromCache:    fromCache,
		}
	}
	if sawInstrumental {
		return LRCLIBResult{
			Status:      LRCLIBStatusInstrumental,
			TrackName:   instRec.TrackName,
			ArtistName:  instRec.ArtistName,
			AlbumName:   instRec.AlbumName,
			DurationSec: instRec.Duration,
			MatchMethod: "search",
			FromCache:   fromCache,
		}
	}
	return LRCLIBResult{Status: LRCLIBStatusNotFound, FromCache: fromCache}
}

var (
	editionBracketRe = regexp.MustCompile(`(?i)\s*[\(\[]\s*(?:(?:\d{4}\s+)?remaster(?:ed)?(?:\s+\d{4})?|live(?:\s+at\s+[^)\]]+)?|deluxe(?:\s+edition)?|bonus\s+track|acoustic(?:\s+version)?|radio\s+edit|single\s+version|album\s+version|mono|stereo|explicit|clean|reimagined|instrumental\s+mix)\s*[\)\]]\s*$`)
	editionDashRe    = regexp.MustCompile(`(?i)\s+[-–—]\s+(?:(?:\d{4}\s+)?remaster(?:ed)?(?:\s+\d{4})?|live|radio\s+edit|single\s+version|album\s+version|bonus\s+track|acoustic|mono|stereo)\s*$`)
)

// StripTrackEditionSuffixes conservatively removes common trailing edition
// tags such as "(Remastered)", "(2011 Remaster)", "[Live]", or "- Radio Edit".
func StripTrackEditionSuffixes(title string) string {
	s := strings.TrimSpace(title)
	for {
		next := editionBracketRe.ReplaceAllString(s, "")
		next = editionDashRe.ReplaceAllString(next, "")
		next = strings.TrimSpace(next)
		if next == s || next == "" {
			return s
		}
		s = next
	}
}
