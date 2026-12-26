package architecture_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestCoreImportBoundaries enforces TD-3 / ARCHITECTURE.md: internal/core must
// stay pure domain rules with no storage, adapter, database, network, process
// or OS filesystem dependencies.
func TestCoreImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	coreDir := filepath.Join(root, "internal", "core")
	entries, err := os.ReadDir(coreDir)
	if err != nil {
		t.Fatalf("read core dir: %v", err)
	}
	forbiddenExact := map[string]bool{
		"database/sql": true,
		"net":          true,
		"net/http":     true,
		"os":           true,
		"os/exec":      true,
		"io/ioutil":    true,
		"syscall":      true,
	}
	forbiddenModulePrefix := []string{
		modulePath + "/internal/storage",
		modulePath + "/internal/adapters",
	}
	fset := token.NewFileSet()
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(coreDir, name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		checked++
		for _, imp := range file.Imports {
			pathValue, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("unquote import in %s: %v", name, err)
			}
			if forbiddenExact[pathValue] {
				t.Errorf("internal/core/%s imports forbidden package %q (core must remain pure; see ARCHITECTURE.md TD-3)", name, pathValue)
			}
			for _, prefix := range forbiddenModulePrefix {
				if pathValue == prefix || strings.HasPrefix(pathValue, prefix+"/") {
					t.Errorf("internal/core/%s imports forbidden internal package %q (see ARCHITECTURE.md TD-3)", name, pathValue)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no non-test Go files found in internal/core")
	}
}

func readModulePath(t *testing.T, goModPath string) string {
	t.Helper()
	data, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	t.Fatal("module path not found in go.mod")
	return ""
}
