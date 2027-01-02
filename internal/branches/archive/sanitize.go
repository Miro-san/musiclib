package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// MaxSegmentBytes is the single path segment UTF-8 byte limit shared across
// archive naming and hygiene checks (ext4 / APFS / SMB safe ceiling).
const MaxSegmentBytes = 255

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func splitBaseExt(name string) (stem, ext string) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return name, ""
	}
	return name[:dot], name[dot:]
}

func hasForbiddenSegmentChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return true
		}
	}
	return false
}

// truncateUTF8Bytes trims s on a valid UTF-8 rune boundary so its byte length
// does not exceed limit.
func truncateUTF8Bytes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	bytes := 0
	for i, r := range s {
		rl := utf8.RuneLen(r)
		if rl < 0 {
			rl = 1
		}
		if bytes+rl > limit {
			return s[:i]
		}
		bytes += rl
	}
	return s
}

// SanitizeFileName checks and normalizes a single file name (stem + optional
// extension) using SanitizeSegment, Windows reserved-name protection, trailing
// dot/space trimming, and UTF-8 rune-safe truncation to maxBytes (defaulting
// to MaxSegmentBytes). Overlong names receive a deterministic "~{sha256[:6]}"
// suffix so distinct long titles do not collide after truncation.
func SanitizeFileName(name string, maxBytes int) (sanitized string, changed bool, reasons []string) {
	if maxBytes <= 0 {
		maxBytes = MaxSegmentBytes
	}
	stem, ext := splitBaseExt(name)
	cleanStem := SanitizeSegment(stem, "Unknown")
	if hasForbiddenSegmentChars(stem) || hasForbiddenSegmentChars(ext) {
		reasons = append(reasons, "illegal_chars")
	}
	if cleanStem != stem {
		trimmed := strings.Trim(stem, " .")
		if trimmed != stem {
			reasons = append(reasons, "trailing_dot_or_space")
		} else if len(reasons) == 0 {
			reasons = append(reasons, "invalid_segment")
		}
	}
	cleanExt := ext
	if ext != "" && hasForbiddenSegmentChars(ext) {
		cleanExt = "." + SanitizeSegment(strings.TrimPrefix(ext, "."), "bin")
	}
	if windowsReservedNames[strings.ToUpper(cleanStem)] {
		cleanStem += "_"
		reasons = append(reasons, "windows_reserved_name")
	}
	sanitized = cleanStem + cleanExt
	if len(sanitized) > maxBytes {
		sum := sha256.Sum256([]byte(name))
		suffix := "~" + hex.EncodeToString(sum[:])[:6]
		budget := maxBytes - len(suffix) - len(cleanExt)
		if budget < 0 {
			cleanExt = ""
			cleanStem = sanitized
			budget = maxBytes - len(suffix)
			if budget < 0 {
				budget = 0
			}
		}
		truncStem := strings.TrimRight(truncateUTF8Bytes(cleanStem, budget), " .")
		if truncStem == "" && budget > 0 {
			truncStem = "u"
		}
		sanitized = truncStem + suffix + cleanExt
		if len(sanitized) > maxBytes {
			sanitized = truncateUTF8Bytes(sanitized, maxBytes)
		}
		reasons = append(reasons, "exceeds_max_bytes")
	}
	changed = sanitized != name
	return sanitized, changed, reasons
}
