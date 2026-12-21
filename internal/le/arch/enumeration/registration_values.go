// Design: docs/architecture/plugin/feature-gates.md -- lexical identity is independent of source population
// Related: enumeration.go -- registrar roots and const-block judgement

package archenumeration

import (
	"go/ast"
	"go/token"
	"strings"

	repoinventory "github.com/ze-software/ze/internal/le/repo/inventory"
)

// registrationExpression retains the file whose lexical index owns expression.
type registrationExpression struct {
	expression ast.Expr
	file       *ast.File
	// listed says the expression was reached through a package variable.
	listed bool
}

// part answers an operand of the expression, reached the way the expression was.
func (source registrationExpression) part(operand ast.Expr) registrationExpression {
	return registrationExpression{expression: operand, file: source.file, listed: source.listed}
}

// registrationValueGraph follows initializer and alias edges within one parsed
// package. Bindings are identities, including locals; names never identify an
// edge. A missing initializer is unknown and establishes no declaration credit.
type registrationValueGraph struct {
	bindings     *repoinventory.ParsedBindings
	initializers map[*repoinventory.ParsedBinding][]registrationExpression
	aliases      map[*repoinventory.ParsedBinding][]registrationExpression
	written      map[*repoinventory.ParsedBinding]bool
	// elements marks the written bindings whose write can reach below the value
	// they hold. A binding only ever written as `reg.Field = ...` is not in it.
	elements map[*repoinventory.ParsedBinding]bool
	// packageNames holds every name the package declares at its top level.
	packageNames map[string]bool
}

func newRegistrationValues(files []*ast.File) *registrationValueGraph {
	values := &registrationValueGraph{
		bindings: repoinventory.NewParsedBindings(files, repoinventory.ParsedBindingOptions{
			CompositeKeys: registrationCompositeKeys,
		}),
		initializers: map[*repoinventory.ParsedBinding][]registrationExpression{},
		aliases:      map[*repoinventory.ParsedBinding][]registrationExpression{},
		written:      map[*repoinventory.ParsedBinding]bool{},
		elements:     map[*repoinventory.ParsedBinding]bool{},
		packageNames: map[string]bool{},
	}
	// Every name is recorded first, because a call reads them to tell a builtin
	// from a package function another file declares.
	for _, file := range files {
		for _, decl := range file.Decls {
			values.declareNames(decl)
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.ValueSpec:
				for index, name := range typed.Names {
					if len(typed.Names) == len(typed.Values) {
						values.define(file, name, typed.Values[index])
						continue
					}
					if binding := values.target(file, name); binding != nil {
						for _, input := range typed.Values {
							values.aliases[binding] = append(values.aliases[binding],
								registrationExpression{expression: input, file: file})
						}
					}
				}
			case *ast.AssignStmt:
				values.assignment(file, typed)
			case *ast.RangeStmt:
				if typed.Tok == token.DEFINE {
					if name, named := typed.Value.(*ast.Ident); named {
						values.define(file, name, typed.X)
					}
				} else {
					values.modify(file, typed.Key)
					values.modify(file, typed.Value)
				}
			case *ast.IncDecStmt:
				values.modify(file, typed.X)
			case *ast.CallExpr:
				if values.writesFirstArgument(file, typed) {
					values.modify(file, typed.Args[0])
				}
			}
			return true
		})
	}
	values.invalidateWrites()
	return values
}

// declareNames records the names one declaration adds to the package scope. A
// method is left out, because a function of the same name is another thing.
func (values *registrationValueGraph) declareNames(decl ast.Decl) {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		if typed.Recv == nil {
			values.packageNames[typed.Name.Name] = true
		}
	case *ast.GenDecl:
		for _, entry := range typed.Specs {
			switch named := entry.(type) {
			case *ast.ValueSpec:
				for _, name := range named.Names {
					values.packageNames[name.Name] = true
				}
			case *ast.TypeSpec:
				values.packageNames[named.Name.Name] = true
			}
		}
	}
}

func (values *registrationValueGraph) define(file *ast.File, name *ast.Ident, expression ast.Expr) {
	binding, known := values.bindings.Binding(file, name)
	if !known {
		return
	}
	if binding == nil {
		return
	}
	source := registrationExpression{expression: expression, file: file}
	values.initializers[binding] = append(values.initializers[binding], source)
	if binding.Kind() == repoinventory.ParsedBindingVariable {
		values.aliases[binding] = append(values.aliases[binding], source)
	}
}

func (values *registrationValueGraph) assignment(file *ast.File, assignment *ast.AssignStmt) {
	for index, target := range assignment.Lhs {
		binding := values.target(file, target)
		if binding == nil {
			continue
		}
		if assignment.Tok == token.DEFINE {
			if name, named := target.(*ast.Ident); named {
				if binding.Ident() == name {
					if binding.Node() == assignment {
						if len(assignment.Lhs) == len(assignment.Rhs) {
							values.define(file, name, assignment.Rhs[index])
						}
						continue
					}
				}
			}
		}
		var inputs []ast.Expr
		if len(assignment.Lhs) == len(assignment.Rhs) {
			inputs = []ast.Expr{assignment.Rhs[index]}
		} else {
			inputs = assignment.Rhs
		}
		for _, input := range inputs {
			values.aliases[binding] = append(values.aliases[binding], registrationExpression{expression: input, file: file})
		}
		values.written[binding] = true
		if !writesOneField(target) {
			values.elements[binding] = true
		}
	}
}

// writesOneField reports whether an assignment target is a field of a named
// variable, as in `reg.CLIHandler = ...`. Such a write replaces what that field
// holds and changes nothing the other fields name.
func writesOneField(target ast.Expr) bool {
	selector, selected := target.(*ast.SelectorExpr)
	if !selected {
		return false
	}
	_, named := selector.X.(*ast.Ident)
	return named
}

// target resolves the base variable a write reaches. Proven nonbindings, such
// as _, and unresolved ownership yield no variable, never a spelling fallback.
func (values *registrationValueGraph) target(file *ast.File, target ast.Expr) *repoinventory.ParsedBinding {
	for target != nil {
		switch typed := target.(type) {
		case *ast.Ident:
			binding, known := values.bindings.Binding(file, typed)
			if !known {
				return nil
			}
			if binding == nil {
				return nil
			}
			if binding.Kind() != repoinventory.ParsedBindingVariable {
				return nil
			}
			return binding
		case *ast.SelectorExpr:
			target = typed.X
		case *ast.IndexExpr:
			target = typed.X
		case *ast.SliceExpr:
			target = typed.X
		case *ast.StarExpr:
			target = typed.X
		case *ast.ParenExpr:
			target = typed.X
		default:
			return nil
		}
	}
	return nil
}

func (values *registrationValueGraph) modify(file *ast.File, target ast.Expr) {
	if binding := values.target(file, target); binding != nil {
		values.written[binding] = true
		values.elements[binding] = true
	}
}

// invalidateWrites withdraws credit from every variable a write can reach.
// Constant edges are excluded, so a mutated table cannot poison an independent
// table that uses the same constants. The file walk includes function-literal
// initializers.
//
// A write through an element, a pointer or the whole variable can reach every
// variable the value was built from. A write of one field cannot enter the
// registration literal the variable holds: the other fields keep what they name.
// Only a registration literal stops it, because another struct can embed a
// pointer, and a write of a promoted field lands behind that pointer.
func (values *registrationValueGraph) invalidateWrites() {
	var elements, fields []*repoinventory.ParsedBinding
	for binding := range values.written {
		if values.elements[binding] {
			elements = append(elements, binding)
			continue
		}
		fields = append(fields, binding)
	}
	values.spreadWrites(elements, func(ast.Expr) bool { return false })
	values.spreadWrites(fields, isRegistrationLiteral)
}

// isRegistrationLiteral reports whether expression is a literal of a type named
// for registration, or the address of one.
func isRegistrationLiteral(expression ast.Expr) bool {
	expression = ast.Unparen(expression)
	if unary, addressed := expression.(*ast.UnaryExpr); addressed {
		expression = ast.Unparen(unary.X)
	}
	literal, composite := expression.(*ast.CompositeLit)
	if !composite {
		return false
	}
	return strings.HasSuffix(calleeName(literal.Type), registrationSuffix)
}

// spreadWrites marks every variable pending reaches through its aliases, and
// enters no source stops names. It visits each binding once.
func (values *registrationValueGraph) spreadWrites(pending []*repoinventory.ParsedBinding, stops func(ast.Expr) bool) {
	seen := map[*repoinventory.ParsedBinding]bool{}
	for len(pending) > 0 {
		last := len(pending) - 1
		binding := pending[last]
		pending = pending[:last]
		if seen[binding] {
			continue
		}
		seen[binding] = true
		values.written[binding] = true
		for _, source := range values.aliases[binding] {
			if stops(source.expression) {
				continue
			}
			ast.Inspect(source.expression, func(node ast.Node) bool {
				if call, called := node.(*ast.CallExpr); called {
					return !values.measures(source.file, call)
				}
				name, named := node.(*ast.Ident)
				if !named {
					return true
				}
				alias, known := values.bindings.Binding(source.file, name)
				if !known {
					return true
				}
				if alias == nil {
					return true
				}
				if alias.Kind() == repoinventory.ParsedBindingVariable {
					pending = append(pending, alias)
				}
				return true
			})
		}
	}
}

// measures reports whether call is the builtin len or cap. Its answer is an
// int, which shares nothing with the operand, so a write to the variable that
// holds it cannot reach the table the call measured. A package function that
// shadows the builtin is not one, and its result can alias its argument.
func (values *registrationValueGraph) measures(file *ast.File, call *ast.CallExpr) bool {
	name, named := call.Fun.(*ast.Ident)
	if !named {
		return false
	}
	switch name.Name {
	case "len", "cap":
	default:
		return false
	}
	return values.builtin(file, name)
}

// writesFirstArgument reports whether call is the builtin delete, clear or
// copy, each of which changes the elements its first operand holds. A write
// inside any other function the table is handed to is not seen.
func (values *registrationValueGraph) writesFirstArgument(file *ast.File, call *ast.CallExpr) bool {
	name, named := call.Fun.(*ast.Ident)
	if !named {
		return false
	}
	// enumeration: exempt (these are the Go builtins that write to an operand, not CLI verbs)
	switch name.Name {
	case "delete", "clear", "copy":
	default:
		return false
	}
	if len(call.Args) == 0 {
		return false
	}
	return values.builtin(file, name)
}

// builtin reports whether a called name is the predeclared function.
//
// In a file with an import that carries no alias, a name no scope declares is
// unknown, because the import may declare it. A call settles that: Go refuses a
// package name used without a selector, so the import cannot own a called name.
// A dot import can supply a function, and a name the package declares once for
// each platform has no single owner. Both stay unknown and answer false.
func (values *registrationValueGraph) builtin(file *ast.File, called *ast.Ident) bool {
	binding, known := values.bindings.Binding(file, called)
	if known {
		if binding == nil {
			return false
		}
		return binding.Kind() == repoinventory.ParsedBindingUniverse
	}
	for _, imported := range file.Imports {
		if imported.Name == nil {
			continue
		}
		if imported.Name.Name == "." {
			return false
		}
	}
	return !values.packageNames[called.Name]
}

// registrationCompositeKeys projects only exact package-local TypeSpecs.
// Imported, ambiguous and cyclic shapes remain unknown and grant no key credit.
func registrationCompositeKeys(view *repoinventory.ParsedBindings, file *ast.File, literal *ast.CompositeLit) repoinventory.ParsedCompositeKeys {
	datatype := literal.Type
	seen := map[*repoinventory.ParsedBinding]bool{}
	for datatype != nil {
		switch typed := datatype.(type) {
		case *ast.MapType, *ast.ArrayType:
			return repoinventory.ParsedKeysExpressions
		case *ast.StructType:
			return repoinventory.ParsedKeysFields
		case *ast.ParenExpr:
			datatype = typed.X
		case *ast.Ident:
			binding, known := view.Binding(file, typed)
			if !known {
				return repoinventory.ParsedKeysUnknown
			}
			if binding == nil {
				return repoinventory.ParsedKeysUnknown
			}
			if !binding.Package() {
				return repoinventory.ParsedKeysUnknown
			}
			if binding.Kind() != repoinventory.ParsedBindingType {
				return repoinventory.ParsedKeysUnknown
			}
			if seen[binding] {
				return repoinventory.ParsedKeysUnknown
			}
			seen[binding] = true
			declaration, named := binding.Node().(*ast.TypeSpec)
			if !named {
				return repoinventory.ParsedKeysUnknown
			}
			file, datatype = binding.File(), declaration.Type
		default:
			return repoinventory.ParsedKeysUnknown
		}
	}
	return repoinventory.ParsedKeysUnknown
}
