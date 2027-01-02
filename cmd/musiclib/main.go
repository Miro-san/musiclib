// Command musiclib is the MusicLib command-line entry point.
//
// R-003a provides read-only `plan` (proposal + Chinese review summary) and
// `apply` (approval validation only: no database writes, no file copies, no
// tag changes).
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/Miro-san/musiclib/internal/app"
	"github.com/Miro-san/musiclib/internal/storage"
)

const appName = "MusicLib"

// version is the application version label. It stays "dev" until the
// project defines a release versioning scheme.
const version = "dev"

// versionLine returns a single-line description of the binary.
func versionLine() string {
	return fmt.Sprintf("%s %s (go %s, %s/%s)", appName, version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

const usageLine = "usage: musiclib [--data-dir <dir>] version [--json] | serve [--data-dir <dir>] [--db <db>] [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--log-file <path|off>] [--gallery-state] [--enable-intake] [--cors-origin <origins>] [--queue-url <url>] [--queue-token <tok>] [--discogs-token <tok>] [--cache-dir <dir>] [--offline] | doctor [--data-dir <dir>] [--dir <dir>] [--lookup] [--lookup-cache-dir <dir>] [--json] [--verbose] [--strict] [--skip-decode] [--skip-quality] [<dir>] | tidy <plan|apply|resume> [--data-dir <dir>] [--report-out <path>] ... | asset <location|register|backup-register|verify|status> ... | gallery <cover-register|lyrics-import|enrich|enrich-batch|sync|status|search-reindex> [--data-dir <dir>] [--report-out <path>] ... | classical seed [--data-dir <dir>] [--db <db>] --file <path> [--apply] [--json] | intake <import|pull> [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json] | init [--data-dir <dir>] [--db <db>] [--with-backup] [--json] | artist <add|update|alias|display-name|list> ... | release <add|update|confirm|list|show> ... | collection <add|update|revoke|list|show|pending-rip> ... | export-catalog [--data-dir <dir>] [--db <db>] [--out <new-file>] | stats [--data-dir <dir>] [--db <db>] [--json] | backup [--data-dir <dir>] [--db <db>] [--out <file>] [--json] | restore [--data-dir <dir>] --backup <file> [--out <new-db>] [--json] | plan [deprecated: use tidy plan] | apply [deprecated: use tidy apply]"

// extractLeadingDataDir parses an optional leading --data-dir <dir> (or
// --data-dir=<dir> / -data-dir) before the subcommand name.
func extractLeadingDataDir(args []string) (dataDir string, hasFlag bool, rest []string, err error) {
	if len(args) == 0 {
		return "", false, args, nil
	}
	first := args[0]
	switch {
	case first == "--data-dir" || first == "-data-dir":
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			return "", true, nil, fmt.Errorf("--data-dir requires a non-empty directory path")
		}
		return args[1], true, args[2:], nil
	case strings.HasPrefix(first, "--data-dir="):
		v := strings.TrimPrefix(first, "--data-dir=")
		if strings.TrimSpace(v) == "" {
			return "", true, nil, fmt.Errorf("--data-dir requires a non-empty directory path")
		}
		return v, true, args[1:], nil
	case strings.HasPrefix(first, "-data-dir="):
		v := strings.TrimPrefix(first, "-data-dir=")
		if strings.TrimSpace(v) == "" {
			return "", true, nil, fmt.Errorf("--data-dir requires a non-empty directory path")
		}
		return v, true, args[1:], nil
	default:
		return "", false, args, nil
	}
}

// injectDataDir inserts --data-dir=<val> before the leaf subcommand's flags
// (so an explicit subcommand --data-dir later in args still wins).
func injectDataDir(subArgs []string, dataDir string, depth int) []string {
	if len(subArgs) < depth {
		return subArgs
	}
	out := make([]string, 0, len(subArgs)+1)
	out = append(out, subArgs[:depth]...)
	out = append(out, "--data-dir="+dataDir)
	out = append(out, subArgs[depth:]...)
	return out
}

// runWithIO executes the command line with args (without the program name)
// and writes stdout/stderr. It returns the process exit code.
func runWithIO(args []string, stdout, stderr io.Writer) int {
	globalDataDir, hasGlobalDataDir, rest, err := extractLeadingDataDir(args)
	if err != nil {
		fmt.Fprintf(stderr, "错误 [USAGE_ERROR]: %s\n%s\n", err.Error(), usageLine)
		return 2
	}
	args = rest

	if len(args) > 0 {
		cmd := args[0]
		sub := args[1:]
		withDataDir := func(depth int) []string {
			if !hasGlobalDataDir {
				return sub
			}
			return injectDataDir(sub, globalDataDir, depth)
		}
		switch cmd {
		case "version", "--version":
			if len(args) == 1 {
				fmt.Fprintln(stdout, versionLine())
				return 0
			}
			if len(args) == 2 && args[1] == "--json" {
				payload := struct {
					App           string   `json:"app"`
					Version       string   `json:"version"`
					GoVersion     string   `json:"go_version"`
					GOOS          string   `json:"goos"`
					GOARCH        string   `json:"goarch"`
					SchemaVersion int      `json:"schema_version"`
					Capabilities  []string `json:"capabilities"`
				}{
					App:           appName,
					Version:       version,
					GoVersion:     runtime.Version(),
					GOOS:          runtime.GOOS,
					GOARCH:        runtime.GOARCH,
					SchemaVersion: storage.LatestSchemaVersion,
					Capabilities:  []string{"core_ledger_v1", "core_ledger_k6", "backup_restore", "archive_plan_dryrun", "hygiene_doctor_v1", "external_lookup_apple_v1", "tidy_write_v1", "asset_tracking_v1", "readonly_http_api_v1", "catalog_snapshot/v1"},
				}
				b, _ := json.MarshalIndent(payload, "", "  ")
				_, _ = stdout.Write(append(b, '\n'))
				return 0
			}
		case "serve":
			return app.RunServe(withDataDir(0), stdout, stderr)
		case "doctor":
			return app.RunDoctor(withDataDir(0), stdout, stderr)
		case "tidy":
			return app.RunTidy(withDataDir(1), stdout, stderr)
		case "asset":
			depth := 1
			if len(sub) > 0 && sub[0] == "location" {
				depth = 2
			}
			return app.RunAsset(withDataDir(depth), stdout, stderr)
		case "gallery":
			return app.RunGallery(withDataDir(1), stdout, stderr)
		case "classical":
			return app.RunClassical(withDataDir(1), stdout, stderr)
		case "intake":
			return app.RunIntake(withDataDir(1), stdout, stderr)
		case "init":
			return app.RunInit(withDataDir(0), stdout, stderr)
		case "artist":
			return app.RunArtist(withDataDir(1), stdout, stderr)
		case "release":
			return app.RunRelease(withDataDir(1), stdout, stderr)
		case "collection":
			return app.RunCollection(withDataDir(1), stdout, stderr)
		case "export-catalog":
			return app.RunExportCatalog(withDataDir(0), stdout, stderr)
		case "stats":
			return app.RunStats(withDataDir(0), stdout, stderr)
		case "backup":
			return app.RunBackup(withDataDir(0), stdout, stderr)
		case "restore":
			return app.RunRestore(withDataDir(0), stdout, stderr)
		case "plan":
			fmt.Fprintln(stderr, "警告 [DEPRECATED]: 顶层 `musiclib plan` 为早期 R-003a 只读预演命令，请改用 `musiclib tidy plan`。")
			return app.RunPlan(sub, stdout, stderr)
		case "apply":
			fmt.Fprintln(stderr, "警告 [DEPRECATED]: 顶层 `musiclib apply` 为早期 R-003a 零写入校验命令，不会落位文件或写账本；请改用 `musiclib tidy apply`。")
			return app.RunApply(sub, stdout, stderr)
		}
	}
	fmt.Fprintln(stdout, usageLine)
	return 2
}

// run keeps the original single-writer signature used by tests.
func run(args []string, stdout io.Writer) int {
	return runWithIO(args, stdout, stdout)
}

func main() {
	os.Exit(runWithIO(os.Args[1:], os.Stdout, os.Stderr))
}
