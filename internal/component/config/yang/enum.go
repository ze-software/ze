// Design: docs/architecture/config/yang-config-design.md -- enumeration values and their help.

package yang

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/suggest"
)

// EnumValues returns the sorted names of an enumeration at a schema path.
// The first segment names a configuration root or an operation. List
// selectors are ignored, as they are in the validator's schema walk.
// Call only after init has registered the built-in modules.
func EnumValues(path string) ([]string, error) {
	schema, err := DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("load the YANG model: %w", err)
	}
	parts := strings.Split(path, "/")
	if parts[0] == "" {
		return nil, fmt.Errorf("resolve %q in the YANG model: the path names no section", path)
	}

	resolved := false
	for _, module := range schema.ModuleNames() {
		cursor := schema.ModuleRoot(module)
		for _, part := range parts {
			name, _, _ := strings.Cut(part, "[")
			cursor = cursor.Child(name)
			if !cursor.Valid() {
				break
			}
		}
		leaf := cursor.Node()
		if leaf == nil {
			continue
		}
		resolved = true
		switch {
		case leaf.Type == nil, leaf.Type.Kind != model.TypeEnumeration:
			continue
		}
		if len(leaf.Type.Enums) == 0 {
			return nil, fmt.Errorf("%s declares no enumeration value in the YANG model", path)
		}
		names := enumNamesInValueOrder(leaf.Type)
		slices.Sort(names)
		return names, nil
	}
	if resolved {
		return nil, fmt.Errorf("%s is not an enumeration in the YANG model", path)
	}
	return nil, fmt.Errorf("resolve %s in the YANG model: no loaded module declares that path", path)
}

// EnumNamesDeclared returns the names in the order of the values RFC 7950
// assigns them. The compiler preserves the base values of a restricted enum.
func EnumNamesDeclared(node *model.Node) ([]string, error) {
	switch {
	case node == nil, node.Type == nil:
		return nil, fmt.Errorf("%w: entry declares no type statement", ErrEnumValue)
	}
	return EnumNamesDeclaredOf(node, node.Type)
}

// EnumNamesDeclaredOf returns the enumeration's names in value order. typ
// is the leaf's own type or a member of its union.
func EnumNamesDeclaredOf(node *model.Node, typ *model.Type) ([]string, error) {
	isEnumeration := node != nil && node.Type != nil && typ != nil && typ.Kind == model.TypeEnumeration
	if !isEnumeration {
		return nil, fmt.Errorf("%w: no type statement of the entry resolves to this enumeration", ErrEnumValue)
	}
	return enumNamesInValueOrder(typ), nil
}

func enumNamesInValueOrder(typ *model.Type) []string {
	names := make([]string, 0, len(typ.Enums))
	for _, member := range typ.Enums {
		names = append(names, member.Name)
	}
	return names
}

// EnumValuesOf returns the enumeration's accepted names and help text in
// assigned value order, for a validation refusal.
func EnumValuesOf(leaf *model.Node, typ *model.Type) []suggest.Value {
	names, _ := EnumNamesDeclaredOf(leaf, typ)
	help := EnumValueSummaries(leaf)
	values := make([]suggest.Value, 0, len(names))
	for _, name := range names {
		values = append(values, suggest.Value{Name: name, Help: help[name]})
	}
	return values
}

// EnumValueSummaries returns the help each accepted value declares. When a
// union lists the same value more than once, the first written summary wins.
// The emitter follows typedefs and preserves help in the linked member.
func EnumValueSummaries(node *model.Node) map[string]string {
	switch {
	case node == nil, node.Type == nil:
		return nil
	}
	summaries := make(map[string]string)
	collectCompiledEnumSummaries(node.Type, summaries)
	if len(summaries) == 0 {
		return nil
	}
	return summaries
}

func collectCompiledEnumSummaries(typ *model.Type, summaries map[string]string) {
	for _, member := range typ.Enums {
		if member.Help == "" {
			continue
		}
		if _, exists := summaries[member.Name]; !exists {
			summaries[member.Name] = member.Help
		}
	}
	for _, member := range typ.Union {
		collectCompiledEnumSummaries(member, summaries)
	}
}

// EnumValueNames returns the sorted, deduplicated values a leaf renders.
// A union's immediate enumeration members all contribute to completion.
func EnumValueNames(node *model.Node) []string {
	switch {
	case node == nil, node.Type == nil:
		return nil
	}
	if node.Type.Kind == model.TypeEnumeration {
		names := enumNamesInValueOrder(node.Type)
		slices.Sort(names)
		return names
	}
	var names []string
	for _, member := range node.Type.Union {
		if member.Kind == model.TypeEnumeration {
			for _, value := range member.Enums {
				names = append(names, value.Name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// ErrEnumValue marks an enumeration whose assigned values break RFC 7950.
var ErrEnumValue = errors.New("YANG enum value invalid")
