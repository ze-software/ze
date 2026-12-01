// Design: docs/architecture/config/syntax.md — the child order of a block
// Related: yang/definition_order.go -- the shared traversal of YANG statements
//
// The order of a block's children, which every printer of the configuration
// follows because it ranges the Children() the converter built.

package config

import (
	"fmt"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// namedChild pairs a child entry with its effective name under the parent
// node. A choice and its cases are transparent at the data layer, so a data
// node inside a case is named as a child of the block that holds the choice.
// The case is not lost: the entry keeps its parent chain through the case and
// the choice, and the converter records it (choiceMembers.record) so
// ApplyDefaults can tell which case is in effect.
type namedChild struct {
	name  string
	entry *gyang.Entry
}

// definitionOrder answers the data children of the block entry in YANG
// definition order (docs/architecture/config/syntax.md, "Child order"), every
// choice and case flattened to the data nodes they hold:
//
//   - a child declared in the block takes its statement's position;
//   - a `uses` is expanded at its position, in the grouping's own order, and a
//     `uses` inside the grouping the same way;
//   - a `choice` is expanded at its position, its cases in source order and
//     each case's nodes in source order;
//   - the children an `augment` added follow the block's own, augment by
//     augment in module and source order, each in its statement order.
//
// goyang's Entry.Dir is a map, so the order is rebuilt from the statements the
// entries keep: goyang leaves Entry.Uses empty unless ParseOptions.StoreUses is
// set, which Ze never sets, and a child merged through `uses` keeps the Node
// of its statement inside the grouping. Every fact the order reads is module
// text (statement order, module names), so two module sets order the children
// they share the same way, whatever was registered or joined.
//
// A child the walk cannot place, one no statement of the block, of a grouping
// it uses or of an augment of it declares, has no position to print at. It is
// recorded as a schema build error naming its path, and left out: the build
// that fails on it answers no schema at all.
func (b *schemaBuilder) definitionOrder(entry *gyang.Entry, path string) []namedChild {
	var children []namedChild
	unplaced := yang.WalkDataChildrenInDefinitionOrder(entry, func(name string, child *gyang.Entry) {
		children = append(children, namedChild{name: name, entry: child})
	})
	for _, name := range unplaced {
		b.recordSchemaBuildError(entry.Node, fmt.Errorf(
			"at %s: YANG node %q has no definition position: no statement of its block, "+
				"of a grouping the block uses or of an augment of the block declares it, "+
				"so the printers have no place for it; report the module that adds it, "+
				"since every node goyang builds from module text has one",
			AppendPath(path, name), name))
	}
	return children
}
