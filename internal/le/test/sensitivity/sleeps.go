// Design: docs/architecture/testing/test-health.md -- does this test guess at timing
//
// sleeps.go finds a time.Sleep in a Go test that says nothing about what it
// waits for. A test that sleeps and then expects an effect is red on a loaded
// machine, and one that sleeps and then expects no effect is green when the
// machine is too slow to show it. The reader can tell neither from a sleep that
// IS the behavior under test.
//
// Three sleeps need no reason. One inside a synctest bubble moves a fake clock.
// One inside a loop that waits for a condition is only the interval of the wait.
// One with a marker comment has already given its reason, in the form the .ci
// tests use: `// sleep(<kind>): <reason>`.

package testsensitivity

import (
	"go/ast"
	"go/token"
	"regexp"
)

// sleepMarker is the comment that gives a sleep its reason. The reason is part
// of the form: a kind alone names no mechanism that a reader can check.
var sleepMarker = regexp.MustCompile(`\bsleep\([a-z-]+\):[ \t]+\S`)

// unexplainedSleep is one sleep with no reason: the function that holds it, and
// its line.
type unexplainedSleep struct {
	function string
	line     int
}

// unexplainedSleeps answers every time.Sleep of file that gives no reason, in
// source order. A helper or a stub counts like a test does, because its delay is
// just as unexplained.
func unexplainedSleeps(fset *token.FileSet, file *ast.File) []unexplainedSleep {
	imports := fileImports(file)
	explained := markedLines(fset, file)

	var found []unexplainedSleep
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Body == nil {
			continue
		}
		var path []ast.Node
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if node == nil {
				path = path[:len(path)-1]
				return true
			}
			path = append(path, node)
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			if !callsPackage(call, imports, "time", "Sleep") {
				return true
			}
			line := fset.Position(call.Pos()).Line
			if explained[line] {
				return true
			}
			if inBubble(path, imports) {
				return true
			}
			if inWait(path) {
				return true
			}
			found = append(found, unexplainedSleep{function: fn.Name.Name, line: line})
			return true
		})
	}
	return found
}

// markedLines names the lines a sleep marker covers: the lines of its comment
// group, and the line below the group.
func markedLines(fset *token.FileSet, file *ast.File) map[int]bool {
	lines := map[int]bool{}
	for _, group := range file.Comments {
		marked := false
		for _, comment := range group.List {
			marked = marked || sleepMarker.MatchString(comment.Text)
		}
		if !marked {
			continue
		}
		for line := fset.Position(group.Pos()).Line; line <= fset.Position(group.End()).Line+1; line++ {
			lines[line] = true
		}
	}
	return lines
}

// callsPackage reports whether call is <package>.<function>, where the file may
// import the package under any name.
func callsPackage(call *ast.CallExpr, imports map[string]string, pkg, function string) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if selector.Sel.Name != function {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && imports[receiver.Name] == pkg
}

// inBubble reports whether the last node of path runs inside a function literal
// given to synctest.Test, where time.Sleep moves the bubble's own clock.
func inBubble(path []ast.Node, imports map[string]string) bool {
	for _, node := range path[:len(path)-1] {
		call, ok := node.(*ast.CallExpr)
		if ok && callsPackage(call, imports, "testing/synctest", "Test") {
			return true
		}
	}
	return false
}

// inWait reports whether the innermost loop around the last node of path waits
// for a condition. The search ends at a function literal: a loop outside it
// does not decide when the literal runs.
func inWait(path []ast.Node) bool {
	for index := len(path) - 2; index >= 0; index-- {
		switch node := path[index].(type) {
		case *ast.FuncLit:
			return false
		case *ast.RangeStmt:
			return leavesEarly(node.Body)
		case *ast.ForStmt:
			// `for !ready() { ... }` waits. `for i := 0; i < 3; i++ { ... }`
			// counts, so it waits only when its body can leave.
			if node.Cond != nil && node.Post == nil {
				return true
			}
			return leavesEarly(node.Body)
		}
	}
	return false
}

// leavesEarly reports whether a loop body can end its own loop. A break that
// ends a statement nested in the body does not, and a function literal's return
// leaves only the literal.
func leavesEarly(body *ast.BlockStmt) bool {
	leaves := false
	var walk func(root ast.Node, nested bool)
	walk = func(root ast.Node, nested bool) {
		ast.Inspect(root, func(node ast.Node) bool {
			if node == root {
				return true
			}
			switch statement := node.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				leaves = true
			case *ast.BranchStmt:
				if statement.Tok != token.BREAK && statement.Tok != token.GOTO {
					return true
				}
				if !nested || statement.Label != nil {
					leaves = true
				}
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				walk(statement, true)
				return false
			}
			return true
		})
	}
	walk(body, false)
	return leaves
}
