// Design: docs/architecture/config/yang-config-design.md -- ownership of configuration roots.

package yang

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/core/opererr"
)

type rootDefinition struct {
	entry  *gyang.Entry
	module *gyang.Module
	plugin string
}

// RefuseRedefinedRoots checks that every effective config root has one
// definition in the resolved compiled-in set.
func RefuseRedefinedRoots(resolved *Resolved) error {
	return refuseRedefinedRoots(resolved, nil, nil)
}

// refuseRedefinedRoots uses one ownership census for compiled and external
// modules. The compiled schema holds its roots even when a deviation removes
// one from the joined schema. External modules claim new roots in declaration
// order so the refusal identifies the plugin that attempted to reuse one.
func refuseRedefinedRoots(compiled, joined *Resolved, declared []declaredModule) error {
	original, err := configRootDefinitions(compiled)
	if err != nil {
		return err
	}
	holders := make(map[string]rootDefinition)
	for _, name := range slices.Sorted(maps.Keys(original)) {
		if err := registerRootDefinitions(holders, original[name], ""); err != nil {
			return err
		}
	}
	if len(declared) == 0 {
		return nil
	}
	candidate, err := configRootDefinitions(joined)
	if err != nil {
		return err
	}
	for _, module := range declared {
		if err := registerRootDefinitions(holders, candidate[module.name], module.external.Plugin); err != nil {
			return err
		}
	}
	return nil
}

// configRootDefinitions records the instantiating module, including for a
// top-level data node an augment attaches under another module's choice.
func configRootDefinitions(resolved *Resolved) (map[string][]rootDefinition, error) {
	byModule := make(map[string][]rootDefinition)
	for _, name := range resolved.ConfModuleNames() {
		for _, entry := range effectiveConfigRoots(resolved.GetEntry(name)) {
			owner, err := entry.InstantiatingModule()
			if err != nil {
				return nil, fmt.Errorf("resolve the defining module of config root %q: %w", entry.Name, err)
			}
			byModule[owner] = append(byModule[owner], rootDefinition{entry: entry, module: resolved.GetModule(owner)})
		}
	}
	return byModule, nil
}

func registerRootDefinitions(holders map[string]rootDefinition, definitions []rootDefinition, plugin string) error {
	for _, definition := range definitions {
		definition.plugin = plugin
		node := definition.entry.Name
		if prior, held := holders[node]; held {
			return redefinedRootRefusal(definition, prior)
		}
		holders[node] = definition
	}
	return nil
}

// effectiveConfigRoots walks the top-level schema namespace, flattening
// choices and cases, which do not occupy a path segment in Ze config. Entries
// with ze:os remain in this census because they still declare config roots.
func effectiveConfigRoots(module *gyang.Entry) []*gyang.Entry {
	pending := []*gyang.Entry{module}
	var roots []*gyang.Entry
	for len(pending) > 0 {
		last := len(pending) - 1
		entry := pending[last]
		pending = pending[:last]
		switch {
		case entry == module, entry.IsChoice(), entry.IsCase():
			for _, name := range slices.Backward(slices.Sorted(maps.Keys(entry.Dir))) {
				pending = append(pending, entry.Dir[name])
			}
		case entry.Kind == gyang.LeafEntry, entry.Kind == gyang.DirectoryEntry:
			roots = append(roots, entry)
		}
	}
	return roots
}

func (d rootDefinition) label() string {
	return "module " + quoted(d.module.Name) + d.pluginLabel()
}

func (d rootDefinition) pluginLabel() string {
	if d.plugin == "" {
		return ""
	}
	return " of plugin " + quoted(d.plugin)
}

func redefinedRootRefusal(duplicate, owner rootDefinition) error {
	definer := owner.label()
	if owner.plugin == "" {
		definer += ", compiled into ze"
	}
	correction := "in " + duplicate.label() + ", remove the second definition of " + quoted(duplicate.entry.Name)
	if owner.module != duplicate.module && owner.entry.Kind == gyang.DirectoryEntry && owner.entry.RPC == nil {
		correction = "in " + duplicate.label() + ", replace the definition of " +
			quoted(duplicate.entry.Name) + " with: " + rootAugmentExample(owner, duplicate)
	}
	reason := "a second definition of a config root is refused: another module extends an existing root with augment"
	if duplicate.plugin != "" {
		reason = "a second definition of a config root is refused: an external module extends an existing root with augment"
	}
	return opererr.New(
		"Module "+quoted(duplicate.module.Name)+duplicate.pluginLabel()+" defines top-level node "+
			quoted(duplicate.entry.Name)+", which "+definer+" already defines",
		reason,
		correction,
	)
}

// rootAugmentExample includes schema-only choice and case segments when the
// existing root is declared under them. An augment names the schema path;
// the operator's configuration names the effective data path.
func rootAugmentExample(owner, duplicate rootDefinition) string {
	var path []string
	var imports []string
	seen := map[string]bool{duplicate.module.Name: true}
	for entry := owner.entry; entry.Parent != nil; entry = entry.Parent {
		name, err := entry.InstantiatingModule()
		if err != nil {
			return "an augment targeting the existing definition in " + owner.label()
		}
		module := entry.Modules().Modules[name]
		prefix := modulePrefix(module)
		path = append(path, prefix+":"+entry.Name)
		if !seen[name] {
			seen[name] = true
			imports = append(imports, "import "+name+" { prefix "+prefix+"; } ")
		}
	}
	slices.Reverse(path)
	return strings.Join(imports, "") + "augment " + quoted("/"+strings.Join(path, "/")) + " { ... }"
}
