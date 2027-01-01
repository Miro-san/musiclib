package gallery

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// SearchQueryPlan describes how a raw user search string should be executed
// against gallery_search_fts (either FTS5 trigram MATCH or parameterized LIKE
// fallback for 1-2 rune tokens such as "命运", "月光", "贝五").
type SearchQueryPlan struct {
	Raw             string     `json:"raw"`
	Normalized      string     `json:"normalized"`
	Tokens          []string   `json:"tokens"`
	UseFTSMatch     bool       `json:"use_fts_match"`
	FTSMatchExpr    string     `json:"fts_match_expr"`
	LikeTokenGroups [][]string `json:"like_token_groups"`
}

// SearchDocFields holds the indexed text columns for matched-field classification.
type SearchDocFields struct {
	PrimaryText string
	AliasText   string
	CatalogText string
	PeopleText  string
	ExtraText   string
}

var (
	catalogPrefixRe = regexp.MustCompile(`^(k|kv|op|bwv|d|rv|hwv|hob|s|woo|l|m|sz|fp)$`)
	kochelKRe       = regexp.MustCompile(`^k([0-9]+[a-z]?)$`)
	kochelKVRe      = regexp.MustCompile(`^kv([0-9]+[a-z]?)$`)
)

// FoldSearchDiacritics folds Latin diacritics and ligatures to plain ASCII
// (e.g. "Dvořák" -> "Dvorak", "Bartók" -> "Bartok", "Saint-Saëns" -> "Saint-Saens",
// "Lutosławski" -> "Lutoslawski") while leaving CJK, Japanese kana, and Hangul intact.
func FoldSearchDiacritics(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch r {
		case 'ł', 'Ł':
			b.WriteRune('l')
			continue
		case 'ø', 'Ø':
			b.WriteRune('o')
			continue
		case 'đ', 'Đ':
			b.WriteRune('d')
			continue
		case 'ß':
			b.WriteString("ss")
			continue
		case 'æ', 'Æ':
			b.WriteString("ae")
			continue
		case 'œ', 'Œ':
			b.WriteString("oe")
			continue
		case 'þ', 'Þ':
			b.WriteString("th")
			continue
		}
		if r < 128 || !unicode.Is(unicode.Latin, r) {
			b.WriteRune(r)
			continue
		}
		for _, dr := range norm.NFD.String(string(r)) {
			if !unicode.Is(unicode.Mn, dr) {
				b.WriteRune(dr)
			}
		}
	}
	return b.String()
}

// NormalizeCatalogNorm folds Latin diacritics, lowercases, and strips whitespace
// and punctuation, keeping only unicode letters and digits (e.g. "K. 448" -> "k448",
// "DG 447 401-2" -> "dg4474012", "Dvořák" -> "dvorak").
func NormalizeCatalogNorm(raw string) string {
	folded := FoldSearchDiacritics(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range strings.ToLower(folded) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ExpandCatalogTokens returns deduplicated lowercase variants for a catalog
// identifier, including Mozart Köchel K./KV equivalence (k448 <-> kv448).
func ExpandCatalogTokens(raw string) []string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return nil
	}
	norm := NormalizeCatalogNorm(trimmed)
	seen := make(map[string]bool, 4)
	out := make([]string, 0, 4)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	add(norm)
	if m := kochelKRe.FindStringSubmatch(norm); len(m) == 2 {
		add("kv" + m[1])
	} else if m := kochelKVRe.FindStringSubmatch(norm); len(m) == 2 {
		add("k" + m[1])
	}
	if len(out) == 0 {
		add(trimmed)
	}
	return out
}

// BuildSearchQueryPlan converts a raw query string into an execution plan for
// SQLite FTS5 trigram search with automatic LIKE fallback for 1-2 rune tokens.
func BuildSearchQueryPlan(raw string) SearchQueryPlan {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return SearchQueryPlan{}
	}

	parts := strings.Fields(trimmed)
	tokens := make([]string, 0, len(parts))
	for i := 0; i < len(parts); i++ {
		cur := parts[i]
		curPrefix := strings.TrimRight(strings.Trim(strings.ToLower(cur), "\"'“”()[]"), ".")
		if i+1 < len(parts) && catalogPrefixRe.MatchString(curPrefix) {
			nextNorm := NormalizeCatalogNorm(parts[i+1])
			if nextNorm != "" && nextNorm[0] >= '0' && nextNorm[0] <= '9' {
				tokens = append(tokens, curPrefix+nextNorm)
				i++
				continue
			}
		}
		norm := NormalizeCatalogNorm(cur)
		if norm == "" {
			norm = strings.ToLower(cur)
		}
		if norm != "" {
			tokens = append(tokens, norm)
		}
	}

	if len(tokens) == 0 {
		return SearchQueryPlan{Raw: trimmed}
	}

	useFTS := true
	likeGroups := make([][]string, 0, len(tokens))
	ftsParts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		equiv := ExpandCatalogTokens(tok)
		if len(equiv) == 0 {
			equiv = []string{tok}
		}
		likeGroups = append(likeGroups, equiv)

		// Trigram tokenizer only indexes substrings of length >= 3 runes.
		// If any effective token is shorter than 3 runes, fall back to LIKE.
		groupCanUseFTS := true
		for _, eq := range equiv {
			if utf8.RuneCountInString(eq) < 3 {
				groupCanUseFTS = false
				break
			}
		}
		if !groupCanUseFTS {
			useFTS = false
			continue
		}
		if len(equiv) == 1 {
			ftsParts = append(ftsParts, quoteFTS5Term(equiv[0]))
		} else {
			quoted := make([]string, 0, len(equiv))
			for _, eq := range equiv {
				quoted = append(quoted, quoteFTS5Term(eq))
			}
			ftsParts = append(ftsParts, "("+strings.Join(quoted, " OR ")+")")
		}
	}

	plan := SearchQueryPlan{
		Raw:             trimmed,
		Normalized:      strings.Join(tokens, " "),
		Tokens:          tokens,
		UseFTSMatch:     useFTS,
		LikeTokenGroups: likeGroups,
	}
	if useFTS {
		plan.FTSMatchExpr = strings.Join(ftsParts, " AND ")
	}
	return plan
}

// ClassifyMatchedField returns a short field hint describing where a query
// matched within a document's indexed text fields.
func ClassifyMatchedField(plan SearchQueryPlan, doc SearchDocFields) string {
	if len(plan.LikeTokenGroups) == 0 {
		return "title"
	}
	checkField := func(text string) bool {
		if strings.TrimSpace(text) == "" {
			return false
		}
		lower := strings.ToLower(text)
		norm := NormalizeCatalogNorm(text)
		for _, group := range plan.LikeTokenGroups {
			for _, eq := range group {
				if strings.Contains(lower, eq) || strings.Contains(norm, eq) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case checkField(doc.CatalogText):
		return "catalog"
	case checkField(doc.PrimaryText):
		return "title"
	case checkField(doc.AliasText):
		return "alias"
	case checkField(doc.PeopleText):
		return "people"
	case checkField(doc.ExtraText):
		return "edition"
	default:
		return "title"
	}
}

func quoteFTS5Term(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}
