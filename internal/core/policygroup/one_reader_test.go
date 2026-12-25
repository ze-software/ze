// Design: docs/architecture/address-group-owner.md -- single authoritative stored-source reader guard (R-6)
// Related: source.go -- PointerMatchesSource

package policygroup

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root")
		}
		dir = parent
	}
}

func importsPolicyGroup(file *ast.File) bool {
	for _, imp := range file.Imports {
		if strings.Trim(imp.Path.Value, `"`) == "github.com/ze-software/ze/internal/core/policygroup" {
			return true
		}
	}
	return false
}

func isSourceSelector(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return sel.Sel.Name == "Source"
}

// VALIDATES: spec-no-built-in-servers R-6 -- no non-test Go code outside
// internal/core/policygroup compares a stored Pointer's Source directly
// (via .Source.Equal or direct field comparison on .Source.Key/.URL/.DNSNames).
// Every reader (firewall reader, firewall restore, address-group owner) asks
// the one shared function policygroup.PointerMatchesSource.
// PREVENTS: firewall and address-group owner disagreeing on whether a stored
// list belongs to a configured source.
func TestOneReaderDecidesTheSource(t *testing.T) {
	root := findRepoRoot(t)
	fset := token.NewFileSet()

	var violations []string
	for _, top := range []string{"cmd", "pkg", "internal"} {
		topDir := filepath.Join(root, top)
		err := filepath.WalkDir(topDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if rel == "internal/core/policygroup" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			src, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			file, parseErr := parser.ParseFile(fset, path, src, 0)
			if parseErr != nil {
				return parseErr
			}
			if !importsPolicyGroup(file) {
				return nil
			}

			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Equal" {
						return true
					}
					if isSourceSelector(sel.X) {
						pos := fset.Position(sel.Pos())
						violations = append(violations, rel+":"+pos.String()+": calls .Source.Equal directly; use policygroup.PointerMatchesSource")
					}
				case *ast.BinaryExpr:
					if node.Op != token.EQL && node.Op != token.NEQ {
						return true
					}
					for _, side := range []ast.Expr{node.X, node.Y} {
						sel, ok := side.(*ast.SelectorExpr)
						if !ok {
							continue
						}
						if sel.Sel.Name == "Key" || sel.Sel.Name == "URL" || sel.Sel.Name == "DNSNames" {
							if isSourceSelector(sel.X) {
								pos := fset.Position(sel.Pos())
								violations = append(violations, rel+":"+pos.String()+": compares .Source."+sel.Sel.Name+" directly; use policygroup.PointerMatchesSource")
							}
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", top, err)
		}
	}

	for _, v := range violations {
		t.Errorf("direct source comparison outside policygroup: %s", v)
	}
}
