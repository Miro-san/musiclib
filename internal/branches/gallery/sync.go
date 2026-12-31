package gallery

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/core"
)

// ArchiveSourceLocalAudio identifies tracklist metadata derived offline from
// local audio tags via ffprobe rather than an external catalog.
const ArchiveSourceLocalAudio = "local_audio"

var syncAudioExts = map[string]bool{
	".flac": true,
	".m4a":  true,
	".mp4":  true,
	".alac": true,
	".mp3":  true,
}

var externalCoverStemPriority = map[string]int{
	"cover":       1,
	"front":       2,
	"large_cover": 3,
	"folder":      4,
}

var externalCoverExtPriority = map[string]int{
	".jpg":  1,
	".jpeg": 2,
	".png":  3,
}

var embeddedLyricsTagPriority = []string{
	"lyrics",
	"©lyr",
	"lyrics-chi",
	"lyrics-eng",
	"lyrics-jpn",
	"unsyncedlyrics",
}

// IsSyncAudioExt reports whether ext (with or without leading dot,
// case-insensitive) is supported by offline gallery sync.
func IsSyncAudioExt(ext string) bool {
	e := strings.ToLower(strings.TrimSpace(ext))
	if e != "" && !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	return syncAudioExts[e]
}

// IsSyncAudioFile reports whether name has a supported audio extension.
func IsSyncAudioFile(name string) bool {
	return IsSyncAudioExt(path.Ext(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")))
}

// RankExternalCoverCandidates filters top-level filenames for supported
// external cover names and sorts them in strict priority order:
// cover > front > large_cover > folder (case-insensitive), then
// .jpg > .jpeg > .png, then lexicographical ascending.
// Entries containing path separators are ignored.
func RankExternalCoverCandidates(fileNames []string) []string {
	type candidate struct {
		name      string
		stemRank  int
		extRank   int
		lowerName string
	}
	ranked := make([]candidate, 0, len(fileNames))
	for _, raw := range fileNames {
		if strings.ContainsRune(raw, '/') || strings.ContainsRune(raw, '\\') {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		ext := path.Ext(trimmed)
		lowerExt := strings.ToLower(ext)
		extRank, okExt := externalCoverExtPriority[lowerExt]
		if !okExt {
			continue
		}
		stem := strings.TrimSuffix(trimmed, ext)
		stemRank, okStem := externalCoverStemPriority[strings.ToLower(stem)]
		if !okStem {
			continue
		}
		ranked = append(ranked, candidate{
			name:      raw,
			stemRank:  stemRank,
			extRank:   extRank,
			lowerName: strings.ToLower(raw),
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.stemRank != b.stemRank {
			return a.stemRank < b.stemRank
		}
		if a.extRank != b.extRank {
			return a.extRank < b.extRank
		}
		if a.lowerName != b.lowerName {
			return a.lowerName < b.lowerName
		}
		return a.name < b.name
	})
	out := make([]string, len(ranked))
	for i, c := range ranked {
		out[i] = c.name
	}
	return out
}

// SelectExternalCoverCandidate returns the highest-priority top-level external
// cover filename if present.
func SelectExternalCoverCandidate(fileNames []string) (string, bool) {
	ranked := RankExternalCoverCandidates(fileNames)
	if len(ranked) == 0 {
		return "", false
	}
	return ranked[0], true
}

// CoverCacheRelPath builds the deterministic content-addressed relative path
// for a validated cover image inside --cover-dir.
func CoverCacheRelPath(sha256Hex, mimeType string) (string, error) {
	sha := strings.ToLower(strings.TrimSpace(sha256Hex))
	if len(sha) != 64 {
		return "", fmt.Errorf("%w: cover sha256 must be 64 hex chars", ErrInvalidGalleryInput)
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return "", fmt.Errorf("%w: cover sha256 is not valid hex: %v", ErrInvalidGalleryInput, err)
	}
	var ext string
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	default:
		return "", fmt.Errorf("%w: unsupported cover mime_type %q", ErrInvalidGalleryInput, mimeType)
	}
	return "by-sha256/" + sha[:2] + "/" + sha + ext, nil
}

// ExtractEmbeddedLyricsTag deterministically extracts the highest-priority
// non-empty embedded lyrics tag from raw audio tags (case-insensitive).
func ExtractEmbeddedLyricsTag(rawTags map[string]string) (string, bool) {
	if len(rawTags) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(rawTags))
	for k := range rawTags {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	folded := make(map[string]string, len(keys))
	exact := make(map[string]bool, len(keys))
	for _, k := range keys {
		val := strings.TrimSpace(rawTags[k])
		if val == "" {
			continue
		}
		fk := strings.ToLower(strings.TrimSpace(k))
		if fk == "" {
			continue
		}
		if _, exists := folded[fk]; exists {
			if !(k == fk && !exact[fk]) {
				continue
			}
		}
		folded[fk] = rawTags[k]
		exact[fk] = k == fk
	}

	for _, tag := range embeddedLyricsTagPriority {
		if val, ok := folded[tag]; ok && strings.TrimSpace(val) != "" {
			return val, true
		}
	}
	return "", false
}

// ParseEmbeddedLyrics classifies embedded lyrics text as synced LRC (when it
// contains at least one [mm:ss.xx] timestamp tag) or plain text, delegating
// normalization to ParseLyricsContent.
func ParseEmbeddedLyrics(raw string) (ParsedLyrics, bool) {
	norm := strings.TrimPrefix(raw, "\uFEFF")
	norm = strings.ReplaceAll(norm, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" {
		return ParsedLyrics{}, false
	}
	if lrcTimeTagRe.MatchString(trimmed) {
		return ParseLyricsContent(".lrc", raw)
	}
	return ParseLyricsContent(".txt", raw)
}

// LocalAudioTrackInput carries normalized metadata probed from one local audio file.
type LocalAudioTrackInput struct {
	FileName    string            `json:"file_name"`
	RelPath     string            `json:"rel_path,omitempty"`
	DiscNumber  int               `json:"disc_number"`
	TrackNumber int               `json:"track_number"`
	Title       string            `json:"title"`
	Artist      string            `json:"artist,omitempty"`
	AlbumArtist string            `json:"album_artist,omitempty"`
	DurationSec float64           `json:"duration_sec"`
	RawTags     map[string]string `json:"raw_tags,omitempty"`
}

// LocalAudioTrackResult pairs a sorted ArchiveTrack with its source filename
// and raw tags so callers can perform embedded-lyrics fallback per track.
type LocalAudioTrackResult struct {
	ArchiveTrack
	FileName string            `json:"file_name"`
	RelPath  string            `json:"rel_path,omitempty"`
	RawTags  map[string]string `json:"-"`
}

// ParseLocalAudioTrackInput combines ffprobe metadata with conservative
// filename/directory fallbacks when disc, track, or title tags are absent.
func ParseLocalAudioTrackInput(relPath string, probe core.TagProbeResult) LocalAudioTrackInput {
	normRel := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	fileName := path.Base(normRel)
	ext := path.Ext(fileName)
	stem := strings.TrimSpace(strings.TrimSuffix(fileName, ext))
	tags := core.NormalizeTags(probe.RawTags)

	ref, hasRef := parseAudioFilenameRef(normRel)
	dirDisc := parseDirDiscHint(path.Dir(normRel))

	disc := parsePositiveInt(tags.Disc)
	if disc <= 0 {
		if hasRef && ref.DiscNumber > 0 {
			disc = ref.DiscNumber
		} else if dirDisc > 0 {
			disc = dirDisc
		} else {
			disc = 1
		}
	}

	track := parsePositiveInt(tags.Track)
	if track <= 0 && hasRef && ref.TrackNumber > 0 {
		track = ref.TrackNumber
	}

	title := strings.TrimSpace(tags.Title)
	if title == "" {
		if hasRef && strings.TrimSpace(ref.TrackTitle) != "" {
			title = strings.TrimSpace(ref.TrackTitle)
		} else if stem != "" {
			title = stem
		} else {
			title = fileName
		}
	}

	return LocalAudioTrackInput{
		FileName:    fileName,
		RelPath:     normRel,
		DiscNumber:  disc,
		TrackNumber: track,
		Title:       title,
		Artist:      strings.TrimSpace(tags.Artist),
		AlbumArtist: strings.TrimSpace(tags.AlbumArtist),
		DurationSec: probe.DurationSeconds,
		RawTags:     probe.RawTags,
	}
}

func parseAudioFilenameRef(normRel string) (TrackFileRef, bool) {
	base := path.Base(normRel)
	ext := path.Ext(base)
	if !IsSyncAudioExt(ext) {
		return TrackFileRef{}, false
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if stem == "" {
		return TrackFileRef{}, false
	}
	dirDisc := parseDirDiscHint(path.Dir(normRel))

	if m := explicitDiscTrk.FindStringSubmatch(stem); m != nil {
		disc, errD := strconv.Atoi(m[1])
		track, errT := strconv.Atoi(m[2])
		if errD == nil && errT == nil && disc >= 1 && disc <= 99 && track >= 1 && track <= 200 {
			return TrackFileRef{
				DiscNumber:  disc,
				TrackNumber: track,
				TrackTitle:  cleanTrackTitle(m[3]),
			}, true
		}
		return TrackFileRef{}, false
	}

	if trackYearPairRe.MatchString(stem) {
		return TrackFileRef{}, false
	}

	if m := compactDiscTrk.FindStringSubmatch(stem); m != nil {
		disc, errD := strconv.Atoi(m[1])
		track, errT := strconv.Atoi(m[2])
		if errD == nil && errT == nil && disc >= 1 && disc <= 99 && track >= 1 && track <= 200 {
			return TrackFileRef{
				DiscNumber:  disc,
				TrackNumber: track,
				TrackTitle:  cleanTrackTitle(m[3]),
			}, true
		}
		return TrackFileRef{}, false
	}

	if countLeadingDigits(stem) >= 4 {
		return TrackFileRef{}, false
	}

	if m := trackOnlyRe.FindStringSubmatch(stem); m != nil {
		track, errT := strconv.Atoi(m[1])
		if errT != nil || track < 1 || track > 200 {
			return TrackFileRef{}, false
		}
		disc := 1
		if dirDisc > 0 {
			disc = dirDisc
		}
		return TrackFileRef{
			DiscNumber:  disc,
			TrackNumber: track,
			TrackTitle:  cleanTrackTitle(m[2]),
		}, true
	}

	return TrackFileRef{}, false
}

func parsePositiveInt(raw string) int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// FormatTrackDuration formats duration seconds as M:SS or H:MM:SS. Non-positive,
// NaN, or infinite inputs return an empty string.
func FormatTrackDuration(seconds float64) string {
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return ""
	}
	total := int(math.Round(seconds))
	if total <= 0 {
		return ""
	}
	if total >= 3600 {
		h := total / 3600
		m := (total % 3600) / 60
		s := total % 60
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

var compilationArtistMarkers = map[string]bool{
	"variousartists":                  true,
	"variousartist":                   true,
	"various":                         true,
	"va":                              true,
	"群星":                              true,
	"群星合辑":                            true,
	"合辑":                              true,
	"原声带":                             true,
	"soundtrack":                      true,
	"ost":                             true,
	"originalsoundtrack":              true,
	"originalmotionpicturesoundtrack": true,
}

// IsCompilationArtist reports whether name represents a generic compilation or
// soundtrack album-artist placeholder (e.g. "Various Artists", "群星", "VA").
func IsCompilationArtist(name string) bool {
	return compilationArtistMarkers[normalizeMatchText(name)]
}

// BuildLocalTracklist sorts local audio tracks deterministically by
// (disc_number, track_number, filename), fills missing track numbers sequentially
// per disc, and returns both the resolved tracks and PopTrackDTO-compatible
// tracklist_json.
func BuildLocalTracklist(inputs []LocalAudioTrackInput) ([]LocalAudioTrackResult, string, error) {
	return BuildLocalTracklistWithAlbumArtist(inputs, "")
}

// BuildLocalTracklistWithAlbumArtist behaves like BuildLocalTracklist and also
// emits ArchiveTrack.Artist when the album is a compilation or a track's artist
// differs from the album artist, keeping solo albums lean.
func BuildLocalTracklistWithAlbumArtist(inputs []LocalAudioTrackInput, albumArtist string) ([]LocalAudioTrackResult, string, error) {
	if len(inputs) == 0 {
		return []LocalAudioTrackResult{}, "", nil
	}

	refAlbumArtist := strings.TrimSpace(albumArtist)
	if refAlbumArtist == "" {
		for _, in := range inputs {
			if aa := strings.TrimSpace(in.AlbumArtist); aa != "" {
				refAlbumArtist = aa
				break
			}
		}
	}
	normRefAlbumArtist := normalizeMatchText(refAlbumArtist)
	refIsCompilation := IsCompilationArtist(refAlbumArtist)

	distinctTrackArtists := make(map[string]bool)
	for _, in := range inputs {
		ta := strings.TrimSpace(in.Artist)
		if ta == "" || IsCompilationArtist(ta) {
			continue
		}
		distinctTrackArtists[normalizeMatchText(ta)] = true
	}

	type normalized struct {
		disc     int
		track    int
		hasTrack bool
		title    string
		artist   string
		duration string
		fileName string
		relPath  string
		rawTags  map[string]string
	}
	items := make([]normalized, 0, len(inputs))
	for _, in := range inputs {
		disc := in.DiscNumber
		if disc <= 0 {
			disc = 1
		}
		track := in.TrackNumber
		hasTrack := track > 0
		if track < 0 {
			track = 0
		}
		fileName := in.FileName
		if fileName == "" && in.RelPath != "" {
			fileName = path.Base(strings.ReplaceAll(in.RelPath, "\\", "/"))
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			stem := strings.TrimSpace(strings.TrimSuffix(fileName, path.Ext(fileName)))
			if stem != "" {
				title = stem
			} else {
				title = fileName
			}
		}
		trArtist := strings.TrimSpace(in.Artist)
		emitArtist := ""
		if trArtist != "" && !IsCompilationArtist(trArtist) {
			normTr := normalizeMatchText(trArtist)
			if refIsCompilation ||
				(normRefAlbumArtist != "" && normTr != normRefAlbumArtist) ||
				(normRefAlbumArtist == "" && len(distinctTrackArtists) >= 2) {
				emitArtist = trArtist
			}
		}
		items = append(items, normalized{
			disc:     disc,
			track:    track,
			hasTrack: hasTrack,
			title:    title,
			artist:   emitArtist,
			duration: FormatTrackDuration(in.DurationSec),
			fileName: fileName,
			relPath:  in.RelPath,
			rawTags:  in.RawTags,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.disc != b.disc {
			return a.disc < b.disc
		}
		if a.hasTrack != b.hasTrack {
			return a.hasTrack
		}
		if a.track != b.track {
			return a.track < b.track
		}
		la, lb := strings.ToLower(a.fileName), strings.ToLower(b.fileName)
		if la != lb {
			return la < lb
		}
		if a.fileName != b.fileName {
			return a.fileName < b.fileName
		}
		return a.relPath < b.relPath
	})

	maxTrackByDisc := make(map[int]int)
	results := make([]LocalAudioTrackResult, 0, len(items))
	archiveTracks := make([]ArchiveTrack, 0, len(items))
	for _, it := range items {
		trackNum := it.track
		if trackNum <= 0 {
			maxTrackByDisc[it.disc]++
			trackNum = maxTrackByDisc[it.disc]
		} else if trackNum > maxTrackByDisc[it.disc] {
			maxTrackByDisc[it.disc] = trackNum
		}
		at := ArchiveTrack{
			DiscNumber:  it.disc,
			TrackNumber: trackNum,
			Title:       it.title,
			Artist:      it.artist,
			Duration:    it.duration,
		}
		archiveTracks = append(archiveTracks, at)
		results = append(results, LocalAudioTrackResult{
			ArchiveTrack: at,
			FileName:     it.fileName,
			RelPath:      it.relPath,
			RawTags:      it.rawTags,
		})
	}

	b, err := json.Marshal(archiveTracks)
	if err != nil {
		return nil, "", fmt.Errorf("marshal local tracklist json: %w", err)
	}
	return results, string(b), nil
}

// ShouldOverwriteLocalTracklist guards existing external archives (such as
// musicbrainz:* or discogs:*). Only empty tracklists or tracklists previously
// derived from local_audio may be written by offline sync.
func ShouldOverwriteLocalTracklist(existingTracklistJSON, existingArchiveSource string) bool {
	src := strings.TrimSpace(existingArchiveSource)
	if src == ArchiveSourceLocalAudio {
		return true
	}
	if src != "" {
		return false
	}
	tl := strings.TrimSpace(existingTracklistJSON)
	return tl == "" || tl == "[]" || tl == "null"
}
