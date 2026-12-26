package core

import "testing"

func TestValidateRelativeTarget(t *testing.T) {
	good := []string{
		"宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a",
		"Artist/Album/track.flac",
		"cover.jpg",
	}
	for _, p := range good {
		if err := ValidateRelativeTarget(p); err != nil {
			t.Fatalf("valid target %q rejected: %v", p, err)
		}
	}
	bad := []string{
		"",
		"   ",
		"/etc/passwd",
		"../escape/01.m4a",
		"Artist/../../escape.m4a",
		"Artist/..",
		"Artist\\02.m4a",
		"C:/Windows/x.m4a",
		"Artist/\x00bad.m4a",
		".",
	}
	for _, p := range bad {
		if err := ValidateRelativeTarget(p); err == nil {
			t.Fatalf("unsafe target %q accepted", p)
		}
	}
}
