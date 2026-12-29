package gallery

import "testing"

func TestParseLyricsContent(t *testing.T) {
	lrc := "\uFEFF[ti:Sample Song]\r\n[ar:Test Artist]\r\n[offset:0]\r\n[00:12.34]First line\r\n[00:15.00][00:45.50]<00:15.10>Repeated <00:16.00>chorus\r\n[01:02.3]Last line\r\n"
	parsed, ok := ParseLyricsContent(".LRC", lrc)
	if !ok {
		t.Fatal("expected valid LRC to parse")
	}
	if parsed.SyncedLRC == "" || parsed.SyncedLRC[0] != '[' {
		t.Fatalf("synced_lrc should preserve normalized content without BOM: %q", parsed.SyncedLRC)
	}
	wantPlain := "First line\nRepeated chorus\nLast line"
	if parsed.PlainText != wantPlain {
		t.Fatalf("plain_text = %q, want %q", parsed.PlainText, wantPlain)
	}

	txtParsed, ok := ParseLyricsContent(".txt", "  Line one\r\nLine two  \n")
	if !ok {
		t.Fatal("expected valid TXT to parse")
	}
	if txtParsed.PlainText != "Line one\nLine two" || txtParsed.SyncedLRC != "" {
		t.Fatalf("unexpected TXT result: %+v", txtParsed)
	}

	for _, tc := range []struct {
		ext, raw string
	}{
		{".lrc", "   \n\t\r\n  "},
		{".txt", ""},
		{".md", "lyrics"},
	} {
		if _, ok := ParseLyricsContent(tc.ext, tc.raw); ok {
			t.Fatalf("expected (%q, %q) to be rejected", tc.ext, tc.raw)
		}
	}
}

func TestParseLyricsFilename(t *testing.T) {
	validCases := []struct {
		path string
		want TrackFileRef
	}{
		{"01 - Opening.lrc", TrackFileRef{DiscNumber: 1, TrackNumber: 1, TrackTitle: "Opening"}},
		{"1-02 Second Song.lrc", TrackFileRef{DiscNumber: 1, TrackNumber: 2, TrackTitle: "Second Song"}},
		{"2-03 - Another.txt", TrackFileRef{DiscNumber: 2, TrackNumber: 3, TrackTitle: "Another"}},
		{"2.04 Dot Form.lrc", TrackFileRef{DiscNumber: 2, TrackNumber: 4, TrackTitle: "Dot Form"}},
		{"CD2/03.txt", TrackFileRef{DiscNumber: 2, TrackNumber: 3, TrackTitle: ""}},
		{"Disc 2/04 - Encore.lrc", TrackFileRef{DiscNumber: 2, TrackNumber: 4, TrackTitle: "Encore"}},
		{"D2T03 Song.lrc", TrackFileRef{DiscNumber: 2, TrackNumber: 3, TrackTitle: "Song"}},
		{"CD2-05 Track.lrc", TrackFileRef{DiscNumber: 2, TrackNumber: 5, TrackTitle: "Track"}},
		{"01. Track One.txt", TrackFileRef{DiscNumber: 1, TrackNumber: 1, TrackTitle: "Track One"}},
		{"03_Underscore.lrc", TrackFileRef{DiscNumber: 1, TrackNumber: 3, TrackTitle: "Underscore"}},
		{"07.lrc", TrackFileRef{DiscNumber: 1, TrackNumber: 7, TrackTitle: ""}},
		{"sub\\CD3\\02 - Backslash.lrc", TrackFileRef{DiscNumber: 3, TrackNumber: 2, TrackTitle: "Backslash"}},
	}
	for _, tc := range validCases {
		got, ok := ParseLyricsFilename(tc.path)
		if !ok {
			t.Errorf("ParseLyricsFilename(%q) returned ok=false, want %+v", tc.path, tc.want)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseLyricsFilename(%q) = %+v, want %+v", tc.path, got, tc.want)
		}
	}

	invalidCases := []string{
		"README.txt",
		"notes.lrc",
		"1999.txt",
		"2024 - Live.txt",
		"00 - Intro.lrc",
		"01-2024.lrc",
		"01 - Track.flac",
		"",
	}
	for _, p := range invalidCases {
		if got, ok := ParseLyricsFilename(p); ok {
			t.Errorf("ParseLyricsFilename(%q) = %+v, want ok=false", p, got)
		}
	}
}
