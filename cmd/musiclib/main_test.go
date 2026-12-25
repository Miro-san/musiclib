package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		var out bytes.Buffer
		if code := run([]string{arg}, &out); code != 0 {
			t.Fatalf("run(%q) exit code = %d, want 0", arg, code)
		}
		got := strings.TrimSpace(out.String())
		if !strings.HasPrefix(got, "MusicLib dev (go ") {
			t.Fatalf("run(%q) output = %q, want prefix %q", arg, got, "MusicLib dev (go ")
		}
		if !strings.Contains(got, "linux/") && !strings.Contains(got, "darwin/") && !strings.Contains(got, "windows/") {
			t.Fatalf("run(%q) output = %q, want GOOS/GOARCH", arg, got)
		}
	}
}

func TestRunUnknownArg(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"bogus"}, &out); code != 2 {
		t.Fatalf("run(bogus) exit code = %d, want 2", code)
	}
	if !strings.Contains(out.String(), "usage: musiclib") {
		t.Fatalf("run(bogus) output = %q, want usage line", out.String())
	}
}
