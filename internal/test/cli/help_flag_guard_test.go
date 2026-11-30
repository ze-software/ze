// Design: docs/architecture/testing/runner-architecture.md -- test tool handlers return to main after flag errors.
package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestMocksAvoidFlagExitOnError(t *testing.T) {
	for _, pos := range flagExitReferences(t, filepath.Join("..", "mock")) {
		t.Errorf("%s: flag.ExitOnError exits before the handler returns", pos)
	}
}

func TestCLISubcommandsAvoidFlagExitOnError(t *testing.T) {
	for _, pos := range flagExitReferences(t, ".") {
		t.Errorf("%s: flag.ExitOnError exits before the handler returns", pos)
	}
}

// Parse every production file cheaply. Only a package with a potential use of
// the constant needs type checking. Supply its source files explicitly so a
// build tag cannot hide a candidate from the guard.
func flagExitReferences(t *testing.T, root string) []token.Position {
	t.Helper()
	type group struct {
		dir        string
		files      []string
		candidates []string
	}
	groups := make(map[string]*group)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.Dir(path)
		key := filepath.Join(dir, file.Name.Name)
		g := groups[key]
		if g == nil {
			g = &group{dir: dir}
			groups[key] = g
		}
		name := filepath.Base(path)
		g.files = append(g.files, name)
		if hasFlagExitCandidate(file) {
			g.candidates = append(g.candidates, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) == 0 {
		t.Fatalf("no production Go sources under %s", root)
	}
	var positions []token.Position
	for _, g := range groups {
		if len(g.candidates) == 0 {
			continue
		}
		pkgs, err := packages.Load(&packages.Config{Context: t.Context(), Dir: g.dir, Mode: packages.LoadSyntax}, g.files...)
		if err != nil {
			t.Fatalf("load flag candidates %v in %s: %v", g.candidates, g.dir, err)
		}
		if len(pkgs) != 1 {
			t.Fatalf("load flag candidates %v in %s: got %d packages, want one", g.candidates, g.dir, len(pkgs))
		}
		pkg := pkgs[0]
		if len(pkg.Errors) != 0 || pkg.TypesInfo == nil {
			t.Fatalf("cannot resolve flag candidates %v in %s: %v", g.candidates, g.dir, pkg.Errors)
		}
		for _, name := range g.candidates {
			if !slices.ContainsFunc(pkg.Syntax, func(file *ast.File) bool {
				return filepath.Base(pkg.Fset.PositionFor(file.Pos(), false).Filename) == name
			}) {
				t.Fatalf("type information missing for flag candidate %s", filepath.Join(g.dir, name))
			}
		}
		for id, obj := range pkg.TypesInfo.Uses {
			if constant, ok := obj.(*types.Const); ok && constant.Pkg() != nil && constant.Pkg().Path() == "flag" && constant.Name() == "ExitOnError" {
				positions = append(positions, pkg.Fset.PositionFor(id.Pos(), false))
			}
		}
	}
	return positions
}

func hasFlagExitCandidate(file *ast.File) bool {
	importsFlag := slices.ContainsFunc(file.Imports, func(imp *ast.ImportSpec) bool {
		path, err := strconv.Unquote(imp.Path.Value)
		return err == nil && path == "flag"
	})
	if importsFlag {
		for node := range ast.Preorder(file) {
			if id, ok := node.(*ast.Ident); ok && id.Name == "ExitOnError" {
				return true
			}
		}
	}
	return false
}

func TestFlagExitReferences(t *testing.T) {
	dir := t.TempDir()
	// Separate valid package files exercise all the binding forms, including a
	// map type declared in another file. The tagged file is inactive by default.
	files := map[string]string{
		"go.mod":         "module example.org/flagguard\n\ngo 1.23\n",
		"other/other.go": "package other\nconst ExitOnError = 2\n",
		"other_import.go": `package fixture
import f "flag"
import flag "example.org/flagguard/other"
var _, _ = flag.ExitOnError, f.ContinueOnError
`,
		"alias.go": `package fixture
import f "flag"
var _ = f.ExitOnError
const text = "f.ExitOnError" // f.ExitOnError
func shadow(f struct{ ExitOnError int }) int { return f.ExitOnError }
type policyMap map[f.ErrorHandling]string
`,
		"dot.go": `package fixture
import . "flag"
var _ = ExitOnError
var _ = map[ErrorHandling]string{ExitOnError: "bad"}
var _ = policyMap{ExitOnError: "also bad"}
var _ = struct{ ExitOnError int }{ExitOnError: 1}
func local() int { ExitOnError := 1; return ExitOnError }
`,
		"tagged.go": `//go:build flagguardfixture
package fixture
import "flag"
var _ = flag.ContinueOnError
var _ = flag.ExitOnError
`,
	}
	if err := os.Mkdir(filepath.Join(dir, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, pos := range flagExitReferences(t, dir) {
		got = append(got, filepath.Base(pos.Filename)+":"+strconv.Itoa(pos.Line))
	}
	slices.Sort(got)
	want := []string{"alias.go:3", "dot.go:3", "dot.go:4", "dot.go:5", "tagged.go:5"}
	if !slices.Equal(got, want) {
		t.Errorf("flag.ExitOnError locations: %v, want %v", got, want)
	}
}
