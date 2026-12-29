package gallery

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

func TestEnrichFromMusicBrainzGraph(t *testing.T) {
	graph := lookup.ReleaseGraph{
		MBID:  "e3544b10-99b6-44e3-9378-a29656a71234",
		Title: "Recital",
		Tracks: []lookup.GraphTrack{
			{
				Disc:     1,
				Position: 1,
				Title:    "Prelude",
				Recording: lookup.Recording{
					MBID:  "r1",
					Title: "Prelude Rec",
					Credits: []lookup.ArtistRelation{
						{Name: "Soloist A", Role: "instrument", Attributes: []string{"solo", "piano"}},
						{Name: "Soloist A", Role: "instrument", Attributes: []string{"solo", "piano"}}, // duplicate
					},
					Works: []lookup.Work{
						{
							MBID:  "w1",
							Title: "BWV 988",
							Credits: []lookup.ArtistRelation{
								{Name: "J.S. Bach", Role: "composer"},
							},
						},
					},
				},
			},
			{
				Disc:     2,
				Position: 1,
				Title:    "",
				Recording: lookup.Recording{
					MBID:  "r2",
					Title: "Aria Fallback",
					Credits: []lookup.ArtistRelation{
						{Name: "Soloist B", Role: "instrument", Attributes: []string{"solo", "piano"}},
					},
				},
			},
		},
	}

	got, err := EnrichFromMusicBrainzGraph(graph)
	if err != nil {
		t.Fatalf("EnrichFromMusicBrainzGraph: %v", err)
	}
	if got.ArchiveSource != "musicbrainz:e3544b10-99b6-44e3-9378-a29656a71234" {
		t.Fatalf("archive_source = %q", got.ArchiveSource)
	}
	if len(got.Tracks) != 2 || got.Tracks[1].DiscNumber != 2 || got.Tracks[1].Title != "Aria Fallback" {
		t.Fatalf("unexpected tracks: %+v", got.Tracks)
	}
	if len(got.Credits) != 2 ||
		got.Credits[0] != (CreditEntry{Role: "instrument (solo, piano)", Value: "Soloist A, Soloist B"}) ||
		got.Credits[1] != (CreditEntry{Role: "composer", Value: "J.S. Bach"}) {
		t.Fatalf("unexpected credits: %+v", got.Credits)
	}

	var decodedTracks []ArchiveTrack
	if err := json.Unmarshal([]byte(got.TracklistJSON), &decodedTracks); err != nil {
		t.Fatalf("unmarshal tracklist_json: %v", err)
	}
	if len(decodedTracks) != 2 {
		t.Fatalf("decodedTracks len = %d", len(decodedTracks))
	}
	parsedCredits, err := ParseCreditsJSON(got.CreditsJSON)
	if err != nil || len(parsedCredits) != 2 {
		t.Fatalf("ParseCreditsJSON: %+v, err=%v", parsedCredits, err)
	}

	if _, err := EnrichFromMusicBrainzGraph(lookup.ReleaseGraph{}); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("expected ErrInvalidGalleryInput for empty MBID, got %v", err)
	}
}

func TestEnrichFromDiscogsRelease(t *testing.T) {
	rel := lookup.DiscogsRelease{
		ID:    101,
		Title: "Suite Album",
		Credits: []lookup.DiscogsCredit{
			{Name: "Producer X", Role: "Produced By"},
		},
		Companies: []lookup.DiscogsCompany{
			{Name: "Plant Y", Role: "Pressed By"},
		},
		Tracks: []lookup.DiscogsTrack{
			{Type: "heading", Title: "CD 1"},
			{
				Position: "A1",
				Type:     "index",
				Title:    "Suite",
				Credits:  []lookup.DiscogsCredit{{Name: "Arranger Z", Role: "Arranged By"}},
				SubTracks: []lookup.DiscogsTrack{
					{Position: "A1a", Title: "Intro", Duration: "1:10", Credits: []lookup.DiscogsCredit{{Name: "Guest", Role: "Voice"}}},
					{Position: "A1b", Title: "Theme", Duration: "2:20"},
				},
			},
			{Position: "B1", Title: "Finale", Duration: "3:30"},
			{Type: "heading", Title: "Disc 2"},
			{Position: "1", Title: "Bonus One", Duration: "4:00"},
			{Position: "CD2-2", Title: "Bonus Two", Duration: "4:15"},
		},
	}

	got, err := EnrichFromDiscogsRelease(rel)
	if err != nil {
		t.Fatalf("EnrichFromDiscogsRelease: %v", err)
	}
	if got.ArchiveSource != "discogs:101" {
		t.Fatalf("archive_source = %q", got.ArchiveSource)
	}
	wantTracks := []ArchiveTrack{
		{DiscNumber: 1, TrackNumber: 1, Title: "Intro", Duration: "1:10"},
		{DiscNumber: 1, TrackNumber: 2, Title: "Theme", Duration: "2:20"},
		{DiscNumber: 1, TrackNumber: 3, Title: "Finale", Duration: "3:30"},
		{DiscNumber: 2, TrackNumber: 1, Title: "Bonus One", Duration: "4:00"},
		{DiscNumber: 2, TrackNumber: 2, Title: "Bonus Two", Duration: "4:15"},
	}
	if len(got.Tracks) != len(wantTracks) {
		t.Fatalf("tracks = %+v, want %+v", got.Tracks, wantTracks)
	}
	for i := range wantTracks {
		if got.Tracks[i] != wantTracks[i] {
			t.Fatalf("track[%d] = %+v, want %+v", i, got.Tracks[i], wantTracks[i])
		}
	}
	if len(got.Credits) != 4 {
		t.Fatalf("credits = %+v, want 4 entries", got.Credits)
	}
	if got.Credits[0] != (CreditEntry{Role: "Produced By", Value: "Producer X"}) ||
		got.Credits[1] != (CreditEntry{Role: "Arranged By", Value: "Arranger Z"}) ||
		got.Credits[2] != (CreditEntry{Role: "Voice", Value: "Guest"}) ||
		got.Credits[3] != (CreditEntry{Role: "Pressed By", Value: "Plant Y"}) {
		t.Fatalf("unexpected credits: %+v", got.Credits)
	}

	if _, err := EnrichFromDiscogsRelease(lookup.DiscogsRelease{ID: 0}); !errors.Is(err, ErrInvalidGalleryInput) {
		t.Fatalf("expected ErrInvalidGalleryInput for non-positive ID, got %v", err)
	}
}
