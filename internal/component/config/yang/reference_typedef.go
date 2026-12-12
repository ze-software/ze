// Design: docs/architecture/config/yang-config-design.md -- references on shared types.
// Related: validator_instance.go -- apply the selected branch's instance rule.
// RFC: standards/rfc/short/rfc7950.md -- Section 9.12, union member order.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// MatchingType selects the first immediate member of a union that accepts
// value. The caller can inspect its typedef chain before descending further.
func (v *Validator) MatchingType(leaf Cursor, typ *model.Type, value string) *model.Type {
	for _, member := range typ.Union {
		if v.validateLeafValue("", leaf, member, value) == nil {
			return member
		}
	}
	return nil
}

// ValueDerivesFrom reports whether a value passes through the named typedef,
// following only the selected path through nested unions.
func (v *Validator) ValueDerivesFrom(leaf Cursor, typ *model.Type, value, module, name string) bool {
	target := model.QualifiedName{Module: module, Local: name}
	for ; typ != nil; typ = v.MatchingType(leaf, typ, value) {
		for i := range typ.TypedefChain {
			if typ.TypedefChain[i].Name == target {
				return true
			}
		}
	}
	return false
}

// ReferenceForValue answers the source that judges value. A reference on
// the leaf covers every value. Otherwise the first reference encountered on
// the selected path wins, from the nearest typedef to its base.
func (v *Validator) ReferenceForValue(leaf Cursor, value string) string {
	if source := GetReferenceExtension(leaf.Node()); source != "" {
		return source
	}
	for typ := leaf.Node().Type; typ != nil; typ = v.MatchingType(leaf, typ, value) {
		for i := range typ.TypedefChain {
			if source := referenceExtension(typ.TypedefChain[i].Extensions); source != "" {
				return source
			}
		}
	}
	return ""
}

// ReferenceSources answers each distinct source the schema names, including
// those on branches for which the caller has no value yet.
func ReferenceSources(node *model.Node) []string {
	if node == nil {
		return nil
	}
	var names []string
	if source := GetReferenceExtension(node); source != "" {
		names = append(names, source)
	}
	return appendTypeSources(names, node.Type)
}

// appendTypeSources visits every declaration, even one shadowed nearer
// the leaf. The compiler bounds union nesting.
func appendTypeSources(names []string, typ *model.Type) []string {
	if typ == nil {
		return names
	}
	for i := range typ.TypedefChain {
		name := referenceExtension(typ.TypedefChain[i].Extensions)
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, branch := range typ.Union {
		names = appendTypeSources(names, branch)
	}
	return names
}
