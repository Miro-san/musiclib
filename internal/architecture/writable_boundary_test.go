package architecture_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The ledger engine boundary (ARCHITECTURE.md "唯一写库者 / Ledger Engine"):
// internal/storage is the only package allowed to import database/sql, open a
// writable database, or hand out a writable *sql.DB / *sql.Tx. Every other
// production package (core, app, adapters, httpapi, cmd) may only use
// storage's read-only helpers and task-shaped engine commands.
//
// Import checks alone are not enough: a package could avoid importing
// database/sql and still obtain a writable handle by calling storage.Open /
// storage.OpenWithBackup / storage.OpenVerifiedCurrent or by re-exporting one
// in a function signature. This gate therefore derives the forbidden storage
// functions from the storage package's own signatures (any exported function
// taking or returning *sql.DB / *sql.Tx), subtracts a reviewed read-only
// allowlist, and flags every call-path reference and every signature mention
// outside internal/storage.

// readOnlyStorageAllowlist lists storage functions that accept or return
// *sql.DB but are safe for non-storage callers: OpenReadOnly returns a
// mode=ro&immutable=1 handle and NewCatalog only wraps such a read handle.
// Everything else that touches *sql.DB/*sql.Tx is writable surface and must
// stay inside internal/storage.
var readOnlyStorageAllowlist = map[string]bool{
	"OpenReadOnly": true,
	"NewCatalog":   true,
}

type boundaryViolation struct {
	File   string
	Reason string
}

// sqlHandleFuncs parses the non-test Go files of storageDir and returns the
// exported function names whose signature takes or returns *sql.DB / *sql.Tx
// (as well as the parsed function count, for fail-closed emptiness checks).
func sqlHandleFuncs(storageDir string) (map[string]bool, int, error) {
	fset := token.NewFileSet()
	funcs := map[string]bool{}
	parsed := 0
	err := filepath.WalkDir(storageDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		parsed++
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || fn.Type == nil {
				continue
			}
			if fieldListUsesSQLHandle(fn.Type.Params) || fieldListUsesSQLHandle(fn.Type.Results) {
				funcs[fn.Name.Name] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	if parsed == 0 {
		return nil, 0, errors.New("no non-test Go files found in storage package")
	}
	return funcs, parsed, nil
}

func fieldListUsesSQLHandle(fl *ast.FieldList) bool {
	if fl == nil {
		return false
	}
	found := false
	for _, f := range fl.List {
		ast.Inspect(f.Type, func(n ast.Node) bool {
			if found {
				return false
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name == "sql" && (sel.Sel.Name == "DB" || sel.Sel.Name == "Tx") {
				found = true
				return false
			}
			return true
		})
	}
	return found
}

// scanWritableBoundary checks every non-test Go file under internal/ and cmd/
// outside internal/storage.
func scanWritableBoundary(root, modulePath string) (int, []boundaryViolation, error) {
	storageDir := filepath.Join(root, "internal", "storage")
	storagePkg := modulePath + "/internal/storage"
	all, _, err := sqlHandleFuncs(storageDir)
	if err != nil {
		return 0, nil, err
	}
	forbidden := map[string]bool{}
	for name := range all {
		if readOnlyStorageAllowlist[name] {
			continue
		}
		forbidden[name] = true
	}
	if len(forbidden) == 0 {
		return 0, nil, errors.New("no writable storage functions derived; the storage signature scan is broken")
	}

	fset := token.NewFileSet()
	checked := 0
	var violations []boundaryViolation
	scanRoot := func(dir string) error {
		return filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if path == storageDir {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return fmt.Errorf("relative path for %s: %w", path, err)
			}
			rel = filepath.ToSlash(rel)
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return fmt.Errorf("parse %s: %w", rel, err)
			}
			checked++

			var storageAlias string
			var sqlAliases map[string]bool
			for _, imp := range file.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return fmt.Errorf("unquote import in %s: %w", rel, err)
				}
				alias := filepath.Base(p)
				if imp.Name != nil {
					alias = imp.Name.Name
				}
				switch p {
				case "database/sql":
					violations = append(violations, boundaryViolation{File: rel, Reason: "imports database/sql (only internal/storage may use database/sql)"})
					if sqlAliases == nil {
						sqlAliases = map[string]bool{}
					}
					if alias != "_" {
						sqlAliases[alias] = true
					}
				case storagePkg:
					if alias == "." {
						violations = append(violations, boundaryViolation{File: rel, Reason: "dot-imports internal/storage (hides which storage symbols are used)"})
					} else if alias != "_" {
						storageAlias = alias
					}
				}
			}

			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.SelectorExpr:
					ident, ok := node.X.(*ast.Ident)
					if !ok {
						return true
					}
					if storageAlias != "" && ident.Name == storageAlias && forbidden[node.Sel.Name] {
						violations = append(violations, boundaryViolation{
							File:   rel,
							Reason: fmt.Sprintf("references writable storage function %s.%s (use OpenReadOnly/NewCatalog or a task-shaped engine command)", storageAlias, node.Sel.Name),
						})
					}
				case *ast.FuncType:
					if len(sqlAliases) == 0 {
						return true
					}
					exposes := false
					ast.Inspect(node, func(m ast.Node) bool {
						if exposes {
							return false
						}
						sel, ok := m.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						ident, ok := sel.X.(*ast.Ident)
						if ok && sqlAliases[ident.Name] && (sel.Sel.Name == "DB" || sel.Sel.Name == "Tx") {
							exposes = true
							return false
						}
						return true
					})
					if exposes {
						violations = append(violations, boundaryViolation{File: rel, Reason: "function signature exposes a database/sql handle outside internal/storage"})
					}
				}
				return true
			})
			return nil
		})
	}
	for _, dir := range []string{filepath.Join(root, "internal"), filepath.Join(root, "cmd")} {
		if _, statErr := os.Stat(dir); statErr != nil {
			return 0, nil, fmt.Errorf("required directory %s: %w", dir, statErr)
		}
		if err := scanRoot(dir); err != nil {
			return 0, nil, err
		}
	}
	if checked == 0 {
		return 0, nil, errors.New("no non-test Go files found outside internal/storage")
	}
	return checked, violations, nil
}

// TestNoWritableHandleOutsideStorage enforces the single-writer boundary:
// only internal/storage may import database/sql or reach writable database
// handles; call-path references to writable storage functions and signatures
// exposing *sql.DB / *sql.Tx are rejected everywhere else.
func TestNoWritableHandleOutsideStorage(t *testing.T) {
	root := filepath.Join("..", "..")
	modulePath := readModulePath(t, filepath.Join(root, "go.mod"))
	checked, violations, err := scanWritableBoundary(root, modulePath)
	if err != nil {
		t.Fatalf("scan writable boundary: %v", err)
	}
	for _, v := range violations {
		t.Errorf("%s: %s", v.File, v.Reason)
	}
	t.Logf("checked %d non-test Go files outside internal/storage", checked)
}

// TestScanWritableBoundaryFailClosed locks in the gate's own behavior with a
// synthetic module tree: alias-insensitive imports, call-path detection,
// signature detection, read-only allowlist, dot imports and fail-closed parse
// handling.
func TestScanWritableBoundaryFailClosed(t *testing.T) {
	const modulePath = "example.com/musiclib"
	const fakeStorage = "package storage\n\nimport \"database/sql\"\n\n" +
		"func Open(ctx int, path string) (*sql.DB, error) { return nil, nil }\n" +
		"func OpenReadOnly(ctx int, path string) (*sql.DB, error) { return nil, nil }\n" +
		"func NewCatalog(db *sql.DB) *Catalog { return &Catalog{db: db} }\n" +
		"func WriteThing(ctx int, db *sql.DB) error { return nil }\n" +
		"func Migrate(ctx int, tx *sql.Tx) error { return nil }\n" +
		"func Helper() int { return 1 }\n\n" +
		"type Catalog struct{ db *sql.DB }\n"

	newTree := func(t *testing.T, files map[string]string) string {
		t.Helper()
		root := t.TempDir()
		all := map[string]string{
			"internal/storage/storage.go": fakeStorage,
			"cmd/main.go":                 "package main\n\nimport \"example.com/musiclib/internal/storage\"\n\nfunc main() { _ = storage.Helper() }\n",
		}
		for rel, content := range files {
			all[rel] = content
		}
		for rel, content := range all {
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

	reasons := func(vs []boundaryViolation) string {
		var b strings.Builder
		for _, v := range vs {
			b.WriteString(v.File + ": " + v.Reason + "\n")
		}
		return b.String()
	}

	t.Run("clean tree with read-only helpers and task commands passes", func(t *testing.T) {
		root := newTree(t, map[string]string{
			"internal/app/read.go": "package app\n\nimport \"example.com/musiclib/internal/storage\"\n\n" +
				"func Read(path string) (int, error) {\n	db, err := storage.OpenReadOnly(nil, path)\n	if err != nil { return 0, err }\n	_ = db\n	_ = storage.NewCatalog(nil)\n	return storage.Helper(), nil\n}\n",
			"internal/core/rules.go": "package core\n\nconst X = 1\n",
		})
		checked, violations, err := scanWritableBoundary(root, modulePath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(violations) != 0 {
			t.Fatalf("violations:\n%s", reasons(violations))
		}
		if checked != 3 {
			t.Fatalf("checked = %d, want 3 (cmd/main.go + app + core; storage skipped)", checked)
		}
	})

	cases := []struct {
		name     string
		file     string
		content  string
		wantText string
	}{
		{
			name:     "direct database/sql import in app",
			file:     "internal/app/bad.go",
			content:  "package app\n\nimport \"database/sql\"\n\nvar _ *sql.DB\n",
			wantText: "imports database/sql",
		},
		{
			name:     "aliased storage import calling Open",
			file:     "internal/app/bad.go",
			content:  "package app\n\nimport st \"example.com/musiclib/internal/storage\"\n\nfunc F(p string) { _, _ = st.Open(nil, p) }\n",
			wantText: "writable storage function st.Open",
		},
		{
			name:     "write helper taking *sql.DB",
			file:     "internal/adapters/httpapi/bad.go",
			content:  "package httpapi\n\nimport \"example.com/musiclib/internal/storage\"\n\nfunc F() { _ = storage.WriteThing(nil, nil) }\n",
			wantText: "writable storage function storage.WriteThing",
		},
		{
			name:     "migration helper taking *sql.Tx",
			file:     "internal/app/bad.go",
			content:  "package app\n\nimport \"example.com/musiclib/internal/storage\"\n\nfunc F() { _ = storage.Migrate(nil, nil) }\n",
			wantText: "writable storage function storage.Migrate",
		},
		{
			name:     "dot import of storage hides call sites",
			file:     "internal/core/bad.go",
			content:  "package core\n\nimport . \"example.com/musiclib/internal/storage\"\n\nvar _ = Helper\n",
			wantText: "dot-imports internal/storage",
		},
		{
			name:     "exported signature exposing sql.DB",
			file:     "internal/app/bad.go",
			content:  "package app\n\nimport \"database/sql\"\n\nfunc Open() *sql.DB { return nil }\n",
			wantText: "function signature exposes a database/sql handle",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newTree(t, map[string]string{tc.file: tc.content})
			_, violations, err := scanWritableBoundary(root, modulePath)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(violations) == 0 {
				t.Fatalf("expected a violation containing %q, got none", tc.wantText)
			}
			if !strings.Contains(reasons(violations), tc.wantText) {
				t.Fatalf("violations:\n%s\nwant substring %q", reasons(violations), tc.wantText)
			}
		})
	}

	t.Run("parse error fails closed naming the file", func(t *testing.T) {
		root := newTree(t, map[string]string{
			"internal/app/broken.go": "package app\n\nimport (\n",
		})
		_, _, err := scanWritableBoundary(root, modulePath)
		if err == nil || !strings.Contains(err.Error(), "parse internal/app/broken.go") {
			t.Fatalf("err = %v, want parse error naming internal/app/broken.go", err)
		}
	})

	t.Run("missing cmd directory fails closed", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "internal", "storage"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "internal", "storage", "storage.go"), []byte(fakeStorage), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := scanWritableBoundary(root, modulePath); err == nil || !strings.Contains(err.Error(), "required directory") {
			t.Fatalf("err = %v, want missing-directory fail-closed error", err)
		}
	})
}
