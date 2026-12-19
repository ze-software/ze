// Design: docs/architecture/plugin/feature-gates.md -- membership follows reachable YANG registration.
package repoinventory

import (
	"go/ast"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const compiledModelPackage = moduleRegistrationPackage + "/model"
const compiledYANGCacheMarker = "internal/le/yang/glue/cache.go"

// deriveCompiledYANG supplies generated Go from the same committed inputs as
// the rest of the source selection. Historical commits use their tracked Go
// files. The derived files participate in the import walk and stay out of
// paths, which is the committed file population used by report statistics.
func (s *Snapshot) deriveCompiledYANG(module string) error {
	// refuse-by-default: guards ReadCommitted -- before the cache marker, the committed Go files supply the registrations for the same package walk.
	if _, derived := s.blobs[compiledYANGCacheMarker]; !derived {
		return nil
	}
	sources := make(map[string][]byte)
	for name, raw := range s.blobs {
		if strings.HasSuffix(name, yangSuffix) {
			sources[name] = raw
		}
	}
	generated, err := yangglue.RenderCompiledGoFromSources(module, sources)
	if err != nil {
		return opererr.Wrap(err, "Cannot derive compiled YANG from commit "+s.revision,
			"The inventory needs the schema declarations produced by that commit's YANG sources.",
			"fix the named YANG sources, run ./le yang glue update, and commit the source fix")
	}
	for _, name := range slices.Sorted(maps.Keys(generated)) {
		if _, tracked := s.blobs[name]; tracked {
			return opererr.New("Generated YANG is tracked at "+name,
				"The inventory derives this build input from the committed YANG source.",
				"remove the generated file with ./le commit")
		}
		s.blobs[name] = generated[name]
		directory := path.Dir(name)
		s.directories[directory] = append(s.directories[directory], name)
		slices.Sort(s.directories[directory])
	}
	return nil
}

// registerCompiledModule reads the generated declaration for the committed build.
// The original YANG path comes from the declaration's root source, not a search
// by basename or module name that could select a test fixture.
func (r *registrations) registerCompiledModule(call *ast.CallExpr, function initializationScope) error {
	source := sourceExpr{value: call, file: function.file, pkg: function.pkg}
	if len(call.Args) != 1 {
		return r.eval.problem(source, "yang.RegisterCompiledModule requires one compiled module")
	}
	argument := sourceExpr{value: call.Args[0], file: function.file, pkg: function.pkg}
	declaration, err := r.eval.compiledDeclaration(argument)
	if err != nil {
		return err
	}
	if declaration.value == nil {
		return r.eval.problem(argument, "YANG registration does not refer to a compiled module literal")
	}
	file, document, err := r.eval.compiledSource(declaration)
	if err != nil {
		return err
	}
	name := path.Base(file)
	if _, duplicate := r.modules[name]; duplicate {
		return r.eval.problem(source, "multiple reachable YANG registrations claim "+name)
	}
	r.modules[name] = path.Dir(file)
	r.moduleIdentities[yangModuleName(document)] = true
	return nil
}

// schemaSource accepts the current compiled pointer and historical text
// registrations so a committed report can still compare across the migration.
func (e *expression) schemaSource(source sourceExpr) (string, string, error) {
	declaration, err := e.compiledDeclaration(source)
	if err != nil {
		return "", "", err
	}
	if declaration.value != nil {
		return e.compiledSource(declaration)
	}
	document, err := e.text(source)
	return "", document, err
}

// compiledDeclaration recognizes the generated named *model.Module variables.
// Other expression forms are left for the historical text reader.
func (e *expression) compiledDeclaration(source sourceExpr) (sourceExpr, error) {
	if source.value == nil {
		return sourceExpr{}, nil
	}
	leave, err := e.enter(source)
	if err != nil {
		return sourceExpr{}, err
	}
	defer leave()
	switch node := source.value.(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.ParenExpr:
		target, err := e.target(source)
		if err != nil {
			return sourceExpr{}, err
		}
		declaration, err := e.compiledDeclaration(target)
		if err != nil {
			return sourceExpr{}, err
		}
		if declaration.value == nil {
			return sourceExpr{}, nil
		}
		if err := e.immutable(source); err != nil {
			return sourceExpr{}, err
		}
		return declaration, nil
	case *ast.UnaryExpr:
		if node.Op != token.AND {
			break
		}
		literal, ok := ast.Unparen(node.X).(*ast.CompositeLit)
		if !ok {
			break
		}
		if e.isCompiledType(source, literal.Type, "Module") {
			return sourceExpr{value: literal, file: source.file, pkg: source.pkg}, nil
		}
	}
	return sourceExpr{}, nil
}

func (e *expression) isCompiledType(source sourceExpr, typ ast.Expr, name string) bool {
	selector, ok := typ.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	directory, imported := e.callableImport(source, selector)
	return imported && directory == compiledModelPackage && selector.Sel.Name == name
}

func (e *expression) compiledSource(declaration sourceExpr) (string, string, error) {
	module, ok := declaration.value.(*ast.CompositeLit)
	if !ok {
		return "", "", e.problem(declaration, "compiled YANG module is not a literal")
	}
	name, err := e.compiledStringField(declaration, module, "Name")
	if err != nil {
		return "", "", err
	}
	sources, ok := literalField(module, "Sources").(*ast.CompositeLit)
	switch {
	case !ok, len(sources.Elts) == 0:
		return "", "", e.problem(declaration, "compiled YANG has no original sources")
	}
	root, ok := sources.Elts[0].(*ast.CompositeLit)
	if !ok {
		return "", "", e.problem(declaration, "compiled YANG source is not a literal")
	}
	if !e.isCompiledType(declaration, root.Type, "Source") {
		return "", "", e.problem(declaration, "compiled YANG source is not a model.Source")
	}
	rootName, err := e.compiledStringField(declaration, root, "Name")
	if err != nil {
		return "", "", err
	}
	file, err := e.compiledStringField(declaration, root, "File")
	if err != nil {
		return "", "", err
	}
	document, err := e.compiledStringField(declaration, root, "Text")
	if err != nil {
		return "", "", err
	}
	sameIdentity := rootName == name && yangModuleName(document) == name
	if !sameIdentity {
		return "", "", e.problem(declaration, "compiled YANG module and original source identities differ")
	}
	matchesCommittedFile := strings.HasSuffix(file, yangSuffix) && string(e.snapshot.blobs[file]) == document
	if !matchesCommittedFile {
		return "", "", e.problem(declaration, "compiled YANG source does not match the committed file "+file)
	}
	return file, document, nil
}

func (e *expression) compiledStringField(source sourceExpr, literal *ast.CompositeLit, name string) (string, error) {
	field := literalField(literal, name)
	if field == nil {
		return "", e.problem(source, "compiled YANG requires field "+name)
	}
	return e.text(sourceExpr{value: field, file: source.file, pkg: source.pkg})
}

func literalField(literal *ast.CompositeLit, name string) ast.Expr {
	for _, element := range literal.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := pair.Key.(*ast.Ident)
		if ok && key.Name == name {
			return pair.Value
		}
	}
	return nil
}
