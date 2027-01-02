package tidy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// CUESheet is a pure parsed representation of a standard CD CUE sheet.
type CUESheet struct {
	Title     string    `json:"title,omitempty"`
	Performer string    `json:"performer,omitempty"`
	Date      string    `json:"date,omitempty"`
	Genre     string    `json:"genre,omitempty"`
	DiscID    string    `json:"disc_id,omitempty"`
	Comment   string    `json:"comment,omitempty"`
	Files     []CUEFile `json:"files"`
}

// CUEFile represents one FILE "<name>" <type> section inside a CUE sheet.
type CUEFile struct {
	FileName string     `json:"file_name"`
	FileType string     `json:"file_type,omitempty"`
	Tracks   []CUETrack `json:"tracks"`
}

// CUETrack represents one TRACK NN AUDIO entry inside a CUEFile.
type CUETrack struct {
	Number    int          `json:"number"`
	Title     string       `json:"title,omitempty"`
	Performer string       `json:"performer,omitempty"`
	Index00   *CUETimecode `json:"index_00,omitempty"`
	Index01   *CUETimecode `json:"index_01,omitempty"`
}

// CUETimecode holds MM:SS:FF (75 CD frames per second).
type CUETimecode struct {
	Minutes int `json:"minutes"`
	Seconds int `json:"seconds"`
	Frames  int `json:"frames"`
}

// TotalFrames returns the absolute 75-fps CD frame offset.
func (tc CUETimecode) TotalFrames() int64 {
	return (int64(tc.Minutes)*60+int64(tc.Seconds))*75 + int64(tc.Frames)
}

// SampleOffset converts MM:SS:FF into an exact integer sample offset at sampleRate.
func (tc CUETimecode) SampleOffset(sampleRate int) (int64, error) {
	if sampleRate <= 0 {
		return 0, fmt.Errorf("invalid sample rate: %d", sampleRate)
	}
	frames := tc.TotalFrames()
	num := frames * int64(sampleRate)
	if num%75 == 0 {
		return num / 75, nil
	}
	return int64(math.Round(float64(num) / 75.0)), nil
}

// CUETrackSlice is one validated sample-accurate track range produced by Scheme A
// (EAC/XLD standard: Track 1 of each FILE begins at sample 0 so any Track 1
// pregap is preserved inside Track 1, guaranteeing 0-sample total alignment and
// bit-exact concatenated PCM equality against the source image).
type CUETrackSlice struct {
	FileName    string
	TrackNumber int
	TrackTotal  int
	Title       string
	Performer   string
	StartSample int64
	EndSample   int64
}

// cp1252Extra maps Windows-1252 bytes 0x80..0x9F to Unicode code points.
var cp1252Extra = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}

// DecodeCUEText decodes raw CUE bytes supporting UTF-8, UTF-8 BOM, UTF-16 LE/BE
// BOM, and Windows-1252 fallback without third-party dependencies.
func DecodeCUEText(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("empty CUE file")
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		rest := raw[3:]
		if !utf8.Valid(rest) {
			return "", errors.New("CUE file has UTF-8 BOM but contains invalid UTF-8 bytes")
		}
		return string(rest), nil
	}
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		return decodeUTF16(raw[2:], binary.LittleEndian)
	}
	if bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		return decodeUTF16(raw[2:], binary.BigEndian)
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", errors.New("CUE file contains NUL bytes without UTF-16 BOM; please convert to UTF-8")
	}
	if utf8.Valid(raw) {
		return string(raw), nil
	}
	if looksLikeDoubleByteCJK(raw) {
		return "", errors.New("CUE file appears to use a legacy non-UTF-8 CJK encoding (e.g. GBK/Shift-JIS); please convert the .cue file to UTF-8")
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, c := range raw {
		if c < 0x80 {
			b.WriteByte(c)
		} else if c < 0xA0 {
			b.WriteRune(cp1252Extra[c-0x80])
		} else {
			b.WriteRune(rune(c))
		}
	}
	return b.String(), nil
}

func decodeUTF16(b []byte, order binary.ByteOrder) (string, error) {
	if len(b)%2 != 0 {
		return "", errors.New("odd byte length in UTF-16 CUE file")
	}
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = order.Uint16(b[i*2:])
	}
	return string(utf16.Decode(u16)), nil
}

func looksLikeDoubleByteCJK(raw []byte) bool {
	pairs := 0
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] >= 0x81 && raw[i] <= 0xFE && raw[i+1] >= 0x80 {
			pairs++
			i++
		}
	}
	return pairs >= 3
}

// ParseCUE parses a CUE sheet from raw bytes.
func ParseCUE(raw []byte) (CUESheet, error) {
	text, err := DecodeCUEText(raw)
	if err != nil {
		return CUESheet{}, err
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var sheet CUESheet
	var curFile *CUEFile
	var curTrack *CUETrack

	lines := strings.Split(text, "\n")
	for lineNo, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		cmd, rest := splitCUECommand(line)
		switch strings.ToUpper(cmd) {
		case "REM":
			subCmd, subVal := splitCUECommand(rest)
			val := unquoteCUE(subVal)
			switch strings.ToUpper(subCmd) {
			case "DATE":
				if sheet.Date == "" {
					sheet.Date = val
				}
			case "GENRE":
				if sheet.Genre == "" {
					sheet.Genre = val
				}
			case "DISCID":
				if sheet.DiscID == "" {
					sheet.DiscID = val
				}
			case "COMMENT":
				if sheet.Comment == "" {
					sheet.Comment = val
				}
			}
		case "PERFORMER":
			val := unquoteCUE(rest)
			if curTrack != nil {
				curTrack.Performer = val
			} else if curFile == nil {
				sheet.Performer = val
			}
		case "TITLE":
			val := unquoteCUE(rest)
			if curTrack != nil {
				curTrack.Title = val
			} else if curFile == nil {
				sheet.Title = val
			}
		case "FILE":
			fname, ftype, ferr := parseCUEFileArgs(rest)
			if ferr != nil {
				return CUESheet{}, fmt.Errorf("cue line %d: %w", lineNo+1, ferr)
			}
			sheet.Files = append(sheet.Files, CUEFile{
				FileName: fname,
				FileType: ftype,
			})
			curFile = &sheet.Files[len(sheet.Files)-1]
			curTrack = nil
		case "TRACK":
			if curFile == nil {
				return CUESheet{}, fmt.Errorf("cue line %d: TRACK before FILE", lineNo+1)
			}
			fields := strings.Fields(rest)
			if len(fields) < 2 {
				return CUESheet{}, fmt.Errorf("cue line %d: malformed TRACK %q", lineNo+1, rest)
			}
			num, nerr := strconv.Atoi(fields[0])
			if nerr != nil || num <= 0 {
				return CUESheet{}, fmt.Errorf("cue line %d: invalid TRACK number %q", lineNo+1, fields[0])
			}
			if !strings.EqualFold(fields[1], "AUDIO") {
				curTrack = nil
				continue
			}
			curFile.Tracks = append(curFile.Tracks, CUETrack{Number: num})
			curTrack = &curFile.Tracks[len(curFile.Tracks)-1]
		case "INDEX":
			if curTrack == nil {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) < 2 {
				return CUESheet{}, fmt.Errorf("cue line %d: malformed INDEX %q", lineNo+1, rest)
			}
			idxNum, ierr := strconv.Atoi(fields[0])
			if ierr != nil {
				return CUESheet{}, fmt.Errorf("cue line %d: invalid INDEX number %q", lineNo+1, fields[0])
			}
			tc, terr := parseCUETimecode(fields[1])
			if terr != nil {
				return CUESheet{}, fmt.Errorf("cue line %d: %w", lineNo+1, terr)
			}
			switch idxNum {
			case 0:
				curTrack.Index00 = &tc
			case 1:
				curTrack.Index01 = &tc
			}
		}
	}

	totalTracks := 0
	for _, f := range sheet.Files {
		for _, tr := range f.Tracks {
			if tr.Index01 == nil {
				return CUESheet{}, fmt.Errorf("cue track %02d (%q) missing INDEX 01", tr.Number, tr.Title)
			}
			totalTracks++
		}
	}
	if len(sheet.Files) == 0 || totalTracks == 0 {
		return CUESheet{}, errors.New("cue contains no FILE/AUDIO TRACK entries")
	}
	return sheet, nil
}

// ComputeTrackSampleRanges computes Scheme A sample ranges for every track in
// sheet: Track 1 of each FILE begins at sample 0 (retaining any leading pregap
// inside Track 1), Track k>1 begins at its INDEX 01, and each track ends at the
// next track's INDEX 01 (or the FILE's totalSamples for the final track).
func ComputeTrackSampleRanges(sheet CUESheet, totalSamplesByFile map[string]int64, sampleRateByFile map[string]int) ([]CUETrackSlice, error) {
	totalTracks := 0
	for _, f := range sheet.Files {
		totalTracks += len(f.Tracks)
	}
	if totalTracks == 0 {
		return nil, errors.New("cue sheet has 0 audio tracks")
	}

	var out []CUETrackSlice
	for _, f := range sheet.Files {
		if len(f.Tracks) == 0 {
			continue
		}
		totalSamples, ok := totalSamplesByFile[f.FileName]
		if !ok || totalSamples <= 0 {
			return nil, fmt.Errorf("missing total sample count for cue FILE %q", f.FileName)
		}
		sr := sampleRateByFile[f.FileName]
		if sr <= 0 {
			return nil, fmt.Errorf("missing sample rate for cue FILE %q", f.FileName)
		}

		index01Offsets := make([]int64, len(f.Tracks))
		for i, tr := range f.Tracks {
			if tr.Index01 == nil {
				return nil, fmt.Errorf("cue track %02d missing INDEX 01", tr.Number)
			}
			off, err := tr.Index01.SampleOffset(sr)
			if err != nil {
				return nil, err
			}
			if off < 0 || off >= totalSamples {
				return nil, fmt.Errorf("cue track %02d INDEX 01 sample offset %d out of range [0, %d)", tr.Number, off, totalSamples)
			}
			if i > 0 && off <= index01Offsets[i-1] {
				return nil, fmt.Errorf("cue track %02d INDEX 01 (%d) is not after previous track (%d)", tr.Number, off, index01Offsets[i-1])
			}
			index01Offsets[i] = off
		}

		var fileSum int64
		for i, tr := range f.Tracks {
			start := index01Offsets[i]
			if i == 0 {
				// Scheme A (EAC/XLD): absorb Track 1 leading pregap into Track 1.
				start = 0
			}
			end := totalSamples
			if i+1 < len(f.Tracks) {
				end = index01Offsets[i+1]
			}
			if end <= start {
				return nil, fmt.Errorf("cue track %02d has empty sample range [%d, %d)", tr.Number, start, end)
			}
			perf := strings.TrimSpace(tr.Performer)
			if perf == "" {
				perf = strings.TrimSpace(sheet.Performer)
			}
			title := strings.TrimSpace(tr.Title)
			if title == "" {
				title = fmt.Sprintf("Track %02d", tr.Number)
			}
			out = append(out, CUETrackSlice{
				FileName:    f.FileName,
				TrackNumber: tr.Number,
				TrackTotal:  totalTracks,
				Title:       title,
				Performer:   perf,
				StartSample: start,
				EndSample:   end,
			})
			fileSum += end - start
		}
		if fileSum != totalSamples {
			return nil, fmt.Errorf("cue sample sum mismatch for %q: sum=%d total=%d", f.FileName, fileSum, totalSamples)
		}
	}
	return out, nil
}

// ResolveCUEAudioFileName resolves a CUE FILE directive safely to an existing
// regular audio file in the album directory without allowing path traversal.
func ResolveCUEAudioFileName(declared string, availableAudio []string) (string, error) {
	decl := strings.TrimSpace(strings.ReplaceAll(declared, "\\", "/"))
	if decl == "" {
		return "", errors.New("empty CUE FILE name")
	}
	if strings.HasPrefix(decl, "/") || strings.Contains(decl, "..") {
		return "", fmt.Errorf("unsafe CUE FILE path %q", declared)
	}
	base := path.Base(decl)
	for _, a := range availableAudio {
		if a == decl || a == base {
			return a, nil
		}
	}
	for _, a := range availableAudio {
		if strings.EqualFold(a, decl) || strings.EqualFold(a, base) {
			return a, nil
		}
	}
	declStem := strings.TrimSuffix(base, path.Ext(base))
	var stemMatches []string
	for _, a := range availableAudio {
		aStem := strings.TrimSuffix(path.Base(a), path.Ext(a))
		if strings.EqualFold(aStem, declStem) {
			stemMatches = append(stemMatches, a)
		}
	}
	if len(stemMatches) == 1 {
		return stemMatches[0], nil
	}
	if len(availableAudio) == 1 {
		return availableAudio[0], nil
	}
	return "", fmt.Errorf("cue FILE %q does not match any audio file in album directory", declared)
}

func splitCUECommand(line string) (string, string) {
	idx := strings.IndexAny(line, " \t")
	if idx < 0 {
		return line, ""
	}
	return line[:idx], strings.TrimSpace(line[idx+1:])
}

func unquoteCUE(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseCUEFileArgs(rest string) (string, string, error) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", errors.New("empty FILE directive")
	}
	if rest[0] == '"' {
		end := strings.IndexByte(rest[1:], '"')
		if end < 0 {
			return "", "", fmt.Errorf("unterminated quoted FILE %q", rest)
		}
		fname := rest[1 : 1+end]
		ftype := strings.TrimSpace(rest[2+end:])
		return fname, ftype, nil
	}
	fields := strings.Fields(rest)
	if len(fields) == 1 {
		return fields[0], "", nil
	}
	return fields[0], fields[1], nil
}

func parseCUETimecode(s string) (CUETimecode, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return CUETimecode{}, fmt.Errorf("invalid CUE timecode %q (want MM:SS:FF)", s)
	}
	m, err1 := strconv.Atoi(parts[0])
	sec, err2 := strconv.Atoi(parts[1])
	fr, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || m < 0 || sec < 0 || sec >= 60 || fr < 0 || fr >= 75 {
		return CUETimecode{}, fmt.Errorf("invalid CUE timecode %q", s)
	}
	return CUETimecode{Minutes: m, Seconds: sec, Frames: fr}, nil
}
