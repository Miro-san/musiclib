package core

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type stubCatalog struct {
	artists    map[string]ArtistLookup
	releases   map[string]ReleaseLookup
	artistErr  error
	releaseErr error
}

func (s *stubCatalog) LookupArtist(_ context.Context, name string) (ArtistLookup, error) {
	if s.artistErr != nil {
		return ArtistLookup{}, s.artistErr
	}
	return s.artists[name], nil
}

func (s *stubCatalog) LookupRelease(_ context.Context, title, artistID string) (ReleaseLookup, error) {
	if s.releaseErr != nil {
		return ReleaseLookup{}, s.releaseErr
	}
	return s.releases[title+"\x00"+artistID], nil
}

func TestResolveArtist(t *testing.T) {
	ctx := context.Background()

	if _, err := ResolveArtist(ctx, "A", nil); err == nil {
		t.Fatal("nil catalog should return error")
	}

	empty, err := ResolveArtist(ctx, "", &stubCatalog{})
	if err != nil {
		t.Fatalf("empty tag: %v", err)
	}
	if empty.Status != IdentityNeedsReview || empty.EffectiveName != "" {
		t.Fatalf("empty = %+v", empty)
	}

	none, err := ResolveArtist(ctx, "NewArtist", &stubCatalog{})
	if err != nil {
		t.Fatalf("no match: %v", err)
	}
	if none.Status != IdentityNewCandidate || none.EffectiveName != "NewArtist" || none.MatchedID != "" {
		t.Fatalf("none = %+v", none)
	}

	singleDisplay, err := ResolveArtist(ctx, "David Tao", &stubCatalog{
		artists: map[string]ArtistLookup{
			"David Tao": {Matches: []ArtistMatch{
				{ID: "a1", CanonicalName: "David Tao", DisplayName: "陶喆", MatchedVia: "alias"},
				{ID: "a1", CanonicalName: "David Tao", DisplayName: "陶喆", MatchedVia: "alias"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("single display: %v", err)
	}
	if singleDisplay.Status != IdentityConfirmed || singleDisplay.MatchedID != "a1" || singleDisplay.MatchedVia != "alias" ||
		!singleDisplay.DisplayNameUsed || singleDisplay.EffectiveName != "陶喆" || len(singleDisplay.Matches) != 1 {
		t.Fatalf("singleDisplay = %+v", singleDisplay)
	}

	singleCanonical, err := ResolveArtist(ctx, "Artist", &stubCatalog{
		artists: map[string]ArtistLookup{
			"Artist": {Matches: []ArtistMatch{{ID: "a2", CanonicalName: "Artist", MatchedVia: "canonical_name"}}},
		},
	})
	if err != nil {
		t.Fatalf("single canonical: %v", err)
	}
	if singleCanonical.Status != IdentityConfirmed || singleCanonical.DisplayNameUsed || singleCanonical.EffectiveName != "Artist" {
		t.Fatalf("singleCanonical = %+v", singleCanonical)
	}

	ambig, err := ResolveArtist(ctx, "Dup", &stubCatalog{
		artists: map[string]ArtistLookup{
			"Dup": {Matches: []ArtistMatch{
				{ID: "a2", CanonicalName: "Dup"},
				{ID: "a1", CanonicalName: "Dup"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("ambiguous: %v", err)
	}
	if ambig.Status != IdentityNeedsReview || len(ambig.Matches) != 2 || ambig.Matches[0].ID != "a1" {
		t.Fatalf("ambig = %+v", ambig)
	}

	if _, err := ResolveArtist(ctx, "Err", &stubCatalog{artistErr: errors.New("boom")}); err == nil || !strings.Contains(err.Error(), "lookup artist") {
		t.Fatalf("lookup err = %v", err)
	}
}

func TestResolveReleaseOutcomes(t *testing.T) {
	ctx := context.Background()
	confirmedArtist := ArtistResolution{Status: IdentityConfirmed, MatchedID: "a1"}
	unresolvedArtist := ArtistResolution{Status: IdentityNewCandidate}

	if _, err := ResolveRelease(ctx, "Album", "2026", confirmedArtist, "", nil); err == nil {
		t.Fatal("nil catalog should return error")
	}

	r, err := ResolveRelease(ctx, "", "2026", confirmedArtist, "", &stubCatalog{})
	if err != nil || r.Status != IdentityNeedsReview || r.Outcome != ReleaseOutcomeEmptyTitle {
		t.Fatalf("empty title = %+v err=%v", r, err)
	}

	r, err = ResolveRelease(ctx, "Album", "2026", unresolvedArtist, "", &stubCatalog{})
	if err != nil || r.Status != IdentityNewCandidate || r.Outcome != ReleaseOutcomeArtistUnresolved {
		t.Fatalf("artist unresolved = %+v err=%v", r, err)
	}

	r, err = ResolveRelease(ctx, "Album", "2026", confirmedArtist, "", &stubCatalog{})
	if err != nil || r.Status != IdentityNewCandidate || r.Outcome != ReleaseOutcomeNoMatches {
		t.Fatalf("no matches = %+v err=%v", r, err)
	}

	r, err = ResolveRelease(ctx, "Album", "2026", confirmedArtist, "", &stubCatalog{
		releases: map[string]ReleaseLookup{
			"Album\x00a1": {Matches: []ReleaseMatch{{ID: "r1", Title: "Album", ReleaseYear: 2026, Status: "confirmed"}}},
		},
	})
	if err != nil || r.Status != IdentityConfirmed || r.Outcome != ReleaseOutcomeSingleConsistent || r.MatchedID != "r1" {
		t.Fatalf("single consistent = %+v err=%v", r, err)
	}

	for _, tc := range []struct {
		name  string
		year  string
		match ReleaseMatch
	}{
		{"missing local year", "", ReleaseMatch{ID: "r1", Title: "Album", ReleaseYear: 2026, Status: "confirmed"}},
		{"missing release year", "2026", ReleaseMatch{ID: "r1", Title: "Album", ReleaseYear: 0, Status: "confirmed"}},
		{"year mismatch", "2026", ReleaseMatch{ID: "r1", Title: "Album", ReleaseYear: 2020, Status: "confirmed"}},
		{"pending row", "2026", ReleaseMatch{ID: "r1", Title: "Album", ReleaseYear: 2026, Status: "pending_confirmation"}},
	} {
		r, err = ResolveRelease(ctx, "Album", tc.year, confirmedArtist, "", &stubCatalog{
			releases: map[string]ReleaseLookup{"Album\x00a1": {Matches: []ReleaseMatch{tc.match}}},
		})
		if err != nil || r.Status != IdentityNeedsReview || r.Outcome != ReleaseOutcomeEvidenceInsufficient || r.MatchedID != "" {
			t.Fatalf("%s: got %+v err=%v", tc.name, r, err)
		}
	}

	r, err = ResolveRelease(ctx, "Album", "2026", confirmedArtist, "", &stubCatalog{
		releases: map[string]ReleaseLookup{
			"Album\x00a1": {Matches: []ReleaseMatch{
				{ID: "r2", Title: "Album", ReleaseYear: 2026, Status: "confirmed"},
				{ID: "r1", Title: "Album", ReleaseYear: 2020, Status: "confirmed"},
				{ID: "r1", Title: "Album", ReleaseYear: 2020, Status: "confirmed"},
			}},
		},
	})
	if err != nil || r.Status != IdentityNeedsReview || r.Outcome != ReleaseOutcomeAmbiguous || len(r.Matches) != 2 || r.Matches[0].ID != "r1" {
		t.Fatalf("ambiguous = %+v err=%v", r, err)
	}

	r, err = ResolveRelease(ctx, "Album", "2026", confirmedArtist, "r1", &stubCatalog{
		releases: map[string]ReleaseLookup{
			"Album\x00a1": {Matches: []ReleaseMatch{
				{ID: "r2", Title: "Album", ReleaseYear: 2026, Status: "confirmed"},
				{ID: "r1", Title: "Album", ReleaseYear: 2020, Status: "confirmed"},
			}},
		},
	})
	if err != nil || r.Status != IdentityConfirmed || r.Outcome != ReleaseOutcomeManualSelected || r.MatchedID != "r1" || r.Chosen == nil || !r.YearMismatch {
		t.Fatalf("manual selected with year mismatch = %+v err=%v", r, err)
	}

	if _, err := ResolveRelease(ctx, "Album", "2026", confirmedArtist, "", &stubCatalog{releaseErr: errors.New("boom")}); err == nil || !strings.Contains(err.Error(), "lookup release") {
		t.Fatalf("lookup err = %v", err)
	}
}

func TestResolveReleaseChoiceErrors(t *testing.T) {
	ctx := context.Background()
	confirmedArtist := ArtistResolution{Status: IdentityConfirmed, MatchedID: "a1"}
	unresolvedArtist := ArtistResolution{Status: IdentityNewCandidate}

	if _, err := ResolveRelease(ctx, "", "2026", confirmedArtist, "r1", &stubCatalog{}); !errors.Is(err, ErrReleaseChoiceMissingTitle) {
		t.Fatalf("missing title err = %v", err)
	}
	if _, err := ResolveRelease(ctx, "Album", "2026", unresolvedArtist, "r1", &stubCatalog{}); !errors.Is(err, ErrReleaseChoiceArtistUnresolved) {
		t.Fatalf("artist unresolved err = %v", err)
	}
	if _, err := ResolveRelease(ctx, "Album", "2026", confirmedArtist, "r1", &stubCatalog{}); !errors.Is(err, ErrReleaseChoiceNoCandidates) {
		t.Fatalf("no candidates err = %v", err)
	}
	r, err := ResolveRelease(ctx, "Album", "2026", confirmedArtist, "nope", &stubCatalog{
		releases: map[string]ReleaseLookup{
			"Album\x00a1": {Matches: []ReleaseMatch{{ID: "r1", Title: "Album", Status: "confirmed"}}},
		},
	})
	if !errors.Is(err, ErrReleaseChoiceNotFound) || len(r.Matches) != 1 {
		t.Fatalf("not found = %+v err=%v", r, err)
	}
	r, err = ResolveRelease(ctx, "Album", "2026", confirmedArtist, "rp", &stubCatalog{
		releases: map[string]ReleaseLookup{
			"Album\x00a1": {Matches: []ReleaseMatch{{ID: "rp", Title: "Album", Status: "pending_confirmation"}}},
		},
	})
	if !errors.Is(err, ErrReleaseChoicePending) || r.Chosen == nil || r.Chosen.ID != "rp" {
		t.Fatalf("pending = %+v err=%v", r, err)
	}
}

func TestMatchHelpers(t *testing.T) {
	if ExtractYear("2026-06-29") != "2026" || ExtractYear(" 1999 ") != "1999" || ExtractYear("abcd") != "" || ExtractYear("20") != "" {
		t.Fatal("ExtractYear returned unexpected result")
	}
	if WorstIdentityStatus(IdentityConfirmed, IdentityConfirmed) != IdentityConfirmed ||
		WorstIdentityStatus(IdentityConfirmed, IdentityNewCandidate) != IdentityNewCandidate ||
		WorstIdentityStatus(IdentityNewCandidate, IdentityNeedsReview) != IdentityNeedsReview {
		t.Fatal("WorstIdentityStatus returned unexpected result")
	}
	am := DedupeAndSortArtistMatches([]ArtistMatch{{ID: "b"}, {ID: "a"}, {ID: "b"}})
	if !reflect.DeepEqual(am, []ArtistMatch{{ID: "a"}, {ID: "b"}}) {
		t.Fatalf("DedupeAndSortArtistMatches = %+v", am)
	}
	rm := DedupeAndSortReleaseMatches([]ReleaseMatch{{ID: "r2"}, {ID: "r1"}, {ID: "r2"}})
	if !reflect.DeepEqual(rm, []ReleaseMatch{{ID: "r1"}, {ID: "r2"}}) {
		t.Fatalf("DedupeAndSortReleaseMatches = %+v", rm)
	}
	if !IsFirstBatchTagAlias("TRACKNUMBER") || !IsFirstBatchTagAlias(" title ") || !IsFirstBatchTagAlias("year") {
		t.Fatal("expected first-batch aliases to return true")
	}
	if IsFirstBatchTagAlias("disc") || IsFirstBatchTagAlias("album_artist") || IsFirstBatchTagAlias("comment") {
		t.Fatal("expected non-first-batch keys to return false")
	}
}
