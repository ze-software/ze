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
// tests use: `// sleep(<kind>): <reason>`. The kinds are declared here, for the
// Go tests and for the .ci tests.

package testsensitivity

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

// CISleepKinds answers the kinds that explain a sleep of a .ci test. What the
// reason of each one states is in docs/architecture/testing/ci-format.md, "Sleeps
// and their justification markers".
func CISleepKinds() []string {
	return []string{"poll-interval", "timer", "timeout-under-test", "needs-linux", "no-signal"}
}

// GoSleepKinds answers the kinds that explain a sleep of a Go test: those of a
// .ci test, a sleep that moves a virtual clock in a helper, where the walk sees
// no bubble, and the delay of a stub or a child that is slow on purpose.
func GoSleepKinds() []string {
	return append(CISleepKinds(), "test-clock", "load-model")
}

// sleepMarker is the comment that gives a sleep its reason. The kind is one of
// GoSleepKinds, so a word such as `settle` does not pass for a reason. The reason
// is part of the form: a kind alone names no mechanism that a reader can check.
var sleepMarker = regexp.MustCompile(`\bsleep\((?:` + strings.Join(GoSleepKinds(), "|") + `)\):[ \t]+\S`)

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
			if inWait(path, imports) {
				return true
			}
			found = append(found, unexplainedSleep{function: fn.Name.Name, line: line})
			return true
		})
	}
	return found
}

// markedLines names the lines a sleep marker covers. A comment on lines of its
// own covers the line below it. A comment beside code covers that line alone, so
// it does not explain the sleep on the next line.
func markedLines(fset *token.FileSet, file *ast.File) map[int]bool {
	lines := map[int]bool{}
	var code map[int]bool // Built at the first marker, because most files have none.
	for _, group := range file.Comments {
		marked := false
		for _, comment := range group.List {
			marked = marked || sleepMarker.MatchString(comment.Text)
		}
		if !marked {
			continue
		}
		if code == nil {
			code = codeLines(fset, file)
		}
		first, last := fset.Position(group.Pos()).Line, fset.Position(group.End()).Line
		if !code[first] {
			last++
		}
		for line := first; line <= last; line++ {
			lines[line] = true
		}
	}
	return lines
}

// codeLines names the lines on which a syntax node of file begins or ends.
// Comments are not code.
func codeLines(fset *token.FileSet, file *ast.File) map[int]bool {
	lines := map[int]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if _, isComment := node.(*ast.CommentGroup); isComment {
			return false
		}
		lines[fset.Position(node.Pos()).Line] = true
		lines[fset.Position(node.End()).Line] = true
		return true
	})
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
func inWait(path []ast.Node, imports map[string]string) bool {
	for index := len(path) - 2; index >= 0; index-- {
		switch node := path[index].(type) {
		case *ast.FuncLit:
			return false
		case *ast.RangeStmt:
			return leavesEarly(node.Body)
		case *ast.ForStmt:
			if endsOnCondition(node, imports) {
				return true
			}
			return leavesEarly(node.Body)
		}
	}
	return false
}

// endsOnCondition reports whether the header of loop waits for a condition.
// `for !ready() { ... }` does, also with the sleep as its post clause.
// `for i := 0; i < 3; i++ { ... }` counts, and `for time.Now().Before(end) { ... }`
// lets a fixed time pass. Those two wait only when their body can leave.
func endsOnCondition(loop *ast.ForStmt, imports map[string]string) bool {
	if loop.Cond == nil {
		return false
	}
	if loop.Post != nil && !isSleepStatement(loop.Post, imports) {
		return false
	}
	return !readsOnlyClock(loop.Cond, imports)
}

// isSleepStatement reports whether statement is a time.Sleep call and nothing
// else.
func isSleepStatement(statement ast.Stmt, imports map[string]string) bool {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expression.X.(*ast.CallExpr)
	return ok && callsPackage(call, imports, "time", "Sleep")
}

// clockMethods are the methods of a time.Time that compare it or move it. In a
// condition that reads the clock, they read nothing else.
var clockMethods = map[string]bool{
	"Add": true, "After": true, "Before": true, "Compare": true, "Equal": true, "Sub": true,
}

// readsOnlyClock reports whether condition asks about the time and nothing else.
// Each side of `&&` and `||` is judged alone, so `!done && time.Now().Before(end)`
// asks about done too. The depth of the expression bounds the recursion.
func readsOnlyClock(condition ast.Expr, imports map[string]string) bool {
	switch expr := condition.(type) {
	case *ast.ParenExpr:
		return readsOnlyClock(expr.X, imports)
	case *ast.UnaryExpr:
		return readsOnlyClock(expr.X, imports)
	case *ast.BinaryExpr:
		if isLogical(expr.Op) {
			return readsOnlyClock(expr.X, imports) && readsOnlyClock(expr.Y, imports)
		}
	}

	clock, other := false, false
	ast.Inspect(condition, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			other = true
			return false
		}
		if receiver, isName := selector.X.(*ast.Ident); isName && imports[receiver.Name] == "time" {
			switch selector.Sel.Name {
			case "Now", "Since", "Until":
				clock = true
			}
			return true
		}
		if !clockMethods[selector.Sel.Name] {
			other = true
		}
		return true
	})
	return clock && !other
}

// isLogical reports whether operator joins two conditions.
func isLogical(operator token.Token) bool { return operator == token.LAND || operator == token.LOR }

// leavesEarly reports whether a loop body can end its own loop. A break that
// ends a statement nested in the body does not, and a function literal's return
// leaves only the literal. A t.Fatal does not count: it is how a window that
// shows that nothing happens fails, not how a wait ends.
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
