package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/musiclib/internal/core"
)

// R-003b claim idempotency constants (D2).
const (
	ClaimIdempotencyScope = "r003b.claim"
	ClaimDecidedBy        = "owner-cli"
)

var (
	// ErrClaimInvalid marks a claim request/evidence validation failure.
	ErrClaimInvalid = errors.New("storage: claim validation failed")
	// ErrClaimCatalogConflict marks a catalog snapshot conflict detected
	// inside the claim write transaction (released changed/deleted, relation
	// missing, row content differs from the proposal snapshot).
	ErrClaimCatalogConflict = errors.New("storage: catalog state conflicts with proposal snapshot")
	// ErrClaimCountStale marks a same release+kind count that no longer equals
	// existing_count_at_plan.
	ErrClaimCountStale = errors.New("storage: collection count changed since plan")
	// ErrClaimAuditConsistency marks a storage-layer audit/item consistency
	// mismatch detected by the same-transaction readback check.
	ErrClaimAuditConsistency = errors.New("storage: claim audit consistency check failed")
)

// Test-only claim seams (production nil; tests must not run in parallel).
var (
	// claimFaultHook is called at named stages to inject failures:
	// after_artist, after_release, after_release_artists, after_item,
	// before_audit, after_audit.
	claimFaultHook func(stage string) error
	// claimTraceHook records every SQL statement executed by the claim write
	// callback (tests assert item-before-audit ordering and no UPDATE).
	claimTraceHook func(query string, args []any)
	// claimItemValuesHook can override the values written into
	// collection_items to simulate an application-layer mismatch.
	claimItemValuesHook func(releaseID, kind string) (string, string)
	// claimAuditValuesHook can override the release_id/claim_kind written into
	// collection_claim_decisions after the readback check (defense in depth:
	// the 002 consistency trigger must reject a mismatch).
	claimAuditValuesHook func(releaseID, kind string) (string, string)
	// claimCountOverrideHook can alter the observed COUNT(*) result to test
	// count-mismatch fail-closed paths.
	claimCountOverrideHook func(count int) int
)

// ClaimLocalTags carries the 5 whitelist local tags for evidence/v1. Missing
// values are JSON null.
type ClaimLocalTags struct {
	Title  *string `json:"title"`
	Artist *string `json:"artist"`
	Album  *string `json:"album"`
	Date   *string `json:"date"`
	Track  *string `json:"track"`
}

// ClaimSourceFile is one redacted source file (file name + SHA-256 only).
type ClaimSourceFile struct {
	FileName string `json:"file_name"`
	SHA256   string `json:"sha256"`
}

// ClaimIgnoredCandidate is one release candidate ignored by --new-release.
type ClaimIgnoredCandidate struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ReleaseYear *int   `json:"release_year"`
	Status      string `json:"status"`
}

// ClaimWriteRequest is everything the storage layer needs to write one R-003b
// collection claim transaction. It is assembled by internal/app from the
// approved proposal/v2 and contains no filesystem operations.
type ClaimWriteRequest struct {
	ProposalID  string
	RequestHash string
	Claim       core.CollectionClaim

	// Existing release snapshot for existing_confirmed / existing_pending.
	ExistingReleaseID     string
	ExpectedReleaseTitle  string
	ExpectedReleaseYear   int // 0 means NULL/unknown
	ExpectedReleaseStatus string
	ExistingArtistID      string
	HumanSelected         bool

	// New pending release inputs (used when Claim.ReleaseResolution == new_pending).
	AlbumTitle      string
	ArtistTag       string
	ArtistMatchedID string // empty => create a new artist row
	LocalYear       *int   // valid 1000..2100 or nil

	AlbumBasename     string
	Sources           []ClaimSourceFile
	LocalTags         ClaimLocalTags
	IgnoredCandidates []ClaimIgnoredCandidate
}

// ClaimWriteResult is the stable result stored in response_json and returned
// on first write and replay.
type ClaimWriteResult struct {
	CollectionItemID string `json:"collection_item_id"`
	AuditID          string `json:"audit_id"`
	ReleaseID        string `json:"release_id"`
	ReleaseStatus    string `json:"release_status"`
	ClaimID          string `json:"claim_id"`
	ProposalID       string `json:"proposal_id"`
	Replayed         bool   `json:"-"`
}

// ---------------------------------------------------------------------------
// evidence/v1 contract
// ---------------------------------------------------------------------------

type evidenceV1 struct {
	Schema               string                     `json:"schema"`
	Claim                evidenceClaim              `json:"claim"`
	Proposal             evidenceProposal           `json:"proposal"`
	SelectionMode        string                     `json:"selection_mode"`
	EditionEvidenceLevel string                     `json:"edition_evidence_level"`
	LocalTags            evidenceLocalTags          `json:"local_tags"`
	ReleaseSnapshot      evidenceReleaseSnapshot    `json:"release_snapshot"`
	IgnoredCandidates    []evidenceIgnoredCandidate `json:"ignored_candidates"`
	YearMismatch         evidenceYearMismatch       `json:"year_mismatch"`
	Source               evidenceSource             `json:"source"`
}

type evidenceClaim struct {
	ClaimID           string `json:"claim_id"`
	Kind              string `json:"kind"`
	Intent            string `json:"intent"`
	ExistingCount     int    `json:"existing_count"`
	ClaimOrdinal      int    `json:"claim_ordinal"`
	ReleaseResolution string `json:"release_resolution"`
}

type evidenceProposal struct {
	ProposalID  string `json:"proposal_id"`
	RequestHash string `json:"request_hash"`
}

type evidenceLocalTags struct {
	Title  *string `json:"title"`
	Artist *string `json:"artist"`
	Album  *string `json:"album"`
	Date   *string `json:"date"`
	Track  *string `json:"track"`
}

type evidenceReleaseSnapshot struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	ReleaseYear   *int     `json:"release_year"`
	Status        string   `json:"status"`
	Label         *string  `json:"label"`
	CatalogNumber *string  `json:"catalog_number"`
	Barcode       *string  `json:"barcode"`
	Country       *string  `json:"country"`
	Format        *string  `json:"format"`
	CreditedNames []string `json:"credited_names"`
}

type evidenceIgnoredCandidate struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ReleaseYear *int   `json:"release_year"`
	Status      string `json:"status"`
}

type evidenceYearMismatch struct {
	Overridden  bool    `json:"overridden"`
	LocalYear   *int    `json:"local_year"`
	ReleaseYear *int    `json:"release_year"`
	Reason      *string `json:"reason"`
}

type evidenceSource struct {
	AlbumBasename string               `json:"album_basename"`
	Files         []evidenceSourceFile `json:"files"`
}

type evidenceSourceFile struct {
	FileName string `json:"file_name"`
	SHA256   string `json:"sha256"`
}

var (
	sha256LowerHex  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	evidenceTopKeys = []string{
		"schema", "claim", "proposal", "selection_mode", "edition_evidence_level",
		"local_tags", "release_snapshot", "ignored_candidates", "year_mismatch", "source",
	}
	evidenceClaimKeys    = []string{"claim_id", "kind", "intent", "existing_count", "claim_ordinal", "release_resolution"}
	evidenceProposalKeys = []string{"proposal_id", "request_hash"}
	evidenceLocalKeys    = []string{"title", "artist", "album", "date", "track"}
	evidenceReleaseKeys  = []string{"id", "title", "release_year", "status", "label", "catalog_number", "barcode", "country", "format", "credited_names"}
	evidenceYearKeys     = []string{"overridden", "local_year", "release_year", "reason"}
	evidenceSourceKeys   = []string{"album_basename", "files"}
	evidenceFileKeys     = []string{"file_name", "sha256"}
	evidenceIgnoredKeys  = []string{"id", "title", "release_year", "status"}
)

func checkEvidenceKeys(raw json.RawMessage, what string, expected []string) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return fmt.Errorf("%w: evidence %s must be a JSON object", ErrClaimInvalid, what)
	}
	if len(obj) != len(expected) {
		return fmt.Errorf("%w: evidence %s must have exactly %d keys (got %d)", ErrClaimInvalid, what, len(expected), len(obj))
	}
	for _, k := range expected {
		if _, ok := obj[k]; !ok {
			return fmt.Errorf("%w: evidence %s missing required key %q", ErrClaimInvalid, what, k)
		}
	}
	return nil
}

// ValidateEvidenceV1 strictly validates an evidence/v1 JSON document: valid
// JSON object, exact 10 top-level keys, exact nested key sets, required
// enums, redacted path segments and no absolute/home paths.
func ValidateEvidenceV1(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("%w: evidence_json is not valid UTF-8", ErrClaimInvalid)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return fmt.Errorf("%w: evidence_json must be a valid JSON object", ErrClaimInvalid)
	}
	if len(top) != len(evidenceTopKeys) {
		return fmt.Errorf("%w: evidence_json must have exactly %d top-level keys (got %d)", ErrClaimInvalid, len(evidenceTopKeys), len(top))
	}
	for _, k := range evidenceTopKeys {
		if _, ok := top[k]; !ok {
			return fmt.Errorf("%w: evidence_json missing top-level key %q", ErrClaimInvalid, k)
		}
	}
	nested := []struct {
		key  string
		name string
		keys []string
	}{
		{"claim", "claim", evidenceClaimKeys},
		{"proposal", "proposal", evidenceProposalKeys},
		{"local_tags", "local_tags", evidenceLocalKeys},
		{"release_snapshot", "release_snapshot", evidenceReleaseKeys},
		{"year_mismatch", "year_mismatch", evidenceYearKeys},
		{"source", "source", evidenceSourceKeys},
	}
	for _, n := range nested {
		if err := checkEvidenceKeys(top[n.key], n.name, n.keys); err != nil {
			return err
		}
	}
	// ignored_candidates must be a JSON array of exact-key objects.
	var ignored []json.RawMessage
	if err := json.Unmarshal(top["ignored_candidates"], &ignored); err != nil || ignored == nil {
		return fmt.Errorf("%w: evidence ignored_candidates must be a JSON array (not null)", ErrClaimInvalid)
	}
	for i, raw := range ignored {
		if err := checkEvidenceKeys(raw, fmt.Sprintf("ignored_candidates[%d]", i), evidenceIgnoredKeys); err != nil {
			return err
		}
	}
	// source.files must be a non-empty JSON array of exact-key objects.
	var sourceObj map[string]json.RawMessage
	_ = json.Unmarshal(top["source"], &sourceObj)
	var files []json.RawMessage
	if err := json.Unmarshal(sourceObj["files"], &files); err != nil || files == nil || len(files) == 0 {
		return fmt.Errorf("%w: evidence source.files must be a non-empty JSON array", ErrClaimInvalid)
	}
	for i, raw := range files {
		if err := checkEvidenceKeys(raw, fmt.Sprintf("source.files[%d]", i), evidenceFileKeys); err != nil {
			return err
		}
	}

	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var ev evidenceV1
	if err := dec.Decode(&ev); err != nil {
		return fmt.Errorf("%w: evidence_json decode: %v", ErrClaimInvalid, err)
	}
	if ev.Schema != "evidence/v1" {
		return fmt.Errorf("%w: evidence schema %q must be \"evidence/v1\"", ErrClaimInvalid, ev.Schema)
	}
	if err := core.ValidateCollectionClaim(core.CollectionClaim{
		ClaimID:                ev.Claim.ClaimID,
		Kind:                   ev.Claim.Kind,
		Intent:                 ev.Claim.Intent,
		ExistingCountAtPlan:    ev.Claim.ExistingCount,
		ClaimOrdinal:           ev.Claim.ClaimOrdinal,
		ReleaseResolution:      ev.Claim.ReleaseResolution,
		DuplicateConfirmation:  ev.Claim.Intent == core.ClaimIntentAdditional,
		YearMismatchOverridden: ev.YearMismatch.Overridden,
		MismatchReason:         ptrDeref(ev.YearMismatch.Reason),
	}); err != nil {
		return fmt.Errorf("%w: evidence claim: %v", ErrClaimInvalid, err)
	}
	if ev.Proposal.ProposalID == "" || !strings.HasPrefix(ev.Proposal.ProposalID, "prp_") {
		return fmt.Errorf("%w: evidence proposal.proposal_id is invalid", ErrClaimInvalid)
	}
	if !sha256LowerHex.MatchString(ev.Proposal.RequestHash) {
		return fmt.Errorf("%w: evidence proposal.request_hash must be 64 lowercase hex", ErrClaimInvalid)
	}
	if _, _, err := core.ClaimEvidenceMapping(ev.Claim.ReleaseResolution, ev.SelectionMode == core.SelectionModeHumanSelectedConfirmed || ev.SelectionMode == core.SelectionModeHumanSelectedPending); err != nil {
		return fmt.Errorf("%w: evidence %v", ErrClaimInvalid, err)
	}
	wantMode, wantLevel, _ := core.ClaimEvidenceMapping(ev.Claim.ReleaseResolution, ev.SelectionMode == core.SelectionModeHumanSelectedConfirmed || ev.SelectionMode == core.SelectionModeHumanSelectedPending)
	if ev.SelectionMode != wantMode || ev.EditionEvidenceLevel != wantLevel {
		return fmt.Errorf("%w: evidence mode/level %q/%q does not match resolution %q", ErrClaimInvalid, ev.SelectionMode, ev.EditionEvidenceLevel, ev.Claim.ReleaseResolution)
	}
	if strings.TrimSpace(ev.ReleaseSnapshot.ID) == "" || strings.TrimSpace(ev.ReleaseSnapshot.Title) == "" {
		return fmt.Errorf("%w: evidence release_snapshot id/title must be non-empty", ErrClaimInvalid)
	}
	if ev.ReleaseSnapshot.Status != "confirmed" && ev.ReleaseSnapshot.Status != "pending_confirmation" {
		return fmt.Errorf("%w: evidence release_snapshot status %q is invalid", ErrClaimInvalid, ev.ReleaseSnapshot.Status)
	}
	if err := validateYearPtr(ev.ReleaseSnapshot.ReleaseYear, "release_snapshot.release_year"); err != nil {
		return err
	}
	if ev.ReleaseSnapshot.CreditedNames == nil {
		return fmt.Errorf("%w: evidence release_snapshot.credited_names must be an array", ErrClaimInvalid)
	}
	if ev.YearMismatch.Overridden {
		if ev.YearMismatch.Reason == nil || strings.TrimSpace(*ev.YearMismatch.Reason) == "" {
			return fmt.Errorf("%w: evidence year_mismatch.reason must be non-empty when overridden", ErrClaimInvalid)
		}
	} else if ev.YearMismatch.Reason != nil {
		return fmt.Errorf("%w: evidence year_mismatch.reason must be null when not overridden", ErrClaimInvalid)
	}
	if err := validateYearPtr(ev.YearMismatch.LocalYear, "year_mismatch.local_year"); err != nil {
		return err
	}
	if err := validateYearPtr(ev.YearMismatch.ReleaseYear, "year_mismatch.release_year"); err != nil {
		return err
	}
	if !safePathSegment(ev.Source.AlbumBasename) {
		return fmt.Errorf("%w: evidence source.album_basename %q is not a safe single segment", ErrClaimInvalid, ev.Source.AlbumBasename)
	}
	for i, f := range ev.Source.Files {
		if !safePathSegment(f.FileName) {
			return fmt.Errorf("%w: evidence source.files[%d].file_name %q is not a safe single segment", ErrClaimInvalid, i, f.FileName)
		}
		if !sha256LowerHex.MatchString(f.SHA256) {
			return fmt.Errorf("%w: evidence source.files[%d].sha256 must be 64 lowercase hex", ErrClaimInvalid, i)
		}
	}
	for i, c := range ev.IgnoredCandidates {
		if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Title) == "" {
			return fmt.Errorf("%w: evidence ignored_candidates[%d] id/title must be non-empty", ErrClaimInvalid, i)
		}
		if c.Status != "confirmed" && c.Status != "pending_confirmation" {
			return fmt.Errorf("%w: evidence ignored_candidates[%d].status %q is invalid", ErrClaimInvalid, i, c.Status)
		}
		if err := validateYearPtr(c.ReleaseYear, "ignored_candidates.release_year"); err != nil {
			return err
		}
	}
	// Generic path redaction over all string leaf values: no /home paths,
	// no absolute path prefixes, no NUL bytes.
	if err := scanEvidenceStrings(data); err != nil {
		return err
	}
	return nil
}

func scanEvidenceStrings(data []byte) error {
	var root any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return fmt.Errorf("%w: evidence_json decode: %v", ErrClaimInvalid, err)
	}
	var walk func(v any) error
	walk = func(v any) error {
		switch t := v.(type) {
		case string:
			lower := strings.ToLower(t)
			if strings.Contains(t, "\x00") {
				return fmt.Errorf("%w: evidence contains NUL byte", ErrClaimInvalid)
			}
			if strings.HasPrefix(t, "/") || strings.Contains(lower, "/home/") || strings.Contains(lower, "file://") {
				return fmt.Errorf("%w: evidence contains a forbidden absolute/home path", ErrClaimInvalid)
			}
		case map[string]any:
			for _, val := range t {
				if err := walk(val); err != nil {
					return err
				}
			}
		case []any:
			for _, val := range t {
				if err := walk(val); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(root)
}

func validateYearPtr(p *int, name string) error {
	if p == nil {
		return nil
	}
	if *p < 1000 || *p > 2100 {
		return fmt.Errorf("%w: evidence %s %d out of range 1000..2100", ErrClaimInvalid, name, *p)
	}
	return nil
}

func ptrDeref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func safePathSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.ContainsAny(s, "/\\") || strings.Contains(s, "..") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return false
	}
	return true
}

func buildEvidenceV1(req ClaimWriteRequest, selectionMode, level string, snapshot evidenceReleaseSnapshot, localYear, releaseYear *int, extraIgnored []ClaimIgnoredCandidate) (string, error) {
	ignored := make([]evidenceIgnoredCandidate, 0, len(extraIgnored))
	for _, c := range extraIgnored {
		ignored = append(ignored, evidenceIgnoredCandidate{ID: c.ID, Title: c.Title, ReleaseYear: c.ReleaseYear, Status: c.Status})
	}
	files := make([]evidenceSourceFile, 0, len(req.Sources))
	for _, s := range req.Sources {
		files = append(files, evidenceSourceFile{FileName: s.FileName, SHA256: s.SHA256})
	}
	var reason *string
	if req.Claim.YearMismatchOverridden {
		r := req.Claim.MismatchReason
		reason = &r
	}
	credited := snapshot.CreditedNames
	if credited == nil {
		credited = []string{}
	}
	ev := evidenceV1{
		Schema: "evidence/v1",
		Claim: evidenceClaim{
			ClaimID:           req.Claim.ClaimID,
			Kind:              req.Claim.Kind,
			Intent:            req.Claim.Intent,
			ExistingCount:     req.Claim.ExistingCountAtPlan,
			ClaimOrdinal:      req.Claim.ClaimOrdinal,
			ReleaseResolution: req.Claim.ReleaseResolution,
		},
		Proposal:             evidenceProposal{ProposalID: req.ProposalID, RequestHash: req.RequestHash},
		SelectionMode:        selectionMode,
		EditionEvidenceLevel: level,
		LocalTags: evidenceLocalTags{
			Title: req.LocalTags.Title, Artist: req.LocalTags.Artist, Album: req.LocalTags.Album,
			Date: req.LocalTags.Date, Track: req.LocalTags.Track,
		},
		ReleaseSnapshot: evidenceReleaseSnapshot{
			ID: snapshot.ID, Title: snapshot.Title, ReleaseYear: snapshot.ReleaseYear,
			Status: snapshot.Status, Label: snapshot.Label, CatalogNumber: snapshot.CatalogNumber,
			Barcode: snapshot.Barcode, Country: snapshot.Country, Format: snapshot.Format,
			CreditedNames: credited,
		},
		IgnoredCandidates: ignored,
		YearMismatch: evidenceYearMismatch{
			Overridden: req.Claim.YearMismatchOverridden, LocalYear: localYear, ReleaseYear: releaseYear, Reason: reason,
		},
		Source: evidenceSource{AlbumBasename: req.AlbumBasename, Files: files},
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return "", fmt.Errorf("%w: marshal evidence_json: %v", ErrClaimInvalid, err)
	}
	if err := ValidateEvidenceV1(data); err != nil {
		return "", err
	}
	return string(data), nil
}

// ---------------------------------------------------------------------------
// Claim write request validation
// ---------------------------------------------------------------------------

func validateClaimWriteRequest(req ClaimWriteRequest) error {
	if err := core.ValidateCollectionClaim(req.Claim); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimInvalid, err)
	}
	if !strings.HasPrefix(req.ProposalID, "prp_") || len(req.ProposalID) == 0 {
		return fmt.Errorf("%w: proposal_id is invalid", ErrClaimInvalid)
	}
	if !sha256LowerHex.MatchString(req.RequestHash) {
		return fmt.Errorf("%w: request_hash must be 64 lowercase hex", ErrClaimInvalid)
	}
	if !safePathSegment(req.AlbumBasename) {
		return fmt.Errorf("%w: album_basename %q is not a safe single segment", ErrClaimInvalid, req.AlbumBasename)
	}
	if len(req.Sources) == 0 {
		return fmt.Errorf("%w: sources are empty", ErrClaimInvalid)
	}
	for i, s := range req.Sources {
		if !safePathSegment(s.FileName) {
			return fmt.Errorf("%w: sources[%d].file_name %q is not a safe single segment", ErrClaimInvalid, i, s.FileName)
		}
		if !sha256LowerHex.MatchString(s.SHA256) {
			return fmt.Errorf("%w: sources[%d].sha256 must be 64 lowercase hex", ErrClaimInvalid, i)
		}
	}
	switch req.Claim.ReleaseResolution {
	case core.ClaimResolutionExistingConfirmed:
		if req.ExistingReleaseID == "" || req.ExistingArtistID == "" {
			return fmt.Errorf("%w: existing_confirmed requires release id and artist id", ErrClaimInvalid)
		}
		if req.ExpectedReleaseStatus != "confirmed" {
			return fmt.Errorf("%w: existing_confirmed snapshot status %q must be confirmed", ErrClaimInvalid, req.ExpectedReleaseStatus)
		}
		if req.Claim.YearMismatchOverridden != (req.ExpectedReleaseYear > 0 && req.LocalYear != nil && *req.LocalYear != req.ExpectedReleaseYear) {
			return fmt.Errorf("%w: year mismatch override flag does not match snapshot", ErrClaimInvalid)
		}
	case core.ClaimResolutionExistingPending:
		if !req.HumanSelected {
			return fmt.Errorf("%w: existing_pending requires explicit human selection", ErrClaimInvalid)
		}
		if req.ExistingReleaseID == "" || req.ExistingArtistID == "" {
			return fmt.Errorf("%w: existing_pending requires release id and artist id", ErrClaimInvalid)
		}
		if req.ExpectedReleaseStatus != "pending_confirmation" {
			return fmt.Errorf("%w: existing_pending snapshot status %q must be pending_confirmation", ErrClaimInvalid, req.ExpectedReleaseStatus)
		}
		if req.Claim.YearMismatchOverridden != (req.ExpectedReleaseYear > 0 && req.LocalYear != nil && *req.LocalYear != req.ExpectedReleaseYear) {
			return fmt.Errorf("%w: year mismatch override flag does not match snapshot", ErrClaimInvalid)
		}
	case core.ClaimResolutionNewPending:
		if req.ExistingReleaseID != "" {
			return fmt.Errorf("%w: new_pending must not carry an existing release id", ErrClaimInvalid)
		}
		if strings.TrimSpace(req.AlbumTitle) == "" || strings.TrimSpace(req.ArtistTag) == "" {
			return fmt.Errorf("%w: new_pending requires local album/artist tags", ErrClaimInvalid)
		}
		if req.Claim.YearMismatchOverridden || req.Claim.MismatchReason != "" {
			return fmt.Errorf("%w: new_pending cannot override a year mismatch", ErrClaimInvalid)
		}
		if req.LocalYear != nil && (*req.LocalYear < 1000 || *req.LocalYear > 2100) {
			return fmt.Errorf("%w: local_year out of range", ErrClaimInvalid)
		}
	default:
		return fmt.Errorf("%w: unsupported release_resolution %q", ErrClaimInvalid, req.Claim.ReleaseResolution)
	}
	selectionMode := core.SelectionModeAutoMatched
	if req.HumanSelected {
		if req.Claim.ReleaseResolution == core.ClaimResolutionExistingPending {
			selectionMode = core.SelectionModeHumanSelectedPending
		} else {
			selectionMode = core.SelectionModeHumanSelectedConfirmed
		}
	}
	if req.Claim.ReleaseResolution == core.ClaimResolutionNewPending {
		selectionMode = core.SelectionModeNewLocal
	}
	if _, _, err := core.ClaimEvidenceMapping(req.Claim.ReleaseResolution, selectionMode != core.SelectionModeAutoMatched && selectionMode != core.SelectionModeNewLocal); err != nil {
		return fmt.Errorf("%w: %v", ErrClaimInvalid, err)
	}
	// Initial evidence validation on request-supplied redacted pieces so bad
	// paths/filenames are rejected before any transaction begins.
	if err := scanEvidenceStrings([]byte(fmt.Sprintf("%q %q", req.AlbumBasename, req.Sources[0].FileName))); err != nil {
		return err
	}
	if len(req.IgnoredCandidates) > 0 {
		for i, c := range req.IgnoredCandidates {
			if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Title) == "" {
				return fmt.Errorf("%w: ignored candidate %d id/title required", ErrClaimInvalid, i)
			}
			if err := validateYearPtr(c.ReleaseYear, "ignored_candidates.release_year"); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Claim write transaction
// ---------------------------------------------------------------------------

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

func claimTrace(query string, args ...any) {
	if claimTraceHook != nil {
		claimTraceHook(query, append([]any(nil), args...))
	}
}

func claimFault(stage string) error {
	if claimFaultHook != nil {
		return claimFaultHook(stage)
	}
	return nil
}

// ClaimOutcomeCheck captures the planned identifiers so a COMMIT error can be
// classified strictly on a fresh read-only connection.
type claimOutcomeCheck struct {
	req              ClaimWriteRequest
	itemID           string
	auditID          string
	releaseID        string
	artistID         string
	createdArtistID  string
	expectedTitle    string
	expectedYear     int
	expectedStatus   string
	expectedEvidence string
}

// ErrEngineOpen reports that the ledger engine failed to open the writable
// catalog (missing file, pending migration, checksum/validation failure, ...).
// App maps it to the environment-error path (exit 5) without ever seeing a
// *sql.DB. The wrapped cause stays reachable through errors.Is/errors.As.
var ErrEngineOpen = errors.New("storage: ledger engine open failed")

// engineOpenError wraps a writable-open failure without changing its message;
// Unwrap exposes both ErrEngineOpen (for App's error classification) and the
// original cause (e.g. ErrMigrationRequired).
type engineOpenError struct{ err error }

func (e *engineOpenError) Error() string { return e.err.Error() }
func (e *engineOpenError) Unwrap() []error {
	return []error{ErrEngineOpen, e.err}
}

// ApplyCollectionClaim is the ledger engine's single-writer task command for
// R-003b claim writes. App passes the already-validated task command and the
// database location; storage opens the existing catalog itself (verified
// current schema, no implicit migration), runs WriteCollectionClaim in one
// transaction, and closes the writable handle before returning. The writable
// *sql.DB never leaves package storage (see internal/architecture
// TestNoWritableHandleOutsideStorage).
func ApplyCollectionClaim(ctx context.Context, dbPath string, req ClaimWriteRequest) (ClaimWriteResult, error) {
	db, err := OpenVerifiedCurrent(ctx, dbPath)
	if err != nil {
		return ClaimWriteResult{}, &engineOpenError{err: err}
	}
	defer db.Close()
	return WriteCollectionClaim(ctx, db, req)
}

// WriteCollectionClaim performs the R-003b idempotent claim write transaction
// (scope "r003b.claim", key claim_id, request_hash proposal hash).
func WriteCollectionClaim(ctx context.Context, db *sql.DB, req ClaimWriteRequest) (ClaimWriteResult, error) {
	if db == nil {
		return ClaimWriteResult{}, errors.New("storage: claim write: nil database")
	}
	if err := validateClaimWriteRequest(req); err != nil {
		return ClaimWriteResult{}, err
	}
	check := &claimOutcomeCheck{req: req}
	idemReq := IdempotencyRequest{
		Scope:       ClaimIdempotencyScope,
		Key:         req.Claim.ClaimID,
		RequestHash: req.RequestHash,
	}
	res, err := runIdempotent(ctx, db, idemReq, check, func(ctx context.Context, tx DBTX) (string, *string, error) {
		return writeClaimTx(ctx, tx, req, check)
	})
	if err != nil {
		return ClaimWriteResult{}, err
	}
	out, err := decodeClaimResponse(res.ResponseJSON)
	if err != nil {
		return ClaimWriteResult{}, err
	}
	out.Replayed = res.Replayed
	return out, nil
}

func decodeClaimResponse(responseJSON string) (ClaimWriteResult, error) {
	var out ClaimWriteResult
	dec := json.NewDecoder(strings.NewReader(responseJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return ClaimWriteResult{}, fmt.Errorf("%w: decode stored claim response: %v", ErrClaimInvalid, err)
	}
	if out.CollectionItemID == "" || out.AuditID == "" || out.ReleaseID == "" || out.ClaimID == "" || out.ProposalID == "" {
		return ClaimWriteResult{}, fmt.Errorf("%w: stored claim response is incomplete", ErrClaimInvalid)
	}
	return out, nil
}

func optionalStringPtr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func nullableIntPtr(ns sql.NullInt64) *int {
	if !ns.Valid {
		return nil
	}
	v := int(ns.Int64)
	return &v
}

func writeClaimTx(ctx context.Context, tx DBTX, req ClaimWriteRequest, check *claimOutcomeCheck) (string, *string, error) {
	claim := req.Claim
	itemID, err := newUUIDv4()
	if err != nil {
		return "", nil, err
	}
	auditID, err := newUUIDv4()
	if err != nil {
		return "", nil, err
	}
	check.itemID = itemID
	check.auditID = auditID
	now := time.Now().UTC().Format(time.RFC3339)

	selectionMode := core.SelectionModeAutoMatched
	if req.Claim.ReleaseResolution == core.ClaimResolutionExistingPending {
		selectionMode = core.SelectionModeHumanSelectedPending
	} else if req.Claim.ReleaseResolution == core.ClaimResolutionExistingConfirmed && req.HumanSelected {
		selectionMode = core.SelectionModeHumanSelectedConfirmed
	} else if req.Claim.ReleaseResolution == core.ClaimResolutionNewPending {
		selectionMode = core.SelectionModeNewLocal
	}
	humanSelected := selectionMode == core.SelectionModeHumanSelectedConfirmed || selectionMode == core.SelectionModeHumanSelectedPending
	_, evidenceLevel, err := core.ClaimEvidenceMapping(req.Claim.ReleaseResolution, humanSelected)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrClaimInvalid, err)
	}

	var snapshot evidenceReleaseSnapshot
	releaseID := req.ExistingReleaseID
	var localYearPtr *int
	if req.LocalYear != nil {
		v := *req.LocalYear
		localYearPtr = &v
	}

	switch claim.ReleaseResolution {
	case core.ClaimResolutionExistingConfirmed, core.ClaimResolutionExistingPending:
		q := `SELECT title, COALESCE(release_year, 0), status, label, catalog_number, barcode, country, format FROM releases WHERE id = ?`
		claimTrace(q, releaseID)
		var title, status string
		var year int
		var label, cat, barcode, country, format sql.NullString
		err := tx.QueryRowContext(ctx, q, releaseID).Scan(&title, &year, &status, &label, &cat, &barcode, &country, &format)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, fmt.Errorf("%w: release %s 已不存在，请重新 plan", ErrClaimCatalogConflict, releaseID)
		}
		if err != nil {
			return "", nil, fmt.Errorf("storage: reread release %s: %w", releaseID, err)
		}
		if title != req.ExpectedReleaseTitle || year != req.ExpectedReleaseYear || status != req.ExpectedReleaseStatus {
			return "", nil, fmt.Errorf("%w: release %s 快照已变化（title/year/status），请重新 plan", ErrClaimCatalogConflict, releaseID)
		}
		linkQ := `SELECT COUNT(*) FROM release_artists WHERE release_id = ? AND artist_id = ?`
		claimTrace(linkQ, releaseID, req.ExistingArtistID)
		var linkCount int
		if err := tx.QueryRowContext(ctx, linkQ, releaseID, req.ExistingArtistID).Scan(&linkCount); err != nil {
			return "", nil, fmt.Errorf("storage: check release_artists relation: %w", err)
		}
		if linkCount == 0 {
			return "", nil, fmt.Errorf("%w: release %s 不再关联歌手 %s，请重新 plan", ErrClaimCatalogConflict, releaseID, req.ExistingArtistID)
		}
		namesQ := `SELECT credited_name FROM release_artists WHERE release_id = ? ORDER BY position, artist_id`
		claimTrace(namesQ, releaseID)
		rows, err := tx.QueryContext(ctx, namesQ, releaseID)
		if err != nil {
			return "", nil, fmt.Errorf("storage: read credited names: %w", err)
		}
		credited := []string{}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return "", nil, fmt.Errorf("storage: scan credited name: %w", err)
			}
			credited = append(credited, n)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return "", nil, fmt.Errorf("storage: iterate credited names: %w", err)
		}
		rows.Close()
		var yearPtr *int
		if year != 0 {
			y := year
			yearPtr = &y
		}
		snapshot = evidenceReleaseSnapshot{
			ID: releaseID, Title: title, ReleaseYear: yearPtr, Status: status,
			Label: nullStringPtr(label), CatalogNumber: nullStringPtr(cat), Barcode: nullStringPtr(barcode),
			Country: nullStringPtr(country), Format: nullStringPtr(format), CreditedNames: credited,
		}
		countQ := `SELECT COUNT(*) FROM collection_items WHERE release_id = ? AND kind = ?`
		claimTrace(countQ, releaseID, claim.Kind)
		currentCount := 0
		if err := tx.QueryRowContext(ctx, countQ, releaseID, claim.Kind).Scan(&currentCount); err != nil {
			return "", nil, fmt.Errorf("storage: count collection items: %w", err)
		}
		if claimCountOverrideHook != nil {
			currentCount = claimCountOverrideHook(currentCount)
		}
		if currentCount != claim.ExistingCountAtPlan {
			return "", nil, fmt.Errorf("%w: 目录状态已变化，请重新 plan（当前 %d 件，提案计划 %d 件；如需再次取得请加 --another-copy）",
				ErrClaimCountStale, currentCount, claim.ExistingCountAtPlan)
		}
		check.releaseID = releaseID
		check.artistID = req.ExistingArtistID
		check.expectedTitle = title
		check.expectedYear = year
		check.expectedStatus = status

	case core.ClaimResolutionNewPending:
		newReleaseID, err := newUUIDv4()
		if err != nil {
			return "", nil, err
		}
		releaseID = newReleaseID
		check.releaseID = releaseID
		check.expectedTitle = req.AlbumTitle
		if req.LocalYear != nil {
			check.expectedYear = *req.LocalYear
		}
		check.expectedStatus = "pending_confirmation"

		artistID := req.ArtistMatchedID
		if artistID == "" {
			newArtistID, err := newUUIDv4()
			if err != nil {
				return "", nil, err
			}
			artistID = newArtistID
			check.createdArtistID = artistID
			insertArtistQ := `INSERT INTO artists (id, canonical_name, disambiguation, notes, version, created_at, updated_at) VALUES (?, ?, NULL, NULL, 1, ?, ?)`
			claimTrace(insertArtistQ, artistID, req.ArtistTag, now, now)
			if _, err := tx.ExecContext(ctx, insertArtistQ, artistID, req.ArtistTag, now, now); err != nil {
				return "", nil, fmt.Errorf("storage: insert artist for new_pending claim: %w", err)
			}
			if err := claimFault("after_artist"); err != nil {
				return "", nil, err
			}
		}
		check.artistID = artistID

		var yearArg any
		var yearPtr *int
		if localYearPtr != nil {
			yearArg = *localYearPtr
			y := *localYearPtr
			yearPtr = &y
		}
		insertReleaseQ := `INSERT INTO releases (id, title, label, catalog_number, barcode, release_year, year_precision, release_date_text, country, format, status, notes, version, created_at, updated_at)
			VALUES (?, ?, NULL, NULL, NULL, ?, 'unknown', NULL, NULL, NULL, 'pending_confirmation', ?, 1, ?, ?)`
		const newPendingNotes = "r003b:new_pending locally created pending release (not merged)"
		claimTrace(insertReleaseQ, releaseID, req.AlbumTitle, yearArg, newPendingNotes, now, now)
		if _, err := tx.ExecContext(ctx, insertReleaseQ, releaseID, req.AlbumTitle, yearArg, newPendingNotes, now, now); err != nil {
			return "", nil, fmt.Errorf("storage: insert pending release: %w", err)
		}
		if err := claimFault("after_release"); err != nil {
			return "", nil, err
		}
		insertLinkQ := `INSERT INTO release_artists (release_id, artist_id, position, role, credited_name) VALUES (?, ?, 1, 'main', ?)`
		claimTrace(insertLinkQ, releaseID, artistID, req.ArtistTag)
		if _, err := tx.ExecContext(ctx, insertLinkQ, releaseID, artistID, req.ArtistTag); err != nil {
			return "", nil, fmt.Errorf("storage: insert release_artists: %w", err)
		}
		if err := claimFault("after_release_artists"); err != nil {
			return "", nil, err
		}
		// §5.6 step 4: confirm the brand-new release has zero same-kind
		// collection items and that equals existing_count_at_plan.
		countQ := `SELECT COUNT(*) FROM collection_items WHERE release_id = ? AND kind = ?`
		claimTrace(countQ, releaseID, claim.Kind)
		currentCount := 0
		if err := tx.QueryRowContext(ctx, countQ, releaseID, claim.Kind).Scan(&currentCount); err != nil {
			return "", nil, fmt.Errorf("storage: count new pending release items: %w", err)
		}
		if claimCountOverrideHook != nil {
			currentCount = claimCountOverrideHook(currentCount)
		}
		if currentCount != 0 || currentCount != claim.ExistingCountAtPlan {
			return "", nil, fmt.Errorf("%w: 新建 Release 同类计数 %d 与提案现有计数 %d 不一致", ErrClaimCountStale, currentCount, claim.ExistingCountAtPlan)
		}
		snapshot = evidenceReleaseSnapshot{
			ID: releaseID, Title: req.AlbumTitle, ReleaseYear: yearPtr, Status: "pending_confirmation",
			Label: nil, CatalogNumber: nil, Barcode: nil, Country: nil, Format: nil,
			CreditedNames: []string{req.ArtistTag},
		}
	default:
		return "", nil, fmt.Errorf("%w: unsupported release_resolution %q", ErrClaimInvalid, claim.ReleaseResolution)
	}

	// Insert collection_items (INSERT only; never UPDATE).
	itemReleaseID, itemKind := releaseID, claim.Kind
	if claimItemValuesHook != nil {
		itemReleaseID, itemKind = claimItemValuesHook(itemReleaseID, itemKind)
	}
	itemQ := `INSERT INTO collection_items (id, release_id, kind, acquisition_channel, acquired_on, notes, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`
	claimTrace(itemQ, itemID, itemReleaseID, itemKind, optionalStringPtr(claim.AcquisitionChannel), optionalStringPtr(claim.AcquiredOn), optionalStringPtr(claim.Notes), now, now)
	if _, err := tx.ExecContext(ctx, itemQ, itemID, itemReleaseID, itemKind,
		optionalStringPtr(claim.AcquisitionChannel), optionalStringPtr(claim.AcquiredOn), optionalStringPtr(claim.Notes), now, now); err != nil {
		return "", nil, fmt.Errorf("storage: insert collection_items: %w", err)
	}
	if err := claimFault("after_item"); err != nil {
		return "", nil, err
	}

	// §5.1 same-transaction readback check before inserting the audit row.
	readbackQ := `SELECT release_id, kind FROM collection_items WHERE id = ?`
	claimTrace(readbackQ, itemID)
	var readReleaseID, readKind string
	if err := tx.QueryRowContext(ctx, readbackQ, itemID).Scan(&readReleaseID, &readKind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, fmt.Errorf("%w: collection_items row %s not found on readback", ErrClaimAuditConsistency, itemID)
		}
		return "", nil, fmt.Errorf("storage: readback collection_items row: %w", err)
	}
	if readReleaseID != releaseID || readKind != claim.Kind {
		return "", nil, fmt.Errorf("%w: item %s has release_id=%q kind=%q, claim expects release_id=%q kind=%q",
			ErrClaimAuditConsistency, itemID, readReleaseID, readKind, releaseID, claim.Kind)
	}
	if err := claimFault("before_audit"); err != nil {
		return "", nil, err
	}

	auditReleaseID, auditKind := releaseID, claim.Kind
	if claimAuditValuesHook != nil {
		auditReleaseID, auditKind = claimAuditValuesHook(auditReleaseID, auditKind)
	}
	var extraIgnored []ClaimIgnoredCandidate
	if claim.ReleaseResolution == core.ClaimResolutionNewPending {
		extraIgnored = req.IgnoredCandidates
	}
	evidenceJSON, err := buildEvidenceV1(req, selectionMode, evidenceLevel, snapshot, localYearPtr, snapshot.ReleaseYear, extraIgnored)
	if err != nil {
		return "", nil, err
	}
	check.expectedEvidence = evidenceJSON

	mismatchArg := any(nil)
	if claim.YearMismatchOverridden {
		mismatchArg = claim.MismatchReason
	}
	auditQ := `INSERT INTO collection_claim_decisions
		(id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal,
		 release_resolution, edition_evidence_level, year_mismatch_overridden, mismatch_reason, decided_by, decided_at, evidence_json, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	overriddenInt := 0
	if claim.YearMismatchOverridden {
		overriddenInt = 1
	}
	claimTrace(auditQ, auditID, itemID, auditReleaseID, claim.ClaimID, req.ProposalID, req.RequestHash, auditKind, claim.Intent,
		claim.ExistingCountAtPlan, claim.ClaimOrdinal, claim.ReleaseResolution, evidenceLevel, overriddenInt, mismatchArg,
		ClaimDecidedBy, now, evidenceJSON, optionalStringPtr(claim.Notes), now)
	if _, err := tx.ExecContext(ctx, auditQ,
		auditID, itemID, auditReleaseID, claim.ClaimID, req.ProposalID, req.RequestHash, auditKind, claim.Intent,
		claim.ExistingCountAtPlan, claim.ClaimOrdinal, claim.ReleaseResolution, evidenceLevel, overriddenInt, mismatchArg,
		ClaimDecidedBy, now, evidenceJSON, optionalStringPtr(claim.Notes), now); err != nil {
		return "", nil, fmt.Errorf("storage: insert collection_claim_decisions: %w", err)
	}
	if err := claimFault("after_audit"); err != nil {
		return "", nil, err
	}

	out := ClaimWriteResult{
		CollectionItemID: itemID,
		AuditID:          auditID,
		ReleaseID:        releaseID,
		ReleaseStatus:    check.expectedStatus,
		ClaimID:          claim.ClaimID,
		ProposalID:       req.ProposalID,
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "", nil, err
	}
	return string(data), &itemID, nil
}

// ---------------------------------------------------------------------------
// Strict COMMIT-outcome verification for claims (§5.2)
// ---------------------------------------------------------------------------

func (c *claimOutcomeCheck) checkIdempotencyOutcome(ctx context.Context, q DBTX, req IdempotencyRequest, written idempotencyWritten) (idempotencyOutcomeClass, IdempotencyResult, string) {
	unknown := func(format string, args ...any) (idempotencyOutcomeClass, IdempotencyResult, string) {
		return outcomeUnknown, IdempotencyResult{}, fmt.Sprintf(format, args...)
	}
	claim := c.req.Claim

	// 1) Idempotency row lookup.
	idemQ := `SELECT request_hash, response_json, entity_id FROM idempotency_keys WHERE scope = ? AND key = ?`
	if err := verifyGuard(ctx, idemQ); err != nil {
		return unknown("idempotency lookup query failed: %v", err)
	}
	var storedHash, storedResp string
	var storedEntity sql.NullString
	err := q.QueryRowContext(ctx, idemQ, req.Scope, req.Key).Scan(&storedHash, &storedResp, &storedEntity)
	if errors.Is(err, sql.ErrNoRows) {
		return c.verifyPreState(ctx, q)
	}
	if err != nil {
		return unknown("idempotency lookup failed: %v", err)
	}
	if storedHash != req.RequestHash {
		return unknown("idempotency row exists with a different request_hash")
	}
	parsed, perr := decodeClaimResponse(storedResp)
	if perr != nil {
		return unknown("stored response_json is not parseable: %v", perr)
	}
	if parsed.ClaimID != claim.ClaimID || parsed.ProposalID != c.req.ProposalID ||
		parsed.CollectionItemID != c.itemID || parsed.ReleaseID != c.releaseID ||
		parsed.AuditID != c.auditID || parsed.ReleaseStatus != c.expectedStatus {
		return unknown("stored response_json does not match the planned claim identifiers")
	}
	if !storedEntity.Valid || storedEntity.String != c.itemID {
		return unknown("idempotency entity_id does not match the planned collection item")
	}
	if written.entityID != nil && *written.entityID != parsed.CollectionItemID {
		return unknown("written entity id differs from stored response")
	}

	// 2) The referenced collection_items row must exist with matching release/kind.
	itemQ := `SELECT release_id, kind FROM collection_items WHERE id = ?`
	if err := verifyGuard(ctx, itemQ); err != nil {
		return unknown("item verification query failed: %v", err)
	}
	var itemRelease, itemKind string
	err = q.QueryRowContext(ctx, itemQ, parsed.CollectionItemID).Scan(&itemRelease, &itemKind)
	if errors.Is(err, sql.ErrNoRows) {
		return unknown("idempotency row exists but collection item %s is missing", parsed.CollectionItemID)
	}
	if err != nil {
		return unknown("item verification failed: %v", err)
	}
	if itemRelease != c.releaseID || itemKind != claim.Kind {
		return unknown("collection item release_id/kind mismatch (item %q/%q, claim %q/%q)", itemRelease, itemKind, c.releaseID, claim.Kind)
	}

	// 3) Exactly one audit row must match claim_id/proposal_id and the item.
	countAuditQ := `SELECT COUNT(*) FROM collection_claim_decisions WHERE claim_id = ? OR proposal_id = ?`
	if err := verifyGuard(ctx, countAuditQ); err != nil {
		return unknown("audit count query failed: %v", err)
	}
	var auditCount int
	if err := q.QueryRowContext(ctx, countAuditQ, claim.ClaimID, c.req.ProposalID).Scan(&auditCount); err != nil {
		return unknown("audit count failed: %v", err)
	}
	if auditCount != 1 {
		return unknown("expected exactly 1 related audit row, found %d", auditCount)
	}
	auditQ := `SELECT id, collection_item_id, release_id, claim_id, proposal_id, request_hash, claim_kind, claim_intent, existing_count, claim_ordinal, release_resolution, year_mismatch_overridden, evidence_json
		FROM collection_claim_decisions WHERE collection_item_id = ?`
	if err := verifyGuard(ctx, auditQ); err != nil {
		return unknown("audit lookup query failed: %v", err)
	}
	var (
		auditRowID, auditItem, auditReleaseID, auditClaimID, auditProposalID, auditHash, auditKindT, auditIntent, auditResolution, auditEvidence string
		auditExisting, auditOrdinal, auditOverridden                                                                                             int
	)
	err = q.QueryRowContext(ctx, auditQ, c.itemID).Scan(&auditRowID, &auditItem, &auditReleaseID, &auditClaimID, &auditProposalID, &auditHash,
		&auditKindT, &auditIntent, &auditExisting, &auditOrdinal, &auditResolution, &auditOverridden, &auditEvidence)
	if errors.Is(err, sql.ErrNoRows) {
		return unknown("collection item exists but its audit row is missing")
	}
	if err != nil {
		return unknown("audit lookup failed: %v", err)
	}
	if auditRowID != parsed.AuditID || auditItem != c.itemID || auditReleaseID != c.releaseID ||
		auditClaimID != claim.ClaimID || auditProposalID != c.req.ProposalID || auditHash != req.RequestHash ||
		auditKindT != claim.Kind || auditIntent != claim.Intent || auditExisting != claim.ExistingCountAtPlan ||
		auditOrdinal != claim.ClaimOrdinal || auditResolution != claim.ReleaseResolution ||
		auditOverridden != boolToInt(claim.YearMismatchOverridden) {
		return unknown("audit row content does not match the claim/item")
	}
	if err := ValidateEvidenceV1([]byte(auditEvidence)); err != nil {
		return unknown("stored evidence_json is invalid: %v", err)
	}

	// 4) Resolution-specific consistency checks.
	switch claim.ReleaseResolution {
	case core.ClaimResolutionExistingConfirmed, core.ClaimResolutionExistingPending:
		relQ := `SELECT title, COALESCE(release_year, 0), status FROM releases WHERE id = ?`
		if err := verifyGuard(ctx, relQ); err != nil {
			return unknown("release verification query failed: %v", err)
		}
		var title, status string
		var year int
		err := q.QueryRowContext(ctx, relQ, c.releaseID).Scan(&title, &year, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return unknown("release %s referenced by the committed item is missing", c.releaseID)
		}
		if err != nil {
			return unknown("release verification failed: %v", err)
		}
		if title != c.expectedTitle || year != c.expectedYear || status != c.expectedStatus {
			return unknown("release row content differs from the proposal snapshot")
		}
		linkQ := `SELECT COUNT(*) FROM release_artists WHERE release_id = ? AND artist_id = ?`
		if err := verifyGuard(ctx, linkQ); err != nil {
			return unknown("release_artists verification query failed: %v", err)
		}
		var links int
		if err := q.QueryRowContext(ctx, linkQ, c.releaseID, c.artistID).Scan(&links); err != nil {
			return unknown("release_artists verification failed: %v", err)
		}
		if links == 0 {
			return unknown("release_artists relation is missing for the committed claim")
		}
	case core.ClaimResolutionNewPending:
		relQ := `SELECT title, COALESCE(release_year, 0), status, year_precision, label, catalog_number, barcode, country, format FROM releases WHERE id = ?`
		if err := verifyGuard(ctx, relQ); err != nil {
			return unknown("new_pending release verification query failed: %v", err)
		}
		var title, status, precision string
		var year int
		var label, cat, barcode, country, format sql.NullString
		err := q.QueryRowContext(ctx, relQ, c.releaseID).Scan(&title, &year, &status, &precision, &label, &cat, &barcode, &country, &format)
		if errors.Is(err, sql.ErrNoRows) {
			return unknown("new_pending release row is missing")
		}
		if err != nil {
			return unknown("new_pending release verification failed: %v", err)
		}
		if title != c.expectedTitle || year != c.expectedYear || status != "pending_confirmation" || precision != "unknown" ||
			label.Valid || cat.Valid || barcode.Valid || country.Valid || format.Valid {
			return unknown("new_pending release row content differs from the proposal snapshot")
		}
		if c.createdArtistID != "" {
			artistQ := `SELECT canonical_name FROM artists WHERE id = ?`
			if err := verifyGuard(ctx, artistQ); err != nil {
				return unknown("new artist verification query failed: %v", err)
			}
			var name string
			err := q.QueryRowContext(ctx, artistQ, c.createdArtistID).Scan(&name)
			if errors.Is(err, sql.ErrNoRows) {
				return unknown("new_pending artist row is missing")
			}
			if err != nil {
				return unknown("new artist verification failed: %v", err)
			}
			if name != c.req.ArtistTag {
				return unknown("new_pending artist row content differs from the proposal")
			}
		}
		linkQ := `SELECT COUNT(*) FROM release_artists WHERE release_id = ? AND artist_id = ? AND position = 1 AND role = 'main' AND credited_name = ?`
		if err := verifyGuard(ctx, linkQ); err != nil {
			return unknown("new_pending release_artists verification query failed: %v", err)
		}
		var links int
		if err := q.QueryRowContext(ctx, linkQ, c.releaseID, c.artistID, c.req.ArtistTag).Scan(&links); err != nil {
			return unknown("new_pending release_artists verification failed: %v", err)
		}
		if links == 0 {
			return unknown("new_pending release_artists row is missing")
		}
	}

	item := c.itemID
	return outcomeCommitted, IdempotencyResult{ResponseJSON: storedResp, EntityID: &item, Replayed: false}, ""
}

func (c *claimOutcomeCheck) verifyPreState(ctx context.Context, q DBTX) (idempotencyOutcomeClass, IdempotencyResult, string) {
	unknown := func(format string, args ...any) (idempotencyOutcomeClass, IdempotencyResult, string) {
		return outcomeUnknown, IdempotencyResult{}, fmt.Sprintf(format, args...)
	}
	claim := c.req.Claim
	// No audit row may exist for this claim or proposal.
	auditQ := `SELECT COUNT(*) FROM collection_claim_decisions WHERE claim_id = ? OR proposal_id = ?`
	if err := verifyGuard(ctx, auditQ); err != nil {
		return unknown("pre-state audit query failed: %v", err)
	}
	var auditCount int
	if err := q.QueryRowContext(ctx, auditQ, claim.ClaimID, c.req.ProposalID).Scan(&auditCount); err != nil {
		return unknown("pre-state audit query failed: %v", err)
	}
	if auditCount > 0 {
		return unknown("audit row(s) exist without an idempotency row (%d)", auditCount)
	}
	itemQ := `SELECT COUNT(*) FROM collection_items WHERE id = ?`
	if err := verifyGuard(ctx, itemQ); err != nil {
		return unknown("pre-state item query failed: %v", err)
	}
	var itemCount int
	if err := q.QueryRowContext(ctx, itemQ, c.itemID).Scan(&itemCount); err != nil {
		return unknown("pre-state item query failed: %v", err)
	}
	if itemCount > 0 {
		return unknown("planned collection item exists without an idempotency row")
	}
	if claim.ReleaseResolution == core.ClaimResolutionNewPending {
		if c.createdArtistID != "" {
			aq := `SELECT COUNT(*) FROM artists WHERE id = ?`
			if err := verifyGuard(ctx, aq); err != nil {
				return unknown("pre-state artist query failed: %v", err)
			}
			var n int
			if err := q.QueryRowContext(ctx, aq, c.createdArtistID).Scan(&n); err != nil {
				return unknown("pre-state artist query failed: %v", err)
			}
			if n > 0 {
				return unknown("new_pending artist row exists without item/audit (partial directory state)")
			}
		}
		rq := `SELECT COUNT(*) FROM releases WHERE id = ?`
		if err := verifyGuard(ctx, rq); err != nil {
			return unknown("pre-state release query failed: %v", err)
		}
		var n int
		if err := q.QueryRowContext(ctx, rq, c.releaseID).Scan(&n); err != nil {
			return unknown("pre-state release query failed: %v", err)
		}
		if n > 0 {
			return unknown("new_pending release row exists without item/audit (partial directory state)")
		}
		lq := `SELECT COUNT(*) FROM release_artists WHERE release_id = ?`
		if err := verifyGuard(ctx, lq); err != nil {
			return unknown("pre-state release_artists query failed: %v", err)
		}
		if err := q.QueryRowContext(ctx, lq, c.releaseID).Scan(&n); err != nil {
			return unknown("pre-state release_artists query failed: %v", err)
		}
		if n > 0 {
			return unknown("new_pending release_artists row exists without item/audit (partial directory state)")
		}
	}
	return outcomeNotCommitted, IdempotencyResult{}, "verified complete pre-state"
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
