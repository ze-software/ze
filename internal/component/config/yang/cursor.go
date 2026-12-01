// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: link.go -- the immutable module set held by the readers.

package yang

import (
	"iter"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Cursor identifies one location in a linked schema. It carries ancestry
// with the traversal, so immutable declarations need no back pointers.
// The zero value is invalid. A module root is valid and has a nil Node.
type Cursor struct {
	schema *Resolved
	module *model.Module
	node   *model.Node
	parent *Cursor
}

// NodeCursor starts an isolated traversal at a detached schema fragment.
func NodeCursor(node *model.Node) Cursor {
	if node == nil {
		return Cursor{}
	}
	module := &model.Module{Name: node.Module}
	moduleRoot := Cursor{module: module}
	return Cursor{module: module, node: node, parent: &moduleRoot}
}

// ModuleRoot returns the initial cursor for the named module.
func (r *Resolved) ModuleRoot(name string) Cursor {
	module, _ := r.Module(name)
	return Cursor{schema: r, module: module}
}

// Valid reports whether the cursor identifies a node or module root.
func (c Cursor) Valid() bool { return c.module != nil }

// Node returns the immutable node, or nil for a module root.
func (c Cursor) Node() *model.Node { return c.node }

// Module returns the module whose tree contains this node. A node contributed
// by a graft can have a different namespace in Node.Module.
func (c Cursor) Module() *model.Module { return c.module }

// Parent returns the raw schema parent. A module root has no parent.
func (c Cursor) Parent() Cursor {
	if c.parent == nil {
		return Cursor{}
	}
	return *c.parent
}

// SameNode reports whether two cursors from one set identify the same member
// or module root, regardless of how their ancestry was traversed.
func (c Cursor) SameNode(other Cursor) bool {
	return c.Valid() && c.module == other.module && c.node == other.node
}

// Child returns the named direct child.
func (c Cursor) Child(name string) Cursor {
	if !c.Valid() {
		return Cursor{}
	}
	var node *model.Node
	if c.node == nil {
		node = c.module.Root(name)
	} else {
		node = c.node.Child(name)
	}
	if node == nil {
		return Cursor{}
	}
	return Cursor{schema: c.schema, module: c.module, node: node, parent: &c}
}

// DataChild returns the named data child through enclosing choices and cases.
func (c Cursor) DataChild(name string) Cursor {
	if direct := c.Child(name); isDataCursor(direct) {
		return direct
	}
	for child := range c.DataChildren() {
		if child.node.Name == name {
			return child
		}
	}
	return Cursor{}
}

// Children visits the raw members. A module visits its data, operation and
// notification tables, each in definition order.
func (c Cursor) Children() iter.Seq[Cursor] {
	return func(yield func(Cursor) bool) {
		if !c.Valid() {
			return
		}
		if c.node != nil {
			c.yieldChildren(c.node.Children, yield)
			return
		}
		for _, nodes := range [...][]*model.Node{c.module.Nodes, c.module.RPCs, c.module.Notifications} {
			if !c.yieldChildren(nodes, yield) {
				return
			}
		}
	}
}

func (c Cursor) yieldChildren(nodes []*model.Node, yield func(Cursor) bool) bool {
	for _, node := range nodes {
		if !yield(Cursor{schema: c.schema, module: c.module, node: node, parent: &c}) {
			return false
		}
	}
	return true
}

// DefinitionChildren visits children in definition order, expanding choices
// and cases. The cursors retain their actual schema ancestry.
func (c Cursor) DefinitionChildren() iter.Seq[Cursor] {
	return func(yield func(Cursor) bool) { c.walkDefinitionChildren(yield) }
}

func (c Cursor) walkDefinitionChildren(yield func(Cursor) bool) bool {
	for child := range c.Children() {
		if child.node.IsSchemaGroup() {
			if !child.walkDefinitionChildren(yield) {
				return false
			}
			continue
		}
		if !yield(child) {
			return false
		}
	}
	return true
}

// DataChildren visits data children in definition order, expanding choices
// and cases and leaving out operations and operation sections.
func (c Cursor) DataChildren() iter.Seq[Cursor] {
	return func(yield func(Cursor) bool) {
		for child := range c.DefinitionChildren() {
			if isDataCursor(child) && !yield(child) {
				return
			}
		}
	}
}

func isDataCursor(c Cursor) bool {
	return c.node != nil && !c.node.IsSchemaGroup() && !c.node.IsOperation() && !c.node.IsOperationSection()
}

func (c Cursor) isDirectory() bool {
	if !c.Valid() {
		return false
	}
	return c.node == nil || !c.node.IsLeaf() && !c.node.IsLeafList()
}

// Path returns the absolute schema path including the containing module,
// choices and cases.
func (c Cursor) Path() string {
	if !c.Valid() {
		return ""
	}
	var reversed []string
	for pos := c; pos.node != nil; pos = pos.Parent() {
		reversed = append(reversed, pos.node.Name)
	}
	var path textbuf.Buffer
	path.Byte('/').Str(c.module.Name)
	for index := len(reversed) - 1; index >= 0; index-- {
		path.Byte('/').Str(reversed[index])
	}
	return path.String()
}
