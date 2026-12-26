package architecture_test

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// forbiddenExactImports lists standard-library packages that would pull IO,
// database, network or process concerns into internal/core.
var forbiddenExactImports = map[string]bool{
	"database/sql": true,
	"net":          true,
	"net/http":     true,
	"os":           true,
	"os/exec":      true,
	"io/ioutil":    true,
	"syscall":      true,
}

// coreViolation is one forbidden import found in a non-test file under
// internal/core. File is repo-relative with forward slashes, so violations in
// subpackages name the exact file (e.g. internal/core/sub/file.go).
type coreViolation struct {
	File   string
	Import string
}

// scanCoreImports recursively walks coreDir (internal/core and every
// subpackage) and reports non-test Go files that import forbidden packages.
// Any traversal, read or parse problem is returned as an error so the gate
// fails closed. Import aliases are irrelevant because the check inspects the
// quoted import path itself.
func scanCoreImports(root, modulePath, coreDir string) (int, []coreViolation, error) {
	forbiddenPrefixes := []string{
		modulePath + "/internal/storage",
		modulePath + "/internal/adapters",
	}
	fset := token.NewFileSet()
	checked := 0
	var violations []coreViolation
	err := filepath.WalkDir(coreDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil // descend into subpackages
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path for %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		checked++
		for _, imp := range file.Imports {
			pathValue, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote import in %s: %w", rel, err)
			}
			if forbiddenExactImports[pathValue] {
				violations = append(violations, coreViolation{File: rel, Import: pathValue})
				continue
			}
			for _, prefix := range forbiddenPrefixes {
				if pathValue == prefix || strings.HasPrefix(pathValue, prefix+"/") {
					violations = append(violations, coreViolation{File: rel, Import: pathValue})
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	if checked == 0 {
		return 0, nil, errors.New("no non-test Go files found in internal/core")
	}
	return checked, violations, nil
}

// TestCoreImportBoundaries enforces TD-3 / ARCHITECTURE.md: internal/core and
// every package under it must stay pure domain rules with no storage, adapter,
// database, network, process or OS filesystem dependencies.
func TestCoreImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	coreDir := filepath.Join(root, "internal", "core")
	checked, violations, err := scanCoreImports(root, modulePath, coreDir)
	if err != nil {
		t.Fatalf("scan internal/core: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s imports forbidden package %q (core must remain pure; see ARCHITECTURE.md TD-3)", v.File, v.Import)
	}
	t.Logf("checked %d non-test Go files under internal/core recursively", checked)
}

// TestScanCoreImportsFailClosed locks in the gate's own behavior: recursion
// into subpackages, alias-insensitive path matching, _test.go exclusion, and
// fail-closed handling of missing dirs, empty dirs and parse errors.
func TestScanCoreImportsFailClosed(t *testing.T) {
	const modulePath = "example.com/musiclib"

	newTree := func(t *testing.T, files map[string]string) (string, string) {
		t.Helper()
		root := t.TempDir()
		for rel, content := range files {
			p := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", p, err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
		}
		return root, filepath.Join(root, "internal", "core")
	}

	t.Run("clean tree including subpackages", func(t *testing.T) {
		root, core := newTree(t, map[string]string{
			"internal/core/core.go":         "package core\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n",
			"internal/core/sub/sub.go":      "package sub\n\nimport \"strings\"\n\nvar _ = strings.TrimSpace\n",
			"internal/core/sub/a/b/b.go":    "package b\n\nconst X = 1\n",
			"internal/core/sub/sub_test.go": "package sub\n\nimport _ \"database/sql\"\n",
		})
		checked, violations, err := scanCoreImports(root, modulePath, core)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if checked != 3 {
			t.Fatalf("checked = %d, want 3 (non-test files only)", checked)
		}
		if len(violations) != 0 {
			t.Fatalf("violations = %+v, want none", violations)
		}
	})

	cases := []struct {
		name  string
		files map[string]string
		want  []coreViolation
	}{
		{
			name:  "top-level forbidden import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport _ \"database/sql\"\n"},
			want:  []coreViolation{{File: "internal/core/bad.go", Import: "database/sql"}},
		},
		{
			name:  "top-level aliased adapters import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport ax \"example.com/musiclib/internal/adapters/localfs\"\n\nvar _ = ax.X\n"},
			want:  []coreViolation{{File: "internal/core/bad.go", Import: "example.com/musiclib/internal/adapters/localfs"}},
		},
		{
			name: "subpackage forbidden storage import",
			files: map[string]string{
				"internal/core/core.go":    "package core\n\nconst X = 1\n",
				"internal/core/sub/sub.go": "package sub\n\nimport st \"example.com/musiclib/internal/storage\"\n\nvar _ = st.X\n",
			},
			want: []coreViolation{{File: "internal/core/sub/sub.go", Import: "example.com/musiclib/internal/storage"}},
		},
		{
			name: "nested subpackage aliased os/exec import",
			files: map[string]string{
				"internal/core/core.go":       "package core\n\nconst X = 1\n",
				"internal/core/sub/deep/d.go": "package deep\n\nimport ex \"os/exec\"\n\nvar _ = ex.ErrNotFound\n",
			},
			want: []coreViolation{{File: "internal/core/sub/deep/d.go", Import: "os/exec"}},
		},
		{
			name:  "storage prefix lookalike is not flagged",
			files: map[string]string{"internal/core/sub/sub.go": "package sub\n\nimport st \"example.com/musiclib/internal/storagex\"\n\nvar _ = st.X\n"},
			want:  nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, core := newTree(t, tc.files)
			_, violations, err := scanCoreImports(root, modulePath, core)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(violations) != len(tc.want) {
				t.Fatalf("violations = %+v, want %+v", violations, tc.want)
			}
			for i := range tc.want {
				if violations[i] != tc.want[i] {
					t.Fatalf("violation[%d] = %+v, want %+v", i, violations[i], tc.want[i])
				}
			}
		})
	}

	t.Run("parse error in subpackage fails closed with its path", func(t *testing.T) {
		root, core := newTree(t, map[string]string{
			"internal/core/core.go":       "package core\n\nconst X = 1\n",
			"internal/core/sub/broken.go": "package sub\n\nimport (\n",
		})
		_, _, err := scanCoreImports(root, modulePath, core)
		if err == nil || !strings.Contains(err.Error(), "parse internal/core/sub/broken.go") {
			t.Fatalf("err = %v, want parse error naming internal/core/sub/broken.go", err)
		}
	})

	t.Run("missing core directory fails closed", func(t *testing.T) {
		root, core := newTree(t, map[string]string{"README.md": "x"})
		_, _, err := scanCoreImports(root, modulePath, core)
		if err == nil {
			t.Fatal("expected error for missing internal/core directory")
		}
	})

	t.Run("empty core directory fails closed", func(t *testing.T) {
		root, core := newTree(t, map[string]string{"internal/core/README.md": "no go files here\n"})
		_, _, err := scanCoreImports(root, modulePath, core)
		if err == nil || !strings.Contains(err.Error(), "no non-test Go files found") {
			t.Fatalf("err = %v, want empty-core failure", err)
		}
	})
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
