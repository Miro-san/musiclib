package gallery

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
)

func TestDetectLyricsLanguage(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"simplified chinese", "[ar:林俊杰]\n[00:01.00]她说的每一句话我都记得", "zh"},
		{"traditional chinese", "[00:01.00]不想讓你知道我有多麼喜歡你", "zh"},
		{"japanese with kanji and kana", "[00:01.00]最後のキスはタバコのflavorがした", "ja"},
		{"korean", "[00:01.00]사랑한다고 말할 걸 그랬어", "ko"},
		{"english", "[00:01.00]We could be heroes just for one day", "other"},
		{"empty metadata only", "[ar:Artist]\n[ti:Song]\n[00:01.00]", "other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectLyricsLanguage(tc.raw); got != tc.want {
				t.Fatalf("DetectLyricsLanguage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDecomposeAndReconstructTranslatedLyrics(t *testing.T) {
	synced := "[ar:David Bowie]\n[00:01.20]I, I will be king\n[00:05.00]\n[00:08.50]And you, you will be queen"
	tpl, lines := DecomposeLyricsForTranslation("ignored", synced)
	wantLines := []string{"I, I will be king", "And you, you will be queen"}
	if !tpl.HasSynced || !reflect.DeepEqual(lines, wantLines) {
		t.Fatalf("decompose = (synced=%v lines=%v), want %v", tpl.HasSynced, lines, wantLines)
	}

	plain, outSynced, err := ReconstructTranslatedLyrics(tpl, []string{"我，我将成为国王", "而你，你将成为王后"})
	if err != nil {
		t.Fatalf("ReconstructTranslatedLyrics: %v", err)
	}
	wantSynced := "[ar:David Bowie]\n[00:01.20]我，我将成为国王\n[00:05.00]\n[00:08.50]而你，你将成为王后"
	if outSynced != wantSynced {
		t.Fatalf("synced =\n%s\nwant:\n%s", outSynced, wantSynced)
	}
	if plain != "我，我将成为国王\n而你，你将成为王后" {
		t.Fatalf("plain = %q", plain)
	}

	// Mismatched count fails closed.
	if _, _, err := ReconstructTranslatedLyrics(tpl, []string{"only one"}); err == nil {
		t.Fatal("expected line count mismatch error")
	}

	// Source hash is CRLF-insensitive.
	h1 := ComputeLyricSourceHash("Line A\r\nLine B", "[00:01.00]Line A\r\n")
	h2 := ComputeLyricSourceHash("Line A\nLine B", "[00:01.00]Line A")
	if h1 != h2 || len(h1) != 64 {
		t.Fatalf("hash mismatch: %q vs %q", h1, h2)
	}
}

func TestMergeLocalTrackDurationsAndParse(t *testing.T) {
	if got := ParseTrackDurationSeconds("3:45"); got != 225 {
		t.Fatalf("ParseTrackDurationSeconds(3:45) = %v", got)
	}
	if got := ParseTrackDurationSeconds("1:02:03"); got != 3723 {
		t.Fatalf("ParseTrackDurationSeconds(1:02:03) = %v", got)
	}
	if got := ParseTrackDurationSeconds("bad"); got != 0 {
		t.Fatalf("ParseTrackDurationSeconds(bad) = %v", got)
	}

	ext := EnrichedArchive{
		ArchiveSource: "musicbrainz:mb-1",
		Tracks:        []ArchiveTrack{{DiscNumber: 1, TrackNumber: 1, Title: "Track One"}},
	}
	localTL := `[{"disc_number":1,"track_number":1,"title":"Local One","artist":"Guest Singer","duration":"4:12"}]`
	merged := MergeLocalTrackDurations(ext, localTL)
	if merged.Tracks[0].Duration != "4:12" || !strings.Contains(merged.TracklistJSON, `"duration":"4:12"`) {
		t.Fatalf("duration not preserved: %+v", merged)
	}
	if merged.Tracks[0].Artist != "Guest Singer" || !strings.Contains(merged.TracklistJSON, `"artist":"Guest Singer"`) {
		t.Fatalf("artist not preserved: %+v", merged)
	}
}

func TestBuildLocalTracklistCompilationArtistAndLRCLIBCandidates(t *testing.T) {
	soloInputs := []LocalAudioTrackInput{
		{FileName: "01.flac", DiscNumber: 1, TrackNumber: 1, Title: "A", Artist: "David Tao", AlbumArtist: "David Tao", DurationSec: 200},
		{FileName: "02.flac", DiscNumber: 1, TrackNumber: 2, Title: "B", Artist: "David Tao", AlbumArtist: "David Tao", DurationSec: 210},
	}
	soloTracks, soloJSON, err := BuildLocalTracklistWithAlbumArtist(soloInputs, "David Tao")
	if err != nil {
		t.Fatal(err)
	}
	if soloTracks[0].Artist != "" || strings.Contains(soloJSON, `"artist"`) {
		t.Fatalf("solo album should omit redundant artist: %s", soloJSON)
	}

	compInputs := []LocalAudioTrackInput{
		{FileName: "01.flac", DiscNumber: 1, TrackNumber: 1, Title: "Song A", Artist: "Alice", DurationSec: 180},
		{FileName: "02.flac", DiscNumber: 1, TrackNumber: 2, Title: "Song B", Artist: "Bob", DurationSec: 190},
	}
	compTracks, compJSON, err := BuildLocalTracklistWithAlbumArtist(compInputs, "Various Artists")
	if err != nil {
		t.Fatal(err)
	}
	if compTracks[0].Artist != "Alice" || compTracks[1].Artist != "Bob" || !strings.Contains(compJSON, `"artist":"Alice"`) {
		t.Fatalf("compilation should emit per-track artist: %+v", compTracks)
	}

	guestTracks, _, err := BuildLocalTracklistWithAlbumArtist([]LocalAudioTrackInput{
		{FileName: "01.flac", DiscNumber: 1, TrackNumber: 1, Title: "Main", Artist: "Solo"},
		{FileName: "02.flac", DiscNumber: 1, TrackNumber: 2, Title: "Collab", Artist: "Solo feat. Guest"},
	}, "Solo")
	if err != nil {
		t.Fatal(err)
	}
	if guestTracks[0].Artist != "" || guestTracks[1].Artist != "Solo feat. Guest" {
		t.Fatalf("expected guest track artist preserved only where distinct: %+v", guestTracks)
	}

	if got := ResolveLRCLIBArtistCandidates("Alice", "Various Artists"); !reflect.DeepEqual(got, []string{"Alice"}) {
		t.Fatalf("VA candidates=%v, want [Alice]", got)
	}
	if got := ResolveLRCLIBArtistCandidates("Alice feat. Bob", "Alice"); !reflect.DeepEqual(got, []string{"Alice feat. Bob", "Alice"}) {
		t.Fatalf("fallback candidates=%v", got)
	}
	if got := ResolveLRCLIBArtistCandidates("群星", "Various Artists"); !reflect.DeepEqual(got, []string{"Various Artists"}) {
		t.Fatalf("compilation placeholder candidates=%v", got)
	}
}

func TestSelectUniqueAutoMatch(t *testing.T) {
	q := AutoMatchQuery{Title: "First Love", Artist: "Utada Hikaru", LocalTrackCount: 12}

	unique := SelectUniqueAutoMatch(q, []lookup.AlbumCandidate{
		{MBID: "mb-1", CollectionName: "First Love", ArtistName: "Utada Hikaru", TrackCount: 12},
		{MBID: "mb-2", CollectionName: "First Love (Deluxe)", ArtistName: "Utada Hikaru", TrackCount: 15},
	})
	if unique.Status != "matched" || unique.Matched == nil || unique.Matched.MBID != "mb-1" {
		t.Fatalf("expected unique match mb-1, got %+v", unique)
	}

	ambig := SelectUniqueAutoMatch(q, []lookup.AlbumCandidate{
		{MBID: "mb-1", CollectionName: "First Love", ArtistName: "Utada Hikaru", TrackCount: 12},
		{MBID: "mb-2", CollectionName: "First Love", ArtistName: "Utada Hikaru", TrackCount: 12},
	})
	if ambig.Status != "needs_review" || len(ambig.Candidates) != 2 {
		t.Fatalf("expected ambiguous needs_review, got %+v", ambig)
	}

	mismatchCount := SelectUniqueAutoMatch(q, []lookup.AlbumCandidate{
		{MBID: "mb-1", CollectionName: "First Love", ArtistName: "Utada Hikaru", TrackCount: 10},
	})
	if mismatchCount.Status != "needs_review" || mismatchCount.Reason != "no_exact_high_confidence_match" {
		t.Fatalf("expected track count mismatch needs_review, got %+v", mismatchCount)
	}

	none := SelectUniqueAutoMatch(q, nil)
	if none.Status != "not_found" {
		t.Fatalf("expected not_found, got %+v", none)
	}
}
