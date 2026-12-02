// Design: docs/architecture/config/yang-config-design.md — YANG schema handling
// Related: loader_grammar.go — parsePathArg fills leafrefPath
// Related: validator_reference.go — the leafref, identityref and instance-identifier checks
// RFC: standards/rfc/short/rfc7950.md -- Sections 9.9, 9.13 and 14, reference paths

package compiler

import (
	"strings"

	"github.com/openconfig/goyang/pkg/yang"
)

// leafrefPath is a parsed leafref path-arg. up is the count of "../" before
// the first step of a relative path, and zero for an absolute path, which
// the grammar never lets open with "../".
type leafrefPath struct {
	up    int
	steps []pathStep
}

// pathStep is one node-identifier of a path, with the predicates that select
// list entries by key.
type pathStep struct {
	node string // node-identifier as written: "name" or "prefix:name"
	keys []pathKey
}

// pathKey is one path-predicate: "[node = current()/../x/y]". up counts the
// ".." after current(), nodes are the node-identifiers after them.
type pathKey struct {
	node  string
	up    int
	nodes []string
}

// localName strips the prefix from a node-identifier. Ze's config data is
// keyed by local names alone, so a step matches a node by its local name.
func localName(nodeID string) string {
	if _, local, found := strings.Cut(nodeID, ":"); found {
		return local
	}
	return nodeID
}

// nodePrefix answers the prefix of a node-identifier, "" when it has none.
func nodePrefix(nodeID string) string {
	if prefix, _, found := strings.Cut(nodeID, ":"); found {
		return prefix
	}
	return ""
}

// pathStatement answers the type statement that writes the path of typ, one
// leafref type of leaf: the statement holding the path substatement, reached
// from leaf's own type statement through union members and the typedefs each
// names, or, when a deviation gave leaf its type, from the deviate's type
// statement. It answers nil when neither holds typ.
func pathStatement(leaf *yang.Entry, typ *yang.YangType) *yang.Type {
	var stmt *yang.Type
	switch node := leaf.Node.(type) {
	case *yang.Leaf:
		stmt = node.Type
	case *yang.LeafList:
		stmt = node.Type
	}
	if found := findPathStatement(stmt, typ); found != nil {
		return found
	}
	return deviationStatement(leaf, typ)
}

// RFC 7950 Section 7.20.3.2: "The argument "replace" replaces properties of
// the target node."
//
// deviationStatement answers the statement that writes the path of typ under
// the type substatement of a deviate in any loaded module or submodule.
// goyang copies a deviate's type onto the target entry, so the deviate that
// gave leaf typ is found by identity, and its module is the one the path is
// written in. goyang copies the type of an "add" deviate as it does a
// "replace" one, so both are searched: the path is resolved in the module
// that wrote it, whichever keyword carried it.
func deviationStatement(leaf *yang.Entry, typ *yang.YangType) *yang.Type {
	modules := leaf.Modules()
	for _, set := range []map[string]*yang.Module{modules.Modules, modules.SubModules} {
		for _, mod := range set {
			if found := moduleDeviationStatement(mod, typ); found != nil {
				return found
			}
		}
	}
	return nil
}

// moduleDeviationStatement answers the statement under one of mod's deviate
// type substatements that writes the path of typ.
func moduleDeviationStatement(mod *yang.Module, typ *yang.YangType) *yang.Type {
	for _, deviation := range mod.Deviation {
		for _, deviate := range deviation.Deviate {
			if found := findPathStatement(deviate.Type, typ); found != nil {
				return found
			}
		}
	}
	return nil
}

// findPathStatement answers the statement under t that writes the path of
// typ. goyang shares a union member's YangType between the union statement
// and every type that copies it, so typ is found by identity. The recursion
// is bounded by the union nesting and typedef chain of the loaded modules,
// which goyang resolved without a loop.
func findPathStatement(t *yang.Type, typ *yang.YangType) *yang.Type {
	if t == nil {
		return nil
	}
	if t.YangType == typ {
		return pathDefinition(t)
	}
	for _, member := range t.Type {
		if found := findPathStatement(member, typ); found != nil {
			return found
		}
	}
	return findPathStatement(typedefStatement(t), typ)
}

// pathDefinition answers the statement that holds the path t's type
// carries: t itself when it writes one, otherwise the type statement of the
// typedef t names, followed down the typedef chain.
func pathDefinition(t *yang.Type) *yang.Type {
	for t != nil && t.Path == nil {
		t = typedefStatement(t)
	}
	return t
}

// typedefStatement answers the type statement of the typedef t names, and
// nil when t names a built-in type.
func typedefStatement(t *yang.Type) *yang.Type {
	if t.YangType == nil {
		return nil
	}
	base := t.YangType.Base
	if base == t {
		return nil
	}
	return base
}

// belongingModule answers the name of the module whose namespace mod's
// definitions carry: its own, or for a submodule the module it belongs to.
func belongingModule(mod *yang.Module) string {
	if mod.BelongsTo != nil {
		return mod.BelongsTo.Name
	}
	return mod.Name
}
