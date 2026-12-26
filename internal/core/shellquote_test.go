package core

import (
	"os/exec"
	"strings"
	"testing"
)

func TestShellQuoteRoundTripThroughPosixShell(t *testing.T) {
	cases := []string{
		"simple/path.json",
		"路径/带 空格/提案.json",
		"it's/a 'quoted' path.json",
		"$HOME/$(id)/`id`/a;b&c|d>e<f.json",
		"a\nb\tc.json",
		"",
		"-leading-dash.json",
		"中文 '单引号' $变量 & 符号.json",
	}
	for _, in := range cases {
		q := ShellQuote(in)
		out, err := exec.Command("/bin/sh", "-c", "printf '%s' "+q).Output()
		if err != nil {
			t.Fatalf("sh failed for %q (quoted %s): %v", in, q, err)
		}
		if string(out) != in {
			t.Fatalf("roundtrip mismatch: input=%q quoted=%s shell=%q", in, q, string(out))
		}
	}
	// Safe tokens stay bare; unsafe ones are single-quoted; embedded quotes escaped.
	if got := ShellQuote("plain/a-b_c.d.json"); got != "plain/a-b_c.d.json" {
		t.Fatalf("safe token changed: %q", got)
	}
	if got := ShellQuote("a b"); got != "'a b'" {
		t.Fatalf("space token = %q", got)
	}
	if got := ShellQuote("it's"); got != "'it'\\''s'" {
		t.Fatalf("single quote token = %q", got)
	}
	if got := ShellQuote(""); got != "''" {
		t.Fatalf("empty token = %q", got)
	}
	if !strings.Contains(ShellQuote("a\nb"), "'") {
		t.Fatal("newline token not quoted")
	}
}
