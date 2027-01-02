package gallery

import (
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

func TestNormalizeAndMissingStudioAlbums(t *testing.T) {
	discog := NormalizeStudioDiscography(lookup.StudioDiscography{
		Albums: []lookup.StudioAlbum{
			{MBID: "mb-3", Title: "Third", FirstReleaseDate: "2003-06"},
			{MBID: "mb-1", Title: "First Album", FirstReleaseDate: "1997"},
			{MBID: "mb-unknown", Title: "Mystery"},
			{MBID: "MB-1", Title: "First Album Dup", FirstReleaseDate: "1997-01"},
			{MBID: "mb-2", Title: "Second", FirstReleaseDate: "1999-12-01"},
			{MBID: "mb-4", Title: "Fourth", FirstReleaseDate: "2005"},
		},
	})
	if len(discog) != 5 {
		t.Fatalf("normalized len = %d, want 5: %+v", len(discog), discog)
	}
	if discog[0].MBID != "mb-1" || discog[0].FirstReleaseYear == nil || *discog[0].FirstReleaseYear != 1997 {
		t.Fatalf("first album = %+v", discog[0])
	}
	if discog[4].MBID != "mb-unknown" || discog[4].FirstReleaseYear != nil {
		t.Fatalf("unknown year should sort last: %+v", discog[4])
	}

	missing := ComputeMissingStudioAlbums(
		discog,
		[]string{"First Album (Remastered)"},
		[]WishlistMatchInput{
			{WorkTitle: "Second"},
			{WorkTitle: "Alias for Fourth", ExternalMBID: "MB-4"},
		},
	)
	if len(missing) != 2 {
		t.Fatalf("missing len = %d, want 2: %+v", len(missing), missing)
	}
	if missing[0].MBID != "mb-3" || missing[0].FirstReleaseYear == nil || *missing[0].FirstReleaseYear != 2003 {
		t.Fatalf("missing[0] = %+v", missing[0])
	}
	if missing[1].MBID != "mb-unknown" || missing[1].FirstReleaseYear != nil {
		t.Fatalf("missing[1] = %+v", missing[1])
	}

	empty := ComputeMissingStudioAlbums(nil, nil, nil)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty missing = %#v, want non-nil empty slice", empty)
	}
}

func TestSelectUniqueArtistMatching(t *testing.T) {
	idA := "11111111-1111-4111-8111-111111111111"
	idB := "22222222-2222-4222-8222-222222222222"

	if got := SelectUniqueArtistMBIDFromReleaseCredits([]string{"David Tao"}, []lookup.ArtistCredit{{MBID: idA, Name: "David Tao"}}); got != idA {
		t.Fatalf("single credit match = %q, want %q", got, idA)
	}
	if got := SelectUniqueArtistMBIDFromReleaseCredits([]string{"陶喆", "David Tao"}, []lookup.ArtistCredit{
		{MBID: idA, Name: "David Tao"},
		{MBID: idB, Name: "Guest"},
	}); got != idA {
		t.Fatalf("multi credit match = %q, want %q", got, idA)
	}
	if got := SelectUniqueArtistMBIDFromReleaseCredits([]string{"Unknown"}, []lookup.ArtistCredit{{MBID: idA, Name: "Other"}}); got != "" {
		t.Fatalf("mismatched credit should return empty, got %q", got)
	}

	// Alias match succeeds when unique.
	if got, ok := SelectUniqueArtistMatch([]string{"陶喆"}, []lookup.ArtistCandidate{
		{MBID: idA, Name: "David Tao", Aliases: []string{"陶喆"}, Score: 100},
	}); !ok || got != idA {
		t.Fatalf("alias match = (%q, %v), want (%q, true)", got, ok, idA)
	}

	// Ambiguous same-name artists with close scores fail closed.
	if got, ok := SelectUniqueArtistMatch([]string{"Lamp"}, []lookup.ArtistCandidate{
		{MBID: idA, Name: "Lamp", Score: 100},
		{MBID: idB, Name: "Lamp", Score: 96},
	}); ok || got != "" {
		t.Fatalf("ambiguous match = (%q, %v), want empty false", got, ok)
	}

	// Clear winner (100 vs <95) resolves uniquely.
	if got, ok := SelectUniqueArtistMatch([]string{"Lamp"}, []lookup.ArtistCandidate{
		{MBID: idA, Name: "Lamp", Score: 100},
		{MBID: idB, Name: "Lamp", Score: 90},
	}); !ok || got != idA {
		t.Fatalf("clear winner = (%q, %v), want (%q, true)", got, ok, idA)
	}
}
