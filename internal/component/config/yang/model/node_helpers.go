// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: node.go -- immutable nodes and their definition order.

package model

import (
	"iter"
	"slices"
)

// Root returns the named direct member of a module.
func (m *Module) Root(name string) *Node {
	for _, roots := range [...][]*Node{m.Nodes, m.RPCs, m.Notifications} {
		if found := namedNode(roots, name); found != nil {
			return found
		}
	}
	return nil
}

// Grouping returns the module's named grouping prototype.
func (m *Module) Grouping(name string) (*Grouping, bool) {
	index := slices.IndexFunc(m.Groupings, func(group Grouping) bool { return group.Name == name })
	if index < 0 {
		return nil, false
	}
	return &m.Groupings[index], true
}

// Child returns the direct member called name, including choice and case
// nodes and operation sections.
func (n *Node) Child(name string) *Node {
	if n == nil {
		return nil
	}
	return namedNode(n.Children, name)
}

func namedNode(nodes []*Node, name string) *Node {
	for _, node := range nodes {
		if node.Name == name {
			return node
		}
	}
	return nil
}

// DataChild looks up a data child through any enclosing choices and cases.
func (n *Node) DataChild(name string) *Node {
	if child := n.Child(name); child != nil && !child.IsSchemaGroup() && !child.IsOperation() && !child.IsOperationSection() {
		return child
	}
	for child := range n.DataChildren() {
		if child.Name == name {
			return child
		}
	}
	return nil
}

// DefinitionChildren expands choices and cases in definition order. Operation
// members are included, so schema readers can select the kinds they consume.
func (n *Node) DefinitionChildren() iter.Seq[*Node] {
	return func(yield func(*Node) bool) {
		if n != nil {
			walkDefinitionChildren(n.Children, yield)
		}
	}
}

func walkDefinitionChildren(children []*Node, yield func(*Node) bool) bool {
	for _, child := range children {
		if child.IsSchemaGroup() {
			if !walkDefinitionChildren(child.Children, yield) {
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

// DataChildren visits the data members in definition order, expanding
// choices and cases.
func (n *Node) DataChildren() iter.Seq[*Node] {
	return func(yield func(*Node) bool) {
		for child := range n.DefinitionChildren() {
			switch {
			case child.IsOperation(), child.IsOperationSection():
				continue
			}
			if !yield(child) {
				return
			}
		}
	}
}

// IsSchemaGroup reports whether n groups alternatives in a schema.
func (n *Node) IsSchemaGroup() bool {
	return n != nil && (n.Kind == NodeChoice || n.Kind == NodeCase)
}

// IsOperation reports whether n names an RPC, action or notification.
func (n *Node) IsOperation() bool {
	return n != nil && (n.Kind == NodeRPC || n.Kind == NodeAction || n.Kind == NodeNotification)
}

// IsOperationSection reports whether n holds an operation's parameters.
func (n *Node) IsOperationSection() bool {
	return n != nil && (n.Kind == NodeInput || n.Kind == NodeOutput)
}

// IsLeaf reports whether n holds a single value.
func (n *Node) IsLeaf() bool { return n != nil && n.Kind == NodeLeaf }

// IsLeafList reports whether n holds a sequence of scalar values.
func (n *Node) IsLeafList() bool { return n != nil && n.Kind == NodeLeafList }

// IsList reports whether n holds list entries.
func (n *Node) IsList() bool { return n != nil && n.Kind == NodeList }

// ReadOnly reports whether n's effective config is false.
func (n *Node) ReadOnly() bool { return n != nil && n.EffectiveConfig == False }

// SingleDefaultValue returns the default when n has exactly one.
func (n *Node) SingleDefaultValue() (string, bool) {
	if values := n.DefaultValues(); len(values) == 1 {
		return values[0], true
	}
	return "", false
}

// DefaultValues returns declared defaults, or an eligible inherited type
// default. The returned values MUST remain immutable.
func (n *Node) DefaultValues() []string {
	if n == nil {
		return nil
	}
	if len(n.Defaults) != 0 {
		return n.Defaults
	}
	switch {
	case n.Type == nil, !n.Type.HasDefault:
		return nil
	}
	switch {
	case n.IsLeaf() && n.Mandatory != True, n.IsLeafList() && n.List != nil && n.List.MinElements == 0:
		return []string{n.Type.Default}
	}
	return nil
}

// Extension returns the first extension with the given qualified name.
func (n *Node) Extension(name QualifiedName) (Extension, bool) {
	if n != nil {
		for _, extension := range n.Extensions {
			if extension.Name == name {
				return extension, true
			}
		}
	}
	return Extension{}, false
}

// HasExtension reports whether the named extension is present.
func (n *Node) HasExtension(name QualifiedName) bool {
	_, found := n.Extension(name)
	return found
}
