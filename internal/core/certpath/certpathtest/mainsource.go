// Design: docs/architecture/pki/pki-store.md -- the connections that apply the path rules
// Related: ../connection.go -- EnforceDefaultTransport, which a program calls first in main

package certpathtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// RequireMainEnforces proves that main in the Go file at path calls
// certpath.EnforceDefaultTransport as a statement of its own, before the first
// statement that calls start, the function that begins the program's work. A call
// inside a branch, or after start, leaves connections without the path rules.
func RequireMainEnforces(t testing.TB, path, start string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if function.Recv == nil && function.Name.Name == "main" {
			requireEnforcedFirst(t, function.Body, start)
			return
		}
	}
	t.Fatalf("%s declares no func main", path)
}

func requireEnforcedFirst(t testing.TB, body *ast.BlockStmt, start string) {
	t.Helper()
	enforced := false
	for _, statement := range body.List {
		enforced = enforced || enforcesDefaultTransport(statement)
		if !callsFunction(statement, start) {
			continue
		}
		if !enforced {
			t.Errorf("main calls %s before certpath.EnforceDefaultTransport", start)
		}
		return
	}
	t.Fatalf("main never calls %s, so this test no longer reads the start it guards", start)
}

// callsFunction reports whether statement calls a function named name anywhere,
// with or without a package in front.
func callsFunction(statement ast.Stmt, name string) bool {
	found := false
	ast.Inspect(statement, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			switch function := call.Fun.(type) {
			case *ast.Ident:
				found = found || function.Name == name
			case *ast.SelectorExpr:
				found = found || function.Sel.Name == name
			}
		}
		return !found
	})
	return found
}

// enforcesDefaultTransport reports whether statement is exactly the call
// certpath.EnforceDefaultTransport().
func enforcesDefaultTransport(statement ast.Stmt) bool {
	if expression, ok := statement.(*ast.ExprStmt); ok {
		if call, ok := expression.X.(*ast.CallExpr); ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
				if qualifier, ok := selector.X.(*ast.Ident); ok {
					return qualifier.Name == "certpath" && selector.Sel.Name == "EnforceDefaultTransport"
				}
			}
		}
	}
	return false
}
