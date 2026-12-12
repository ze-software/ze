// Design: docs/architecture/cli/root-namespace-grammar.md -- the flag-register feeder
// Related: flags.go -- the scan that asks these questions of each registry call.
//
// resolve.go answers what a name in a registration stands for, from source.
//
// A flag registration is written in more shapes than a literal: a FlagSpec held
// by a package variable and reused by several registrations, a Name built by
// concatenating a constant onto "--", a command path built inside a loop over a
// table of tools. Each shape is read here, statically, so a flag the registry
// declares at runtime is a flag the F4 check sees declared. What this file
// cannot read is answered as unresolved and counted by the caller, never
// guessed: a dropped declaration reads to F4 as a flag nobody declared.

package cligrammar

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// resolveDepthMax bounds how many names one resolution follows: a constant
// built from constants, a variable naming a FlagSpec held by another. Go refuses
// such a cycle at compile time, so the bound only stops a source that does not
// compile from looping the scan.
const resolveDepthMax = 16

// scope answers what an expression in one source file names.
//
// NOT safe for concurrent use: the package resolver it holds parses its
// directory on the first lookup.
type scope struct {
	pkg *packageConstants
	// locals holds every composite literal the file assigns to a name, with
	// `:=`, `=` or `var`, so a registration given a variable is still read.
	// It is keyed by name alone, which is what a flag set or a FlagSpec slice
	// is in practice: built once in the function that registers it.
	locals map[string]ast.Expr
	// bindings holds what a range over a composite literal gives its value
	// variable on one iteration: the element under the variable's name, and
	// each field of a struct element under `<variable>.<field>`.
	bindings map[string]ast.Expr
}

// fileScope answers the scope of one parsed file, with every composite literal
// it assigns to a name.
func fileScope(file *ast.File, pkg *packageConstants) scope {
	locals := map[string]ast.Expr{}
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Lhs) != len(typed.Rhs) {
				return true
			}
			for index, lhs := range typed.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				if _, composite := typed.Rhs[index].(*ast.CompositeLit); composite {
					locals[name.Name] = typed.Rhs[index]
				}
			}
		case *ast.ValueSpec:
			if len(typed.Names) != len(typed.Values) {
				return true
			}
			for index, name := range typed.Names {
				if _, composite := typed.Values[index].(*ast.CompositeLit); composite {
					locals[name.Name] = typed.Values[index]
				}
			}
		}
		return true
	})
	return scope{pkg: pkg, locals: locals}
}

// str answers the string an expression holds: a literal, a constant (of the
// enclosing block or of the package, in any of its files), a concatenation of
// those, or the field of a range element. A variable or a parameter is
// unresolved rather than read through, because its value is decided at
// runtime, and an outer constant with the same name is never borrowed for it.
func (s scope) str(expr ast.Expr, depth int) (string, bool) {
	if depth > resolveDepthMax {
		return "", false
	}
	switch typed := expr.(type) {
	case *ast.BasicLit:
		return literalString(typed)
	case *ast.ParenExpr:
		return s.str(typed.X, depth+1)
	case *ast.BinaryExpr:
		return s.concatenation(typed, depth)
	case *ast.SelectorExpr:
		bound, ok := s.field(typed)
		if !ok {
			return "", false
		}
		return s.str(bound, depth+1)
	case *ast.Ident:
		return s.identString(typed, depth)
	}
	return "", false
}

// concatenation answers `left + right` when both sides resolve to a string.
func (s scope) concatenation(expr *ast.BinaryExpr, depth int) (string, bool) {
	if expr.Op != token.ADD {
		return "", false
	}
	left, ok := s.str(expr.X, depth+1)
	if !ok {
		return "", false
	}
	right, ok := s.str(expr.Y, depth+1)
	if !ok {
		return "", false
	}
	return left + right, true
}

// identString answers the string a name holds. A loop binding comes first,
// then the declaration the parser resolved the name to in its own file, then
// the package's constants, which is where a name declared in a sibling file is.
func (s scope) identString(ident *ast.Ident, depth int) (string, bool) {
	if bound, ok := s.bindings[ident.Name]; ok {
		return s.str(bound, depth+1)
	}
	if ident.Obj == nil {
		return s.pkg.constant(ident.Name, depth+1)
	}
	if ident.Obj.Kind != ast.Con {
		return "", false
	}
	spec, ok := ident.Obj.Decl.(*ast.ValueSpec)
	if !ok {
		return "", false
	}
	if len(spec.Names) != len(spec.Values) {
		return "", false
	}
	for index, name := range spec.Names {
		if name.Name == ident.Name {
			return s.str(spec.Values[index], depth+1)
		}
	}
	return "", false
}

// field answers what `<variable>.<field>` is bound to inside a range over a
// table of struct literals.
func (s scope) field(selector *ast.SelectorExpr) (ast.Expr, bool) {
	variable, ok := selector.X.(*ast.Ident)
	if !ok {
		return nil, false
	}
	bound, ok := s.bindings[variable.Name+"."+selector.Sel.Name]
	return bound, ok
}

// composite answers the composite literal an expression stands for: the
// literal itself, or the one a loop binding, a file assignment or a package
// variable holds under the name.
func (s scope) composite(expr ast.Expr, depth int) (*ast.CompositeLit, bool) {
	if depth > resolveDepthMax {
		return nil, false
	}
	switch typed := expr.(type) {
	case *ast.CompositeLit:
		return typed, true
	case *ast.ParenExpr:
		return s.composite(typed.X, depth+1)
	case *ast.SelectorExpr:
		bound, ok := s.field(typed)
		if !ok {
			return nil, false
		}
		return s.composite(bound, depth+1)
	case *ast.Ident:
		if bound, ok := s.bindings[typed.Name]; ok {
			return s.composite(bound, depth+1)
		}
		if local, ok := s.locals[typed.Name]; ok {
			return s.composite(local, depth+1)
		}
		value, ok := s.pkg.variable(typed.Name)
		if !ok {
			return nil, false
		}
		return s.pkg.scope().composite(value, depth+1)
	}
	return nil, false
}

// specNames answers the flag tokens a RegisterCommandFlags argument holds, and
// false when the argument is not a FlagSpec slice this scan can read. An
// element whose Name resolves to nothing is counted in UnresolvedFlagNames and
// left out, never dropped in silence.
func (s scope) specNames(expr ast.Expr, surface *goSurface) ([]string, bool) {
	slice, ok := s.composite(expr, 0)
	if !ok {
		return nil, false
	}
	names := make([]string, 0, len(slice.Elts))
	for _, element := range slice.Elts {
		name, ok := s.specName(element)
		if !ok {
			surface.UnresolvedFlagNames++
			continue
		}
		names = append(names, name)
	}
	return names, true
}

// specName answers the Name of one FlagSpec, written inline or held by a
// variable.
func (s scope) specName(expr ast.Expr) (string, bool) {
	spec, ok := s.composite(expr, 0)
	if !ok {
		return "", false
	}
	for _, field := range spec.Elts {
		pair, ok := field.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name != "Name" {
			continue
		}
		return s.str(pair.Value, 0)
	}
	return "", false
}

// rangeTable is a range over a table written as a composite literal of a slice
// or an array: the loop's value variable, the table's elements, and the field
// names of its struct element in declaration order (nil when the element type
// is not a struct literal).
type rangeTable struct {
	variable string
	elements []ast.Expr
	fields   []string
}

// table answers the table a range statement walks, and false for any other
// range, whose body is then read once with no binding.
func (s scope) table(loop *ast.RangeStmt) (rangeTable, bool) {
	value, ok := loop.Value.(*ast.Ident)
	if !ok {
		return rangeTable{}, false
	}
	if value.Name == "_" {
		return rangeTable{}, false
	}
	literal, ok := s.composite(loop.X, 0)
	if !ok {
		return rangeTable{}, false
	}
	array, ok := literal.Type.(*ast.ArrayType)
	if !ok {
		return rangeTable{}, false
	}
	var fields []string
	if structure, ok := array.Elt.(*ast.StructType); ok {
		for _, field := range structure.Fields.List {
			for _, name := range field.Names {
				fields = append(fields, name.Name)
			}
		}
	}
	return rangeTable{variable: value.Name, elements: literal.Elts, fields: fields}, true
}

// bind answers the scope one iteration over a table sees: the value variable
// bound to the element, and each field of a struct element bound under
// `<variable>.<field>`, by key or by position.
func (s scope) bind(table rangeTable, element ast.Expr) scope {
	bindings := make(map[string]ast.Expr, len(s.bindings)+1+len(table.fields))
	maps.Copy(bindings, s.bindings)
	bindings[table.variable] = element
	if table.fields == nil {
		return scope{pkg: s.pkg, locals: s.locals, bindings: bindings}
	}
	literal, ok := element.(*ast.CompositeLit)
	if !ok {
		return scope{pkg: s.pkg, locals: s.locals, bindings: bindings}
	}
	for index, value := range literal.Elts {
		if pair, keyed := value.(*ast.KeyValueExpr); keyed {
			if key, ok := pair.Key.(*ast.Ident); ok {
				bindings[table.variable+"."+key.Name] = pair.Value
			}
			continue
		}
		if index < len(table.fields) {
			bindings[table.variable+"."+table.fields[index]] = value
		}
	}
	return scope{pkg: s.pkg, locals: s.locals, bindings: bindings}
}

// packageConstantsOf answers the package resolver for one directory, shared by
// every file the walk reads there.
func (s *goSurface) packageConstantsOf(dir string) *packageConstants {
	if s.constants == nil {
		s.constants = map[string]*packageConstants{}
	}
	if constants, ok := s.constants[dir]; ok {
		return constants
	}
	constants := &packageConstants{dir: dir}
	s.constants[dir] = constants
	return constants
}

// packageConstants resolves a package-level constant or variable by name. The
// directory's sources are parsed on the first lookup only: nearly every
// directory declares its flags as literals and never asks.
//
// NOT safe for concurrent use.
type packageConstants struct {
	dir string
	// loaded is true once the directory's non-test sources were parsed.
	loaded bool
	// constants and variables hold the initializer of every top-level
	// constant and variable, by name.
	constants map[string]ast.Expr
	variables map[string]ast.Expr
}

// scope answers the scope a package-level initializer is read in: no file
// locals and no loop bindings, only the package.
func (c *packageConstants) scope() scope {
	return scope{pkg: c}
}

// constant answers the string a package-level constant holds, and false for a
// name that is not one: not declared, not a string, or an iota (which is not
// a spelling this scan can compare).
func (c *packageConstants) constant(name string, depth int) (string, bool) {
	c.load()
	value, ok := c.constants[name]
	if !ok {
		return "", false
	}
	return c.scope().str(value, depth)
}

// variable answers the initializer of a package-level variable.
func (c *packageConstants) variable(name string) (ast.Expr, bool) {
	c.load()
	value, ok := c.variables[name]
	return value, ok
}

// load parses the directory's non-test sources once and keeps every top-level
// initializer.
func (c *packageConstants) load() {
	if c.loaded {
		return
	}
	c.loaded = true
	c.constants = map[string]ast.Expr{}
	c.variables = map[string]ast.Expr{}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		// An unreadable directory resolves nothing, and every caller counts
		// what it could not resolve rather than reading the empty maps as an
		// answer.
		return
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if !packageSource(entry) {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(c.dir, entry.Name()), nil, 0)
		if err != nil {
			// scanGoFile reports the parse error for this file; what it
			// might declare is simply unresolved here.
			continue
		}
		collectPackageValues(file, c.constants, c.variables)
	}
}

// collectPackageValues adds the initializer of every top-level constant and
// variable of file to the two maps.
func collectPackageValues(file *ast.File, constants, variables map[string]ast.Expr) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		var into map[string]ast.Expr
		// Only a const or a var declaration carries an initializer.
		//exhaustive:ignore
		switch gen.Tok {
		case token.CONST:
			into = constants
		case token.VAR:
			into = variables
		default:
			continue
		}
		for _, spec := range gen.Specs {
			values, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if len(values.Names) != len(values.Values) {
				continue
			}
			for index, name := range values.Names {
				into[name.Name] = values.Values[index]
			}
		}
	}
}

// packageSource reports whether a directory entry is a non-test Go source,
// which is what declares the package's names.
func packageSource(entry os.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	if !strings.HasSuffix(entry.Name(), ".go") {
		return false
	}
	return !strings.HasSuffix(entry.Name(), "_test.go")
}

// literalString answers the value of a string-literal expression.
func literalString(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok {
		return "", false
	}
	if lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return value, true
}
