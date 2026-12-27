package localfs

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

func TestCanonicalTargetPath(t *testing.T) {
	if CanonicalTargetPath("./A/B.M4A") != CanonicalTargetPath("a/b.m4a") {
		t.Fatalf("canonical mismatch: %q vs %q", CanonicalTargetPath("./A/B.M4A"), CanonicalTargetPath("a/b.m4a"))
	}
	if CanonicalTargetPath(`a\b.m4a`) != "a/b.m4a" {
		t.Fatalf("backslash not normalized: %q", CanonicalTargetPath(`a\b.m4a`))
	}
	if CanonicalTargetPath("歌手/2021 - 专辑/01 - Song.m4a") != CanonicalTargetPath("歌手/2021 - 专辑/01 - song.m4a") {
		t.Fatal("failed to fold case")
	}
}
