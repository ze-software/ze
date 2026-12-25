// Design: docs/architecture/config/yang-config-design.md -- the compiled schema as a source of names
// Related: yang_schema.go -- YANGSchema, the schema that is asked

package config

import (
	"fmt"
	"slices"
)

// ListsUnder answers the names of the lists directly under the container at
// path in the compiled schema, sorted. A path is one or more names with '/'
// between them, such as "interface", whose lists are the interface kinds of this
// build. It reads the schema on each call, so a list that another module adds is
// found. Safe for concurrent use. The caller owns the result.
func ListsUnder(path string) ([]string, error) {
	schema, err := YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("lists under %q: %w", path, err)
	}
	node, err := schema.Lookup(path)
	if err != nil {
		return nil, fmt.Errorf("lists under %q: %w", path, err)
	}
	container, isContainer := node.(*ContainerNode)
	if !isContainer {
		return nil, fmt.Errorf("lists under %q: the schema node is %T, not a container", path, node)
	}
	var lists []string
	for _, child := range container.Children() {
		if container.Get(child).Kind() == NodeList {
			lists = append(lists, child)
		}
	}
	slices.Sort(lists)
	return lists, nil
}
