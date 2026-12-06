// Design: docs/architecture/doctor-and-health-checks.md -- single modprobe loader invariant (AC-21)
// Detail: loader_linux.go -- the sole allowed kernel-dataplane modprobe exec site

package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	modprobeToken       = "modprobe"
	allowedLoaderPrefix = "internal/component/kernelcap/loader/"
	allowedLePrefix     = "internal/le/"
	allowedVPPPrefix    = "internal/component/vpp/"
)

type modprobeExecHit struct {
	file string
	line int
	call string
}

// TestNoModprobeOutsideTheLoader walks every non-test Go source file under
// internal/ and cmd/ and parses its AST to ensure no code invokes modprobe
// outside the unified vendor-kernel loader, dev tooling (internal/le/), or the
// deferred post-release VPP package (internal/component/vpp/).
//
// VALIDATES: AC-21 zero kernel-dataplane modprobe exec calls remain outside
// internal/component/kernelcap/loader/, and the scanner itself positively
// detects both the allowed loader site and synthetic violations.
// PREVENTS: ad-hoc per-subsystem modprobe calls creeping back beside the
// unified kernelcap loader (ai/rules/no-layering.md).
func TestNoModprobeOutsideTheLoader(t *testing.T) {
	verifyModprobeASTDetector(t)

	repoRoot := filepath.Join("..", "..", "..", "..")
	roots := []string{"internal", "cmd"}

	scanned := 0
	allowedLoaderSites := 0
	var violations []modprobeExecHit

	for _, root := range roots {
		rootAbs := filepath.Join(repoRoot, root)
		err := filepath.WalkDir(rootAbs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				relDir, relErr := filepath.Rel(repoRoot, path)
				if relErr == nil && filepath.ToSlash(relDir)+"/" == allowedLePrefix {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") {
				return nil
			}
			if strings.HasSuffix(name, "_test.go") {
				return nil
			}

			rel, relErr := filepath.Rel(repoRoot, path)
			if relErr != nil {
				return relErr
			}
			relSlash := filepath.ToSlash(rel)
			scanned++

			hits, parseErr := findModprobeExecsInFile(path, relSlash)
			if parseErr != nil {
				return parseErr
			}
			if len(hits) == 0 {
				return nil
			}
			if strings.HasPrefix(relSlash, allowedLoaderPrefix) {
				allowedLoaderSites += len(hits)
				return nil
			}
			if strings.HasPrefix(relSlash, allowedLePrefix) {
				return nil
			}
			if strings.HasPrefix(relSlash, allowedVPPPrefix) {
				return nil
			}
			violations = append(violations, hits...)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}

	if scanned == 0 {
		t.Fatal("scanner visited zero non-test Go files under internal/ and cmd/")
	}
	if allowedLoaderSites == 0 {
		t.Fatalf("scanner did not recognize the allowed modprobe exec site under %s; detector may be vacuous", allowedLoaderPrefix)
	}
	for _, v := range violations {
		t.Errorf("%s:%d: forbidden modprobe exec %s outside %s", v.file, v.line, v.call, allowedLoaderPrefix)
	}
}

func verifyModprobeASTDetector(t *testing.T) {
	t.Helper()
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "exec.Command literal",
			src:  `package p; import "os/exec"; func f() { _ = exec.Command("modprobe", "l2tp_ppp") }`,
		},
		{
			name: "exec.CommandContext literal",
			src:  `package p; import ("context"; "os/exec"); func f(ctx context.Context) { _ = exec.CommandContext(ctx, "modprobe", "act_police") }`,
		},
		{
			name: "exec.CommandContext variable",
			src:  `package p; import ("context"; "os/exec"); func f(ctx context.Context, modprobePath string) { _ = exec.CommandContext(ctx, modprobePath, "--", "act_police") }`,
		},
		{
			name: "exec.LookPath literal",
			src:  `package p; import "os/exec"; func f() { _, _ = exec.LookPath("modprobe") }`,
		},
		{
			name: "syscall.Exec literal",
			src:  `package p; import "syscall"; func f() { _ = syscall.Exec("/sbin/modprobe", []string{"modprobe", "nf_tables"}, nil) }`,
		},
		{
			name: "const indirection",
			src:  `package p; import "os/exec"; const helperBin = "modprobe"; func f() { _ = exec.Command(helperBin, "nf_tables") }`,
		},
	}
	for _, tc := range cases {
		hits, err := findModprobeExecsInSource("synthetic.go", tc.src)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.name, err)
		}
		if len(hits) == 0 {
			t.Fatalf("detector missed synthetic violation %q", tc.name)
		}
	}
}

func findModprobeExecsInFile(path, displayPath string) ([]modprobeExecHit, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, err
	}
	return findModprobeExecsInAST(fset, file, displayPath), nil
}

func findModprobeExecsInSource(displayPath, src string) ([]modprobeExecHit, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, displayPath, src, 0)
	if err != nil {
		return nil, err
	}
	return findModprobeExecsInAST(fset, file, displayPath), nil
}

func findModprobeExecsInAST(fset *token.FileSet, file *ast.File, displayPath string) []modprobeExecHit {
	execAliases, sysAliases := collectExecImportAliases(file)
	if len(execAliases) == 0 && len(sysAliases) == 0 {
		return nil
	}

	stringBindings := collectStringBindings(file)
	var hits []modprobeExecHit

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		callName, matched := matchExecCall(call.Fun, execAliases, sysAliases)
		if !matched {
			return true
		}
		for _, arg := range call.Args {
			if exprReferencesModprobe(arg, stringBindings) {
				pos := fset.Position(call.Pos())
				hits = append(hits, modprobeExecHit{
					file: displayPath,
					line: pos.Line,
					call: callName,
				})
				break
			}
		}
		return true
	})

	return hits
}

func collectExecImportAliases(file *ast.File) (execAliases, sysAliases map[string]bool) {
	execAliases = make(map[string]bool)
	sysAliases = make(map[string]bool)

	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		var alias string
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		switch importPath {
		case "os/exec":
			if alias == "" {
				alias = "exec"
			}
			execAliases[alias] = true
		case "syscall":
			if alias == "" {
				alias = "syscall"
			}
			sysAliases[alias] = true
		case "golang.org/x/sys/unix":
			if alias == "" {
				alias = "unix"
			}
			sysAliases[alias] = true
		}
	}
	return execAliases, sysAliases
}

func matchExecCall(fun ast.Expr, execAliases, sysAliases map[string]bool) (string, bool) {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	if execAliases[pkgIdent.Name] {
		switch sel.Sel.Name {
		case "Command", "CommandContext", "LookPath":
			return pkgIdent.Name + "." + sel.Sel.Name, true
		}
	}
	if sysAliases[pkgIdent.Name] {
		if sel.Sel.Name == "Exec" {
			return pkgIdent.Name + ".Exec", true
		}
	}
	return "", false
}

func collectStringBindings(file *ast.File) map[string]string {
	bindings := make(map[string]string)
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if i >= len(node.Values) {
					continue
				}
				if s, ok := literalString(node.Values[i]); ok {
					bindings[name.Name] = s
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				if i >= len(node.Rhs) {
					continue
				}
				ident, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				if s, ok := literalString(node.Rhs[i]); ok {
					bindings[ident.Name] = s
				}
			}
		}
		return true
	})
	return bindings
}

func literalString(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok {
		return "", false
	}
	if lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func exprReferencesModprobe(expr ast.Expr, bindings map[string]string) bool {
	if expr == nil {
		return false
	}
	switch node := expr.(type) {
	case *ast.BasicLit:
		if s, ok := literalString(node); ok {
			return strings.Contains(strings.ToLower(s), modprobeToken)
		}
	case *ast.Ident:
		if strings.Contains(strings.ToLower(node.Name), modprobeToken) {
			return true
		}
		if bound, ok := bindings[node.Name]; ok {
			return strings.Contains(strings.ToLower(bound), modprobeToken)
		}
	case *ast.BinaryExpr:
		if exprReferencesModprobe(node.X, bindings) {
			return true
		}
		return exprReferencesModprobe(node.Y, bindings)
	case *ast.SelectorExpr:
		if strings.Contains(strings.ToLower(node.Sel.Name), modprobeToken) {
			return true
		}
		return exprReferencesModprobe(node.X, bindings)
	case *ast.CallExpr:
		for _, arg := range node.Args {
			if exprReferencesModprobe(arg, bindings) {
				return true
			}
		}
	case *ast.CompositeLit:
		for _, elt := range node.Elts {
			if exprReferencesModprobe(elt, bindings) {
				return true
			}
		}
	case *ast.ParenExpr:
		return exprReferencesModprobe(node.X, bindings)
	case *ast.UnaryExpr:
		return exprReferencesModprobe(node.X, bindings)
	case *ast.SliceExpr:
		return exprReferencesModprobe(node.X, bindings)
	}
	return false
}
