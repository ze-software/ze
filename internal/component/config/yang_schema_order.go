// Design: docs/architecture/config/syntax.md -- child order of a block.
// Related: yang/cursor.go -- ordered traversal with choice and case context.

package config

import "github.com/ze-software/ze/internal/component/config/yang"

// namedChild has the data name and the original schema ancestry of a child.
// The lowering keeps the latter for choice defaults.
type namedChild struct {
	name   string
	cursor yang.Cursor
}

// definitionOrder returns the data children in linker order. Cases and choices
// have already contributed their ordered children to the cursor traversal.
func definitionOrder(parent yang.Cursor) []namedChild {
	var children []namedChild
	for child := range parent.DefinitionChildren() {
		children = append(children, namedChild{name: child.Node().Name, cursor: child})
	}
	return children
}
