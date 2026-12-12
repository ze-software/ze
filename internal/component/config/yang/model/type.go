// Design: docs/architecture/config/yang-config-design.md -- YANG type validation.
// Related: node.go -- compiled schema nodes.

package model

import (
	"strconv"
	"strings"
)

// Type holds the effective constraints of a resolved type. The typedef chain
// preserves the qualified names and declaration locations of the source types.
type Type struct {
	Name               string
	Kind               TypeKind
	TypedefChain       []Typedef
	Ranges             []Interval
	Lengths            []Interval
	RangeMessage       string
	LengthMessage      string
	Patterns           []PatternRef
	FractionDigits     uint8
	Enums              []Enum
	Bits               []Bit
	Union              []*Type
	Units              string
	Default            string
	HasDefault         bool
	TypedefDefaultBase *Type
	RequireInstance    bool
	Leafref            *Leafref
	Identityref        *Identityref
}

// TypeKind names a resolved YANG base type.
type TypeKind uint8

const (
	TypeUnspecified TypeKind = iota
	TypeInt8
	TypeInt16
	TypeInt32
	TypeInt64
	TypeUint8
	TypeUint16
	TypeUint32
	TypeUint64
	TypeBinary
	TypeBits
	TypeBoolean
	TypeDecimal64
	TypeEmpty
	TypeEnumeration
	TypeIdentityref
	TypeInstanceIdentifier
	TypeLeafref
	TypeString
	TypeUnion
)

// Typedef identifies a declaration in a type's derivation chain.
type Typedef struct {
	Extensions  []Extension
	Name        QualifiedName
	Origin      Origin
	Help        string
	Description string
}

// Number stores an exact signed magnitude. FractionDigits is zero for an
// integer and the decimal scale for a decimal64. Magnitude covers uint64.
type Number struct {
	Magnitude      uint64
	FractionDigits uint8
	Negative       bool
}

// String renders the exact signed magnitude in base ten, retaining the type's
// fractional digits when the bound is decimal64.
func (n Number) String() string {
	var digits [20]byte
	magnitude := string(strconv.AppendUint(digits[:0], n.Magnitude, 10))
	if fraction := int(n.FractionDigits); fraction > 0 {
		if len(magnitude) <= fraction {
			magnitude = strings.Repeat("0", fraction-len(magnitude)+1) + magnitude
		}
		point := len(magnitude) - fraction
		magnitude = magnitude[:point] + "." + magnitude[point:]
	}
	if n.Negative {
		return "-" + magnitude
	}
	return magnitude
}

// Interval is an inclusive range or length constraint.
type Interval struct {
	Min Number
	Max Number
}

// PatternRef addresses a pattern in its compiled module's table. Invert and
// ErrorMessage belong to the constraint that uses the expression.
type PatternRef struct {
	Module       string
	Index        int
	Invert       bool
	ErrorMessage string
}

// Enum carries one enumeration member in assigned value order.
type Enum struct {
	Name        string
	Value       int32
	Description string
	Help        string
	IfFeature   bool
	Origin      Origin
}

// Bit carries one declared bit and its assigned position.
type Bit struct {
	Name        string
	Position    uint32
	Description string
	IfFeature   bool
	Origin      Origin
}

// Leafref keeps the exact path text and its compiled steps. The first step is
// relative to the schema root for an absolute path and to Up ancestors of
// its context otherwise.
type Leafref struct {
	Text       string
	Origin     Origin
	Absolute   bool
	InGrouping bool
	Up         int
	Steps      []PathStep
}

// PathStep selects a qualified node and optionally its list keys.
type PathStep struct {
	Name PathName
	Keys []PathKey
}

// PathName retains the written prefix for diagnostics and grouping uses. An
// instantiated step also names the module selected by that prefix.
type PathName struct {
	Name   QualifiedName
	Prefix string
}

// PathKey selects a list entry by comparing a key to a path from current().
// Up is the count of parent steps before following Nodes from that context.
type PathKey struct {
	Name  PathName
	Up    int
	Nodes []PathName
}

// Identityref identifies the declared base of an identityref.
type Identityref struct {
	Base   QualifiedName
	Origin Origin
}
