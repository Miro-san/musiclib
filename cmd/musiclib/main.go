// Command musiclib is the MusicLib command-line entry point.
//
// R-003a provides read-only `plan` (proposal + Chinese review summary) and
// `apply` (approval validation only: no database writes, no file copies, no
// tag changes).
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"example.com/musiclib/internal/adapters/httpapi"
	"example.com/musiclib/internal/app"
)

const appName = "MusicLib"

// version is the application version label. It stays "dev" until the
// project defines a release versioning scheme.
const version = "dev"

// versionLine returns a single-line description of the binary.
func versionLine() string {
	return fmt.Sprintf("%s %s (go %s, %s/%s)", appName, version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

const usageLine = "usage: musiclib version | --version | plan --dir <专辑目录> [--db <目录库>] [--archive-root <目录>] [--template <模板>] [--choose-release <候选ID>] [--collect physical|digital [--new-release | --another-copy] [--confirm-year-mismatch --mismatch-reason <理由>] [--acquisition-channel <渠道>] [--acquired-on YYYY-MM-DD] [--notes <备注>]] [--out <提案.json>] [--json] | apply --plan <提案.json> [--db <目录库>] [--approve --confirm-hash <hash> | --reject | --cancel] | serve --db <目录库> [--listen 127.0.0.1:8787] [--web-dir <前端构建目录>]"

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
		case "plan":
			return app.RunPlan(args[1:], stdout, stderr)
		case "apply":
			return app.RunApply(args[1:], stdout, stderr)
		case "serve":
			return httpapi.Run(args[1:], stdout, stderr)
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
