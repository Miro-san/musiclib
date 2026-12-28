package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CatalogReader is the read-only view of existing catalog entities used to
// match local tags against what is already known. Implementations MUST NOT
// write to the database.
type CatalogReader interface {
	LookupArtist(ctx context.Context, name string) (ArtistLookup, error)
	LookupRelease(ctx context.Context, title, artistID string) (ReleaseLookup, error)
}

// ArtistMatch is one existing artist that matches a local tag.
type ArtistMatch struct {
	ID            string `json:"id"`
	CanonicalName string `json:"canonical_name"`
	DisplayName   string `json:"display_name,omitempty"`
	MatchedVia    string `json:"matched_via"`
}

// ArtistLookup is the result of looking up a local artist name.
type ArtistLookup struct {
	Matches []ArtistMatch `json:"matches"`
}

// ReleaseMatch is one existing release that matches the album tag.
type ReleaseMatch struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	ReleaseYear   int    `json:"release_year,omitempty"`
	Status        string `json:"status,omitempty"`
	CatalogNumber string `json:"catalog_number,omitempty"`
	Label         string `json:"label,omitempty"`
	Country       string `json:"country,omitempty"`
	Format        string `json:"format,omitempty"`
}

// ReleaseLookup is the result of looking up an album title for an artist.
type ReleaseLookup struct {
	Matches []ReleaseMatch `json:"matches"`
}

// IdentityStatus is the pure domain match status for an artist or release.
type IdentityStatus string

const (
	IdentityConfirmed    IdentityStatus = "confirmed"
	IdentityNewCandidate IdentityStatus = "new_candidate"
	IdentityNeedsReview  IdentityStatus = "needs_review"
)

// WorstIdentityStatus returns the most conservative status among statuses.
func WorstIdentityStatus(statuses ...IdentityStatus) IdentityStatus {
	rank := func(s IdentityStatus) int {
		switch s {
		case IdentityNeedsReview:
			return 3
		case IdentityNewCandidate:
			return 2
		default:
			return 1
		}
	}
	worst := IdentityConfirmed
	for _, s := range statuses {
		if rank(s) > rank(worst) {
			worst = s
		}
	}
	return worst
}

// Sentinel errors for manual release selection validation.
var (
	ErrReleaseChoiceMissingTitle            = errors.New("release choice requires an album title")
	ErrReleaseChoiceArtistUnresolved        = errors.New("release choice requires a uniquely matched artist")
	ErrReleaseChoiceNoCandidates            = errors.New("no existing release candidates available")
	ErrReleaseChoiceNotFound                = errors.New("chosen release id is not in candidate list")
	ErrReleaseChoicePending                 = errors.New("pending_confirmation release cannot be selected as confirmed")
	ErrReleaseYearOverrideReasonRequired    = errors.New("choosing a release with a different year requires an explicit reason")
	ErrReleaseCatalogOverrideReasonRequired = errors.New("core: choose-reason is required when local catalog number differs from chosen release")
	ErrReleaseChoiceConflict                = errors.New("cannot specify both choose_release and new_release_edition")
)

// ArtistResolution is the structured, locale-free result of matching a local
// artist tag against a read-only CatalogReader.
type ArtistResolution struct {
	Status          IdentityStatus
	TagValue        string
	EffectiveName   string
	MatchedID       string
	MatchedVia      string
	DisplayNameUsed bool
	Matches         []ArtistMatch
}

// ResolveArtist matches a local artist tag against catalog without writing.
// When artistTag is empty, EffectiveName is left empty so callers can supply
// their own placeholder text.
func ResolveArtist(ctx context.Context, artistTag string, catalog CatalogReader) (ArtistResolution, error) {
	if catalog == nil {
		return ArtistResolution{}, errors.New("core: catalog reader is nil")
	}
	res := ArtistResolution{
		TagValue:      artistTag,
		EffectiveName: artistTag,
	}
	if artistTag == "" {
		res.Status = IdentityNeedsReview
		res.EffectiveName = ""
		return res, nil
	}
	lookup, err := catalog.LookupArtist(ctx, artistTag)
	if err != nil {
		return ArtistResolution{}, fmt.Errorf("lookup artist %q: %w", artistTag, err)
	}
	matches := dedupeAndSortArtistMatches(lookup.Matches)
	res.Matches = matches
	switch len(matches) {
	case 0:
		res.Status = IdentityNewCandidate
	case 1:
		res.Status = IdentityConfirmed
		res.MatchedID = matches[0].ID
		res.MatchedVia = matches[0].MatchedVia
		if matches[0].DisplayName != "" {
			res.EffectiveName = matches[0].DisplayName
			res.DisplayNameUsed = true
		} else {
			res.EffectiveName = matches[0].CanonicalName
		}
	default:
		res.Status = IdentityNeedsReview
	}
	return res, nil
}

// ReleaseOutcome classifies how a release title was resolved under R-02 rules.
type ReleaseOutcome string

const (
	ReleaseOutcomeEmptyTitle           ReleaseOutcome = "empty_title"
	ReleaseOutcomeArtistUnresolved     ReleaseOutcome = "artist_unresolved"
	ReleaseOutcomeNoMatches            ReleaseOutcome = "no_matches"
	ReleaseOutcomeSingleConsistent     ReleaseOutcome = "single_consistent"
	ReleaseOutcomeEditionUnverified    ReleaseOutcome = "edition_unverified"
	ReleaseOutcomeCatalogMismatch      ReleaseOutcome = "catalog_mismatch"
	ReleaseOutcomeEvidenceInsufficient ReleaseOutcome = "evidence_insufficient"
	ReleaseOutcomeAmbiguous            ReleaseOutcome = "ambiguous"
	ReleaseOutcomeManualSelected       ReleaseOutcome = "manual_selected"
	ReleaseOutcomeNewEditionSelected   ReleaseOutcome = "new_edition_selected"
)

// ReleaseResolveInput describes the read-only local clues and optional human
// selection passed into ResolveRelease.
type ReleaseResolveInput struct {
	Title             string
	Year              string
	CatalogNumber     string
	Artist            ArtistResolution
	ChooseReleaseID   string
	ChooseReason      string
	NewReleaseEdition bool
}

// ReleaseResolution is the structured, locale-free result of matching a local
// release title against a read-only CatalogReader.
type ReleaseResolution struct {
	Status          IdentityStatus
	Outcome         ReleaseOutcome
	Title           string
	MatchedID       string
	Matches         []ReleaseMatch
	Chosen          *ReleaseMatch
	YearMismatch    bool
	CatalogMismatch bool
	CatalogMatched  bool
	ChooseReason    string
}

// ResolveRelease enforces R-02 and Issue #30 edition identity boundaries:
//   - title+artist+year alone never proves local files belong to an existing
//     confirmed release edition (returns edition_unverified for human review);
//   - conflicting catalog numbers are always surfaced as catalog_mismatch;
//   - an explicit chooseReleaseID selects among confirmed candidates, and
//     requires a non-empty ChooseReason whenever the local year differs;
//   - NewReleaseEdition explicitly requests creating a new pending edition even
//     when matching candidates already exist.
func ResolveRelease(ctx context.Context, in ReleaseResolveInput, catalog CatalogReader) (ReleaseResolution, error) {
	if catalog == nil {
		return ReleaseResolution{}, errors.New("core: catalog reader is nil")
	}
	res := ReleaseResolution{Title: in.Title}
	if in.ChooseReleaseID != "" && in.NewReleaseEdition {
		return res, ErrReleaseChoiceConflict
	}
	switch {
	case in.Title == "":
		if in.ChooseReleaseID != "" || in.NewReleaseEdition {
			return res, ErrReleaseChoiceMissingTitle
		}
		res.Status = IdentityNeedsReview
		res.Outcome = ReleaseOutcomeEmptyTitle
		return res, nil
	case in.Artist.Status != IdentityConfirmed:
		if in.ChooseReleaseID != "" || in.NewReleaseEdition {
			return res, ErrReleaseChoiceArtistUnresolved
		}
		res.Status = IdentityNewCandidate
		res.Outcome = ReleaseOutcomeArtistUnresolved
		return res, nil
	}

	lookup, err := catalog.LookupRelease(ctx, in.Title, in.Artist.MatchedID)
	if err != nil {
		return ReleaseResolution{}, fmt.Errorf("lookup release %q: %w", in.Title, err)
	}
	matches := dedupeAndSortReleaseMatches(lookup.Matches)
	res.Matches = matches

	if in.NewReleaseEdition {
		res.Status = IdentityNewCandidate
		res.Outcome = ReleaseOutcomeNewEditionSelected
		res.ChooseReason = strings.TrimSpace(in.ChooseReason)
		return res, nil
	}

	if in.ChooseReleaseID != "" {
		if len(matches) == 0 {
			return res, ErrReleaseChoiceNoCandidates
		}
		var chosen *ReleaseMatch
		for i := range matches {
			if matches[i].ID == in.ChooseReleaseID {
				cp := matches[i]
				chosen = &cp
				break
			}
		}
		if chosen == nil {
			return res, ErrReleaseChoiceNotFound
		}
		res.Chosen = chosen
		if chosen.Status == "pending_confirmation" {
			return res, ErrReleaseChoicePending
		}
		yearMismatch := in.Year != "" && chosen.ReleaseYear > 0 && strconv.Itoa(chosen.ReleaseYear) != in.Year
		localCat := normalizeCatalogNumber(in.CatalogNumber)
		candCat := normalizeCatalogNumber(chosen.CatalogNumber)
		catalogMismatch := localCat != "" && candCat != "" && localCat != candCat
		reason := strings.TrimSpace(in.ChooseReason)
		if yearMismatch && reason == "" {
			return res, ErrReleaseYearOverrideReasonRequired
		}
		if catalogMismatch && reason == "" {
			return res, ErrReleaseCatalogOverrideReasonRequired
		}
		res.Status = IdentityConfirmed
		res.Outcome = ReleaseOutcomeManualSelected
		res.MatchedID = chosen.ID
		res.YearMismatch = yearMismatch
		res.CatalogMismatch = catalogMismatch
		res.CatalogMatched = localCat != "" && localCat == candCat
		res.ChooseReason = reason
		return res, nil
	}

	switch len(matches) {
	case 0:
		res.Status = IdentityNewCandidate
		res.Outcome = ReleaseOutcomeNoMatches
	case 1:
		m := matches[0]
		localCat := normalizeCatalogNumber(in.CatalogNumber)
		candCat := normalizeCatalogNumber(m.CatalogNumber)
		if localCat != "" && candCat != "" && localCat != candCat {
			res.Status = IdentityNeedsReview
			res.Outcome = ReleaseOutcomeCatalogMismatch
			res.CatalogMismatch = true
			return res, nil
		}
		if in.Year != "" && m.ReleaseYear > 0 && strconv.Itoa(m.ReleaseYear) == in.Year && m.Status != "pending_confirmation" {
			res.Status = IdentityNeedsReview
			res.Outcome = ReleaseOutcomeEditionUnverified
			res.CatalogMatched = localCat != "" && localCat == candCat
			return res, nil
		}
		res.Status = IdentityNeedsReview
		res.Outcome = ReleaseOutcomeEvidenceInsufficient
	default:
		res.Status = IdentityNeedsReview
		res.Outcome = ReleaseOutcomeAmbiguous
	}
	return res, nil
}

func normalizeCatalogNumber(cat string) string {
	return strings.ToUpper(strings.TrimSpace(cat))
}

// ExtractYear returns the leading 4-digit year from date, or "" when absent.
func ExtractYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		if _, err := strconv.Atoi(date[:4]); err == nil {
			return date[:4]
		}
	}
	return ""
}

// dedupeAndSortArtistMatches deduplicates matches by ID and sorts by ID.
func dedupeAndSortArtistMatches(in []ArtistMatch) []ArtistMatch {
	seen := map[string]bool{}
	out := make([]ArtistMatch, 0, len(in))
	for _, m := range in {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// dedupeAndSortReleaseMatches deduplicates matches by ID and sorts by ID.
func dedupeAndSortReleaseMatches(in []ReleaseMatch) []ReleaseMatch {
	seen := map[string]bool{}
	out := make([]ReleaseMatch, 0, len(in))
	for _, m := range in {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
