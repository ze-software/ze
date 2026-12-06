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
