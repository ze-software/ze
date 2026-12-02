// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: emit.go -- declarations are emitted before deviations.

package compiler

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang/model"

	"github.com/ze-software/ze/internal/component/config/yang/internal/identifier"
)

func hasDeviations(resolved *rawResolved) bool {
	set := resolved.set()
	for _, group := range [...]map[string]*gyang.Module{set.Modules.Modules, set.SubModules} {
		for _, source := range group {
			if len(source.Deviation) != 0 {
				return true
			}
		}
	}
	return false
}

// resolveBeforeDeviations reuses the oracle's exact inputs in a separate
// parser. The checked oracle stays immutable. This private view is used only
// by emission, since reference checks belong to the final linked schema.
func resolveBeforeDeviations(oracle *rawResolved) (*rawResolved, error) {
	type sourceInput struct {
		file string
		text string
	}
	set := oracle.set()
	held := set.held()
	sources := make([]*gyang.Module, 0, len(held))
	for source := range held {
		sources = append(sources, source)
	}
	slices.SortFunc(sources, func(a, b *gyang.Module) int {
		if order := cmp.Compare(a.Kind(), b.Kind()); order != 0 {
			return order
		}
		return cmp.Compare(a.FullName(), b.FullName())
	})
	loader := NewLoader()
	loader.modules.ParseOptions = set.ParseOptions
	inserted := make(map[sourceInput]bool, len(sources))
	for _, source := range sources {
		text, captured := set.texts[source]
		if !captured {
			return nil, fmt.Errorf("%s: no captured text for pre-deviation schema source %q", gyang.Source(source), source.Name)
		}
		input := sourceInput{file: emitOrigin(source).Location.File, text: text}
		if inserted[input] {
			continue
		}
		if err := loader.AddModuleFromText(input.file, input.text); err != nil {
			return nil, err
		}
		inserted[input] = true
	}
	for source := range loader.modules.held() {
		source.Deviation = nil
	}
	loader.modules.resolved = true
	if err := loader.process(); err != nil {
		return nil, fmt.Errorf("resolve pre-deviation schema: %w", err)
	}
	return &rawResolved{modules: loader.modules}, nil
}

// emitDeviations takes original deviation statements from the checked oracle.
// The selected source files on each module identify its included submodules.
func emitDeviations(oracle *rawResolved, modules []*model.Module) error {
	set := oracle.set()
	for _, module := range modules {
		for index, source := range module.Sources {
			name := source.Name
			if source.Revision != "" {
				name += "@" + source.Revision
			}
			sources := set.Modules.Modules
			if index != 0 {
				sources = set.SubModules
			}
			original := sources[name]
			if original == nil {
				return fmt.Errorf("%s: missing checked source for deviation emission", source.File)
			}
			for _, declaration := range original.Deviation {
				deviation, err := emitDeviation(declaration, module)
				if err != nil {
					return err
				}
				module.Deviations = append(module.Deviations, deviation)
			}
		}
		if len(module.Deviations) > 0 {
			module.HasBody = true
		}
	}
	return nil
}

func emitDeviation(declaration *gyang.Deviation, module *model.Module) (model.Deviation, error) {
	path, absolute := strings.CutPrefix(declaration.Name, "/")
	if !absolute {
		return model.Deviation{}, fmt.Errorf("%s: deviation target must be absolute: %q", gyang.Source(declaration), declaration.Name)
	}
	deviation := model.Deviation{Origin: emitOrigin(declaration), Order: StatementOrder(declaration)}
	for step := range strings.SplitSeq(path, "/") {
		length := identifier.ReferenceLength(step)
		switch {
		case length == 0, length != len(step):
			return model.Deviation{}, fmt.Errorf("%s: invalid deviation target step %q", gyang.Source(declaration), step)
		}
		owner := gyang.FindModuleByPrefix(declaration, nodePrefix(step))
		if owner == nil {
			return model.Deviation{}, fmt.Errorf("%s: no resolved module for deviation target step %q", gyang.Source(declaration), step)
		}
		deviation.Target = append(deviation.Target, model.QualifiedName{Module: belongingModule(owner), Local: localName(step)})
	}
	targetModule := deviation.Target[len(deviation.Target)-1].Module
	for _, deviate := range declaration.Deviate {
		operation, err := emitDeviationOperation(deviate, targetModule, module)
		if err != nil {
			return model.Deviation{}, err
		}
		deviation.Operations = append(deviation.Operations, operation)
	}
	return deviation, nil
}

func emitDeviationOperation(deviate *gyang.Deviate, targetModule string, module *model.Module) (model.DeviationOperation, error) {
	entry := gyang.ToEntry(deviate)
	operation := model.DeviationOperation{
		Origin:    emitOrigin(deviate),
		Declared:  emitDeclaredProperties(deviate.Statement()),
		Config:    emitTriState(entry.Config),
		Defaults:  slices.Clone(entry.Default),
		Mandatory: emitTriState(entry.Mandatory),
		Must:      extraArguments(entry, "must"),
		Unique:    extraArguments(entry, "unique"),
		Units:     entry.Units,
	}
	switch deviate.Name {
	case "add":
		operation.Kind = model.DeviationAdd
	case "replace":
		operation.Kind = model.DeviationReplace
	case "delete":
		operation.Kind = model.DeviationDelete
	case "not-supported":
		operation.Kind = model.DeviationNotSupported
	default:
		return model.DeviationOperation{}, fmt.Errorf("%s: unknown deviation operation %q", gyang.Source(deviate), deviate.Name)
	}
	if entry.ListAttr != nil {
		operation.MinElements = entry.ListAttr.MinElements
		operation.MaxElements = entry.ListAttr.MaxElements
	}
	if deviate.Type != nil {
		compiled, err := emitType(deviate.Type, targetModule, module)
		if err != nil {
			return model.DeviationOperation{}, err
		}
		operation.Type = compiled
	}
	return operation, nil
}
