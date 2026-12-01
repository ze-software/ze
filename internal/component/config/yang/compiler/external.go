// Design: docs/architecture/config/yang-config-design.md -- joining an external plugin's module.

package compiler

import (
	"errors"
	"fmt"
	"sync/atomic"

	gyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

var externalCompileCalls atomic.Uint64

// ExternalCompileCalls returns the count of external candidate compilations.
func ExternalCompileCalls() uint64 { return externalCompileCalls.Load() }

// CompileExternal compiles the declared modules and loads only built-in text
// addressed by their import and include closures. Dependencies already passed
// the source checks at generation. Runtime Join checks the combined graph.
func CompileExternal(base *configyang.Resolved, externals []configyang.ExternalModule) ([]configyang.CompiledExternalModule, error) {
	if len(externals) == 0 {
		return nil, nil
	}
	externalCompileCalls.Add(1)
	parsed := make([]*gyang.Module, 0, len(externals))
	candidates := make([]configyang.CompiledExternalModule, 0, len(externals))
	for _, external := range externals {
		module, err := parseExternal(external)
		if err != nil {
			if earlier := configyang.CheckExternalDeclarations(base, candidates); earlier != nil {
				return nil, earlier
			}
			return nil, err
		}
		parsed = append(parsed, module)
		candidates = append(candidates, configyang.CompiledExternalModule{
			Declaration: external,
			Module:      &model.Module{Name: module.Name, Namespace: module.Namespace.Name},
		})
	}
	if err := configyang.CheckExternalDeclarations(base, candidates); err != nil {
		return nil, err
	}
	return compileExternalUnit(base, candidates, parsed)
}

// compileExternalUnit resolves a closed compile unit. A failed unit is tried
// per member only if the compiler cannot attribute its original refusal.
func compileExternalUnit(base *configyang.Resolved, candidates []configyang.CompiledExternalModule, parsed []*gyang.Module) ([]configyang.CompiledExternalModule, error) {
	loader := NewLoader()
	if err := loadExternalClosure(loader, base, candidates, parsed); err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		external := candidate.Declaration
		if err := loader.AddModuleFromText(externalFile(external), external.Text); err != nil {
			return nil, configyang.RefuseExternalModule(external, err)
		}
	}
	for index, external := range parsed {
		if err := loader.checkKnownDependencies(external); err != nil {
			return nil, configyang.RefuseExternalModule(candidates[index].Declaration, err)
		}
	}
	raw, err := loader.resolveRaw()
	var emitted []*model.Module
	if err == nil {
		emitted, err = emitRaw(raw)
	}
	if err != nil {
		if len(candidates) == 1 {
			return nil, configyang.RefuseExternalModule(candidates[0].Declaration, err)
		}
		if owner, found := failingExternal(loader, candidates, err); found {
			return nil, configyang.RefuseExternalModule(owner, err)
		}
		for index := range candidates {
			// A singleton does not retry.
			_, aloneErr := compileExternalUnit(base, candidates[index:index+1], parsed[index:index+1])
			if aloneErr != nil {
				return nil, aloneErr
			}
		}
		return nil, configyang.RefuseExternalTogether(candidates, err)
	}
	byName := make(map[string]*model.Module, len(emitted))
	for _, module := range emitted {
		byName[module.Name] = module
	}
	result := make([]configyang.CompiledExternalModule, 0, len(candidates))
	for _, candidate := range candidates {
		module := byName[candidate.Module.Name]
		if module == nil {
			return nil, configyang.RefuseExternalModule(candidate.Declaration, errors.New("declared module is absent from the compiler output"))
		}
		result = append(result, configyang.CompiledExternalModule{Declaration: candidate.Declaration, Module: module})
	}
	return result, nil
}

// checkKnownDependencies keeps the selected external unit closed before
// goyang can try to read a missing import or include from the process directory.
func (l *Loader) checkKnownDependencies(module *gyang.Module) error {
	for _, included := range module.Include {
		if l.modules.SubModules[included.Name] == nil {
			return fmt.Errorf("no such submodule: %s", included.Name)
		}
	}
	for _, imported := range module.Import {
		if l.modules.Modules.Modules[imported.Name] == nil {
			return fmt.Errorf("no such module: %s", imported.Name)
		}
	}
	return nil
}

// loadExternalClosure walks the import edges of already compiled modules.
// Includes are represented by the exact source texts on their owning module.
func loadExternalClosure(loader *Loader, base *configyang.Resolved, externals []configyang.CompiledExternalModule, parsed []*gyang.Module) error {
	selected := make(map[string]bool, len(externals))
	var pending []string
	for index, candidate := range externals {
		selected[candidate.Module.Name] = true
		for _, imported := range parsed[index].Import {
			pending = append(pending, imported.Name)
		}
	}
	type sourceInput struct{ file, text string }
	loaded := make(map[sourceInput]bool)
	patterns := make(compiledPatterns)
	for index := 0; index < len(pending); index++ {
		name := pending[index]
		if selected[name] {
			continue
		}
		selected[name] = true
		module, available := base.Module(name)
		if !available {
			// The parser reports the unresolved import at its declaration.
			continue
		}
		for _, imported := range module.Imports {
			pending = append(pending, imported.Module)
		}
		for _, source := range module.Sources {
			if source.Text == "" && source.Name == name {
				source, _ = base.ModuleSource(name)
			}
			input := sourceInput{source.File, source.Text}
			if loaded[input] {
				continue
			}
			if err := loader.AddModuleFromText(source.File, source.Text); err != nil {
				return fmt.Errorf("reload YANG module %s: %w", source.Name, err)
			}
			loaded[input] = true
		}
		for i, record := range module.Patterns {
			if re, ok := base.Pattern(name, i); ok {
				patterns[record.Expression] = re
			}
		}
	}
	loader.modules.markJudged(patterns)
	return nil
}
