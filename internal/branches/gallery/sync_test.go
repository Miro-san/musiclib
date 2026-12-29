package gallery

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestRankExternalCoverCandidates(t *testing.T) {
	files := []string{
		"notes.txt",
		"sub/cover.jpg",
		"LARGE_COVER.JPG",
		"front.png",
		"Front.jpeg",
		"folder.png",
		"FOLDER.jpg",
		"cover.png",
		"Cover.JPEG",
		"cover.jpg",
		"back.jpg",
	}
	got := RankExternalCoverCandidates(files)
	want := []string{
		"cover.jpg",
		"Cover.JPEG",
		"cover.png",
		"Front.jpeg",
		"front.png",
		"LARGE_COVER.JPG",
		"FOLDER.jpg",
		"folder.png",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RankExternalCoverCandidates = %v, want %v", got, want)
	}

	best, ok := SelectExternalCoverCandidate([]string{"folder.jpg", "large_cover.jpg"})
	if !ok || best != "large_cover.jpg" {
		t.Fatalf("SelectExternalCoverCandidate = (%q, %v), want (large_cover.jpg, true)", best, ok)
	}
	if _, ok := SelectExternalCoverCandidate([]string{"readme.txt", "nested/cover.jpg"}); ok {
		t.Fatal("expected no candidate")
	}
}

func TestCoverCacheRelPath(t *testing.T) {
	sha := strings.Repeat("a1", 32)
	gotJPG, err := CoverCacheRelPath(strings.ToUpper(sha), "image/jpeg")
	if err != nil {
		t.Fatalf("CoverCacheRelPath jpeg: %v", err)
	}
	if gotJPG != "by-sha256/a1/"+sha+".jpg" {
		t.Fatalf("got %q", gotJPG)
	}
	gotPNG, err := CoverCacheRelPath(sha, "image/png")
	if err != nil {
		t.Fatalf("CoverCacheRelPath png: %v", err)
	}
	if gotPNG != "by-sha256/a1/"+sha+".png" {
		t.Fatalf("got %q", gotPNG)
	}
	if _, err := CoverCacheRelPath("short", "image/jpeg"); err == nil {
		t.Fatal("expected error for short sha")
	}
	if _, err := CoverCacheRelPath(strings.Repeat("z", 64), "image/jpeg"); err == nil {
		t.Fatal("expected error for non-hex sha")
	}
	if _, err := CoverCacheRelPath(sha, "image/webp"); err == nil {
		t.Fatal("expected error for unsupported mime")
	}
}

func TestExtractAndParseEmbeddedLyrics(t *testing.T) {
	// Priority order: lyrics > ©lyr > lyrics-chi > lyrics-eng > lyrics-jpn > unsyncedlyrics.
	val, ok := ExtractEmbeddedLyricsTag(map[string]string{
		"UNSYNCEDLYRICS": "unsynced",
		"lyrics-eng":     "english",
		"©LYR":           "[00:01.00]apple synced",
		"lyrics":         "   ",
	})
	if !ok || val != "[00:01.00]apple synced" {
		t.Fatalf("ExtractEmbeddedLyricsTag = (%q, %v)", val, ok)
	}

	val2, ok := ExtractEmbeddedLyricsTag(map[string]string{
		"LYRICS": "plain top priority",
		"©lyr":   "[00:01.00]second priority",
	})
	if !ok || val2 != "plain top priority" {
		t.Fatalf("expected lyrics to beat ©lyr, got (%q, %v)", val2, ok)
	}

	if _, ok := ExtractEmbeddedLyricsTag(map[string]string{"title": "Song", "lyrics-jpn": " \t\n "}); ok {
		t.Fatal("expected blank lyrics to be ignored")
	}

	synced, ok := ParseEmbeddedLyrics("\uFEFF[ar:Artist]\r\n[00:12.34]First line\r\n[00:16.00]Second line\r\n")
	if !ok {
		t.Fatal("ParseEmbeddedLyrics synced returned false")
	}
	if synced.SyncedLRC == "" || !strings.Contains(synced.SyncedLRC, "[00:12.34]First line") {
		t.Fatalf("expected synced_lrc preserved, got %+v", synced)
	}
	if synced.PlainText != "First line\nSecond line" {
		t.Fatalf("plain_text = %q, want stripped lines", synced.PlainText)
	}

	plain, ok := ParseEmbeddedLyrics("Line A\r\nLine B\n")
	if !ok {
		t.Fatal("ParseEmbeddedLyrics plain returned false")
	}
	if plain.SyncedLRC != "" || plain.PlainText != "Line A\nLine B" {
		t.Fatalf("unexpected plain lyrics: %+v", plain)
	}
	if _, ok := ParseEmbeddedLyrics("   \r\n\t "); ok {
		t.Fatal("expected whitespace embedded lyrics to return false")
	}
}

func TestBuildLocalTracklistSortingAndFormatting(t *testing.T) {
	if got := FormatTrackDuration(0); got != "" {
		t.Fatalf("0s = %q", got)
	}
	if got := FormatTrackDuration(math.NaN()); got != "" {
		t.Fatalf("NaN = %q", got)
	}
	if got := FormatTrackDuration(245.6); got != "4:06" {
		t.Fatalf("245.6s = %q, want 4:06", got)
	}
	if got := FormatTrackDuration(3723.2); got != "1:02:03" {
		t.Fatalf("3723.2s = %q, want 1:02:03", got)
	}

	inputs := []LocalAudioTrackInput{
		ParseLocalAudioTrackInput("M500000999.flac", core.TagProbeResult{
			DurationSeconds: 182.2,
			RawTags:         map[string]string{"disc": "2/2", "track": "1/5", "title": "Disc Two Opener"},
		}),
		ParseLocalAudioTrackInput("M500000002.flac", core.TagProbeResult{
			DurationSeconds: 210.4,
			RawTags:         map[string]string{"disc": "1/2", "track": "2/10", "title": "Second Song"},
		}),
		ParseLocalAudioTrackInput("bonus_b.flac", core.TagProbeResult{
			DurationSeconds: 65,
			RawTags:         map[string]string{"title": "Bonus B"},
		}),
		ParseLocalAudioTrackInput("M500000001.flac", core.TagProbeResult{
			DurationSeconds: 195.8,
			RawTags:         map[string]string{"disc": "1", "track": "1", "title": "First Song"},
		}),
		ParseLocalAudioTrackInput("bonus_a.flac", core.TagProbeResult{
			DurationSeconds: 60,
			RawTags:         map[string]string{"title": "Bonus A"},
		}),
	}

	resolved, rawJSON, err := BuildLocalTracklist(inputs)
	if err != nil {
		t.Fatalf("BuildLocalTracklist: %v", err)
	}
	if len(resolved) != 5 {
		t.Fatalf("resolved len = %d, want 5", len(resolved))
	}

	var decoded []ArchiveTrack
	if err := json.Unmarshal([]byte(rawJSON), &decoded); err != nil {
		t.Fatalf("unmarshal tracklist_json: %v", err)
	}
	want := []ArchiveTrack{
		{DiscNumber: 1, TrackNumber: 1, Title: "First Song", Duration: "3:16"},
		{DiscNumber: 1, TrackNumber: 2, Title: "Second Song", Duration: "3:30"},
		{DiscNumber: 1, TrackNumber: 3, Title: "Bonus A", Duration: "1:00"},
		{DiscNumber: 1, TrackNumber: 4, Title: "Bonus B", Duration: "1:05"},
		{DiscNumber: 2, TrackNumber: 1, Title: "Disc Two Opener", Duration: "3:02"},
	}
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("decoded tracklist = %+v, want %+v", decoded, want)
	}
}

func TestShouldOverwriteLocalTracklist(t *testing.T) {
	cases := []struct {
		name   string
		tl     string
		source string
		want   bool
	}{
		{"empty profile", "", "", true},
		{"empty json array", "[]", "", true},
		{"existing local_audio", `[{"title":"Old"}]`, ArchiveSourceLocalAudio, true},
		{"existing musicbrainz", `[{"title":"MB"}]`, "musicbrainz:mb-123", false},
		{"existing discogs", "", "discogs:999", false},
		{"manual non-empty without source", `[{"title":"Manual"}]`, "", false},
	}
	for _, tc := range cases {
		if got := ShouldOverwriteLocalTracklist(tc.tl, tc.source); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
