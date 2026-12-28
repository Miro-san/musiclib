package hygiene

import (
	"regexp"
	"sort"
	"strings"
)

// Metadata junk classification categories (H-011).
const (
	JunkCatPlatformWatermark = "platform_drm_watermark"
	JunkCatPlatformScraperID = "platform_scraper_id"
	JunkCatPromoAd           = "promo_ad"
	JunkCatRipperSignature   = "ripper_signature"
	JunkCatMalformedEmpty    = "malformed_empty"
)

var (
	reAMRipperSig = regexp.MustCompile(`(?i)^am\s+(jp|us|cn|tw|hk|uk)\b`)

	// Tier 1: Protected identity, provenance, playback and structural tags.
	// These MUST NEVER be flagged as junk (except explicit malformed date=0000
	// or pure platform watermark values in COPYRIGHT).
	protectedExactKeys = map[string]bool{
		"title": true, "artist": true, "album": true,
		"albumartist": true, "album_artist": true,
		"date": true, "year": true, "originaldate": true, "releasetime": true,
		"track": true, "tracknumber": true, "tracktotal": true, "totaltracks": true,
		"disc": true, "discnumber": true, "disctotal": true, "totaldiscs": true,
		"compilation": true, "genre": true,
		"composer": true, "lyricist": true, "conductor": true,
		"performer": true, "performers": true,
		"lyrics": true, "unsyncedlyrics": true, "syncedlyrics": true,
		"isrc": true, "upc": true, "ean": true, "barcode": true,
		"catalognumber": true, "label": true, "publisher": true, "organization": true,
		"itunesalbumid": true, "itunsmpb": true, "itunnorm": true,
		"major_brand": true, "minor_version": true, "compatible_brands": true,
		"creation_time": true, "encoder": true, "rating": true,
		"sort_name": true, "sort_artist": true, "sort_album": true,
		"sort_album_artist": true, "sort_composer": true,
		"titlesort": true, "artistsort": true, "albumsort": true,
		"albumartistsort": true, "composersort": true,
	}

	protectedKeyPrefixes = []string{
		"replaygain_",
		"musicbrainz_",
		"discogs_",
		"acoustid_",
		"sort_",
	}

	scraperKeyPrefixes = []string{
		"qbz:",
		"qqmusic",
		"qmci",
		"kugou",
		"kuwo",
		"netease",
		"ncm_",
		"163key",
		"tme_",
		"tidal_track_id",
		"deezer_",
	}

	watermarkInspectKeys = map[string]bool{
		"comment": true, "description": true, "c": true,
		"copyright": true, "encodedby": true, "encoded_by": true,
	}

	promoInspectKeys = map[string]bool{
		"comment": true, "description": true, "c": true,
		"url": true, "www": true, "encodedby": true,
		"encoded_by": true, "synopsis": true,
	}

	ripperInspectKeys = map[string]bool{
		"comment": true, "description": true, "c": true,
		"encodedby": true, "encoded_by": true,
	}

	purePlatformWatermarks = map[string]bool{
		"qq音乐": true, "qqmusic": true, "qqmusic版权所有": true,
		"腾讯音乐": true, "酷狗音乐": true, "酷我音乐": true,
		"网易云音乐": true, "虾米音乐": true, "咪咕音乐": true,
		"百度音乐": true,
	}

	promoPhrases = []string{
		"http://", "https://", "www.", "t.me/",
		"微信公众号", "关注公众号", "qq群", "免费下载",
		"仅限试听", "无损音乐下载", "无损音乐吧", "hires音乐下载", "关注获取更多",
	}

	ripperPhrases = []string{
		"apple music rip", "qobuz-dl", "tidal-dl", "streamrip",
	}
)

// ClassifyJunkTags applies the deterministic three-tier metadata hygiene model
// (Tier 1 protected, Tier 2 known junk, Tier 3 unknown preserved) to one
// track's raw tags and returns all Tier-2 matches sorted deterministically.
func ClassifyJunkTags(rawTags map[string]string) []JunkTagMatch {
	if len(rawTags) == 0 {
		return nil
	}
	var matches []JunkTagMatch
	for rawKey, val := range rawTags {
		lk := strings.ToLower(strings.TrimSpace(rawKey))
		if lk == "" {
			continue
		}
		if m, ok := classifyOneTag(rawKey, lk, val); ok {
			matches = append(matches, m)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		li := strings.ToLower(matches[i].RawKey)
		lj := strings.ToLower(matches[j].RawKey)
		if li != lj {
			return li < lj
		}
		return matches[i].RawKey < matches[j].RawKey
	})
	return matches
}

func classifyOneTag(rawKey, lk, val string) (JunkTagMatch, bool) {
	trimmed := strings.TrimSpace(val)
	valLower := strings.ToLower(trimmed)

	// Special Tier-1 exceptions checked before general protection skip:
	// 1. Obviously invalid placeholder dates (0000 / 0000-00-00).
	if (lk == "date" || lk == "year") && (trimmed == "0000" || trimmed == "0000-00-00") {
		return JunkTagMatch{RawKey: rawKey, Category: JunkCatMalformedEmpty, Reason: "无效占位年份 " + trimmed}, true
	}
	// 2. COPYRIGHT whose entire value (ignoring ©/℗/spaces) is a pure streaming platform watermark.
	if lk == "copyright" {
		if isPurePlatformWatermark(valLower) {
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatPlatformWatermark, Reason: "纯流媒体平台版权水印"}, true
		}
		return JunkTagMatch{}, false
	}

	// Tier 1: Strictly protected keys (never flagged as junk).
	if isProtectedKey(lk) {
		return JunkTagMatch{}, false
	}

	// Tier 2a: Platform scraper ID keys.
	for _, p := range scraperKeyPrefixes {
		if strings.HasPrefix(lk, p) {
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatPlatformScraperID, Reason: "平台抓取内部编号"}, true
		}
	}

	// Tier 2b: Streaming DRM / store watermark strings (non-protected keys + inspected text keys).
	if watermarkInspectKeys[lk] || !isProtectedKey(lk) {
		switch {
		case strings.Contains(valLower, "163 key(don't modify):"):
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatPlatformWatermark, Reason: "网易云 163 key 加密水印"}, true
		case strings.Contains(valLower, "downloaded from sony select") || strings.Contains(valLower, "sales in mainland china only"):
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatPlatformWatermark, Reason: "Sony Select 下载声明"}, true
		}
		if watermarkInspectKeys[lk] && isPurePlatformWatermark(valLower) {
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatPlatformWatermark, Reason: "纯流媒体平台水印"}, true
		}
	}

	// Tier 2c: Website / downloader / QQ group promo ads (only on text-comment keys).
	if promoInspectKeys[lk] {
		for _, phrase := range promoPhrases {
			if strings.Contains(valLower, phrase) {
				return JunkTagMatch{RawKey: rawKey, Category: JunkCatPromoAd, Reason: "广告/引流信息"}, true
			}
		}
	}

	// Tier 2d: Ripper / uploader signatures (only on comment/description/encodedby keys).
	if ripperInspectKeys[lk] {
		if reAMRipperSig.MatchString(trimmed) {
			return JunkTagMatch{RawKey: rawKey, Category: JunkCatRipperSignature, Reason: "抓轨/下载工具署名"}, true
		}
		for _, phrase := range ripperPhrases {
			if strings.Contains(valLower, phrase) {
				return JunkTagMatch{RawKey: rawKey, Category: JunkCatRipperSignature, Reason: "抓轨/下载工具署名"}, true
			}
		}
	}

	// Tier 2e: Malformed NUL bytes or empty non-structural tags (plus empty comment/description).
	if strings.ContainsRune(val, '\x00') {
		return JunkTagMatch{RawKey: rawKey, Category: JunkCatMalformedEmpty, Reason: "含异常 NUL 控制字符"}, true
	}
	if trimmed == "" {
		return JunkTagMatch{RawKey: rawKey, Category: JunkCatMalformedEmpty, Reason: "空值无意义标签"}, true
	}

	// Tier 3: Unknown / custom tags are preserved untouched.
	return JunkTagMatch{}, false
}

func isProtectedKey(lk string) bool {
	if protectedExactKeys[lk] {
		return true
	}
	for _, p := range protectedKeyPrefixes {
		if strings.HasPrefix(lk, p) {
			return true
		}
	}
	return false
}

func isPurePlatformWatermark(valLower string) bool {
	cleaned := strings.NewReplacer("©", "", "℗", "", " ", "", "\t", "", "\r", "", "\n", "").Replace(valLower)
	return purePlatformWatermarks[cleaned]
}
