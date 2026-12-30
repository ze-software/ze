// Design: docs/architecture/testing/test-health.md -- can this test check nothing and pass
// Related: assertions.go -- the walk that finds a check
//
// looponly.go finds a Test whose every check sits in a loop over what product
// code answered. When the product answers nothing, the loop runs zero times, no
// check runs, and the test passes: a test over `registry.All()` stays green
// over an empty registry.
//
// A loop over a table the test declares is not such a loop, and neither is one
// over the answer of a test helper: the author wrote that population.

package testsensitivity

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// testSupportTree holds the first-party packages that serve tests. What they
// answer is a fixture, so a loop over it is a loop over a declared table.
const testSupportTree = "/internal/test/"

// loopOnly reports whether every check of body sits in a loop over a product
// answer. The caller MUST have established that body can fail at all.
func loopOnly(body *ast.BlockStmt, sc scope) bool {
	sc.closures = closures(body)
	answers := productAnswers(body, sc)
	sc.mayNotRun = func(loop *ast.RangeStmt) bool {
		if name, ok := loop.X.(*ast.Ident); ok {
			return answers[name.Name]
		}
		return isProductCall(loop.X, sc)
	}
	return !canFail(body, sc, helperDepth)
}

// closures names the variables of body that hold a function literal. The test
// wrote that function, so its answer is the test's own table.
func closures(body *ast.BlockStmt) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.AssignStmt:
			for index, value := range statement.Rhs {
				if _, isLiteral := value.(*ast.FuncLit); !isLiteral {
					continue
				}
				if name, isName := statement.Lhs[index].(*ast.Ident); isName {
					names[name.Name] = true
				}
			}
		case *ast.ValueSpec:
			for index, value := range statement.Values {
				if _, isLiteral := value.(*ast.FuncLit); isLiteral {
					names[statement.Names[index].Name] = true
				}
			}
		}
		return true
	})
	return names
}

// productAnswers names the variables of body that hold a product answer and
// nothing else. A name assigned anything else as well is left out: the walk
// does not follow which assignment a loop reads.
func productAnswers(body *ast.BlockStmt, sc scope) map[string]bool {
	answers := map[string]bool{}
	other := map[string]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for index, left := range assign.Lhs {
			name, isName := left.(*ast.Ident)
			if !isName {
				continue
			}
			// Only the first result of a call is its answer. The others are the
			// error or the found flag beside it.
			if index == 0 && len(assign.Rhs) == 1 && isPlainAssign(assign.Tok) && isProductCall(assign.Rhs[0], sc) {
				answers[name.Name] = true
				continue
			}
			other[name.Name] = true
		}
		return true
	})
	for name := range other {
		delete(answers, name)
	}
	return answers
}

// isPlainAssign reports whether tok stores the right side as it is.
func isPlainAssign(tok token.Token) bool { return tok == token.DEFINE || tok == token.ASSIGN }

// isProductCall reports whether expr calls product code: a function that no
// test file of the package declares, and that is not a closure of the test, a
// builtin, a conversion to a predeclared type, the standard library, a
// third-party module or a test-support package.
//
// A method is judged by its name alone, because the walk has no types. A method
// that a test file declares under the same name counts as the test's own, which
// leaves the test out of the findings.
func isProductCall(expr ast.Expr, sc scope) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if types.Universe.Lookup(fun.Name) != nil {
			return false
		}
		if sc.closures[fun.Name] {
			return false
		}
		_, declaredByTest := sc.pkgFuncs[fun.Name]
		return !declaredByTest
	case *ast.SelectorExpr:
		if receiver, isName := fun.X.(*ast.Ident); isName {
			if sc.testing[receiver.Name] {
				return false
			}
			if path, imported := sc.imports[receiver.Name]; imported {
				return isProductPackage(path, sc.index.module)
			}
		}
		_, declaredByTest := sc.pkgFuncs[fun.Sel.Name]
		return !declaredByTest
	}
	return false
}

// isProductPackage reports whether an import path is first-party and outside
// the test-support tree.
func isProductPackage(path, module string) bool {
	if module == "" {
		return false
	}
	if !strings.HasPrefix(path, module+"/") {
		return false
	}
	return !strings.Contains(path+"/", testSupportTree)
}
