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

func TestRunVersionJSON(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"version", "--json"}, &out); code != 0 {
		t.Fatalf("run(version --json) exit code = %d, want 0", code)
	}
	got := out.String()
	for _, want := range []string{`"app": "MusicLib"`, `"schema_version": 6`, `"core_ledger_v1"`, `"core_ledger_k6"`, `"hygiene_doctor_v1"`, `"external_lookup_apple_v1"`, `"tidy_write_v1"`, `"asset_tracking_v1"`, `"readonly_http_api_v1"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("version --json missing %s:\n%s", want, got)
		}
	}
}
