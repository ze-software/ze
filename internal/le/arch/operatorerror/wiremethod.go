// Design: docs/architecture/core-design.md -- registration; the operator boundary set is derived from it
//
// Overview: operatorerror.go -- the boundary set and the return-site statuses
// Related: resolve.go -- the package index and the handler each registration names
//
// wiremethod.go answers which wire methods one registration literal stands
// for. Most literals spell theirs. Two shapes register several RPCs with one
// literal, and the wire method is then one step away from it:
//
//	for _, c := range list { RPCRegistration{WireMethod: c.method} }   one per element of list
//	func proxy(wire string) RPCRegistration { ...WireMethod: wire }    one per call of proxy
//
// Each is followed that one step and no further. A wire method the syntax
// cannot read is left out rather than guessed, so the comparison with the
// runtime registry (registry_link_test.go) reports the RPC as missed.

package archoperatorerror

import (
	"go/ast"
	"go/token"
)

// listLiteral is a composite literal holding the elements of a list, with the
// file it is written in.
type listLiteral struct {
	file    *sourceFile
	literal *ast.CompositeLit
}

// wireMethods answers the wire methods a registration's WireMethod expression
// stands for, and none when the syntax cannot read any.
func (file *sourceFile) wireMethods(expr ast.Expr) []string {
	var methods []string
	switch node := ast.Unparen(expr).(type) {
	case *ast.Ident:
		function := file.enclosingFunc(node.Pos())
		if position := paramPosition(function, node.Name); position >= 0 {
			return file.argumentValues(function, position)
		}
	case *ast.SelectorExpr:
		if base, isIdent := node.X.(*ast.Ident); isIdent {
			function := file.enclosingFunc(base.Pos())
			if loop := loopBinding(function, base); loop != nil {
				for _, list := range file.listLiterals(function, loop.X) {
					methods = append(methods, list.fieldValues(node.Sel.Name)...)
				}
				return methods
			}
		}
	}
	if method := file.stringValue(expr); method != "" {
		methods = append(methods, method)
	}
	return methods
}

// enclosingFunc answers the function declaration of the file that holds at,
// or nil for a position at package level.
func (file *sourceFile) enclosingFunc(at token.Pos) *ast.FuncDecl {
	var enclosing *ast.FuncDecl
	for _, decl := range file.ast.Decls {
		function, isFunc := decl.(*ast.FuncDecl)
		if !isFunc {
			continue
		}
		if holds(function, at) {
			enclosing = function
		}
	}
	return enclosing
}

// holds reports whether node's source range holds at.
func holds(node ast.Node, at token.Pos) bool {
	if at < node.Pos() {
		return false
	}
	return at < node.End()
}

// paramPosition answers the position of function's parameter called name, or
// -1 when function is nil, declares none, or its body binds the name again:
// the value at a use is then not the caller's argument.
func paramPosition(function *ast.FuncDecl, name string) int {
	if function == nil {
		return -1
	}
	position := fieldPosition(function.Type.Params, name)
	if position < 0 {
		return -1
	}
	if bindings(function.Body, name) > 0 {
		return -1
	}
	return position
}

// fieldPosition answers the position of the field or parameter called name in
// fields, counting each name of a group and an unnamed field as one, or -1.
func fieldPosition(fields *ast.FieldList, name string) int {
	position := 0
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			position++
			continue
		}
		for _, declared := range field.Names {
			if declared.Name == name {
				return position
			}
			position++
		}
	}
	return -1
}

// argumentValues answers the string each call of function in its own package
// passes at position. A call in another package is not read.
func (file *sourceFile) argumentValues(function *ast.FuncDecl, position int) []string {
	var values []string
	for _, caller := range file.index.dirs[file.dir].files {
		ast.Inspect(caller.ast, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			if len(call.Args) <= position {
				return true
			}
			for _, ref := range caller.index.functions(caller, call.Fun) {
				if ref.decl != function {
					continue
				}
				if value := caller.stringValue(call.Args[position]); value != "" {
					values = append(values, value)
				}
			}
			return true
		})
	}
	return values
}

// loopBinding answers the innermost range loop of function whose value
// variable use names, or nil when there is none or the loop's body binds the
// name again or writes to it: the value at a use is then not the element.
func loopBinding(function *ast.FuncDecl, use *ast.Ident) *ast.RangeStmt {
	if function == nil {
		return nil
	}
	var loop *ast.RangeStmt
	ast.Inspect(function, func(node ast.Node) bool {
		statement, isRange := node.(*ast.RangeStmt)
		if !isRange {
			return true
		}
		if !holds(statement.Body, use.Pos()) {
			return true
		}
		if rootedIn(statement.Value, use.Name) {
			loop = statement
		}
		return true
	})
	if loop != nil {
		if bindings(loop.Body, use.Name) > 0 {
			loop = nil
		}
	}
	return loop
}

// listLiterals answers the composite literals the ranged expression list
// names inside function: the literal itself, the one a call returns, or the
// one a variable holds. The variable is followed once, to a literal or a call.
func (file *sourceFile) listLiterals(function *ast.FuncDecl, list ast.Expr) []listLiteral {
	if name, isIdent := ast.Unparen(list).(*ast.Ident); isIdent {
		held, known := file.heldValue(function, name.Name)
		// refuse-by-default: guards wireMethods -- a list the syntax cannot find names no wire method, so the registry comparison reports its RPCs as missed.
		if !known {
			return nil
		}
		file, list = held.file, held.expr
	}
	var literals []listLiteral
	switch node := ast.Unparen(list).(type) {
	case *ast.CompositeLit:
		literals = append(literals, listLiteral{file: file, literal: node})
	case *ast.CallExpr:
		for _, ref := range file.index.functions(file, node.Fun) {
			for _, result := range topLevelResults(ref.decl.Body) {
				if literal, isLiteral := result.(*ast.CompositeLit); isLiteral {
					literals = append(literals, listLiteral{file: ref.file, literal: literal})
				}
			}
		}
	}
	return literals
}

// heldValue answers the value the variable called name holds inside function:
// the one `name := value` of its body when nothing else there writes to it,
// or the package-level variable when the function declares no such name.
func (file *sourceFile) heldValue(function *ast.FuncDecl, name string) (valueRef, bool) {
	if fieldPosition(function.Type.Params, name) >= 0 {
		return valueRef{}, false
	}
	writes := bindings(function.Body, name)
	if writes == 0 {
		value, known := file.index.dirs[file.dir].values[name]
		return value, known
	}
	if writes > 1 {
		return valueRef{}, false
	}
	var defined ast.Expr
	ast.Inspect(function.Body, func(node ast.Node) bool {
		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign {
			return true
		}
		if assign.Tok != token.DEFINE {
			return true
		}
		if len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for position, target := range assign.Lhs {
			if rootedIn(target, name) {
				defined = assign.Rhs[position]
			}
		}
		return true
	})
	return valueRef{file: file, expr: defined}, defined != nil
}

// bindings counts the places under body that bind name or write to it or to a
// part of it: an assignment, a declaration, a range clause, and a parameter
// or field of a nested function or struct type.
func bindings(body *ast.BlockStmt, name string) int {
	count := 0
	bound := func(exprs ...ast.Expr) {
		for _, expr := range exprs {
			if rootedIn(expr, name) {
				count++
			}
		}
	}
	named := func(names []*ast.Ident) {
		for _, ident := range names {
			bound(ident)
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.AssignStmt:
			bound(statement.Lhs...)
		case *ast.RangeStmt:
			bound(statement.Key, statement.Value)
		case *ast.ValueSpec:
			named(statement.Names)
		case *ast.Field:
			named(statement.Names)
		}
		return true
	})
	return count
}

// rootedIn reports whether expr is the variable called name or a part of it
// (a field, an element, what it points at). The walk descends one operand per
// step, so it is bounded by the expression's own depth.
func rootedIn(expr ast.Expr, name string) bool {
	for {
		switch node := expr.(type) {
		case *ast.Ident:
			return node.Name == name
		case *ast.SelectorExpr:
			expr = node.X
		case *ast.IndexExpr:
			expr = node.X
		case *ast.StarExpr:
			expr = node.X
		case *ast.ParenExpr:
			expr = node.X
		default:
			return false
		}
	}
}

// fieldValues answers the string each element of the list gives the field
// called name, keyed or by position. An element whose field the syntax cannot
// read answers none.
func (list listLiteral) fieldValues(name string) []string {
	array, isArray := list.literal.Type.(*ast.ArrayType)
	// refuse-by-default: guards wireMethods -- a literal that is no list (a map, a struct) names no wire method, so the registry comparison reports its RPCs as missed.
	if !isArray {
		return nil
	}
	position := list.file.structFieldPosition(array.Elt, name)
	var values []string
	for _, element := range list.literal.Elts {
		if unary, isUnary := element.(*ast.UnaryExpr); isUnary {
			element = unary.X
		}
		inner, isLiteral := element.(*ast.CompositeLit)
		if !isLiteral {
			continue
		}
		if value := list.file.stringValue(elementField(inner, name, position)); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// structFieldPosition answers the position of the field called name in the
// struct typ names, or -1 when the file's package declares no such struct or
// field. An imported struct is not read: go vet refuses an unkeyed literal of
// one, and a keyed literal needs no position.
func (file *sourceFile) structFieldPosition(typ ast.Expr, name string) int {
	if star, isStar := typ.(*ast.StarExpr); isStar {
		typ = star.X
	}
	ident, isIdent := typ.(*ast.Ident)
	if !isIdent {
		return -1
	}
	structure, known := file.index.dirs[file.dir].structs[ident.Name]
	if !known {
		return -1
	}
	return fieldPosition(structure.Fields, name)
}

// elementField answers the expression a struct literal gives the field called
// name, or the one at position when its elements are unkeyed, and nil when it
// gives none.
func elementField(literal *ast.CompositeLit, name string, position int) ast.Expr {
	var value ast.Expr
	for at, element := range literal.Elts {
		pair, isPair := element.(*ast.KeyValueExpr)
		if !isPair {
			if at == position {
				value = element
			}
			continue
		}
		if key, isKey := pair.Key.(*ast.Ident); isKey && key.Name == name {
			value = pair.Value
		}
	}
	return value
}
