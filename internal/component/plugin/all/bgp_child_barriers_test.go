//go:build ze_bgp

// Design: docs/architecture/api/commands.md -- registered BGP child declaration barriers

package all

import (
	"net"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRegisteredShowBGPChildrenDoNotInheritParentAliases derives the population
// from all command registration channels and reads the aliases operators see.
// A child may declare its own summary; it must not inherit the parent's chain.
// A word after `show bgp` is only one of its child subjects, the peers are the
// subject `show bgp peer`, and bare `show bgp` declares only its `| summary`
// and `| status` views (docs/architecture/api/commands.md, Design decisions,
// the 2026-12-14 rows), so `show bgp` declares no alias and no child takes its
// aliases from `show bgp` or from the peer subject.
//
// The aliases to keep off a child are the peer subject's, `| capabilities` and
// `| statistics` (the third 2026-12-14 row). No shipped command sits below
// `show bgp peer`, so a probe child is registered there: without it nothing
// could inherit the peer subject's aliases and the check could not fail.
func TestRegisteredShowBGPChildrenDoNotInheritParentAliases(t *testing.T) {
	if own := command.AliasesForCommand("show bgp"); len(own) != 0 {
		t.Fatalf("show bgp declares no alias of its own, its views are | summary and | status: %v", own)
	}
	parent := command.AliasesForCommand("show bgp peer")
	if len(parent) < 1 {
		t.Fatalf("show bgp peer lost its own aliases: %v", parent)
	}
	for _, name := range []string{"capabilities", "statistics"} {
		if !slices.ContainsFunc(parent, func(alias command.Alias) bool { return alias.Name == name }) {
			t.Fatalf("show bgp peer lost its alias %s: %v", name, parent)
		}
	}
	const probe = "show bgp peer ac26-alias-child"
	registerBGPBarrierProbe(t, probe)
	probeDeclared := command.DeclaredForCommand(probe)
	if probeDeclared.AliasesPath == "show bgp peer" {
		t.Errorf("%s takes its aliases from show bgp peer", probe)
	}
	for _, alias := range probeDeclared.Aliases {
		for _, inherited := range parent {
			if alias.Name == inherited.Name && alias.Expansion == inherited.Expansion {
				t.Errorf("%s inherits show bgp peer alias %s: %s", probe, alias.Name, alias.Expansion)
			}
		}
	}
	paths := registeredShowBGPPaths(t)
	if !slices.Contains(paths, "show bgp peer") {
		t.Fatalf("registration population omits the peer subject %q", "show bgp peer")
	}
	if !slices.Contains(paths, probe) {
		t.Fatalf("registration population omits the probe child %q", probe)
	}
	for _, path := range paths {
		declared := command.DeclaredForCommand(path)
		if declared.AliasesPath == path {
			continue
		}
		if declared.AliasesPath == "show bgp" || declared.AliasesPath == "show bgp peer" {
			t.Errorf("%s takes its aliases from %s", path, declared.AliasesPath)
		}
	}
	for _, control := range []string{"show bgp reject-asn", "show bgp decode", "show bgp encode", "show bgp rpki"} {
		if !slices.Contains(paths, control) {
			t.Fatalf("registration population omits control %q", control)
		}
	}
	for _, path := range paths {
		declared := command.DeclaredForCommand(path)
		// A set declared on the child's own path is the child's, even when it
		// equals the parent's. Every other child is still compared with the parent.
		if declared.AliasesPath == path {
			continue
		}
		for _, alias := range declared.Aliases {
			for _, inherited := range parent {
				if alias.Name == inherited.Name && alias.Expansion == inherited.Expansion {
					t.Errorf("%s inherits show bgp peer alias %s: %s", path, alias.Name, alias.Expansion)
				}
			}
		}
	}
}

// TestRegisteredShowBGPChildShapesBlockNewBranches registers a new branch with
// no answer declarations and checks both its canonical and selector spellings.
// The declarations of `show bgp` and of `show bgp peer` must survive while the
// new branch inherits none of them.
func TestRegisteredShowBGPChildShapesBlockNewBranches(t *testing.T) {
	const path = "show bgp ac26-child detail"
	registerBGPBarrierProbe(t, path)
	for _, spelling := range []string{path, "show bgp ac26-child", "show bgp ac26-child 192.0.2.1 detail"} {
		if shape, declared := command.ShapeForCommand(spelling); declared {
			t.Errorf("%s inherits parent answer shape %s", spelling, shape)
		}
		if columns := command.ColumnsForCommand(spelling); len(columns) != 0 {
			t.Errorf("%s inherits parent columns %v", spelling, columns)
		}
		if fields := command.AddressFieldsForCommand(spelling); len(fields) != 0 {
			t.Errorf("%s inherits parent address fields %v", spelling, fields)
		}
	}
	// Both parents keep their own declarations, so the probe above has a parent
	// declaration to inherit and the boundary is what keeps it off. Bare
	// `show bgp` answers the whole BGP data, the speaker figures beside every
	// configured peer's row under "peers", and its `| summary` and `| status`
	// views answer the same named list envelope; `show bgp peer` answers the
	// peer rows as a bare list. Both are rows read against declared columns,
	// so both are `tab` (docs/architecture/api/commands.md, Design decisions,
	// the second and third 2026-12-14 rows).
	if shape, declared := command.ShapeForCommand("show bgp"); !declared || shape != command.ShapeTab {
		t.Errorf("show bgp lost its own tab shape: %s/%v", shape, declared)
	}
	if shape, declared := command.ShapeForCommand("show bgp peer"); !declared || shape != command.ShapeTab {
		t.Errorf("show bgp peer lost its own tab shape: %s/%v", shape, declared)
	}
	// A peer row holds the peer's IP under "address" and its local bind
	// address under "local-ip"; "name" is the configured peer name, never an
	// IP address (the second 2026-12-14 row), so it is not an address field.
	if fields := command.AddressFieldsForCommand("show bgp"); !slices.Equal(fields, []string{"address", "local-ip"}) {
		t.Errorf("show bgp lost its own address fields: %v", fields)
	}
	if fields := command.AddressFieldsForCommand("show bgp peer"); !slices.Equal(fields, []string{"address", "local-ip"}) {
		t.Errorf("show bgp peer lost its own address fields: %v", fields)
	}
}

// TestRegisteredShowBGPChildDeclarationsSurvivePluginWithdrawal installs a
// runtime declaration on a registered branch, withdraws it, then registers it
// again. The owner's values win while present; withdrawal exposes the branch
// floor rather than the parent declarations.
func TestRegisteredShowBGPChildDeclarationsSurvivePluginWithdrawal(t *testing.T) {
	const path = "show bgp ac26-lifecycle"
	const owner = "ac26-runtime-child"
	registerBGPBarrierProbe(t, path)
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })
	for range 2 {
		if err := command.RegisterPluginShapes(owner, []command.PluginShape{{
			Command: path, Shape: command.ShapeMap,
			Columns: []string{"probe-address", "probe-state"}, AddressFields: []string{"probe-address"},
		}}); err != nil {
			t.Fatal(err)
		}
		if shape, declared := command.ShapeForCommand(path); !declared || shape != command.ShapeMap {
			t.Errorf("registered child shape = %s/%v, want map/true", shape, declared)
		}
		if columns := command.ColumnsForCommand(path); len(columns) != 1 || !slices.Equal(columns[0], command.ColumnOrder{"probe-address", "probe-state"}) {
			t.Errorf("registered child columns = %v", columns)
		}
		if fields := command.AddressFieldsForCommand(path); !slices.Equal(fields, []string{"probe-address"}) {
			t.Errorf("registered child address fields = %v", fields)
		}
		command.UnregisterPluginShapes(owner)
		if _, declared := command.ShapeForCommand(path); declared {
			t.Error("withdrawn child shape inherited show bgp")
		}
		if columns := command.ColumnsForCommand(path); len(columns) != 0 {
			t.Errorf("withdrawn child inherited columns %v", columns)
		}
		if fields := command.AddressFieldsForCommand(path); len(fields) != 0 {
			t.Errorf("withdrawn child inherited address fields %v", fields)
		}
	}
}

// registeredShowBGPPaths joins handlers with all their model spellings, local
// handlers, streaming registrations and compiled plugin declarations. No one
// channel is a complete command inventory.
func registeredShowBGPPaths(t *testing.T) []string {
	t.Helper()
	schema, err := yang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	wireToPaths := yang.WireMethodToPaths(schema)
	paths := make(map[string]bool)
	add := func(path string) {
		if strings.HasPrefix(path, "show bgp ") {
			paths[path] = true
		}
	}
	for _, registration := range plugindispatch.AllBuiltinRPCs() {
		for _, path := range wireToPaths[registration.WireMethod] {
			add(path)
		}
	}
	for _, path := range plugindispatch.StreamingPrefixes() {
		add(path)
	}
	for _, registration := range command.ListLocal() {
		add(registration.Path)
	}
	registrations := registry.All()
	for i := range registrations {
		for j := range registrations[i].Commands {
			declaration := &registrations[i].Commands[j]
			add(declaration.Name)
		}
	}
	result := make([]string, 0, len(paths))
	for path := range paths {
		result = append(result, path)
	}
	slices.Sort(result)
	return result
}

// registerBGPBarrierProbe adds a command without changing the shipping plugin
// population after this test. These tests cannot run in parallel with another
// test that changes the process-wide plugin registry.
func registerBGPBarrierProbe(t *testing.T, path string) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	if err := registry.Register(registry.Registration{
		Name: "ac26-child-probe", Description: "BGP child barrier probe",
		RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
		Commands: []rpc.CommandDecl{{Name: path}},
	}); err != nil {
		t.Fatal(err)
	}
}
