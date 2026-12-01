// Design: docs/architecture/config/yang-config-design.md — YANG schema handling
// Related: validator_instance.go — the reference walk that reads defaults in use
// Related: module_default.go — the module notation a default is written in
// Related: ../schema_defaults.go — ApplyDefaults, the second consumer of CaseInEffect
// RFC: rfc/short/rfc7950.md -- Sections 7.6.1 and 7.9.3, defaults in use

package yang

// RFC 7950 Section 7.6.1: "The usage of the default value depends on the
// leaf's closest ancestor node in the schema tree that is not a non-presence
// container (see Section 7.5.1)" and "Otherwise, if this ancestor is a case
// node, the default value MUST be used if any node from the case exists in
// the data tree or the case node is the choice's default case, and if no
// nodes from any other case exist in the data tree."
//
// defaultInUse reports whether the default of e, absent from data, the
// children of its data parent, is in use. The data parent itself is in the
// tree, or is a non-presence container whose own use absentContainerInUse
// answered, so what remains is the choices between e and data: each case on
// the way must be the one in effect.
func defaultInUse(e Cursor, data map[string]any) bool {
	return CaseInEffect(e, data)
}

// absentContainerInUse reports whether e, absent from data, is a
// non-presence container that the reference walk enters as empty, so the
// defaults below it can be in use: a non-presence container is never the
// ancestor Section 7.6.1 tests, and every case between it and data must be
// in effect.
func absentContainerInUse(e Cursor, data map[string]any) bool {
	if !isNonPresenceContainer(e.Node()) {
		return false
	}
	return CaseInEffect(e, data)
}

// canonicalDefaults answers the defaults of a leaf or leaf-list, its own
// else its type's, each in the canonical form of the module notation it was
// written in (CanonicalModuleDefault): "0x10" is the value 16. A default the
// notation refuses is answered as written, because the schema build refuses
// the module for it.
func canonicalDefaults(e Cursor) []string {
	node := e.Node()
	defaults := node.Defaults
	if len(defaults) == 0 && node.Type != nil && node.Type.HasDefault {
		defaults = []string{node.Type.Default}
	}
	out := make([]string, 0, len(defaults))
	for _, def := range defaults {
		canonical, err := CanonicalModuleDefault(e, node.Type, def)
		if err != nil {
			canonical = def
		}
		out = append(out, canonical)
	}
	return out
}
