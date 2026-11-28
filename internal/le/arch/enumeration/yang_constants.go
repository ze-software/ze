// Design: docs/architecture/config/yang-config-design.md -- the Go vocabulary must equal its leaf
// Related: yang_mapping.go -- only the vocabulary expressions reach this evaluator

package archenumeration

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	repoinventory "github.com/ze-software/ze/internal/le/repo/inventory"
)

type enumDefinition struct {
	file     *ast.File
	value    ast.Expr
	datatype ast.Expr
	ordinal  int
	alias    bool
	// An inherited initializer is textually substituted at this spec. Names
	// introduced by earlier specs can now shadow their original bindings.
	localNames map[string]*ast.Ident
	specStart  token.Pos
}

// enumConstants uses Go's own constant semantics without loading imports or
// type-checking function bodies. Each expression gets only the declarations
// its identifiers actually resolve to. An unknown or runtime value refuses.
type enumConstants struct {
	fset         *token.FileSet
	bindings     *repoinventory.ParsedBindings
	definitions  map[*ast.Ident]enumDefinition
	alternatives map[string][]*ast.Ident
	objects      map[*ast.Ident]types.Object
	active       map[*ast.Ident]bool
}

func newEnumConstants(fset *token.FileSet, files []*ast.File, bindings *repoinventory.ParsedBindings) *enumConstants {
	values := &enumConstants{
		fset: fset, bindings: bindings, definitions: make(map[*ast.Ident]enumDefinition),
		alternatives: make(map[string][]*ast.Ident), objects: make(map[*ast.Ident]types.Object),
		active: make(map[*ast.Ident]bool),
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch decl := node.(type) {
			case *ast.FuncDecl:
				values.indexName(file, decl.Name)
			case *ast.GenDecl:
				var previous *ast.ValueSpec
				var localNames map[string]*ast.Ident
				for ordinal, entry := range decl.Specs {
					switch spec := entry.(type) {
					case *ast.TypeSpec:
						values.indexName(file, spec.Name)
						values.definitions[spec.Name] = enumDefinition{file: file, datatype: spec.Type, ordinal: -1, alias: spec.Assign.IsValid()}
					case *ast.ValueSpec:
						if len(spec.Values) > 0 {
							previous = spec
						}
						for i, name := range spec.Names {
							values.indexName(file, name)
							if decl.Tok == token.CONST && previous != nil && i < len(previous.Values) {
								def := enumDefinition{
									file: file, value: previous.Values[i], datatype: previous.Type, ordinal: ordinal,
								}
								if previous != spec {
									if localNames == nil {
										localNames = values.localConstNames(file, decl)
									}
									def.localNames, def.specStart = localNames, spec.Pos()
								}
								values.definitions[name] = def
							}
						}
					}
				}
			}
			return true
		})
	}
	return values
}

// Only local const names enter scope after their own spec. Package constants
// are visible throughout the package and already have their lexical bindings.
func (values *enumConstants) localConstNames(file *ast.File, group *ast.GenDecl) map[string]*ast.Ident {
	names := make(map[string]*ast.Ident)
	for _, entry := range group.Specs {
		if spec, ok := entry.(*ast.ValueSpec); ok {
			for _, name := range spec.Names {
				binding, known := values.bindings.Binding(file, name)
				if known && binding != nil && !binding.Package() {
					names[name.Name] = name
				}
			}
		}
	}
	return names
}

// Keep variables and functions among the alternative declarations. A name
// that denotes a runtime value in any scanned variant cannot prove agreement.
func (values *enumConstants) indexName(file *ast.File, name *ast.Ident) {
	binding, known := values.bindings.Binding(file, name)
	if known && binding != nil && binding.Package() {
		key := file.Name.Name + "." + name.Name
		values.alternatives[key] = append(values.alternatives[key], name)
	}
}

func (values *enumConstants) stringValue(file *ast.File, expr ast.Expr) (string, bool) {
	result, ok := values.evaluate(enumDefinition{file: file, ordinal: -1}, expr)
	if !ok {
		return "", false
	}
	if result.Value == nil {
		return "", false
	}
	if result.Value.Kind() != constant.String {
		return "", true // Non-string constants contribute no vocabulary.
	}
	return constant.StringVal(result.Value), true
}

// evaluate asks go/types to apply conversions, operators and builtins. The
// scope is temporary and has no import graph. An unproved name prevents the
// call, so an incomplete package check can never supply a successful value.
func (values *enumConstants) evaluate(def enumDefinition, expr ast.Expr) (types.TypeAndValue, bool) {
	scope := types.NewPackage("enumeration", "enumeration")
	resolved := true
	ast.Inspect(expr, func(node ast.Node) bool {
		name, ok := node.(*ast.Ident)
		if !ok {
			return resolved
		}
		if scope.Scope().Lookup(name.Name) != nil {
			return true
		}
		if earlier := def.localNames[name.Name]; earlier != nil && earlier.Pos() < def.specStart {
			name = earlier
		}
		obj, known := values.objectAt(def.file, name)
		if !known {
			resolved = false
			return false
		}
		if obj == types.Universe.Lookup(name.Name) {
			if name.Name == "iota" && def.ordinal >= 0 {
				scope.Scope().Insert(types.NewConst(name.Pos(), scope, name.Name, types.Typ[types.UntypedInt], constant.MakeInt64(int64(def.ordinal))))
			}
			return true
		}
		scope.Scope().Insert(obj)
		return true
	})
	if !resolved {
		return types.TypeAndValue{}, false
	}
	info := types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}
	if err := types.CheckExpr(values.fset, scope, token.NoPos, expr, &info); err != nil {
		return types.TypeAndValue{}, false
	}
	result, ok := info.Types[expr]
	return result, ok
}

func (values *enumConstants) objectAt(file *ast.File, name *ast.Ident) (types.Object, bool) {
	binding, known := values.bindings.Binding(file, name)
	if known {
		if binding == nil {
			return nil, false
		}
		if binding.Kind() == repoinventory.ParsedBindingUniverse {
			obj := types.Universe.Lookup(name.Name)
			return obj, obj != nil
		}
		return values.object(binding.Ident())
	}
	// A dot import may introduce this name; its values are outside the
	// same-package contract. Ordinary imports cannot introduce a constant.
	for _, imported := range file.Imports {
		if imported.Name != nil && imported.Name.Name == "." {
			return nil, false
		}
	}
	variants := values.alternatives[file.Name.Name+"."+name.Name]
	if len(variants) == 0 {
		obj := types.Universe.Lookup(name.Name)
		return obj, obj != nil
	}
	if len(variants) == 1 {
		return nil, false // A sole declaration that lexical lookup could not establish is unknown.
	}
	first, ok := values.object(variants[0])
	if !ok {
		return nil, false
	}
	for _, other := range variants[1:] {
		obj, known := values.object(other)
		if !known {
			return nil, false
		}
		if !sameEnumConstant(first, obj) {
			return nil, false
		}
	}
	return first, true
}

func sameEnumConstant(first, other types.Object) bool {
	a, ok := first.(*types.Const)
	if !ok {
		return false
	}
	b, ok := other.(*types.Const)
	if !ok {
		return false
	}
	// A mapped word has the same spelling whether a platform declaration
	// supplies a typed string or an untyped string constant.
	if a.Val().Kind() == constant.String && b.Val().Kind() == constant.String {
		return constant.StringVal(a.Val()) == constant.StringVal(b.Val())
	}
	return a.Val().Kind() == b.Val().Kind() && a.Val().ExactString() == b.Val().ExactString() &&
		types.Identical(a.Type().Underlying(), b.Type().Underlying())
}

// An active declaration bounds recursion by the number of real declarations;
// cached objects also preserve the identity of named types across expressions.
func (values *enumConstants) object(name *ast.Ident) (types.Object, bool) {
	if obj, cached := values.objects[name]; cached {
		return obj, true
	}
	if values.active[name] {
		return nil, false
	}
	def, known := values.definitions[name]
	if !known {
		return nil, false
	}
	values.active[name] = true
	defer delete(values.active, name)
	var obj types.Object
	switch {
	case def.value == nil:
		datatype, ok := values.evaluate(def, def.datatype)
		if !ok {
			return nil, false
		}
		if !datatype.IsType() {
			return nil, false
		}
		if def.alias {
			obj = types.NewTypeName(name.Pos(), nil, name.Name, datatype.Type)
		} else {
			named := types.NewTypeName(name.Pos(), nil, name.Name, nil)
			types.NewNamed(named, datatype.Type.Underlying(), nil)
			obj = named
		}
	default:
		expr := def.value
		if def.datatype != nil {
			// A typed constant takes its declared type at its definition.
			expr = &ast.CallExpr{Fun: def.datatype, Args: []ast.Expr{expr}}
		}
		val, ok := values.evaluate(def, expr)
		if !ok {
			return nil, false
		}
		if val.Value == nil {
			return nil, false
		}
		obj = types.NewConst(name.Pos(), nil, name.Name, val.Type, val.Value)
	}
	values.objects[name] = obj
	return obj, true
}
