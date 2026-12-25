// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Overview: packages.go -- the comparison of the Go packages

package docsurface

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

// registeringDirectories hold the functions that compile a command, or
// something a command says about itself, into Ze. The functions are read from
// them, so a new one is judged with no edit here.
var registeringDirectories = []string{
	"internal/component/command",
	"internal/component/command/registry",
}

// registeringPackage is one of those packages as its files declare it.
type registeringPackage struct {
	directory, importPath, name string
	functions                   map[string]bool
}

type registeringFunctions struct {
	module   string
	packages []registeringPackage
}

// modulePath reads the path every import of this module starts with.
func modulePath(t *trees) (string, error) {
	text, present, err := t.read(sideAfter, "go.mod")
	if err != nil {
		return "", err
	}
	if !present {
		return "", errors.New("the later tree holds no go.mod, so its imports cannot be resolved")
	}
	for line := range strings.Lines(text) {
		words := strings.Fields(line)
		if len(words) < 2 {
			continue
		}
		if words[0] == "module" {
			return strings.Trim(words[1], "\"`"), nil
		}
	}
	return "", errors.New("the go.mod of the later tree states no module path, so its imports cannot be resolved")
}

// readRegisteringFunctions reads the exported functions whose name starts with
// Register or MustRegister. The earlier side is read too when it differs, so a
// call of a function this change removes is still recognized there. A directory
// that yields none is an error, whatever the other holds: every command
// registered through it would read as unchanged.
func readRegisteringFunctions(t *trees, module string) (registeringFunctions, error) {
	found := registeringFunctions{module: module}
	for _, directory := range registeringDirectories {
		sides := []side{sideAfter}
		if slices.ContainsFunc(t.changed, func(name string) bool { return path.Dir(name) == directory }) {
			sides = append(sides, sideBefore)
		}
		pkg := registeringPackage{
			directory:  directory,
			importPath: module + "/" + directory,
			functions:  make(map[string]bool),
		}
		for _, s := range sides {
			if err := pkg.read(t, s); err != nil {
				return registeringFunctions{}, err
			}
		}
		if len(pkg.functions) == 0 {
			return registeringFunctions{}, fmt.Errorf(
				"no function named Register* or MustRegister* was found in %s, so a command registered through it cannot be recognized; correct registeringDirectories in internal/le/doc/surface/packages_registering.go",
				directory)
		}
		found.packages = append(found.packages, pkg)
	}
	return found, nil
}

// read adds the registering functions one side of the package declares.
func (p *registeringPackage) read(t *trees, s side) error {
	names, err := t.list(s, p.directory)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !isProductGo(name) {
			continue
		}
		text, _, err := t.read(s, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.SkipObjectResolution)
		if err != nil {
			// A carried file that does not parse is reported as a changed
			// declaration, and its other side still gives its functions.
			if _, carried := slices.BinarySearch(t.changed, name); carried {
				continue
			}
			return fmt.Errorf("cannot read the registering functions of %s: %w", p.directory, err)
		}
		if p.name == "" {
			p.name = file.Name.Name
		}
		for _, declared := range file.Decls {
			function, isFunction := declared.(*ast.FuncDecl)
			if !isFunction {
				continue
			}
			if function.Recv != nil {
				continue
			}
			if isRegisteringName(function.Name.Name) {
				p.functions[function.Name.Name] = true
			}
		}
	}
	return nil
}

func isRegisteringName(name string) bool {
	return strings.HasPrefix(name, "Register") || strings.HasPrefix(name, "MustRegister")
}

// calledIn says whether call, written in source, calls a registering function:
// through an import under any alias, through a dot import, or by its bare name
// inside the package that declares it.
func (r registeringFunctions) calledIn(source *goSource, call *ast.CallExpr) bool {
	called := ast.Unparen(call.Fun)
	switch indexed := called.(type) {
	case *ast.IndexExpr:
		called = indexed.X
	case *ast.IndexListExpr:
		called = indexed.X
	}
	switch function := called.(type) {
	case *ast.Ident:
		if function.Obj != nil {
			if _, declared := function.Obj.Decl.(*ast.FuncDecl); !declared {
				return false
			}
		}
		return slices.ContainsFunc(r.packages, func(pkg registeringPackage) bool {
			if !pkg.functions[function.Name] {
				return false
			}
			if pkg.directory == source.directory {
				return true
			}
			local, imported := source.importedAs(pkg.importPath, pkg.name)
			return imported && local == "."
		})
	case *ast.SelectorExpr:
		qualifier, plain := function.X.(*ast.Ident)
		if !plain {
			return false
		}
		if qualifier.Obj != nil {
			return false
		}
		return slices.ContainsFunc(r.packages, func(pkg registeringPackage) bool {
			local, imported := source.importedAs(pkg.importPath, pkg.name)
			return imported && local == qualifier.Name && pkg.functions[function.Sel.Name]
		})
	}
	return false
}

// goImport is one import of a file. name is empty when the file writes none.
type goImport struct{ name, path string }

func goImports(file *ast.File) ([]goImport, error) {
	imports := make([]goImport, 0, len(file.Imports))
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("import %s: %w", spec.Path.Value, err)
		}
		written := ""
		if spec.Name != nil {
			written = spec.Name.Name
		}
		imports = append(imports, goImport{name: written, path: imported})
	}
	return imports, nil
}
