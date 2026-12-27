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
	ID          string `json:"id"`
	Title       string `json:"title"`
	ReleaseYear int    `json:"release_year,omitempty"`
	Status      string `json:"status,omitempty"`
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
	ErrReleaseChoiceMissingTitle     = errors.New("release choice requires an album title")
	ErrReleaseChoiceArtistUnresolved = errors.New("release choice requires a uniquely matched artist")
	ErrReleaseChoiceNoCandidates     = errors.New("no existing release candidates available")
	ErrReleaseChoiceNotFound         = errors.New("chosen release id is not in candidate list")
	ErrReleaseChoicePending          = errors.New("pending_confirmation release cannot be selected as confirmed")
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
	matches := DedupeAndSortArtistMatches(lookup.Matches)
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
	ReleaseOutcomeEvidenceInsufficient ReleaseOutcome = "evidence_insufficient"
	ReleaseOutcomeAmbiguous            ReleaseOutcome = "ambiguous"
	ReleaseOutcomeManualSelected       ReleaseOutcome = "manual_selected"
)

// ReleaseResolution is the structured, locale-free result of matching a local
// release title against a read-only CatalogReader.
type ReleaseResolution struct {
	Status       IdentityStatus
	Outcome      ReleaseOutcome
	Title        string
	MatchedID    string
	Matches      []ReleaseMatch
	Chosen       *ReleaseMatch
	YearMismatch bool
}

// ResolveRelease enforces R-02 edition identity boundaries:
//   - title+artist alone never confirms a specific release version;
//   - a single match is confirmed only when year matches and status is not
//     pending_confirmation;
//   - an explicit chooseReleaseID selects among album-level candidates and
//     rejects pending_confirmation rows.
func ResolveRelease(ctx context.Context, title, year string, artist ArtistResolution, chooseReleaseID string, catalog CatalogReader) (ReleaseResolution, error) {
	if catalog == nil {
		return ReleaseResolution{}, errors.New("core: catalog reader is nil")
	}
	res := ReleaseResolution{Title: title}
	switch {
	case title == "":
		if chooseReleaseID != "" {
			return res, ErrReleaseChoiceMissingTitle
		}
		res.Status = IdentityNeedsReview
		res.Outcome = ReleaseOutcomeEmptyTitle
		return res, nil
	case artist.Status != IdentityConfirmed:
		if chooseReleaseID != "" {
			return res, ErrReleaseChoiceArtistUnresolved
		}
		res.Status = IdentityNewCandidate
		res.Outcome = ReleaseOutcomeArtistUnresolved
		return res, nil
	}

	lookup, err := catalog.LookupRelease(ctx, title, artist.MatchedID)
	if err != nil {
		return ReleaseResolution{}, fmt.Errorf("lookup release %q: %w", title, err)
	}
	matches := DedupeAndSortReleaseMatches(lookup.Matches)
	res.Matches = matches

	if chooseReleaseID != "" {
		if len(matches) == 0 {
			return res, ErrReleaseChoiceNoCandidates
		}
		var chosen *ReleaseMatch
		for i := range matches {
			if matches[i].ID == chooseReleaseID {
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
		res.Status = IdentityConfirmed
		res.Outcome = ReleaseOutcomeManualSelected
		res.MatchedID = chosen.ID
		res.YearMismatch = year != "" && chosen.ReleaseYear > 0 && strconv.Itoa(chosen.ReleaseYear) != year
		return res, nil
	}

	switch len(matches) {
	case 0:
		res.Status = IdentityNewCandidate
		res.Outcome = ReleaseOutcomeNoMatches
	case 1:
		m := matches[0]
		if year != "" && m.ReleaseYear > 0 && strconv.Itoa(m.ReleaseYear) == year && m.Status != "pending_confirmation" {
			res.Status = IdentityConfirmed
			res.Outcome = ReleaseOutcomeSingleConsistent
			res.MatchedID = m.ID
		} else {
			res.Status = IdentityNeedsReview
			res.Outcome = ReleaseOutcomeEvidenceInsufficient
		}
	default:
		res.Status = IdentityNeedsReview
		res.Outcome = ReleaseOutcomeAmbiguous
	}
	return res, nil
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

// DedupeAndSortArtistMatches deduplicates matches by ID and sorts by ID.
func DedupeAndSortArtistMatches(in []ArtistMatch) []ArtistMatch {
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

// DedupeAndSortReleaseMatches deduplicates matches by ID and sorts by ID.
func DedupeAndSortReleaseMatches(in []ReleaseMatch) []ReleaseMatch {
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
