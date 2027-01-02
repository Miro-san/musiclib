package archive

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeFileNameRules(t *testing.T) {
	t.Run("colon replaced preserving extension", func(t *testing.T) {
		got, changed, reasons := SanitizeFileName("01 - 飞机场的10:30.m4a", 0)
		if got != "01 - 飞机场的10_30.m4a" || !changed {
			t.Fatalf("got=(%q, %v, %v)", got, changed, reasons)
		}
		if len(reasons) != 1 || reasons[0] != "illegal_chars" {
			t.Fatalf("reasons=%v, want [illegal_chars]", reasons)
		}
	})

	t.Run("trailing dot and space trimmed", func(t *testing.T) {
		got, changed, reasons := SanitizeFileName("Track Name . .m4a", 0)
		if got != "Track Name.m4a" || !changed {
			t.Fatalf("got=(%q, %v, %v)", got, changed, reasons)
		}
		found := false
		for _, r := range reasons {
			if r == "trailing_dot_or_space" {
				found = true
			}
		}
		if !found {
			t.Fatalf("reasons=%v, want trailing_dot_or_space", reasons)
		}
	})

	t.Run("windows reserved name suffixed", func(t *testing.T) {
		got, changed, reasons := SanitizeFileName("con.flac", 0)
		if got != "con_.flac" || !changed {
			t.Fatalf("got=(%q, %v, %v)", got, changed, reasons)
		}
		found := false
		for _, r := range reasons {
			if r == "windows_reserved_name" {
				found = true
			}
		}
		if !found {
			t.Fatalf("reasons=%v, want windows_reserved_name", reasons)
		}
	})

	t.Run("overlong chinese name truncates on rune boundary without collision", func(t *testing.T) {
		prefix := "01 - " + strings.Repeat("这是一首很长的中文歌名", 12)
		a := prefix + "甲.flac"
		b := prefix + "乙.flac"
		ga, changedA, reasonsA := SanitizeFileName(a, MaxSegmentBytes)
		gb, changedB, reasonsB := SanitizeFileName(b, MaxSegmentBytes)
		if !changedA || !changedB {
			t.Fatalf("expected both names truncated: %v %v", changedA, changedB)
		}
		if len(ga) > MaxSegmentBytes || len(gb) > MaxSegmentBytes {
			t.Fatalf("truncated bytes exceed 255: %d / %d", len(ga), len(gb))
		}
		if !utf8.ValidString(ga) || !utf8.ValidString(gb) {
			t.Fatalf("invalid utf8 after truncation: %q / %q", ga, gb)
		}
		if !strings.HasSuffix(ga, ".flac") || !strings.HasSuffix(gb, ".flac") {
			t.Fatalf("extension lost: %q / %q", ga, gb)
		}
		if ga == gb {
			t.Fatalf("distinct overlong titles collided: %q", ga)
		}
		if !containsString(reasonsA, "exceeds_max_bytes") || !containsString(reasonsB, "exceeds_max_bytes") {
			t.Fatalf("missing exceeds_max_bytes reason: %v / %v", reasonsA, reasonsB)
		}
	})

	t.Run("pathological overlong extension stays within maxBytes", func(t *testing.T) {
		name := "a." + strings.Repeat("x", 300)
		got, changed, reasons := SanitizeFileName(name, MaxSegmentBytes)
		if !changed {
			t.Fatalf("expected pathological name to be truncated")
		}
		if len(got) > MaxSegmentBytes {
			t.Fatalf("truncated bytes exceed 255: %d (%q)", len(got), got)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("invalid utf8: %q", got)
		}
		if !containsString(reasons, "exceeds_max_bytes") {
			t.Fatalf("missing exceeds_max_bytes reason: %v", reasons)
		}
	})

	t.Run("clean name unchanged", func(t *testing.T) {
		got, changed, reasons := SanitizeFileName("01 - 雨 (Intro).m4a", 0)
		if got != "01 - 雨 (Intro).m4a" || changed || len(reasons) != 0 {
			t.Fatalf("got=(%q, %v, %v), want unchanged", got, changed, reasons)
		}
	})
}
