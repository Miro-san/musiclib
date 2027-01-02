package gallery

import (
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

func TestNeedsCoverCalibration(t *testing.T) {
	cases := []struct {
		name       string
		chk        CoverCalibrationCheck
		wantNeed   bool
		wantReason string
	}{
		{"missing cover", CoverCalibrationCheck{HasCover: false}, true, "missing_cover"},
		{"discogs source", CoverCalibrationCheck{HasCover: true, CoverSource: "discogs", Width: 1200, Height: 1200}, true, "low_priority_source:discogs"},
		{"inline_base64 source", CoverCalibrationCheck{HasCover: true, CoverSource: "inline_base64", Width: 1200, Height: 1200}, true, "low_priority_source:inline_base64"},
		{"unknown dims", CoverCalibrationCheck{HasCover: true, Width: 0, Height: 0}, true, "unknown_dimensions"},
		{"short edge < 600", CoverCalibrationCheck{HasCover: true, Width: 599, Height: 599}, true, "short_edge_below_600"},
		{"non-square 1.12:1", CoverCalibrationCheck{HasCover: true, Width: 1120, Height: 1000}, true, "non_square_aspect_ratio"},
		{"borderline square 1.04:1", CoverCalibrationCheck{HasCover: true, Width: 1040, Height: 1000}, false, "already_calibrated"},
		{"calibrated 1200x1200", CoverCalibrationCheck{HasCover: true, Width: 1200, Height: 1200}, false, "already_calibrated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			need, reason := NeedsCoverCalibration(tc.chk)
			if need != tc.wantNeed || reason != tc.wantReason {
				t.Fatalf("got (%v, %q), want (%v, %q)", need, reason, tc.wantNeed, tc.wantReason)
			}
		})
	}
	if !IsCalibratedCoverQuality(1200, 1200) || !IsCalibratedCoverQuality(600, 620) {
		t.Fatal("expected calibrated quality true for valid square/near-square covers")
	}
	if IsCalibratedCoverQuality(599, 599) || IsCalibratedCoverQuality(1120, 1000) {
		t.Fatal("expected calibrated quality false for small or rectangular covers")
	}
}

func TestSelectCalibratedCoverCandidateStrictMatching(t *testing.T) {
	t.Run("diacritics exact match and tie-break by track count", func(t *testing.T) {
		cands := []lookup.AlbumCandidate{
			{CollectionID: 20, ArtistName: "Die Toten Hosen", CollectionName: "Zuruck zum Gluck", TrackCount: 12, ArtworkURL: "https://is1-ssl.mzstatic.com/a.jpg"},
			{CollectionID: 10, ArtistName: "Die Toten Hosen", CollectionName: "Zurück zum Glück", TrackCount: 14, ArtworkURL: "https://is1-ssl.mzstatic.com/b.jpg"},
		}
		got, ok := SelectCalibratedCoverCandidate([]string{"Die Toten Hosen"}, "Zurück zum Glück", cands)
		if !ok || got.CollectionID != 10 {
			t.Fatalf("expected collection 10, got %+v ok=%v", got, ok)
		}
	})

	t.Run("japanese exact match", func(t *testing.T) {
		cands := []lookup.AlbumCandidate{
			{CollectionID: 7, ArtistName: "Lamp", CollectionName: "恋人へ", TrackCount: 8, ArtworkURL: "https://is1-ssl.mzstatic.com/koibito.jpg"},
		}
		got, ok := SelectCalibratedCoverCandidate([]string{"Lamp"}, "恋人へ", cands)
		if !ok || got.CollectionID != 7 {
			t.Fatalf("expected match for 恋人へ, got %+v ok=%v", got, ok)
		}
	})

	t.Run("rejects wrong artist, tribute, live, single, compilation, empty artwork", func(t *testing.T) {
		cands := []lookup.AlbumCandidate{
			{CollectionID: 1, ArtistName: "Die Toten Hosen Tribute Band", CollectionName: "In Aller Stille", TrackCount: 13, ArtworkURL: "https://is1-ssl.mzstatic.com/1.jpg"},
			{CollectionID: 2, ArtistName: "Die Toten Hosen", CollectionName: "In Aller Stille (Live)", TrackCount: 13, ArtworkURL: "https://is1-ssl.mzstatic.com/2.jpg"},
			{CollectionID: 3, ArtistName: "Die Toten Hosen", CollectionName: "In Aller Stille - Single", TrackCount: 2, ArtworkURL: "https://is1-ssl.mzstatic.com/3.jpg"},
			{CollectionID: 4, ArtistName: "Die Toten Hosen", CollectionName: "In Aller Stille Greatest Hits", TrackCount: 20, ArtworkURL: "https://is1-ssl.mzstatic.com/4.jpg"},
			{CollectionID: 5, ArtistName: "Die Toten Hosen", CollectionName: "In Aller Stille", TrackCount: 13, ArtworkURL: ""},
			{CollectionID: 6, ArtistName: "Various Artists", CollectionName: "In Aller Stille", TrackCount: 13, ArtworkURL: "https://is1-ssl.mzstatic.com/6.jpg"},
		}
		if got, ok := SelectCalibratedCoverCandidate([]string{"Die Toten Hosen"}, "In Aller Stille", cands); ok {
			t.Fatalf("expected strict rejection, got %+v", got)
		}
	})

	t.Run("allows live token when query itself is live", func(t *testing.T) {
		cands := []lookup.AlbumCandidate{
			{CollectionID: 99, ArtistName: "Nirvana", CollectionName: "MTV Unplugged in New York (Live)", TrackCount: 14, ArtworkURL: "https://is1-ssl.mzstatic.com/unplugged.jpg"},
		}
		got, ok := SelectCalibratedCoverCandidate([]string{"Nirvana"}, "MTV Unplugged in New York (Live)", cands)
		if !ok || got.CollectionID != 99 {
			t.Fatalf("expected live match when query specifies live, got %+v ok=%v", got, ok)
		}
	})
}
