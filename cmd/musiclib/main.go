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

const usageLine = "usage: musiclib version [--json] | serve --db <db> [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--gallery-state] [--enable-intake] [--discogs-token <tok>] [--cache-dir <dir>] [--offline] | doctor [--dir <dir>] [--lookup] [--lookup-cache-dir <dir>] [--json] [--verbose] [--strict] [--skip-decode] [--skip-quality] [<dir>] | tidy <plan|apply|resume> ... | asset <location|register|backup-register|verify|status> ... | gallery <cover-register|lyrics-import|enrich|enrich-batch|sync|status|search-reindex> ... | classical seed --db <db> --file <path> [--apply] [--json] | intake import --db <db> --file <items.json> [--cover-dir <dir>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json] | init --db <db> [--with-backup] [--json] | artist <add|update|alias|display-name|list> ... | release <add|update|confirm|list|show> ... | collection <add|update|revoke|list|show> ... | export-catalog --db <db> [--out <new-file>] | stats --db <db> [--json] | backup --db <db> [--out <file>] [--json] | restore --backup <file> --out <new-db> [--json] | plan ... | apply ..."

// runWithIO executes the command line with args (without the program name)
// and writes stdout/stderr. It returns the process exit code.
func runWithIO(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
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
			return app.RunServe(args[1:], stdout, stderr)
		case "doctor":
			return app.RunDoctor(args[1:], stdout, stderr)
		case "tidy":
			return app.RunTidy(args[1:], stdout, stderr)
		case "asset":
			return app.RunAsset(args[1:], stdout, stderr)
		case "gallery":
			return app.RunGallery(args[1:], stdout, stderr)
		case "classical":
			return app.RunClassical(args[1:], stdout, stderr)
		case "intake":
			return app.RunIntake(args[1:], stdout, stderr)
		case "init":
			return app.RunInit(args[1:], stdout, stderr)
		case "artist":
			return app.RunArtist(args[1:], stdout, stderr)
		case "release":
			return app.RunRelease(args[1:], stdout, stderr)
		case "collection":
			return app.RunCollection(args[1:], stdout, stderr)
		case "export-catalog":
			return app.RunExportCatalog(args[1:], stdout, stderr)
		case "stats":
			return app.RunStats(args[1:], stdout, stderr)
		case "backup":
			return app.RunBackup(args[1:], stdout, stderr)
		case "restore":
			return app.RunRestore(args[1:], stdout, stderr)
		case "plan":
			return app.RunPlan(args[1:], stdout, stderr)
		case "apply":
			return app.RunApply(args[1:], stdout, stderr)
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
