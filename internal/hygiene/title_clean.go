package hygiene

import (
	"regexp"
	"strings"
)

var (
	// Matches compound bit/sample-rate specs such as "24/48", "24_48", "24-96",
	// "16/44.1", "24bit-96kHz", "24-bit/48kHz", "24 bit / 192 kHz".
	specPairPattern = regexp.MustCompile(`(?i)^(?:16|24|32)(?:\s*-?\s*bit)?\s*[/_\-]\s*(?:44(?:\.1)?|48|88(?:\.2)?|96|176(?:\.4)?|192|352(?:\.8)?|384)(?:\s*khz)?$`)
	// Matches standalone bit-depth tokens: "16bit", "24-bit", "24 bit", "32bit".
	specBitPattern = regexp.MustCompile(`(?i)^(?:16|24|32)\s*-?\s*bit$`)
	// Matches standalone sample-rate tokens: "44.1kHz", "48kHz", "96 kHz", "192kHz", "44100Hz".
	specRatePattern = regexp.MustCompile(`(?i)^(?:(?:44(?:\.1)?|48|88(?:\.2)?|96|176(?:\.4)?|192|352(?:\.8)?|384)\s*khz|(?:44100|48000|88200|96000|176400|192000|352800|384000)\s*hz)$`)
	// Pre-normalizes multi-word spec tokens before whitespace/delimiter splitting.
	specCompoundNormPattern = regexp.MustCompile(`(?i)(?:(?:16|24|32)(?:\s*-?\s*bit)?\s*[/_\-]\s*(?:44(?:\.1)?|48|88(?:\.2)?|96|176(?:\.4)?|192|352(?:\.8)?|384)(?:\s*khz)?|(?:16|24|32)\s*-?\s*bit|(?:44(?:\.1)?|48|88(?:\.2)?|96|176(?:\.4)?|192|352(?:\.8)?|384)\s*khz|(?:44100|48000|88200|96000|176400|192000|352800|384000)\s*hz|hi[\s_-]?res|web[\s_-]?flac|cd[\s_-]?flac|sacd[\s_-]?iso)`)
)

var specKeywordSet = map[string]bool{
	"flac":     true,
	"alac":     true,
	"wav":      true,
	"ape":      true,
	"aiff":     true,
	"aif":      true,
	"dsd":      true,
	"dsd64":    true,
	"dsd128":   true,
	"dsd256":   true,
	"dsd512":   true,
	"dsf":      true,
	"dff":      true,
	"mqa":      true,
	"hi-res":   true,
	"hires":    true,
	"hi_res":   true,
	"lossless": true,
	"pcm":      true,
	"dxd":      true,
	"web-flac": true,
	"cd-flac":  true,
	"sacd-iso": true,
}

// CleanAlbumTitleSpecSuffix strips trailing parenthetical (...) or bracketed
// [...] audio-format/bit-depth/sample-rate noise suffixes (case-insensitive)
// such as "(24/48)", "(24_48)", "(24-96)", "[24bit-96kHz]", "[FLAC]",
// "[Hi-Res]", "[DSD64]", "[MQA]".
//
// Strict whitelist policy: a trailing bracketed group is stripped ONLY when
// EVERY token inside it is a recognized audio-spec token. Musical or edition
// suffixes such as "(Deluxe)", "(Remastered)", "(Reimagined)", "(Live)",
// "(Acoustic)", "(Bonus Track Version)", "(20th Anniversary)", "- Single",
// year parentheses, or "(GZS-1133, 24k DCC Gold Disc)" are strictly preserved.
func CleanAlbumTitleSpecSuffix(raw string) string {
	orig := strings.TrimSpace(raw)
	if orig == "" {
		return ""
	}
	cur := orig
	for {
		trimmed := strings.TrimRight(cur, " \t")
		if len(trimmed) < 3 {
			break
		}
		last := trimmed[len(trimmed)-1]
		var open byte
		switch last {
		case ')':
			open = '('
		case ']':
			open = '['
		default:
			return cur
		}
		openIdx := strings.LastIndexByte(trimmed[:len(trimmed)-1], open)
		if openIdx <= 0 {
			break
		}
		inner := trimmed[openIdx+1 : len(trimmed)-1]
		if strings.ContainsAny(inner, "()[]") {
			break
		}
		if !isPureAudioSpecGroup(inner) {
			break
		}
		before := strings.TrimRight(trimmed[:openIdx], " \t")
		if before == "" {
			break
		}
		cur = before
	}
	return cur
}

func isPureAudioSpecGroup(inner string) bool {
	s := strings.TrimSpace(inner)
	if s == "" {
		return false
	}
	matchedAny := false
	rest := specCompoundNormPattern.ReplaceAllStringFunc(s, func(m string) string {
		matchedAny = true
		return " "
	})
	tokens := strings.FieldsFunc(rest, func(r rune) bool {
		switch r {
		case ' ', '\t', '/', '_', '-', ',', '·', '+', ';', '|':
			return true
		default:
			return false
		}
	})
	for _, tok := range tokens {
		low := strings.ToLower(strings.TrimSpace(tok))
		if low == "" {
			continue
		}
		if specKeywordSet[low] || specPairPattern.MatchString(low) || specBitPattern.MatchString(low) || specRatePattern.MatchString(low) {
			matchedAny = true
			continue
		}
		return false
	}
	return matchedAny
}
