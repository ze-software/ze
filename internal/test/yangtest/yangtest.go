// Design: docs/architecture/config/yang-config-design.md -- isolated test schema inputs.

// Package yangtest prepares local schema fixtures for repository tests.
package yangtest

import (
	"maps"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	_ "github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// Source supplies one file of fixture YANG.
type Source struct {
	File string
	Text string
}

// UseModule is UseModules for a fixture containing one source file.
func UseModule(t testing.TB, file, text string) func() {
	t.Helper()
	return UseModules(t, Source{File: file, Text: text})
}

// UseModules compiles a local schema for a test of an entry point that reads
// the process schema. A failed compile is that entry point's test input. The
// caller restores the previous schema when the test ends.
func UseModules(t testing.TB, sources ...Source) func() {
	t.Helper()
	modules, err := compileSources(sources)
	return yang.UseDefaultSchemaFixture(modules, err)
}

// UsePluginModule prepares a registration's compiled module and installs the
// same independently linked declarations for a serial process-reader test.
func UsePluginModule(t testing.TB, file, text string) (*model.Module, func()) {
	t.Helper()
	module, declarations := compilePluginModule(t, file, text)
	return module, yang.UseDefaultSchemaFixture(declarations, nil)
}

// CompilePluginModule prepares a registration's compiled module without
// providing it to the process-reader test fixture.
func CompilePluginModule(t testing.TB, file, text string) *model.Module {
	t.Helper()
	module, _ := compilePluginModule(t, file, text)
	return module
}

func compilePluginModule(t testing.TB, file, text string) (*model.Module, []*model.Module) {
	t.Helper()
	declarations, err := compileSources([]Source{{File: file, Text: text}})
	if err != nil {
		t.Fatalf("compile fixture module %s: %v", file, err)
	}
	for _, module := range declarations {
		for _, source := range module.Sources {
			if source.File == file && source.Name == module.Name {
				return module, declarations
			}
		}
	}
	t.Fatalf("compiled fixture does not hold a module from %s", file)
	return nil, nil
}

func compileSources(sources []Source) ([]*model.Module, error) {
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(yang.RegisteredCompiledModules()...); err != nil {
		return nil, err
	}
	for _, source := range sources {
		if err := loader.AddModuleFromText(source.File, source.Text); err != nil {
			return nil, err
		}
	}
	modules, _, err := loader.Compile()
	return modules, err
}

// ExternalModules supplies declarations from fixture sources for the real
// external join path. It preserves the source names in diagnostics.
func ExternalModules(sources map[string]string) ([]yang.ExternalModule, error) {
	modules := make([]yang.ExternalModule, 0, len(sources))
	for _, file := range slices.Sorted(maps.Keys(sources)) {
		module, err := compiler.ExternalModuleFromText(file, sources[file])
		if err != nil {
			return nil, err
		}
		modules = append(modules, module)
	}
	return modules, nil
}
