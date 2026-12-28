// Design: docs/architecture/config/yang-config-design.md -- native value restrictions.
// Overview: yang_schema.go -- YANG-to-schema conversion and scalar leaf metadata.
// Related: leaf_value.go -- memberLeaf hands these facts to ValidateLeafValue.

package config

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const (
	addressModule = "ze-types"
	addressName   = "address"
)

// addressType retains the compiled leaf and its own module set for branch
// selection. A nil selector means no branch can derive from zt:address.
type addressType struct {
	leaf      yang.Cursor
	validator *yang.Validator
}

// hasAddressType keeps branch selection off unrelated writes. The compiler
// bounds union nesting. Only ValueDerivesFrom decides which branch wins.
func hasAddressType(typ *model.Type) bool {
	if typ == nil {
		return false
	}
	target := model.QualifiedName{Module: addressModule, Local: addressName}
	for i := range typ.TypedefChain {
		if typ.TypedefChain[i].Name == target {
			return true
		}
	}
	return slices.ContainsFunc(typ.Union, hasAddressType)
}

// yangValueLeaf reads one native type into the value restrictions a scalar or
// multi-valued node carries. Keeping this producer shared prevents a leaf-list
// from retaining a constraint's message while dropping the restriction itself.
func (b *schemaBuilder) yangValueLeaf(cursor yang.Cursor, path string) *LeafNode {
	entry := cursor.Node()
	node := Leaf(yangTypeToValueType(entry.Type))
	if typ := entry.Type; typ != nil && typ.Kind == model.TypeEnumeration {
		node.Enums, node.EnumHelp = b.enumFacts(entry, typ, path)
	}
	node.Format = yang.LeafValueFormat(entry, entry.Type)
	if typ := entry.Type; typ != nil {
		node.Ranges = rangeBounds(typ.Ranges)
		node.Lengths = rangeBounds(typ.Lengths)
		node.Patterns, node.PatternInverts = b.patternsFromType(entry, typ, path)
	}
	node.Constraint = yang.LeafConstraintMessages(cursor, entry.Type)
	node.Union = b.unionMembersFromType(cursor, entry.Type, path)
	if hasAddressType(entry.Type) {
		node.address = &addressType{leaf: cursor, validator: b.typeValidator()}
	}
	markDecimal64(node, entry.Type)
	return node
}

func (b *schemaBuilder) yangToMultiLeaf(cursor yang.Cursor, path string) *MultiLeafNode {
	entry := cursor.Node()
	value := b.yangValueLeaf(cursor, path)
	return &MultiLeafNode{
		Type: value.Type, Enums: value.Enums, EnumHelp: value.EnumHelp,
		Format: value.Format, Patterns: value.Patterns, PatternInverts: value.PatternInverts,
		Ranges: value.Ranges, Lengths: value.Lengths, Union: value.Union, address: value.address,
		FractionDigits: value.FractionDigits, Constraint: value.Constraint,
		ReplaceWhole: hasReplaceWholeExtension(entry),
	}
}

func (b *schemaBuilder) yangToBracketLeafList(cursor yang.Cursor, path string) *BracketLeafListNode {
	entry := cursor.Node()
	value := b.yangValueLeaf(cursor, path)
	return &BracketLeafListNode{
		Type: value.Type, Enums: value.Enums, EnumHelp: value.EnumHelp,
		Format: value.Format, Patterns: value.Patterns, PatternInverts: value.PatternInverts,
		Ranges: value.Ranges, Lengths: value.Lengths, Union: value.Union, address: value.address,
		FractionDigits: value.FractionDigits, Constraint: value.Constraint,
		Ordered:      getOrderedExtension(entry),
		rejectsEmpty: yang.RejectsEmptyLeafList(cursor),
		Ephemeral:    hasEphemeralExtension(entry),
		ReplaceWhole: hasReplaceWholeExtension(entry),
	}
}

func (b *schemaBuilder) yangToValueOrArray(cursor yang.Cursor, path string) *ValueOrArrayNode {
	entry := cursor.Node()
	value := b.yangValueLeaf(cursor, path)
	return &ValueOrArrayNode{
		Type: value.Type, ValidValues: value.Enums, EnumHelp: value.EnumHelp,
		Format: value.Format, Patterns: value.Patterns, PatternInverts: value.PatternInverts,
		Ranges: value.Ranges, Lengths: value.Lengths, Union: value.Union, address: value.address,
		FractionDigits: value.FractionDigits, Constraint: value.Constraint,
		Ordered:      getOrderedExtension(entry),
		rejectsEmpty: yang.RejectsEmptyLeafList(cursor),
		Ephemeral:    hasEphemeralExtension(entry),
		ReplaceWhole: hasReplaceWholeExtension(entry),
	}
}
