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
	"unicode"
)

// forbiddenCoreExactImports lists standard-library packages that would pull
// IO, network or process concerns into internal/core. database/sql (and all
// subpackages such as database/sql/driver) is checked via prefix matching.
var forbiddenCoreExactImports = map[string]bool{
	"net":       true,
	"net/http":  true,
	"os":        true,
	"os/exec":   true,
	"io/ioutil": true,
	"syscall":   true,
}

// boundaryViolation describes one forbidden import or text rule violation.
// File is repo-relative with forward slashes, so subpackage violations name
// the exact file (e.g. internal/core/sub/file.go).
type boundaryViolation struct {
	File   string
	Detail string
}

// scanImports walks dir recursively and reports non-test Go files that import
// any exact package in exact or any prefix in prefixes (matching exact path or
// subpackage). Any traversal, read or parse problem fails closed; empty dirs
// also fail closed. Import aliases do not bypass matching because the quoted
// import path is inspected directly.
func scanImports(root, dir, label string, exact map[string]bool, prefixes []string) (int, []boundaryViolation, error) {
	fset := token.NewFileSet()
	checked := 0
	var violations []boundaryViolation
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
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
			if exact[pathValue] {
				violations = append(violations, boundaryViolation{File: rel, Detail: pathValue})
				continue
			}
			for _, prefix := range prefixes {
				if pathValue == prefix || strings.HasPrefix(pathValue, prefix+"/") {
					violations = append(violations, boundaryViolation{File: rel, Detail: pathValue})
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
		return 0, nil, fmt.Errorf("no non-test Go files found in %s", label)
	}
	return checked, violations, nil
}

var forbiddenHygieneExactImports = map[string]bool{
	"io/fs":         true,
	"io/ioutil":     true,
	"path/filepath": true,
	"C":             true,
}

func scanCoreImports(root, modulePath, coreDir string) (int, []boundaryViolation, error) {
	prefixes := []string{
		modulePath + "/internal/storage",
		modulePath + "/internal/adapters",
		modulePath + "/internal/branches",
		modulePath + "/internal/app",
		modulePath + "/internal/hygiene",
		"database/sql",
	}
	return scanImports(root, coreDir, "internal/core", forbiddenCoreExactImports, prefixes)
}

func scanHygieneImports(root, modulePath, hygieneDir string) (int, []boundaryViolation, error) {
	prefixes := []string{
		modulePath + "/internal/storage",
		modulePath + "/internal/adapters",
		modulePath + "/internal/branches",
		modulePath + "/internal/app",
		"database/sql",
		"modernc.org/sqlite",
		"os",
		"net",
		"syscall",
	}
	return scanImports(root, hygieneDir, "internal/hygiene", forbiddenHygieneExactImports, prefixes)
}

func scanBranchImports(root, modulePath, branchesDir string) (int, []boundaryViolation, error) {
	prefixes := []string{
		modulePath + "/internal/app",
		modulePath + "/internal/storage",
		"database/sql",
		"modernc.org/sqlite",
	}
	return scanImports(root, branchesDir, "internal/branches", nil, prefixes)
}

func scanAdapterImports(root, modulePath, adaptersDir string) (int, []boundaryViolation, error) {
	prefixes := []string{
		modulePath + "/internal/branches",
		modulePath + "/internal/storage",
		modulePath + "/internal/app",
		modulePath + "/internal/hygiene",
		"database/sql",
		"modernc.org/sqlite",
	}
	return scanImports(root, adaptersDir, "internal/adapters", nil, prefixes)
}

// isDisallowedCoreRune reports CJK Han ideographs (including Extension A and
// other Han blocks), CJK Symbols and Punctuation (U+3000..U+303F), and
// Halfwidth/Fullwidth Forms (U+FF00..U+FFEF).
func isDisallowedCoreRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		(r >= 0x3000 && r <= 0x303f) ||
		(r >= 0xff00 && r <= 0xffef)
}

// scanCoreNoChinese recursively scans non-test Go files (both code and
// comments) under coreDir and reports any file containing Chinese/CJK Han
// characters or CJK/fullwidth punctuation. Presentation text belongs in
// app/branches, not core.
func scanCoreNoChinese(root, coreDir string) (int, []boundaryViolation, error) {
	checked := 0
	var violations []boundaryViolation
	err := filepath.WalkDir(coreDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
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
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		checked++
		for lineNo, line := range strings.Split(string(data), "\n") {
			for _, r := range line {
				if isDisallowedCoreRune(r) {
					violations = append(violations, boundaryViolation{
						File:   rel,
						Detail: fmt.Sprintf("line %d contains disallowed CJK/fullwidth character %q (U+%04X)", lineNo+1, r, r),
					})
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

// TestCoreImportBoundaries enforces TD-3 / T2 / ARCHITECTURE.md: internal/core
// and every subpackage must stay pure domain rules with no storage, adapter,
// branch, app, database, network, process or OS filesystem dependencies.
func TestCoreImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	checked, violations, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core"))
	if err != nil {
		t.Fatalf("scan internal/core: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s imports forbidden package %q (core must remain pure; see ARCHITECTURE.md)", v.File, v.Detail)
	}
	t.Logf("checked %d non-test Go files under internal/core recursively", checked)
}

// TestBranchImportBoundaries enforces CORE.md §5 / T2: branches must not
// bypass the core/app service layer to access storage or SQLite directly.
// Importing internal/adapters is allowed (see ARCHITECTURE.md §2).
func TestBranchImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	checked, violations, err := scanBranchImports(root, modulePath, filepath.Join(root, "internal", "branches"))
	if err != nil {
		t.Fatalf("scan internal/branches: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s imports forbidden package %q (branches must not access storage/SQLite directly; see CORE.md §5)", v.File, v.Detail)
	}
	t.Logf("checked %d non-test Go files under internal/branches recursively", checked)
}

// TestAdapterImportBoundaries enforces ARCHITECTURE.md §2 / T2: adapters must
// not invert dependencies by importing branches, storage, app or SQL packages.
func TestAdapterImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	checked, violations, err := scanAdapterImports(root, modulePath, filepath.Join(root, "internal", "adapters"))
	if err != nil {
		t.Fatalf("scan internal/adapters: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s imports forbidden package %q (adapters must not depend on branches/storage/app/SQL; see ARCHITECTURE.md §2)", v.File, v.Detail)
	}
	t.Logf("checked %d non-test Go files under internal/adapters recursively", checked)
}

// TestCoreNoChineseText enforces T1/T2: non-test files under internal/core
// must not contain localized Chinese presentation or error text.
func TestCoreNoChineseText(t *testing.T) {
	root := filepath.Join("..", "..")
	checked, violations, err := scanCoreNoChinese(root, filepath.Join(root, "internal", "core"))
	if err != nil {
		t.Fatalf("scan internal/core for Chinese text: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s: %s (presentation text belongs in app/branches; see ARCHITECTURE.md)", v.File, v.Detail)
	}
	t.Logf("checked %d non-test Go files under internal/core for Chinese text", checked)
}

// TestHygieneImportBoundaries enforces ARCHITECTURE.md (group 5):
// internal/hygiene must stay pure rule evaluation with zero IO, zero external
// processes, zero network, zero database and zero adapters/branches/app/storage
// dependencies.
func TestHygieneImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	checked, violations, err := scanHygieneImports(root, modulePath, filepath.Join(root, "internal", "hygiene"))
	if err != nil {
		t.Fatalf("scan internal/hygiene: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s imports forbidden package %q (hygiene must remain pure with zero IO/DB/adapters; see ARCHITECTURE.md)", v.File, v.Detail)
	}
	t.Logf("checked %d non-test Go files under internal/hygiene recursively", checked)
}

func TestScanHygieneImportsFailClosed(t *testing.T) {
	const modulePath = "github.com/Miro-san/musiclib"
	t.Run("clean tree allows core and stdlib", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/hygiene/h.go":      "package hygiene\n\nimport _ \"github.com/Miro-san/musiclib/internal/core\"\n",
			"internal/hygiene/h_test.go": "package hygiene\n\nimport _ \"os\"\n",
		})
		checked, violations, err := scanHygieneImports(root, modulePath, filepath.Join(root, "internal", "hygiene"))
		if err != nil || checked != 1 || len(violations) != 0 {
			t.Fatalf("got checked=%d violations=%+v err=%v", checked, violations, err)
		}
	})
	for _, pkg := range []string{
		"os",
		"os/exec",
		"os/user",
		"io/fs",
		"path/filepath",
		"syscall",
		"net",
		"net/http",
		"net/url",
		"C",
		"database/sql",
		"modernc.org/sqlite",
		modulePath + "/internal/adapters/localfs",
		modulePath + "/internal/storage",
		modulePath + "/internal/app",
		modulePath + "/internal/branches/archive",
	} {
		t.Run("forbids "+pkg, func(t *testing.T) {
			root := newTestTree(t, map[string]string{
				"internal/hygiene/bad.go": "package hygiene\n\nimport _ \"" + pkg + "\"\n",
			})
			_, violations, err := scanHygieneImports(root, modulePath, filepath.Join(root, "internal", "hygiene"))
			if err != nil || len(violations) != 1 || violations[0].Detail != pkg {
				t.Fatalf("pkg=%s: violations=%+v err=%v", pkg, violations, err)
			}
		})
	}
}

func newTestTree(t *testing.T, files map[string]string) string {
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
	return root
}

func assertViolations(t *testing.T, got, want []boundaryViolation) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("violations = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("violation[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestScanCoreImportsFailClosed(t *testing.T) {
	const modulePath = "github.com/Miro-san/musiclib"

	t.Run("clean tree including subpackages", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/core/core.go":         "package core\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n",
			"internal/core/sub/sub.go":      "package sub\n\nimport \"strings\"\n\nvar _ = strings.TrimSpace\n",
			"internal/core/sub/a/b/b.go":    "package b\n\nconst X = 1\n",
			"internal/core/sub/sub_test.go": "package sub\n\nimport _ \"database/sql\"\n",
		})
		checked, violations, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if checked != 3 {
			t.Fatalf("checked = %d, want 3 (non-test files only)", checked)
		}
		assertViolations(t, violations, nil)
	})

	cases := []struct {
		name  string
		files map[string]string
		want  []boundaryViolation
	}{
		{
			name:  "top-level forbidden stdlib import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport _ \"database/sql\"\n"},
			want:  []boundaryViolation{{File: "internal/core/bad.go", Detail: "database/sql"}},
		},
		{
			name:  "database/sql/driver subpackage forbidden",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport _ \"database/sql/driver\"\n"},
			want:  []boundaryViolation{{File: "internal/core/bad.go", Detail: "database/sql/driver"}},
		},
		{
			name:  "database/sqlx lookalike is not flagged",
			files: map[string]string{"internal/core/ok.go": "package core\n\nimport _ \"database/sqlx\"\n"},
			want:  nil,
		},
		{
			name:  "top-level aliased adapters import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport ax \"github.com/Miro-san/musiclib/internal/adapters/localfs\"\n\nvar _ = ax.X\n"},
			want:  []boundaryViolation{{File: "internal/core/bad.go", Detail: "github.com/Miro-san/musiclib/internal/adapters/localfs"}},
		},
		{
			name:  "top-level branches import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport _ \"github.com/Miro-san/musiclib/internal/branches/archive\"\n"},
			want:  []boundaryViolation{{File: "internal/core/bad.go", Detail: "github.com/Miro-san/musiclib/internal/branches/archive"}},
		},
		{
			name: "subpackage aliased branches import",
			files: map[string]string{
				"internal/core/core.go":    "package core\n\nconst X = 1\n",
				"internal/core/sub/sub.go": "package sub\n\nimport ar \"github.com/Miro-san/musiclib/internal/branches/archive\"\n\nvar _ = ar.X\n",
			},
			want: []boundaryViolation{{File: "internal/core/sub/sub.go", Detail: "github.com/Miro-san/musiclib/internal/branches/archive"}},
		},
		{
			name:  "top-level app import",
			files: map[string]string{"internal/core/bad.go": "package core\n\nimport _ \"github.com/Miro-san/musiclib/internal/app\"\n"},
			want:  []boundaryViolation{{File: "internal/core/bad.go", Detail: "github.com/Miro-san/musiclib/internal/app"}},
		},
		{
			name: "subpackage forbidden storage import",
			files: map[string]string{
				"internal/core/core.go":    "package core\n\nconst X = 1\n",
				"internal/core/sub/sub.go": "package sub\n\nimport st \"github.com/Miro-san/musiclib/internal/storage\"\n\nvar _ = st.X\n",
			},
			want: []boundaryViolation{{File: "internal/core/sub/sub.go", Detail: "github.com/Miro-san/musiclib/internal/storage"}},
		},
		{
			name: "nested subpackage aliased os/exec import",
			files: map[string]string{
				"internal/core/core.go":       "package core\n\nconst X = 1\n",
				"internal/core/sub/deep/d.go": "package deep\n\nimport ex \"os/exec\"\n\nvar _ = ex.ErrNotFound\n",
			},
			want: []boundaryViolation{{File: "internal/core/sub/deep/d.go", Detail: "os/exec"}},
		},
		{
			name:  "storage and branches prefix lookalikes are not flagged",
			files: map[string]string{"internal/core/sub/sub.go": "package sub\n\nimport (\n\t_ \"github.com/Miro-san/musiclib/internal/storagex\"\n\t_ \"github.com/Miro-san/musiclib/internal/branchesx\"\n)\n"},
			want:  nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newTestTree(t, tc.files)
			_, violations, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertViolations(t, violations, tc.want)
		})
	}

	t.Run("parse error in subpackage fails closed with its path", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/core/core.go":       "package core\n\nconst X = 1\n",
			"internal/core/sub/broken.go": "package sub\n\nimport (\n",
		})
		_, _, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core"))
		if err == nil || !strings.Contains(err.Error(), "parse internal/core/sub/broken.go") {
			t.Fatalf("err = %v, want parse error naming internal/core/sub/broken.go", err)
		}
	})

	t.Run("missing core directory fails closed", func(t *testing.T) {
		root := newTestTree(t, map[string]string{"README.md": "x"})
		if _, _, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core")); err == nil {
			t.Fatal("expected error for missing internal/core directory")
		}
	})

	t.Run("empty core directory fails closed", func(t *testing.T) {
		root := newTestTree(t, map[string]string{"internal/core/README.md": "no go files here\n"})
		_, _, err := scanCoreImports(root, modulePath, filepath.Join(root, "internal", "core"))
		if err == nil || !strings.Contains(err.Error(), "no non-test Go files found") {
			t.Fatalf("err = %v, want empty-core failure", err)
		}
	})
}

func TestScanBranchImportsFailClosed(t *testing.T) {
	const modulePath = "github.com/Miro-san/musiclib"

	t.Run("clean tree allows core and adapters", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/branches/archive/a.go":      "package archive\n\nimport (\n\t_ \"github.com/Miro-san/musiclib/internal/core\"\n\t_ \"github.com/Miro-san/musiclib/internal/adapters/localfs\"\n)\n",
			"internal/branches/archive/a_test.go": "package archive\n\nimport _ \"database/sql\"\n",
		})
		checked, violations, err := scanBranchImports(root, modulePath, filepath.Join(root, "internal", "branches"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if checked != 1 {
			t.Fatalf("checked = %d, want 1", checked)
		}
		assertViolations(t, violations, nil)
	})

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []boundaryViolation
	}{
		{
			name:  "app import forbidden",
			files: map[string]string{"internal/branches/archive/a.go": "package archive\n\nimport _ \"github.com/Miro-san/musiclib/internal/app\"\n"},
			want:  []boundaryViolation{{File: "internal/branches/archive/a.go", Detail: "github.com/Miro-san/musiclib/internal/app"}},
		},
		{
			name:  "app import forbidden",
			files: map[string]string{"internal/branches/b/s.go": "package b\n\nimport _ \"github.com/Miro-san/musiclib/internal/app\"\n"},
			want:  []boundaryViolation{{File: "internal/branches/b/s.go", Detail: "github.com/Miro-san/musiclib/internal/app"}},
		},
		{
			name:  "storage import forbidden",
			files: map[string]string{"internal/branches/archive/a.go": "package archive\n\nimport st \"github.com/Miro-san/musiclib/internal/storage\"\n\nvar _ = st.X\n"},
			want:  []boundaryViolation{{File: "internal/branches/archive/a.go", Detail: "github.com/Miro-san/musiclib/internal/storage"}},
		},
		{
			name:  "database/sql forbidden in nested subpackage",
			files: map[string]string{"internal/branches/b/sub/s.go": "package sub\n\nimport _ \"database/sql\"\n"},
			want:  []boundaryViolation{{File: "internal/branches/b/sub/s.go", Detail: "database/sql"}},
		},
		{
			name:  "database/sql/driver subpackage forbidden",
			files: map[string]string{"internal/branches/b/s.go": "package b\n\nimport _ \"database/sql/driver\"\n"},
			want:  []boundaryViolation{{File: "internal/branches/b/s.go", Detail: "database/sql/driver"}},
		},
		{
			name:  "modernc.org/sqlite forbidden",
			files: map[string]string{"internal/branches/b/s.go": "package b\n\nimport _ \"modernc.org/sqlite\"\n"},
			want:  []boundaryViolation{{File: "internal/branches/b/s.go", Detail: "modernc.org/sqlite"}},
		},
		{
			name:  "storagex lookalike allowed",
			files: map[string]string{"internal/branches/b/s.go": "package b\n\nimport _ \"github.com/Miro-san/musiclib/internal/storagex\"\n"},
			want:  nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newTestTree(t, tc.files)
			_, violations, err := scanBranchImports(root, modulePath, filepath.Join(root, "internal", "branches"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertViolations(t, violations, tc.want)
		})
	}

	t.Run("missing or empty branches dir fails closed", func(t *testing.T) {
		root := newTestTree(t, map[string]string{"README.md": "x"})
		if _, _, err := scanBranchImports(root, modulePath, filepath.Join(root, "internal", "branches")); err == nil {
			t.Fatal("expected error for missing internal/branches")
		}
		empty := newTestTree(t, map[string]string{"internal/branches/README.md": "empty\n"})
		if _, _, err := scanBranchImports(empty, modulePath, filepath.Join(empty, "internal", "branches")); err == nil {
			t.Fatal("expected error for empty internal/branches")
		}
	})
}

func TestScanAdapterImportsFailClosed(t *testing.T) {
	const modulePath = "github.com/Miro-san/musiclib"

	t.Run("clean tree allows core", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/adapters/localfs/a.go":      "package localfs\n\nimport _ \"github.com/Miro-san/musiclib/internal/core\"\n",
			"internal/adapters/localfs/a_test.go": "package localfs_test\n\nimport _ \"github.com/Miro-san/musiclib/internal/branches/archive\"\n",
		})
		checked, violations, err := scanAdapterImports(root, modulePath, filepath.Join(root, "internal", "adapters"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if checked != 1 {
			t.Fatalf("checked = %d, want 1", checked)
		}
		assertViolations(t, violations, nil)
	})

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []boundaryViolation
	}{
		{
			name:  "branches import forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"github.com/Miro-san/musiclib/internal/branches/archive\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "github.com/Miro-san/musiclib/internal/branches/archive"}},
		},
		{
			name:  "storage import forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"github.com/Miro-san/musiclib/internal/storage\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "github.com/Miro-san/musiclib/internal/storage"}},
		},
		{
			name:  "app import forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"github.com/Miro-san/musiclib/internal/app\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "github.com/Miro-san/musiclib/internal/app"}},
		},
		{
			name:  "hygiene import forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"github.com/Miro-san/musiclib/internal/hygiene\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "github.com/Miro-san/musiclib/internal/hygiene"}},
		},
		{
			name:  "database/sql import forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"database/sql\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "database/sql"}},
		},
		{
			name:  "database/sql/driver subpackage forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"database/sql/driver\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "database/sql/driver"}},
		},
		{
			name:  "modernc.org/sqlite forbidden",
			files: map[string]string{"internal/adapters/localfs/a.go": "package localfs\n\nimport _ \"modernc.org/sqlite\"\n"},
			want:  []boundaryViolation{{File: "internal/adapters/localfs/a.go", Detail: "modernc.org/sqlite"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newTestTree(t, tc.files)
			_, violations, err := scanAdapterImports(root, modulePath, filepath.Join(root, "internal", "adapters"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertViolations(t, violations, tc.want)
		})
	}

	t.Run("missing or empty adapters dir fails closed", func(t *testing.T) {
		root := newTestTree(t, map[string]string{"README.md": "x"})
		if _, _, err := scanAdapterImports(root, modulePath, filepath.Join(root, "internal", "adapters")); err == nil {
			t.Fatal("expected error for missing internal/adapters")
		}
		empty := newTestTree(t, map[string]string{"internal/adapters/README.md": "empty\n"})
		if _, _, err := scanAdapterImports(empty, modulePath, filepath.Join(empty, "internal", "adapters")); err == nil {
			t.Fatal("expected error for empty internal/adapters")
		}
	})
}

func TestScanCoreNoChineseFailClosed(t *testing.T) {
	t.Run("clean tree ignores test files", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/core/a.go":      "package core\n\nconst Msg = \"hello\"\n",
			"internal/core/a_test.go": "package core\n\nconst Fixture = \"测试\"\n",
		})
		checked, violations, err := scanCoreNoChinese(root, filepath.Join(root, "internal", "core"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if checked != 1 {
			t.Fatalf("checked = %d, want 1", checked)
		}
		assertViolations(t, violations, nil)
	})

	t.Run("detects Chinese in top-level and subpackage", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/core/a.go":       "package core\n\nconst Msg = \"中文\"\n",
			"internal/core/sub/sub.go": "package sub\n\n// 注释\n",
		})
		_, violations, err := scanCoreNoChinese(root, filepath.Join(root, "internal", "core"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(violations) != 2 || violations[0].File != "internal/core/a.go" || violations[1].File != "internal/core/sub/sub.go" {
			t.Fatalf("violations = %+v, want 2 violations naming both files", violations)
		}
	})

	t.Run("detects CJK Extension A and CJK/fullwidth punctuation", func(t *testing.T) {
		root := newTestTree(t, map[string]string{
			"internal/core/ext_a.go":     "package core\n\nconst Msg = \"㐀\"\n",
			"internal/core/cjk_punct.go": "package core\n\n// end。\n",
			"internal/core/fullwidth.go": "package core\n\nconst Sep = \"，\"\n",
		})
		_, violations, err := scanCoreNoChinese(root, filepath.Join(root, "internal", "core"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(violations) != 3 {
			t.Fatalf("violations = %+v, want 3 violations (ext A, CJK punct, fullwidth)", violations)
		}
	})

	t.Run("missing or empty core dir fails closed", func(t *testing.T) {
		root := newTestTree(t, map[string]string{"README.md": "x"})
		if _, _, err := scanCoreNoChinese(root, filepath.Join(root, "internal", "core")); err == nil {
			t.Fatal("expected error for missing internal/core")
		}
		empty := newTestTree(t, map[string]string{"internal/core/README.md": "empty\n"})
		if _, _, err := scanCoreNoChinese(empty, filepath.Join(empty, "internal", "core")); err == nil {
			t.Fatal("expected error for empty internal/core")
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
