// Design: docs/architecture/testing/test-health.md -- can this test go red at all
//
// assertions.go answers one question about one Test function: is there a
// reachable call that can FAIL it? A Test with no such call executes code,
// moves coverage, and passes unconditionally -- deleting the body of the
// function under test would not turn it red.

package testsensitivity

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// escapeComment authorizes a genuinely assertion-free test (a "does not panic"
// smoke test, a generator that only needs to complete). It must carry a reason.
const escapeComment = "test-asserts-nothing:"

// failureSelectors are the method names that can fail a test, on testing.TB,
// *testing.T, *testing.B, *testing.F, or an assertion helper's receiver. Skip
// and SkipNow are deliberately absent: skipping is not failing.
var failureSelectors = map[string]bool{
	"Error": true, "Errorf": true,
	"Fatal": true, "Fatalf": true,
	"Fail": true, "FailNow": true,
}

// isTestFunc reports whether fn is an assertion site this detector can judge.
//
// Only Test functions qualify. Three neighbors are deliberately excluded
// because "has no assertion" is not a defect for them:
//
//   - TestMain is a harness, not a test.
//   - Benchmark* measures; an assertion inside the timed loop is the
//     antipattern.
//   - Fuzz* delegates its oracle to the fuzzing engine, which fails the run on
//     a panic or a crasher. A fuzz body with no explicit assertion is still
//     doing its job.
func isTestFunc(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || fn.Body == nil {
		return false
	}
	name := fn.Name.Name
	if name == "TestMain" || !strings.HasPrefix(name, "Test") {
		return false
	}
	// go test only treats TestX as an entry point when X does not begin with a
	// lowercase letter.
	rest := strings.TrimPrefix(name, "Test")
	return rest == "" || rest[0] < 'a' || rest[0] > 'z'
}

// hasEscape reports whether the test carries the opt-out annotation, in its doc
// comment OR anywhere inside its body.
//
// The body case needs the file's comment list and the function's position
// range: comments are not AST nodes hanging off a FuncDecl, they live in
// File.Comments, so an ast.Inspect over the declaration can only ever re-find
// the doc comment. The earlier version did exactly that, which meant the
// natural placement (a comment on the first line of the body) was silently
// ignored while the gate's own failure message told the developer to "annotate
// the test".
func hasEscape(fn *ast.FuncDecl, file *ast.File) bool {
	if fn.Doc != nil {
		for _, comment := range fn.Doc.List {
			if strings.Contains(comment.Text, escapeComment) {
				return true
			}
		}
	}
	if file == nil {
		return false
	}
	for _, group := range file.Comments {
		if group.Pos() < fn.Pos() || group.End() > fn.End() {
			continue
		}
		for _, comment := range group.List {
			if strings.Contains(comment.Text, escapeComment) {
				return true
			}
		}
	}
	return false
}

// pkgKey identifies a Go package within a directory. A directory legally holds
// both `foo` and `foo_test`, and each may declare a helper of the same name.
type pkgKey string

// pkgHelper is one function packageFuncs indexed, with the assertion-library
// aliases and the imports of the file that declares it. A test file that
// imports only "testing" may call a helper in a sibling file that asserts
// through testify's require, and the caller's file names no `require`: judging
// the helper's body against the caller's aliases reported that test as
// asserting nothing (eleven yang tests on 2026-10-12).
type pkgHelper struct {
	decl    *ast.FuncDecl
	aliases map[string]bool
	imports map[string]string
}

// packageFuncs indexes top-level functions and methods PER PACKAGE, so a helper
// named `check` in `foo_test` never shadows a different `check` in `foo`.
//
// Flattening every file into one map made the result depend on Go's randomized
// map iteration order: with a same-named helper in both packages, whichever won
// the write decided whether canFail followed an asserting helper or an inert
// one, and the reported count flapped between runs on an unchanged tree. A
// ratchet whose count is nondeterministic fires spuriously and cannot be
// diagnosed.
//
// Methods are indexed by name too (without their receiver type, which is a
// deliberate over-approximation): a table-driven test whose case struct carries
// `func (c tcase) check(t *testing.T)` asserts for real, and treating that as a
// failure path is the safe direction for a ratchet.
//
// Each helper carries the assertion aliases and imports of the file that
// declares it, because its body is judged in that file's scope (pkgHelper).
func packageFuncs(parsed map[string]*ast.File, order []string) map[pkgKey]map[string]pkgHelper {
	out := map[pkgKey]map[string]pkgHelper{}
	for _, name := range order {
		file := parsed[name]
		if file == nil {
			continue
		}
		key := pkgKey(file.Name.Name)
		if out[key] == nil {
			out[key] = map[string]pkgHelper{}
		}
		aliases, imports := assertAliases(file), fileImports(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, seen := out[key][fn.Name.Name]; !seen {
				out[key][fn.Name.Name] = pkgHelper{decl: fn, aliases: aliases, imports: imports}
			}
		}
	}
	return out
}

// testingIdents collects identifiers bound to testing.TB or *testing.T/B/F,
// including the parameters of subtest closures
// (`t.Run("x", func(t *testing.T) {...})`), since those routinely rebind the
// name. ast.Inspect descends into FuncLit, so one pass covers them all.
//
// imports maps the file's local package names to their import paths, so a test
// file that aliases the standard library (`gotesting "testing"`, required inside
// a package named `testing`) still resolves its testing receivers.
func testingIdents(node ast.Node, imports map[string]string) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(node, func(node ast.Node) bool {
		fnType, ok := node.(*ast.FuncType)
		if !ok || fnType.Params == nil {
			return true
		}
		for _, field := range fnType.Params.List {
			typ := field.Type
			star, isStar := typ.(*ast.StarExpr)
			if isStar {
				typ = star.X
			}
			selector, isSelector := typ.(*ast.SelectorExpr)
			if !isSelector {
				continue
			}
			pkg, isIdent := selector.X.(*ast.Ident)
			if !isIdent {
				continue
			}
			if !isTestingImport(pkg.Name, imports) {
				continue
			}
			switch selector.Sel.Name {
			case "T", "B", "F":
				if !isStar {
					continue
				}
			case "TB":
				if isStar {
					continue
				}
			default:
				continue
			}
			for _, name := range field.Names {
				out[name.Name] = true
			}
		}
		return true
	})
	return out
}

// isTestingImport reports whether name refers to the standard library "testing"
// package in the file whose imports are given.
func isTestingImport(name string, imports map[string]string) bool {
	if imports == nil {
		return name == "testing"
	}
	return imports[name] == "testing"
}

// union merges two identifier sets without mutating either.
func union(left, right map[string]bool) map[string]bool {
	out := make(map[string]bool, len(left)+len(right))
	for key := range left {
		out[key] = true
	}
	for key := range right {
		out[key] = true
	}
	return out
}

// assertAliases maps a file's import aliases to true when the imported package
// is an assertion library. Without this, `import req ".../require"` renders
// every req.NoError invisible and the test is wrongly reported as asserting
// nothing.
func assertAliases(file *ast.File) map[string]bool {
	// Deliberately NOT seeded with the common names. Seeding meant a local
	// variable called `assert`, `is` or `must` was treated as an assertion
	// package, so `assert := fake{}; assert.Equal(1, 2)` credited a test that
	// asserts nothing. An alias is registered only when an assertion library is
	// actually imported under it.
	out := map[string]bool{}
	for _, imported := range file.Imports {
		path := strings.Trim(imported.Path.Value, `"`)
		if !isAssertionImport(path) {
			continue
		}
		if imported.Name != nil {
			out[imported.Name.Name] = true
			continue
		}
		if _, name, found := strings.CutLast(path, "/"); found {
			out[name] = true
			continue
		}
		out[path] = true
	}
	return out
}

// isAssertionImport recognizes assertion libraries by their FINAL path element,
// never by substring.
//
// `strings.Contains(path, "/is")` matched
// `github.com/ze-software/ze/internal/plugins/isis/...`, so in every ISIS test
// file the packages `types`, `packet`, `lsdb`, `spf`, `circuit`, ... were all
// registered as assertion aliases and any call on them credited the test. 143
// live tests took that path and two genuinely inert ones hid behind it.
func isAssertionImport(path string) bool {
	if strings.Contains(path, "testify") || strings.Contains(path, "gocheck") ||
		strings.Contains(path, "quicktest") {
		return true
	}
	last := path
	if _, name, found := strings.CutLast(path, "/"); found {
		last = name
	}
	switch last {
	case "assert", "require", "is", "should", "must", "qt":
		return true
	}
	return false
}

// fileImports maps a file's local package names to the import paths behind
// them, so a call written `markupcheck.AssertNoMarkup(t, ...)` can be resolved
// to the package that declares it. An aliased import is keyed by its alias; a
// dot or blank import is skipped, since neither produces a qualified call.
func fileImports(file *ast.File) map[string]string {
	out := map[string]string{}
	for _, imported := range file.Imports {
		path := strings.Trim(imported.Path.Value, `"`)
		name := path
		if _, last, found := strings.CutLast(path, "/"); found {
			name = last
		}
		if imported.Name != nil {
			if imported.Name.Name == "_" || imported.Name.Name == "." {
				continue
			}
			name = imported.Name.Name
		}
		out[name] = path
	}
	return out
}

// pkgIndex resolves a first-party import path to the functions its non-test
// files declare. Without it, a test whose only assertion is a call into a
// shared assert helper (`markupcheck.AssertNoMarkup(t, ...)`,
// `golden.AssertPortFidelity(t, ...)`) reads as asserting nothing: the helper
// index canFail consults is built per DIRECTORY, so nothing outside the test's
// own directory is ever followed. Nine live tests took that path.
//
// Parsing is lazy and cached, so only a package a test actually calls is read.
type pkgIndex struct {
	root   string
	module string
	cache  map[string]map[string]pkgHelper
}

// newPkgIndex reads the module path from root's go.mod. A tree with no go.mod
// yields an index that resolves nothing, which leaves the gate exactly as
// conservative as it was before cross-package following existed.
func newPkgIndex(root string) *pkgIndex {
	index := &pkgIndex{root: root, cache: map[string]map[string]pkgHelper{}}
	data, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // fixed in-repo path
	if err != nil {
		return index
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			index.module = strings.TrimSpace(rest)
			break
		}
	}
	return index
}

// funcs answers the top-level functions importPath declares, or nothing when
// the path is not first-party. Only non-test files are read: a `_test.go`
// helper is unreachable from another package.
//
// A directory that cannot be read or parsed yields an empty index rather than
// an error. That is the fail-closed direction here: nothing gets credited, so
// the caller stays on the assert-nothing list and the ratchet says so out loud.
func (p *pkgIndex) funcs(importPath string) map[string]pkgHelper {
	if cached, seen := p.cache[importPath]; seen {
		return cached
	}
	out := map[string]pkgHelper{}
	p.cache[importPath] = out

	if p.module == "" {
		return out
	}
	var rel string
	suffix := strings.TrimPrefix(importPath, p.module)
	switch {
	case importPath == p.module:
		rel = "."
	case strings.HasPrefix(suffix, "/"):
		rel = strings.TrimPrefix(suffix, "/")
	default:
		return out
	}

	dir := filepath.Join(p.root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	names := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)

	for _, name := range names {
		file, parseErr := parseGo(filepath.Join(dir, name))
		if parseErr != nil {
			continue
		}
		aliases, imports := assertAliases(file), fileImports(file)
		for _, decl := range file.Decls {
			fn, isFunc := decl.(*ast.FuncDecl)
			if !isFunc || fn.Body == nil || fn.Recv != nil {
				continue
			}
			if _, seen := out[fn.Name.Name]; !seen {
				out[fn.Name.Name] = pkgHelper{decl: fn, aliases: aliases, imports: imports}
			}
		}
	}
	return out
}

// scope is everything canFail needs to judge one function body: the helpers it
// may follow by name inside its own package, the assertion-library aliases its
// file imports, the packages its file imports (so a shared assert helper is
// followed across the package boundary), the identifiers bound to a testing
// value, and the lazily-parsed index those cross-package lookups read.
type scope struct {
	pkgFuncs map[string]pkgHelper
	aliases  map[string]bool
	imports  map[string]string
	testing  map[string]bool
	index    *pkgIndex
	// mayNotRun names the loops of a test's own body whose checks do not count,
	// because the loop can run zero times (looponly.go). Nil counts every check.
	// A helper is judged without it: the loops of a helper are the helper's own.
	mayNotRun func(*ast.RangeStmt) bool
	// closures names the variables of a test's own body that hold a function
	// literal. Only loopOnly sets it and reads it (looponly.go).
	closures map[string]bool
}

// inHelperFile is the scope a same-package helper's body is judged in: the
// aliases and imports of the helper's own file, plus the testing identifiers
// its parameters bind.
func (s scope) inHelperFile(helper pkgHelper) scope {
	s.aliases = helper.aliases
	s.imports = helper.imports
	s.testing = testingIdents(helper.decl, helper.imports)
	s.mayNotRun = nil
	return s
}

// withTesting answers a copy whose testing identifiers also hold extra, leaving
// the receiver untouched so a sibling branch of the walk is unaffected.
func (s scope) withTesting(extra map[string]bool) scope {
	s.testing = union(s.testing, extra)
	return s
}

// helperDepth credits a scenario helper that delegates to an assertion helper
// while keeping recursive and non-asserting helper walks bounded.
const helperDepth = 2

// canFail reports whether the body contains a reachable call that can fail the
// test. ast.Inspect descends into function literals, so subtests registered
// with t.Run and callbacks passed to t.Cleanup are covered without special
// cases. A subtest passed to t.Run by name is followed by
// namedSubtestCanFail.
//
// depth bounds helper following. sc.testing holds identifiers bound to
// testing.TB or *testing.T/B/F in scope. It is passed in rather than derived
// from body alone, because a test's own t parameter is declared in the
// FuncDecl's signature, not inside its block.
func canFail(body *ast.BlockStmt, sc scope, depth int) bool {
	if body == nil {
		return false
	}
	failed := false
	ast.Inspect(body, func(node ast.Node) bool {
		if failed {
			return false
		}
		// A compile-time interface assertion (`var _ Clock = (*V)(nil)`) is a
		// real assertion: breaking it stops the package building, which is a
		// louder failure than a t.Error. Treat it as a failure path.
		if spec, ok := node.(*ast.ValueSpec); ok && spec.Type != nil {
			for _, name := range spec.Names {
				if name.Name == "_" {
					failed = true
					return false
				}
			}
		}
		if loop, ok := node.(*ast.RangeStmt); ok && sc.mayNotRun != nil {
			return !sc.mayNotRun(loop)
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if callCanFail(call, sc, depth) {
			failed = true
			return false
		}
		return true
	})
	return failed
}

// callCanFail reports whether one call site can fail the test.
func callCanFail(call *ast.CallExpr, sc scope, depth int) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if selectorCanFail(fun, sc, depth) {
			return true
		}
		return namedSubtestCanFail(fun, call.Args, sc, depth)
	case *ast.Ident:
		if fun.Name == "panic" {
			return true
		}
		if depth > 0 {
			if helper, known := sc.pkgFuncs[fun.Name]; known &&
				canFail(helper.decl.Body, sc.inHelperFile(helper), depth-1) {
				return true
			}
		}
	}
	return false
}

// namedSubtestCanFail reports whether `t.Run(name, fn)` or
// `synctest.Test(t, fn)` runs a test function that can fail the test, where fn
// is a package function passed by name. A function literal needs no such step,
// because ast.Inspect descends into it; a name is only an identifier to the
// walk, so without this a Test that only dispatches named functions read as
// asserting nothing. The function is followed like a helper, one level of
// depth, which also bounds a subtest that registers itself.
func namedSubtestCanFail(fun *ast.SelectorExpr, args []ast.Expr, sc scope, depth int) bool {
	if depth == 0 {
		return false
	}
	receiver, isIdent := fun.X.(*ast.Ident)
	if !isIdent {
		return false
	}
	if !runsTestFunction(receiver.Name, fun.Sel.Name, sc) {
		return false
	}
	for _, arg := range args {
		name, isName := arg.(*ast.Ident)
		if !isName {
			continue
		}
		helper, known := sc.pkgFuncs[name.Name]
		if !known {
			continue
		}
		if canFail(helper.decl.Body, sc.inHelperFile(helper), depth-1) {
			return true
		}
	}
	return false
}

// runsTestFunction reports whether `receiver.method(...)` calls the test
// function it is given with a *testing.T: Run on a testing receiver, or Test of
// the standard library's testing/synctest, under whatever name the file
// imports it. Any other call that takes a function by name may never call it.
func runsTestFunction(receiver, method string, sc scope) bool {
	switch method {
	case "Run":
		return sc.testing[receiver]
	case "Test":
		return sc.imports[receiver] == "testing/synctest"
	}
	return false
}

// selectorCanFail reports whether a qualified call can fail the test.
//
// A failure method counts ONLY on a testing receiver or an assertion-library
// alias. Matching the method NAME alone credited any `fmt.Errorf(...)`,
// the standard logger's own Fatalf, or a business method called `Fail()` --
// so a test that
// constructs an error and asserts nothing was reported as asserting. 78 live
// tests took that path, 66 of them via `fmt.Errorf`, which is everyday Go
// inside a table-driven test.
func selectorCanFail(fun *ast.SelectorExpr, sc scope, depth int) bool {
	receiver, isIdent := fun.X.(*ast.Ident)
	onTestReceiver := isIdent && (sc.testing[receiver.Name] || sc.aliases[receiver.Name])
	if failureSelectors[fun.Sel.Name] && onTestReceiver {
		return true
	}
	// assert.Equal / require.NoError and friends: every exported call on an
	// assertion package can fail the test.
	if isIdent && sc.aliases[receiver.Name] && fun.Sel.Name != "Error" {
		return true
	}
	if depth == 0 {
		return false
	}

	// A method on a local value (`c.check(t)` on a table case) is a real
	// assertion site; follow it by name.
	if helper, known := sc.pkgFuncs[fun.Sel.Name]; known &&
		canFail(helper.decl.Body, sc.inHelperFile(helper), depth-1) {
		return true
	}
	if !isIdent {
		return false
	}

	// A call into another first-party package (`markupcheck.AssertNoMarkup(t,
	// ...)`) is followed the same way into the package the file imports under
	// that name, and from there through that package's own functions, within the
	// same depth. The helper is credited only when a body it reaches can fail, so
	// a fixture builder that merely takes a *testing.T still counts for nothing.
	path, imported := sc.imports[receiver.Name]
	if !imported {
		return false
	}
	declared := sc.index.funcs(path)
	helper, known := declared[fun.Sel.Name]
	if !known {
		return false
	}
	sc.pkgFuncs = declared
	return canFail(helper.decl.Body, sc.inHelperFile(helper), depth-1)
}
