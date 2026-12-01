// Design: docs/architecture/config/yang-config-design.md -- Decided, not built: modules compiled at build time.

// Package model contains the data shared by the YANG compiler and runtime readers.
package model

import (
	"cmp"
	"slices"
)

// Module is one compiled module. Generated code initializes the data as Go
// literals. Callers MUST treat a module and everything it references as
// immutable once it is passed to the linker. HasBody records whether the
// original module declares anything beyond its metadata, imports and
// revisions. The augment and RPC flags describe its own statements, even
// when they make no additions to the linked tree.
type Module struct {
	Name            string
	Namespace       string
	Prefix          string
	HasBody         bool
	DeclaresAugment bool
	DeclaresRPC     bool
	Organization    string
	Revision        string
	Imports         []Import
	Sources         []Source
	Nodes           []*Node
	RPCs            []*Node
	Notifications   []*Node
	Groupings       []Grouping
	Identities      []Identity
	Grafts          []Graft
	Deviations      []Deviation
	Patterns        []Pattern
}

// Import identifies the module and revision selected by an import statement.
type Import struct {
	Source   string // lexical module or submodule holding the import
	Module   string
	Prefix   string
	Revision string
}

// Source preserves the name and exact text of a module or included submodule.
type Source struct {
	Prefix   string // namespace prefix, from belongs-to for a submodule
	Name     string
	File     string
	Revision string
	Text     string
}

// QualifiedName identifies a schema node, identity, or typedef by its owning
// module and local name. Module is the module name, independent of the prefix
// used by the statement that refers to it.
type QualifiedName struct {
	Module string
	Local  string
}

// Location identifies a statement in the source inventory.
type Location struct {
	File   string
	Line   int
	Column int
}

// Origin records where a declaration was written. Module names its owner and
// Source names the module or submodule whose text contains it.
type Origin struct {
	Module   string
	Source   string
	Location Location
}

// OrderKey records the position of a statement in definition order. Position
// holds the zero-based index at each step from the source root.
type OrderKey struct {
	Module   string
	Source   string
	Position []int
}

// Compare compares two statement positions by module, source, and position.
func (key OrderKey) Compare(other OrderKey) int {
	if order := cmp.Compare(key.Module, other.Module); order != 0 {
		return order
	}
	if order := cmp.Compare(key.Source, other.Source); order != 0 {
		return order
	}
	return slices.Compare(key.Position, other.Position)
}

// Grouping holds ordered declarations used to instantiate a grouping. A use
// determines their instance namespaces and reference context.
type Grouping struct {
	Name   string
	Origin Origin
	Nodes  []*Node
}

// Identity records the direct ancestors of a declared identity.
type Identity struct {
	Name   QualifiedName
	Origin Origin
	Bases  []QualifiedName
}

// Graft adds nodes to a module-qualified path in the schema tree. Nodes are
// in statement order and carry metadata contributed by the augment.
type Graft struct {
	Target []QualifiedName
	Order  OrderKey
	Origin Origin
	Nodes  []*Node
}

// Pattern is one expression a compiled module uses. Its origin can be a
// dependency when a type inherits the pattern.
type Pattern struct {
	Expression string
	Origin     Origin
}

// SourceText returns the original module text, including its whitespace.
func (module *Module) SourceText() string {
	if len(module.Sources) == 0 {
		return ""
	}
	return module.Sources[0].Text
}
