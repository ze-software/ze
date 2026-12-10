// VALIDATES: spec-ospf-13 plugin-self-containment (owner half) -- the OSPF command schema
// owned by this component declares every `show ospf ...` and `clear ospf ...` command
// token. The central show/clear schemas assert the SAME tokens are ABSENT (the central-guard
// half, in internal/component/cmd/{show,clear}/yang/self_containment_test.go), so removing the
// OSPF plugin removes the whole subtree with no dangling, handler-less CLI node.
// PREVENTS: the owner schema silently losing a command token (leaving a registered CLI verb
// with no schema node) while the central guard still passes -- both halves must hold together.
package yang

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
)

func TestOSPFCmdSchemaOwnsShowOSPF(t *testing.T) {
	want := []string{
		`ze:command "ze-ospf:show-ospf";`,
		`ze:command "ze-ospf:show-instance";`,
		`ze:command "ze-ospf:show-graceful-restart";`,
		`ze:command "ze-ospf:show-segment-routing";`,
		`ze:command "ze-ospf:show-neighbor";`,
		`ze:command "ze-ospf:show-interface";`,
		`ze:command "ze-ospf:show-database";`,
		`ze:command "ze-ospf:show-database-router-information";`,
		`ze:command "ze-ospf:show-te-database";`,
		`ze:command "ze-ospf:show-route";`,
		`ze:command "ze-ospf:show-route-fast-reroute";`,
		`ze:command "ze-ospf:show-virtual-links";`,
		`ze:command "ze-ospf:show-border-routers";`,
		`ze:command "ze-ospf:show-spf";`,
		`ze:command "ze-ospf:show-ldp-sync";`,
	}
	for _, tok := range want {
		if !strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema is missing show command %q (owner half of plugin-self-containment; see ai/rules/plugins.md)", tok)
		}
	}
	retired := []string{
		`ze:command "ze-ospf:show-database-router";`,
		`ze:command "ze-ospf:show-database-network";`,
		`ze:command "ze-ospf:show-database-summary";`,
		`ze:command "ze-ospf:show-database-asbr-summary";`,
		`ze:command "ze-ospf:show-database-external";`,
		`ze:command "ze-ospf:show-database-nssa-external";`,
		`ze:command "ze-ospf:show-database-opaque-link";`,
		`ze:command "ze-ospf:show-database-opaque-area";`,
		`ze:command "ze-ospf:show-database-opaque-as";`,
	}
	for _, tok := range retired {
		if strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema still declares retired LSA-type command %q (moved onto | limit type)", tok)
		}
	}
}

// TestNewCommandsDiscoverable / TestV3NewCommandsDiscoverable: spec-ospf-ext-14 R-4 and
// spec-cli-command-rationalization-families AC-1 -- every surviving IPv4 and IPv6 command
// self-documents its dispatch key in the owner schema, and every retired detail/scope/
// extended/duplicate subcommand token is absent.
func TestNewCommandsDiscoverable(t *testing.T) {
	want := []string{
		`ze:command "ze-ospf:show-database";`,
		`ze:command "ze-ospf:show-spf";`,
		`ze:command "ze-ospf:show-neighbor";`,
		`ze:command "ze-ospf:show-interface";`,
		`ze:command "ze-ospf:debug-inject";`,
		`ze:command "ze-ospf:debug-inject-enable";`,
		`ze:command "ze-ospf:debug-inject-disable";`,
	}
	for _, tok := range want {
		if !strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema is missing surviving IPv4 command %q (spec-ospf-ext-14 discoverability)", tok)
		}
	}
	retired := []string{
		`ze:command "ze-ospf:show-database-opaque-area-detail";`,
		`ze:command "ze-ospf:show-database-opaque-as-detail";`,
		`ze:command "ze-ospf:show-database-opaque-link-detail";`,
		`ze:command "ze-ospf:show-spf-detail";`,
		`ze:command "ze-ospf:show-neighbor-detail";`,
		`ze:command "ze-ospf:show-interface-detail";`,
	}
	for _, tok := range retired {
		if strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema still declares retired IPv4 detail command %q (moved onto | recursive)", tok)
		}
	}
}

func TestV3NewCommandsDiscoverable(t *testing.T) {
	want := []string{
		`ze:command "ze-ospf:show-ipv6";`,
		`ze:command "ze-ospf:show-ipv6-interface";`,
		`ze:command "ze-ospf:show-ipv6-graceful-restart";`,
		`ze:command "ze-ospf:show-ipv6-segment-routing";`,
		`ze:command "ze-ospf:show-ospfv3-database";`,
		`ze:command "ze-ospf:show-ospfv3-database-router-information";`,
		`ze:command "ze-ospf:show-ospfv3-instance";`,
		`ze:command "ze-ospf:show-ospfv3-neighbor";`,
		`ze:command "ze-ospf:show-ospfv3-spf";`,
		`ze:command "ze-ospf:show-ospfv3-route";`,
		`ze:command "ze-ospf:debug-ospfv3-inject";`,
	}
	for _, tok := range want {
		if !strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema is missing surviving IPv6 command %q (spec-ospf-ext-14 discoverability)", tok)
		}
	}
	retired := []string{
		`ze:command "ze-ospf:show-ospfv3-database-detail";`,
		`ze:command "ze-ospf:show-ospfv3-database-router-detail";`,
		`ze:command "ze-ospf:show-ospfv3-database-scope-link";`,
		`ze:command "ze-ospf:show-ospfv3-database-scope-area";`,
		`ze:command "ze-ospf:show-ospfv3-database-scope-as";`,
		`ze:command "ze-ospf:show-ospfv3-database-extended";`,
		`ze:command "ze-ospf:show-ospfv3-database-segment-routing";`,
		`ze:command "ze-ospf:show-ospfv3-neighbor-detail";`,
		`ze:command "ze-ospf:show-ospfv3-interface-detail";`,
		`ze:command "ze-ospf:show-ospfv3-spf-detail";`,
	}
	for _, tok := range retired {
		if strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema still declares retired IPv6 command %q", tok)
		}
	}
}

// ospfv3AddressFamilyNames are the four values the address-family keyword
// admits: the names the ospf address-family config spells (multiaf.go afName*).
var ospfv3AddressFamilyNames = []string{"ipv4-multicast", "ipv4-unicast", "ipv6-multicast", "ipv6-unicast"}

// ospfCmdTree builds the command tree of the embedded modules plus this
// package's command module, so the assertions read the module a reviewer can
// open rather than whatever else the binary registered.
func ospfCmdTree(t *testing.T) *command.Node {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions), "load the embedded modules")
	require.NoError(t, loader.AddModuleFromText("ze-ospf-cmd", ZeOSPFCmd.SourceText()), "load the OSPF command module")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve the OSPF command module")
	return configyang.BuildCommandTree(schema)
}

// addressFamilyDef answers the address-family definition node declares, or
// fails the test naming the path that lacks it.
func addressFamilyDef(t *testing.T, node *command.Node, path string) command.ArgDef {
	t.Helper()
	for _, def := range node.ArgDefs {
		if def.Name() == "address-family" {
			return def
		}
	}
	t.Fatalf("%q declares no address-family leaf", path)
	return command.ArgDef{}
}

// TestOSPFCommandSchemaCarriesAddressFamily: spec-cli-command-rationalization-families
// AC-1 and spec-ospfv3-views-every-address-family AC-3/AC-6.
// VALIDATES: ZERO `show ospf*` command nodes declare an `address-family` YANG leaf
// (narrowing moved onto `| limit address-family <af>`), retired OSPFv3 subcommand nodes
// are absent, `show ospf ipv6 route` binds `ze-ospf:show-ospfv3-route`, `debug ipv6 ospf
// inject lsa` retains the `address-family` modifier group with all four config spellings,
// the two AF listings take no keyword, and the `address-family` enumeration accepts all
// four valid values and refuses `bogus` naming all four.
// METHOD: build the command tree from the module, walk every `show ospf*` node, inspect
// surviving and retired paths, and validate the four AF spellings and `bogus`.
func TestOSPFCommandSchemaCarriesAddressFamily(t *testing.T) {
	root := ospfCmdTree(t)

	// Walk the entire `show ospf` subtree and verify ZERO nodes declare an address-family leaf.
	showOSPF := command.FindNode(root, []string{"show", "ospf"})
	require.NotNil(t, showOSPF, "the module declares no show ospf subtree")
	var walkShowOSPF func(path string, node *command.Node)
	walkShowOSPF = func(path string, node *command.Node) {
		for _, def := range node.ArgDefs {
			assert.NotEqual(t, "address-family", def.Name(), "%q must not carry an address-family YANG leaf (moved onto | limit address-family)", path)
		}
		for _, child := range node.Children {
			walkShowOSPF(path+" "+child.Name, child)
		}
	}
	walkShowOSPF("show ospf", showOSPF)

	survivingViews := []string{
		"show ospf ipv6 interface",
		"show ospf ipv6 graceful-restart",
		"show ospf ipv6 segment-routing",
		"show ospf ipv6 database",
		"show ospf ipv6 database router-information",
		"show ospf ipv6 neighbor",
		"show ospf ipv6 spf",
		"show ospf ipv6 route",
		"show ospf database router-information",
	}
	for _, path := range survivingViews {
		t.Run(path, func(t *testing.T) {
			node := command.FindNode(root, strings.Fields(path))
			require.NotNil(t, node, "the module declares no %q command", path)
			require.NotEmpty(t, node.WireMethod, "%q is not a command", path)
			for _, def := range node.ArgDefs {
				assert.NotEqual(t, "address-family", def.Name(), "%q must not declare an address-family YANG leaf", path)
			}
		})
	}

	retiredViews := []string{
		"show ospf ipv6 interface detail",
		"show ospf ipv6 database detail",
		"show ospf ipv6 database router detail",
		"show ospf ipv6 database scope link",
		"show ospf ipv6 database scope area",
		"show ospf ipv6 database scope as",
		"show ospf ipv6 database extended",
		"show ospf ipv6 database segment-routing",
		"show ospf ipv6 neighbor detail",
		"show ospf ipv6 spf detail",
	}
	for _, path := range retiredViews {
		t.Run("retired "+path, func(t *testing.T) {
			assert.Nil(t, command.FindNode(root, strings.Fields(path)), "retired command %q must be absent from ze-ospf-cmd.yang", path)
		})
	}

	t.Run("show ospf ipv6 route wire method", func(t *testing.T) {
		node := command.FindNode(root, strings.Fields("show ospf ipv6 route"))
		require.NotNil(t, node)
		assert.Equal(t, "ze-ospf:show-ospfv3-route", node.WireMethod)
	})

	t.Run("debug ipv6 ospf inject lsa", func(t *testing.T) {
		group := command.FindNode(root, strings.Fields("debug ipv6 ospf inject lsa address-family"))
		require.NotNil(t, group, "debug ipv6 ospf inject lsa has no address-family modifier group")
		assert.Equal(t, command.ModifierOnce, group.Modifier, "the address-family group is typed at most once")
		def := addressFamilyDef(t, group, "debug ipv6 ospf inject lsa address-family")
		assert.Equal(t, command.ArgEnum, def.Kind())
		assert.Equal(t, ospfv3AddressFamilyNames, slices.Sorted(def.EnumValues()))
	})

	for _, path := range []string{"show ospf ipv6", "show ospf ipv6 instance"} {
		t.Run(path+" takes no keyword", func(t *testing.T) {
			node := command.FindNode(root, strings.Fields(path))
			require.NotNil(t, node)
			for _, def := range node.ArgDefs {
				assert.NotEqual(t, "address-family", def.Name(), "%q lists every family and takes no address-family", path)
			}
		})
	}

	t.Run("limit address-family validation accepts all four and refuses bogus", func(t *testing.T) {
		const owner = "test-ospf-yang-limit-af"
		const cmd = "show ospf ipv6 neighbor"
		require.NoError(t, command.RegisterPluginPipeFilters(owner, []string{cmd}, []command.PluginPipeFilter{{
			Command: cmd,
			Filter: command.PipeFilter{
				Name:        "limit",
				Description: "Narrow output to one running OSPFv3 address family",
				Argument:    command.ArgText,
				Keys:        []string{"address-family"},
			},
		}}))
		t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })

		group := command.FindNode(root, strings.Fields("debug ipv6 ospf inject lsa address-family"))
		require.NotNil(t, group)
		def := addressFamilyDef(t, group, "debug ipv6 ospf inject lsa address-family")

		for _, af := range ospfv3AddressFamilyNames {
			_, _, errMsg := command.ProcessPipesDefaultFormatChecked(cmd+" | limit address-family "+af, "")
			assert.Empty(t, errMsg, "valid pipe %s | limit address-family %s was refused", cmd, af)
			validated, err := command.ValidateArgs([]string{"address-family", af}, []command.ArgDef{def}, nil)
			require.NoError(t, err)
			assert.Equal(t, []string{"address-family", af}, validated.Tokens())
		}
		_, err := command.ValidateArgs([]string{"address-family", "bogus"}, []command.ArgDef{def}, nil)
		require.Error(t, err, "address-family bogus was accepted")
		for _, name := range ospfv3AddressFamilyNames {
			assert.Contains(t, err.Error(), name, "the refusal does not name %s", name)
		}
	})
}

func TestOSPFCmdSchemaOwnsClearOSPF(t *testing.T) {
	want := []string{
		`ze:command "ze-ospf:clear-process";`,
		`ze:command "ze-ospf:clear-neighbor";`,
		`ze:command "ze-ospf:clear-counters";`,
	}
	for _, tok := range want {
		if !strings.Contains(ZeOSPFCmd.SourceText(), tok) {
			t.Errorf("OSPF cmd schema is missing clear command %q (owner half of plugin-self-containment; see ai/rules/plugins.md)", tok)
		}
	}
}
