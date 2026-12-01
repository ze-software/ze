// Design: docs/architecture/command-ownership.md -- YANG as data, generated glue wires it in.
// Related: sources.go -- the bytes shared by wiring and compilation.

package yangglue

import (
	"errors"
	"fmt"
	"slices"

	goyang "github.com/openconfig/goyang/pkg/yang"
)

// errUnheldDependency marks a module that imports or includes a module no
// schema package and no embedded bootstrap module holds.
var errUnheldDependency = errors.New("YANG module depends on a module no yang directory holds")

type sourceKind uint8

const (
	sourceKindUnspecified sourceKind = iota
	sourceKindModule
	sourceKindSubmodule
)

type sourceName struct {
	kind sourceKind
	name string
}

// schemaReference distinguishes a module import from a submodule include.
// An empty revision asks for the newest declared revision.
type schemaReference struct {
	sourceName
	revision string
}

type schemaModule struct {
	ref          schemaReference
	location     string
	dependencies []schemaReference
}

type sourceDeclaration struct {
	ref         schemaReference
	file        *sourceFile
	packagePath string // Empty for the registry's embedded bootstrap source.
}

// sourceIndex groups declarations by kind and name, retaining their revisions.
type sourceIndex map[sourceName][]sourceDeclaration

func (index sourceIndex) add(packagePath string, files []sourceFile) error {
	for fileIndex := range files {
		file := &files[fileIndex]
		for _, declared := range file.declarations {
			name := declared.ref.sourceName
			for _, prev := range index[name] {
				if prev.ref.revision == declared.ref.revision {
					return fmt.Errorf("%s: duplicate YANG declaration %s also in %s", declared.location, name.name, prev.file.path)
				}
			}
			index[name] = append(index[name], sourceDeclaration{
				ref: declared.ref, file: file, packagePath: packagePath,
			})
		}
	}
	return nil
}

// lookup follows the loader's Modules.FindModule selection: prefer a requested
// revision, then the bare name (the declaration with the newest revision).
func (index sourceIndex) lookup(owner schemaModule, ref schemaReference) (sourceDeclaration, error) {
	declared := index[ref.sourceName]
	if len(declared) == 0 {
		return sourceDeclaration{}, fmt.Errorf("%w: %s imports %s", errUnheldDependency, owner.ref.name, ref.name)
	}
	latest := declared[0]
	for _, declaration := range declared {
		if ref.revision != "" && declaration.ref.revision == ref.revision {
			return declaration, nil
		}
		if latest.ref.revision < declaration.ref.revision {
			latest = declaration
		}
	}
	return latest, nil
}

// dependencyImports maps every parsed import or include to the package that
// supplies it. The compile closure and this generator use the same index to
// prevent the registration set from disagreeing with the compiler input.
func dependencyImports(root, module string, snapshot *sourceSnapshot) (map[string][]string, error) {
	imports := make(map[string][]string, len(snapshot.packages))
	for _, pkg := range snapshot.packages {
		for _, file := range pkg.files {
			for _, declaration := range file.declarations {
				for _, dependency := range declaration.dependencies {
					holder, err := snapshot.index.lookup(declaration, dependency)
					if err != nil {
						return nil, err
					}
					if holder.packagePath == "" {
						continue
					}
					if holder.packagePath == pkg.path {
						continue
					}
					importPath := module + "/" + relativeTo(root, holder.packagePath)
					if !slices.Contains(imports[pkg.path], importPath) {
						imports[pkg.path] = append(imports[pkg.path], importPath)
					}
				}
			}
		}
		slices.Sort(imports[pkg.path])
	}
	return imports, nil
}

func readSchemaModule(statement *goyang.Statement) (schemaModule, error) {
	var kind sourceKind
	switch statement.Keyword {
	case "module":
		kind = sourceKindModule
	case "submodule":
		kind = sourceKindSubmodule
	default:
		return schemaModule{}, fmt.Errorf("%s: expected a YANG module or submodule, got %s", statement.Location(), statement.Keyword)
	}
	result := schemaModule{
		ref:      schemaReference{sourceName: sourceName{kind: kind, name: statement.Argument}},
		location: statement.Location(),
	}
	for _, child := range statement.SubStatements() {
		switch child.Keyword {
		case "revision":
			result.ref.revision = max(result.ref.revision, child.Argument)
		case "import":
			result.dependencies = append(result.dependencies, readSchemaReference(child, sourceKindModule))
		case "include":
			result.dependencies = append(result.dependencies, readSchemaReference(child, sourceKindSubmodule))
		}
	}
	return result, nil
}

func readSchemaReference(statement *goyang.Statement, kind sourceKind) schemaReference {
	ref := schemaReference{sourceName: sourceName{kind: kind, name: statement.Argument}}
	for _, child := range statement.SubStatements() {
		if child.Keyword == "revision-date" {
			ref.revision = child.Argument
			break
		}
	}
	return ref
}
