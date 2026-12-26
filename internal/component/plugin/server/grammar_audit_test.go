// Design: docs/architecture/cli/command-namespacing.md -- CLI command grammar gate
//
// Feeder 3 of the CLI grammar gate (ai/rules/cli.md, "Mechanical
// Enforcement"). Feeders 1 (static YANG tree, internal/le/cli/grammar/register.go) and
// 2 (plugin registration, validateCommandName) already enforce grammar on 100% of
// This in-process test locks that coverage against regression from the runtime
// side, WITHOUT booting a daemon or maintaining an all-plugins config.
//
// TestRuntimeBuiltinSurfaceGrammar walks the exact inputs the server feeds to
// loadBuiltinsWithAliases (server.go:257) -- every registered builtin RPC mapped
// through yang.WireMethodToPaths -- and re-runs grammar.CheckName on each path,
// skipping category-exempt handlers via grammar.ExemptCategory(WireMethod). This
// is the one check the live `system command list` RPC could not do: the RPC
// payload strips the wire method (command_registry.go:115-120), so exemption by
// wire-method namespace is only possible in-process.
//
// Why not a daemon-boot audit: builtins are 100% YANG-derived (command.go:53-98
// skips any handler with no YANG path) so they are a strict subset of Feeder 1's
// tree, and plugin commands are rejected at registration by Feeder 2. The merged
// runtime surface can therefore contain only conforming commands by construction;
// a boot-and-dump audit adds no catch value.

package server_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"

	// Trigger every builtin RPC init() registration, matching the composition
	// root the running daemon assembles (mirrors all_import_test.go).
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// TestRuntimeBuiltinSurfaceGrammar validates that every builtin command the daemon
// actually assembles into its dispatcher is verb-first grammar-clean.
//
// VALIDATES: Feeder 3 -- the runtime builtin assembly source (AllBuiltinRPCs x
//
//	WireMethodToPaths) has zero grammar violations, with category-exempt handlers
//	skipped by wire method (the check the RPC surface cannot perform).
//
// PREVENTS: a builtin RPC whose YANG-derived CLI path (or an alias path) drifts from
//
//	the grammar reaching the dispatcher unchecked; the exemption set silently
//	swallowing the whole surface.
func TestRuntimeBuiltinSurfaceGrammar(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	wireToPaths := yang.WireMethodToPaths(loader)

	var findings []grammar.Finding
	checked := 0
	exempt := map[string]int{}

	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		// Category-exempt handlers (bridge / wire-protocol / editor) are keyed on
		// the wire-method namespace -- available here, unavailable over the RPC.
		if cat, ok := grammar.ExemptCategory(reg.WireMethod); ok {
			exempt[cat]++
			continue
		}
		// Handlers with no YANG path are not CLI-dispatchable; loadBuiltinsWithAliases
		// skips them (command.go:80-84), so they carry no CLI grammar. Skip likewise.
		for _, path := range wireToPaths[reg.WireMethod] {
			checked++
			findings = append(findings, grammar.CheckName(path)...)
		}
	}

	for _, f := range findings {
		t.Errorf("[%s] %q: %s", f.Rule, f.Command, f.Message)
	}

	// Non-vacuous: we must have actually grammar-checked a large surface, not
	// skipped everything. The parent gate reports ~255 built-in nodes; the ~290
	// runtime figure includes aliases. A floor well below either catches a
	// wiring break (empty AllBuiltinRPCs / empty WireMethodToPaths) without being
	// brittle to the exact count.
	if checked < 100 {
		t.Fatalf("audited too few builtin command paths (%d); builtin registration or YANG map is broken", checked)
	}
	// The exemption branch must be exercised on real data. The bridge surface is
	// ONE member since 2026-09-05: `ze-meta:bgp-help`, the bridge's own word, spelled
	// the same on both sides of the line protocol. The eight BGP methods that
	// used to sit beside it answer at `send bgp <selector> <form>` and are
	// checked rather than exempt, so a floor of 2 here would demand an exemption
	// nothing is owed.
	assert.GreaterOrEqual(t, exempt["bridge"], 1,
		"bridge-exempt builtins not found; exemption path not exercised")

	t.Logf("audited %d builtin command paths; exempt: %v", checked, exempt)
}

// TestEveryPluginCommandIsItsNodePath validates that every command a
// compiled-in plugin serves is the path of a YANG node holding ze:command,
// across every module the daemon links: each builtin RPC proxying to a plugin
// command, and each command a plugin registration declares.
//
// VALIDATES: for each RPCRegistration with a PluginCommand, a ze:command node
// declares its wire method and PluginCommand is one of the CLI paths
// yang.WireMethodToPaths answers for that wire method; for each
// registry.Registration, every name in Commands is one of those node paths.
// PREVENTS: a plugin command name that is no node path (`replay-routes` behind
// `replay routes`), and a plugin command with no node at all (`show fib vpp`
// declared at Stage 1 alone): the dispatcher judges the words typed after a
// plugin command against the leaves of its node, so a command with no node
// has no grammar, every word typed after it is refused, a handler that reads
// one breaks, and help, completion and the catalog have no node to read.
func TestEveryPluginCommandIsItsNodePath(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	wireToPaths := yang.WireMethodToPaths(loader)
	nodePaths := make(map[string]bool)
	for _, paths := range wireToPaths {
		for _, path := range paths {
			nodePaths[path] = true
		}
	}

	checked := 0
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.PluginCommand == "" {
			continue // a builtin that answers without a plugin
		}
		checked++
		paths, declared := wireToPaths[reg.WireMethod]
		if !declared {
			t.Errorf("%s: the builtin proxying plugin command %q has no ze:command node; "+
				"declare the node %q with ze:command %q in the owning plugin's -cmd YANG module",
				reg.WireMethod, reg.PluginCommand, reg.PluginCommand, reg.WireMethod)
			continue
		}
		assert.True(t, slices.Contains(paths, reg.PluginCommand),
			"%s: plugin command %q is not its node path (%v)", reg.WireMethod, reg.PluginCommand, paths)
	}

	declared := 0
	for _, reg := range registry.AllWithoutYANG() {
		for _, decl := range reg.Commands {
			declared++
			if !nodePaths[decl.Name] {
				t.Errorf("plugin %q declares command %q, and no ze:command node has that path; "+
					"declare the node in the plugin's -cmd YANG module, with a leaf for each word "+
					"its handler reads, and register the builtin proxy whose PluginCommand is %q",
					reg.Name, decl.Name, decl.Name)
			}
		}
	}

	// Non-vacuous: the plugin proxies and the declarations of the RIB, the
	// routing protocols and the system plugins number well above these
	// floors; fewer means the composition root or the YANG map stopped
	// feeding this test.
	if checked < 20 {
		t.Fatalf("checked too few plugin commands (%d); builtin registration or YANG map is broken", checked)
	}
	if declared < 20 {
		t.Fatalf("checked too few declared plugin commands (%d); plugin registration is broken", declared)
	}
	t.Logf("checked %d proxied and %d declared plugin commands against their node paths", checked, declared)
}
