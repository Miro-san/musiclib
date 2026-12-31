package gallery

import (
	"testing"
)

func TestMaxLRCTimestampSeconds(t *testing.T) {
	sec, ok := MaxLRCTimestampSeconds("[ar:Artist]\n[00:12.5]\n[01:02.34]line\n[03:20.456]end\n")
	if !ok || sec < 200.45 || sec > 200.46 {
		t.Fatalf("got (%v, %v), want ~200.456", sec, ok)
	}
	if _, ok := MaxLRCTimestampSeconds("[ar:Only Meta]\nplain line"); ok {
		t.Fatal("expected ok=false when no timestamps present")
	}
}

func TestValidateLRCLIBLyrics(t *testing.T) {
	// 1. Duration overflow: max > local + 15 triggers; == local + 15 passes.
	warns := ValidateLRCLIBLyrics(1, 1, "Song", 100, "a\nb", "[01:55.10]end")
	if len(warns) != 1 || warns[0].Code != LRCLIBWarnDurationOverflow {
		t.Fatalf("expected lrc_duration_overflow, got %+v", warns)
	}
	if got := ValidateLRCLIBLyrics(1, 1, "Song", 100, "a\nb", "[01:55.00]end"); len(got) != 0 {
		t.Fatalf("exact +15s tolerance should pass, got %+v", got)
	}
	if got := ValidateLRCLIBLyrics(1, 1, "Song", 0, "a\nb", "[09:59.00]end"); len(got) != 0 {
		t.Fatalf("zero duration should skip checks, got %+v", got)
	}
	if got := ValidateLRCLIBLyrics(1, 1, "Song", 100, "a\nb\nc", ""); len(got) != 0 {
		t.Fatalf("empty synced_lrc should skip overflow check, got %+v", got)
	}

	// 2. Short track long lyrics: dur < 45 && lines >= 6 triggers.
	sixLines := "l1\nl2\nl3\nl4\nl5\nl6"
	fiveLines := "l1\nl2\nl3\nl4\nl5"
	warns = ValidateLRCLIBLyrics(1, 2, "Intro", 30, sixLines, "")
	if len(warns) != 1 || warns[0].Code != LRCLIBWarnShortTrackLongLyrics {
		t.Fatalf("expected short_track_long_lyrics, got %+v", warns)
	}
	if got := ValidateLRCLIBLyrics(1, 2, "Intro", 30, fiveLines, ""); len(got) != 0 {
		t.Fatalf("5 lines should pass, got %+v", got)
	}
	if got := ValidateLRCLIBLyrics(1, 2, "Intro", 45, sixLines, ""); len(got) != 0 {
		t.Fatalf("45s track should pass, got %+v", got)
	}
}

func TestDetectAlbumLyricDuplicates(t *testing.T) {
	// Different track titles with identical normalized body -> warning.
	dups := DetectAlbumLyricDuplicates([]AlbumTrackLyricSample{
		{DiscNumber: 1, TrackNumber: 1, TrackTitle: "Track A", PlainText: "Hello World\nSecond Line"},
		{DiscNumber: 1, TrackNumber: 2, TrackTitle: "Track B", SyncedLRC: "[00:01.00]hello world\n[00:02.00]secondline"},
		{DiscNumber: 1, TrackNumber: 3, TrackTitle: "Track C", PlainText: "Unique lyrics"},
	})
	if len(dups) != 2 || dups[0].Code != LRCLIBWarnDuplicateAlbumLyrics || dups[1].Code != LRCLIBWarnDuplicateAlbumLyrics {
		t.Fatalf("expected 2 duplicate warnings, got %+v", dups)
	}

	// Same title / (Reprise) must NOT false-positive.
	reprise := DetectAlbumLyricDuplicates([]AlbumTrackLyricSample{
		{DiscNumber: 1, TrackNumber: 1, TrackTitle: "Theme", PlainText: "Same lyrics"},
		{DiscNumber: 1, TrackNumber: 9, TrackTitle: "Theme (Reprise)", PlainText: "Same lyrics"},
	})
	if len(reprise) != 0 {
		t.Fatalf("reprise should not trigger duplicate warning, got %+v", reprise)
	}
}
