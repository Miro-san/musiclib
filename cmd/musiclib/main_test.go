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

// 合并 PR #22（--collect）与 PR #24（serve）时 usageLine 冲突的回归断言：
// 顶行帮助必须同时列出两种用法，任何一侧都不能被覆盖丢失。
func TestUsageLineKeepsPlanCollectAndServe(t *testing.T) {
	var out bytes.Buffer
	if code := run(nil, &out); code != 2 {
		t.Fatalf("run(nil) exit code = %d, want 2", code)
	}
	usage := out.String()
	for _, want := range []string{
		"usage: musiclib version | --version | plan ",
		"[--collect physical|digital",
		"apply --plan <提案.json>",
		"serve --db <目录库> [--listen 127.0.0.1:8787] [--web-dir <前端构建目录>]",
	} {
		if !strings.Contains(usage, want) {
			t.Fatalf("usage line missing %q: %s", want, usage)
		}
	}
}
