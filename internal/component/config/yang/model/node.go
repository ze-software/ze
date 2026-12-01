// Design: docs/architecture/config/yang-config-design.md -- Decided, not built: modules compiled at build time.
// Related: module.go -- the immutable compiled module.

package model

// Node holds one instantiated schema node. Module names its namespace's
// module. Origin names the declaration, which may come from a grouping in
// a different module. Config is the explicit declaration and EffectiveConfig
// includes the inheritance at this node's location in the schema.
type Node struct {
	Name            string
	Module          string
	Prefix          string // Prefix retained by the instance-identifier reader.
	Kind            NodeKind
	Origin          Origin
	Order           OrderKey
	Config          TriState
	EffectiveConfig TriState
	Mandatory       TriState
	Declared        PropertySet
	Presence        bool
	Description     string
	Units           string
	Defaults        []string
	List            *List
	When            []string
	Must            []string
	Children        []*Node
	Extensions      []Extension
	Type            *Type
}

// NodeKind classifies the YANG statement represented by a node.
type NodeKind uint8

const (
	NodeUnspecified NodeKind = iota
	NodeContainer
	NodeList
	NodeLeaf
	NodeLeafList
	NodeChoice
	NodeCase
	NodeRPC
	NodeAction
	NodeInput
	NodeOutput
	NodeNotification
	NodeAnyData
	NodeAnyXML
)

// TriState preserves the distinction between an omitted statement and an
// explicitly declared false or true value.
type TriState uint8

const (
	Unspecified TriState = iota
	False
	True
)

// PropertySet records which properties an instantiated node or deviation
// explicitly declares, including properties whose value can be zero or empty.
type PropertySet uint16

const (
	PropertyConfig PropertySet = 1 << iota
	PropertyDefault
	PropertyMandatory
	PropertyMinElements
	PropertyMaxElements
	PropertyMust
	PropertyType
	PropertyUnique
	PropertyUnits
)

// List holds the bounds and ordering of a list or leaf-list. Key and Unique
// carry the declared YANG paths on a list.
type List struct {
	Key           string
	Unique        []string
	MinElements   uint64
	MaxElements   uint64
	OrderedByUser bool
}

// Extension is a use of an extension with its declaring module resolved.
type Extension struct {
	Name          QualifiedName
	Argument      string
	HasArgument   bool
	Origin        Origin
	Substatements []Statement
}

// Statement preserves the syntax of a substatement of an extension.
type Statement struct {
	Keyword       string
	Argument      string
	HasArgument   bool
	Origin        Origin
	Substatements []Statement
}

// Deviation records operations on a single qualified target path.
type Deviation struct {
	Target     []QualifiedName
	Origin     Origin
	Order      OrderKey
	Operations []DeviationOperation
}

// DeviationOperation records the properties present on one deviate statement.
// Declared distinguishes a missing operand from an explicit zero operand.
type DeviationOperation struct {
	Kind        DeviationKind
	Origin      Origin
	Declared    PropertySet
	Config      TriState
	Defaults    []string
	Mandatory   TriState
	MinElements uint64
	MaxElements uint64
	Must        []string
	Type        *Type
	Unique      []string
	Units       string
}

// DeviationKind classifies a deviate statement.
type DeviationKind uint8

const (
	DeviationUnspecified DeviationKind = iota
	DeviationAdd
	DeviationReplace
	DeviationDelete
	DeviationNotSupported
)
