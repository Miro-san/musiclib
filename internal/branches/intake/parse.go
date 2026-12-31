package intake

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// ErrInvalidIntakeInput is returned when an intake_item/v1 payload fails validation.
var ErrInvalidIntakeInput = errors.New("intake: invalid input")

const (
	defaultDecidedBy = "owner"
	defaultReason    = "intake: physical collection add"
)

var (
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	dataURIPattern = regexp.MustCompile(`(?is)^data:image/[a-z0-9.+-]+;base64,`)
	validRelTypes  = map[string]bool{
		"studio":      true,
		"live":        true,
		"compilation": true,
		"ep":          true,
		"single":      true,
		"soundtrack":  true,
	}
)

// ParseIntakeItems parses a single intake_item/v1 JSON object, a JSON array,
// an {"items":[...]} envelope, or NDJSON lines.
func ParseIntakeItems(raw []byte) ([]IntakeItem, bool, error) {
	trimmed := bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 {
		return nil, false, fmt.Errorf("%w: empty intake payload", ErrInvalidIntakeInput)
	}

	if trimmed[0] == '[' {
		var items []IntakeItem
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		if err := dec.Decode(&items); err != nil {
			return nil, false, fmt.Errorf("%w: decode intake array: %v", ErrInvalidIntakeInput, err)
		}
		if err := ensureEOF(dec); err != nil {
			return nil, false, fmt.Errorf("%w: trailing data after intake array: %v", ErrInvalidIntakeInput, err)
		}
		if len(items) == 0 {
			return nil, false, fmt.Errorf("%w: intake item list is empty", ErrInvalidIntakeInput)
		}
		return items, true, nil
	}

	if trimmed[0] == '{' {
		// Check for single JSON object vs NDJSON stream.
		var rawObj map[string]json.RawMessage
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		if err := dec.Decode(&rawObj); err != nil {
			return nil, false, fmt.Errorf("%w: decode intake object: %v", ErrInvalidIntakeInput, err)
		}
		if err := ensureEOF(dec); err != nil {
			// Multiple JSON values -> parse line-by-line as NDJSON.
			return parseNDJSON(trimmed)
		}

		// Envelope {"items": [...]} without top-level artist/title.
		if itemsRaw, hasItems := rawObj["items"]; hasItems {
			_, hasArtist := rawObj["artist"]
			_, hasTitle := rawObj["title"]
			if !hasArtist && !hasTitle && len(bytes.TrimSpace(itemsRaw)) > 0 && bytes.TrimSpace(itemsRaw)[0] == '[' {
				var env struct {
					Items []IntakeItem `json:"items"`
				}
				if err := json.Unmarshal(trimmed, &env); err != nil {
					return nil, false, fmt.Errorf("%w: decode intake envelope: %v", ErrInvalidIntakeInput, err)
				}
				if len(env.Items) == 0 {
					return nil, false, fmt.Errorf("%w: intake item list is empty", ErrInvalidIntakeInput)
				}
				return env.Items, true, nil
			}
		}

		var single IntakeItem
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, false, fmt.Errorf("%w: decode intake item: %v", ErrInvalidIntakeInput, err)
		}
		return []IntakeItem{single}, false, nil
	}

	return nil, false, fmt.Errorf("%w: expected JSON object, array, or NDJSON", ErrInvalidIntakeInput)
}

func parseNDJSON(trimmed []byte) ([]IntakeItem, bool, error) {
	lines := strings.Split(string(trimmed), "\n")
	items := make([]IntakeItem, 0, len(lines))
	for i, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		var item IntakeItem
		dec := json.NewDecoder(strings.NewReader(l))
		if err := dec.Decode(&item); err != nil {
			return nil, false, fmt.Errorf("%w: decode NDJSON line %d: %v", ErrInvalidIntakeInput, i+1, err)
		}
		if err := ensureEOF(dec); err != nil {
			return nil, false, fmt.Errorf("%w: trailing data on NDJSON line %d: %v", ErrInvalidIntakeInput, i+1, err)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, false, fmt.Errorf("%w: intake item list is empty", ErrInvalidIntakeInput)
	}
	return items, true, nil
}

func ensureEOF(dec *json.Decoder) error {
	var extra any
	err := dec.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("unexpected extra JSON value")
}

// ValidateAndNormalizeItem validates and trims an IntakeItem. When
// requireIdempotencyKey is true, IdempotencyKey must be non-empty.
func ValidateAndNormalizeItem(in IntakeItem, requireIdempotencyKey bool) (IntakeItem, error) {
	out := in
	out.Schema = strings.TrimSpace(in.Schema)
	if out.Schema == "" {
		out.Schema = SchemaIntakeItemV1
	} else if out.Schema != SchemaIntakeItemV1 {
		return IntakeItem{}, fmt.Errorf("%w: unsupported schema %q (expected %q)", ErrInvalidIntakeInput, out.Schema, SchemaIntakeItemV1)
	}

	out.Artist = strings.TrimSpace(in.Artist)
	out.Title = strings.TrimSpace(in.Title)
	if out.Artist == "" {
		return IntakeItem{}, fmt.Errorf("%w: artist is required", ErrInvalidIntakeInput)
	}
	if out.Title == "" {
		return IntakeItem{}, fmt.Errorf("%w: title is required", ErrInvalidIntakeInput)
	}

	if out.ReleaseYear != nil {
		y := *out.ReleaseYear
		if y < 1000 || y > 2100 {
			return IntakeItem{}, fmt.Errorf("%w: release_year %d must be between 1000 and 2100", ErrInvalidIntakeInput, y)
		}
		out.ReleaseYear = &y
	}
	if out.PriceCents != nil {
		p := *out.PriceCents
		if p < 0 {
			return IntakeItem{}, fmt.Errorf("%w: price_cents must be >= 0", ErrInvalidIntakeInput)
		}
		out.PriceCents = &p
	}

	out.Label = strings.TrimSpace(in.Label)
	out.CatalogNo = strings.TrimSpace(in.CatalogNo)
	out.Barcode = strings.TrimSpace(in.Barcode)
	out.Country = strings.TrimSpace(in.Country)
	out.Format = strings.TrimSpace(in.Format)
	out.ReleaseType = strings.ToLower(strings.TrimSpace(in.ReleaseType))
	if out.ReleaseType != "" && !validRelTypes[out.ReleaseType] {
		return IntakeItem{}, fmt.Errorf("%w: invalid release_type %q", ErrInvalidIntakeInput, out.ReleaseType)
	}

	if out.DiscogsReleaseID < 0 {
		return IntakeItem{}, fmt.Errorf("%w: discogs_release_id must be >= 0", ErrInvalidIntakeInput)
	}
	if out.DiscogsMasterID < 0 {
		return IntakeItem{}, fmt.Errorf("%w: discogs_master_id must be >= 0", ErrInvalidIntakeInput)
	}

	out.MBID = strings.ToLower(strings.TrimSpace(in.MBID))
	if out.MBID != "" && !uuidPattern.MatchString(out.MBID) {
		return IntakeItem{}, fmt.Errorf("%w: invalid mbid %q", ErrInvalidIntakeInput, out.MBID)
	}

	out.RawEvidenceProvider = strings.TrimSpace(in.RawEvidenceProvider)
	out.RawEvidenceJSON = RawJSONString(strings.TrimSpace(string(in.RawEvidenceJSON)))
	if out.RawEvidenceJSON != "" {
		if out.RawEvidenceProvider == "" {
			return IntakeItem{}, fmt.Errorf("%w: raw_evidence_provider is required when raw_evidence_json is supplied", ErrInvalidIntakeInput)
		}
		if !json.Valid([]byte(out.RawEvidenceJSON)) {
			return IntakeItem{}, fmt.Errorf("%w: raw_evidence_json must be valid JSON", ErrInvalidIntakeInput)
		}
	}

	out.AcquiredOn = strings.TrimSpace(in.AcquiredOn)
	out.AcquisitionChannel = strings.TrimSpace(in.AcquisitionChannel)
	out.Currency = strings.TrimSpace(in.Currency)
	out.Condition = strings.TrimSpace(in.Condition)
	out.ShelfLocation = strings.TrimSpace(in.ShelfLocation)
	out.Notes = strings.TrimSpace(in.Notes)

	out.ITunesArtworkURL = strings.TrimSpace(in.ITunesArtworkURL)
	out.DiscogsCoverURL = strings.TrimSpace(in.DiscogsCoverURL)
	out.CoverDataBase64 = strings.TrimSpace(in.CoverDataBase64)

	out.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if requireIdempotencyKey && out.IdempotencyKey == "" {
		return IntakeItem{}, fmt.Errorf("%w: idempotency_key is required for commit", ErrInvalidIntakeInput)
	}

	out.Resolution = Resolution(strings.TrimSpace(string(in.Resolution)))
	if out.Resolution != "" && !ValidResolution(out.Resolution) {
		return IntakeItem{}, fmt.Errorf("%w: invalid resolution %q", ErrInvalidIntakeInput, out.Resolution)
	}
	out.TargetReleaseID = strings.TrimSpace(in.TargetReleaseID)
	out.TargetWorkID = strings.TrimSpace(in.TargetWorkID)

	out.DecidedBy = strings.TrimSpace(in.DecidedBy)
	if out.DecidedBy == "" {
		out.DecidedBy = defaultDecidedBy
	}
	out.Reason = strings.TrimSpace(in.Reason)
	if out.Reason == "" {
		out.Reason = defaultReason
	}

	return out, nil
}

// NormalizeBarcode removes common visual separators for duplicate detection.
func NormalizeBarcode(raw string) string {
	r := strings.NewReplacer(" ", "", "-", "", "_", "", "\t", "")
	return strings.TrimSpace(r.Replace(strings.TrimSpace(raw)))
}

// DecodeCoverBase64 decodes either a data:image/...;base64, URI or bare base64
// string while enforcing maxBytes on the decoded payload.
func DecodeCoverBase64(raw string, maxBytes int) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("%w: cover_data_base64 is empty", ErrInvalidIntakeInput)
	}
	if loc := dataURIPattern.FindStringIndex(s); loc != nil && loc[0] == 0 {
		s = s[loc[1]:]
	}
	repl := strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "")
	s = repl.Replace(s)
	if s == "" {
		return nil, fmt.Errorf("%w: cover_data_base64 payload is empty", ErrInvalidIntakeInput)
	}
	if maxBytes > 0 && base64.StdEncoding.DecodedLen(len(s)) > maxBytes+4 {
		return nil, fmt.Errorf("%w: cover_data_base64 exceeds maximum allowed size (%d bytes)", ErrInvalidIntakeInput, maxBytes)
	}

	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("%w: decode cover_data_base64: %v", ErrInvalidIntakeInput, err)
		}
	}
	if len(decoded) == 0 {
		return nil, fmt.Errorf("%w: decoded cover image is empty", ErrInvalidIntakeInput)
	}
	if maxBytes > 0 && len(decoded) > maxBytes {
		return nil, fmt.Errorf("%w: decoded cover image exceeds maximum allowed size (%d bytes)", ErrInvalidIntakeInput, maxBytes)
	}
	return decoded, nil
}
