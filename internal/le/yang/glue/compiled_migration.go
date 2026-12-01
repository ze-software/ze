// Design: docs/architecture/config/exabgp-syntax.md -- the migration parser has its own schema.
// Related: compiled.go -- built-in schema generation.

package yangglue

import (
	"fmt"
	"go/format"
	"path/filepath"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func renderCompiledMigration(root, modulePath string, snapshot *sourceSnapshot, targets map[string]compiledTarget, inputs map[string][]*sourceFile) ([]glue, error) {
	source := snapshot.migration
	if len(source.declarations) != 1 {
		return nil, fmt.Errorf("%s: ExaBGP migration requires one root YANG module", source.path)
	}
	declaration := source.declarations[0]
	if declaration.ref.kind != sourceKindModule {
		return nil, fmt.Errorf("%s: ExaBGP migration requires a YANG module", declaration.location)
	}
	name := declaration.ref.name
	resolved, err := resolveCompiledFiles(inputs[name])
	if err != nil {
		return nil, err
	}
	entry := resolved.GetEntry(name)
	if entry == nil {
		return nil, fmt.Errorf("%s: ExaBGP migration module %s did not resolve", source.path, name)
	}
	if err := config.LoadYANGModule(config.NewSchema(), entry); err != nil {
		return nil, fmt.Errorf("%s: %w", source.path, err)
	}
	modules, err := compileModuleValues(resolved)
	if err != nil {
		return nil, err
	}
	for _, module := range modules {
		if module.Name != name {
			continue
		}
		target := targets[source.path]
		compiled, err := renderCompiledSource(target.packageName, modulePath, []*model.Module{module})
		if err != nil {
			return nil, err
		}
		registration, err := renderMigrationRegistration(root, modulePath, target, modules, targets)
		if err != nil {
			return nil, err
		}
		return []glue{
			{path: filepath.Join(target.directory, compiledFileName), want: compiled},
			{path: filepath.Join(target.directory, registerFileName), want: registration},
		}, nil
	}
	return nil, fmt.Errorf("%s: no compiled ExaBGP migration module %s", source.path, name)
}

// renderMigrationRegistration exposes the isolated link population. The
// migration root is never registered in the daemon's schema registry.
func renderMigrationRegistration(root, modulePath string, target compiledTarget, modules []*model.Module, targets map[string]compiledTarget) ([]byte, error) {
	var output textbuf.Buffer
	writeCompiledHeader(&output, target.packageName)
	output.Str("\nimport (\n\t").Quoted(modulePath + modelPackageSuffix).Byte('\n')
	aliases := make(map[string]string)
	var values []string
	for _, module := range modules {
		value := moduleVarName(module.Name)
		dependency, err := targetForCompiledModule(module, targets)
		if err != nil {
			return nil, err
		}
		if dependency.directory == target.directory {
			values = append(values, value)
			continue
		}
		alias := aliases[dependency.directory]
		if alias == "" {
			alias = "schema" + strconv.Itoa(len(aliases))
			aliases[dependency.directory] = alias
			output.Str("\t").Str(alias).Byte(' ').Quoted(modulePath + "/" + relativeTo(root, dependency.directory)).Byte('\n')
		}
		values = append(values, alias+"."+value)
	}
	output.Str(")\n\n")
	output.Str("// CompiledModules returns the modules linked by the ExaBGP migration parser.\n")
	output.Str("func CompiledModules() []*model.Module {\n\treturn []*model.Module{")
	for _, value := range values {
		output.Str(value).Byte(',')
	}
	output.Str("}\n}\n")
	return format.Source(output.Bytes())
}
