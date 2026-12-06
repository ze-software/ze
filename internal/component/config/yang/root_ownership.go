// Design: docs/architecture/config/yang-config-design.md -- ownership of configuration roots.

package yang

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/opererr"
)

type rootDefinition struct {
	entry  Cursor
	module *model.Module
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
		for _, entry := range effectiveConfigRoots(resolved.ModuleRoot(name)) {
			node := entry.Node()
			module, found := resolved.Module(node.Module)
			if !found {
				return nil, errors.New("resolve the defining module of config root " + quoted(node.Name) +
					": no module named " + quoted(node.Module))
			}
			byModule[module.Name] = append(byModule[module.Name], rootDefinition{entry: entry, module: module})
		}
	}
	return byModule, nil
}

func registerRootDefinitions(holders map[string]rootDefinition, definitions []rootDefinition, plugin string) error {
	for _, definition := range definitions {
		definition.plugin = plugin
		node := definition.entry.Node().Name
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
func effectiveConfigRoots(module Cursor) []Cursor {
	pending := []Cursor{module}
	var roots []Cursor
	for len(pending) > 0 {
		last := len(pending) - 1
		entry := pending[last]
		pending = pending[:last]
		node := entry.Node()
		switch {
		case node == nil, node.IsSchemaGroup():
			for _, child := range slices.Backward(schemaChildrenByName(entry)) {
				pending = append(pending, child)
			}
			continue
		}
		//exhaustive:ignore
		switch node.Kind {
		case model.NodeLeaf, model.NodeLeafList, model.NodeContainer, model.NodeList, model.NodeRPC, model.NodeAction:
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
	correction := "in " + duplicate.label() + ", remove the second definition of " + quoted(duplicate.entry.Node().Name)
	if owner.module.Name != duplicate.module.Name && augmentableRoot(owner.entry.Node().Kind) {
		correction = "in " + duplicate.label() + ", replace the definition of " +
			quoted(duplicate.entry.Node().Name) + " with: " + rootAugmentExample(owner, duplicate)
	}
	reason := "a second definition of a config root is refused: another module extends an existing root with augment"
	if duplicate.plugin != "" {
		reason = "a second definition of a config root is refused: an external module extends an existing root with augment"
	}
	return opererr.New(
		"Module "+quoted(duplicate.module.Name)+duplicate.pluginLabel()+" defines top-level node "+
			quoted(duplicate.entry.Node().Name)+", which "+definer+" already defines",
		reason,
		correction,
	)
}

func augmentableRoot(kind model.NodeKind) bool {
	switch kind {
	case model.NodeContainer, model.NodeList:
		return true
	case model.NodeUnspecified, model.NodeLeaf, model.NodeLeafList, model.NodeChoice, model.NodeCase,
		model.NodeRPC, model.NodeAction, model.NodeInput, model.NodeOutput, model.NodeNotification,
		model.NodeAnyData, model.NodeAnyXML:
		return false
	default:
		return false
	}
}

// rootAugmentExample includes schema-only choice and case segments when the
// existing root is declared under them. An augment names the schema path;
// the operator's configuration names the effective data path.
func rootAugmentExample(owner, duplicate rootDefinition) string {
	var path []string
	var imports []string
	seen := map[string]bool{duplicate.module.Name: true}
	for entry := owner.entry; entry.Node() != nil; entry = entry.Parent() {
		node := entry.Node()
		name := node.Module
		module, found := entry.schema.Module(name)
		if !found {
			return "an augment targeting the existing definition in " + owner.label()
		}
		prefix := module.Prefix
		if prefix == "" {
			prefix = name
		}
		path = append(path, prefix+":"+node.Name)
		if !seen[name] {
			seen[name] = true
			imports = append(imports, "import "+name+" { prefix "+prefix+"; } ")
		}
	}
	slices.Reverse(path)
	return strings.Join(imports, "") + "augment " + quoted("/"+strings.Join(path, "/")) + " { ... }"
}
