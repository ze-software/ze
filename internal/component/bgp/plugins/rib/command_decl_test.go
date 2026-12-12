//go:build ze_bgp

// VALIDATES: every command commandDecls names is also a key of the dispatch
// table, so each command the plugin declares has a handler that answers it.
// PREVENTS: a declaration whose name and table key disagree: the engine would
// publish and forward a command the plugin answers with "unknown command",
// and nothing would go red (ai/rules/principles.md).

package rib

import "testing"

func TestEveryDeclaredCommandIsInTheDispatchTable(t *testing.T) {
	decls := commandDecls()
	if len(decls) == 0 {
		t.Fatal("the plugin declares no command")
	}
	for _, decl := range decls {
		if _, found := registeredCommands[decl.Name]; found {
			continue
		}
		t.Errorf("%q is declared, and the dispatch table does not name it", decl.Name)
	}
}

// VALIDATES: every command commandDecls names has its node in the bgp-rib
// command modules, and the node carries the ze:help summary every surface
// publishes for it.
// PREVENTS: a declared command the catalog lists with a blank summary, now
// that the declaration carries no summary and the node is its one source.
func TestEveryDeclaredCommandCarriesItsNodeSummary(t *testing.T) {
	decls := commandDecls()
	if len(decls) == 0 {
		t.Fatal("the plugin declares no command")
	}
	tree := ribCommandTree(t)
	for _, decl := range decls {
		commandNodeSummary(t, tree, decl.Name)
	}
}
