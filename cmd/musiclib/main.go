// Command musiclib is the MusicLib command-line entry point.
//
// At DEV-002 it only reports build/version information; collection
// features are intentionally not implemented yet.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
)

const appName = "MusicLib"

// version is the application version label. It stays "dev" until the
// project defines a release versioning scheme.
const version = "dev"

// versionLine returns a single-line description of the binary.
func versionLine() string {
	return fmt.Sprintf("%s %s (go %s, %s/%s)", appName, version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// run executes the command line with args (without the program name)
// and writes output to stdout. It returns the process exit code.
func run(args []string, stdout io.Writer) int {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintln(stdout, versionLine())
		return 0
	}
	fmt.Fprintln(stdout, "usage: musiclib version | --version")
	return 2
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}
