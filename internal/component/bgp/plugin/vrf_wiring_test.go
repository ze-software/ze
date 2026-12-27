// Design: docs/architecture/core-design.md -- BGP multi-VRF Phase 1 registration and config delivery wiring
// Related: register.go -- BGP ConfigRoots, network-instance ConfigNeed, and parseInstanceBGPSection

package plugin

import (
	"context"
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"

	// Blank-import the real runtime plugins so the tests exercise the actual
	// compile-time registry metadata and dependency graph rather than fakes.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/aigp"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/bmp"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/epe"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_family"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_irr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_path_asn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/gr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/healthcheck"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/hostname"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/llnh"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/ls_export"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/role"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/route_refresh"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki_decorator"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rs"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/softver"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/watchdog"
	_ "github.com/ze-software/ze/internal/component/iface"
	_ "github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/sysctl"
	_ "github.com/ze-software/ze/internal/component/sysrib"
	_ "github.com/ze-software/ze/internal/plugins/connected"
	_ "github.com/ze-software/ze/internal/plugins/irr"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/static"
)

const (
	vrfTestInstanceRed    = "red"
	vrfTestTableID        = uint32(1001)
	vrfTestTableIDText    = "1001"
	vrfTestRouterID       = "192.0.2.1"
	vrfTestInterfaceEth1  = "eth1"
	vrfTestInterfaceRoot  = "interface"
	vrfTestPluginStatic   = "static"
	vrfTestPluginAdjRIBIn = "bgp-adj-rib-in"
	vrfTestPrePolicyRoot  = configRootBGP + "/pre-policy-rib"
	vrfTestInstancePrePol = instanceRootBGP + "/pre-policy-rib"
	vrfTestBGPDistance    = 20

	vrfTestIfaceDummy = `{"interface":{"backend":"test","dummy":{` +
		`"zdiag0":{"unit":{"default":{"ipv4":{"address":"10.90.0.1/24"}}}}}}}`
	vrfTestNetworkRed = `{"network":{"instance":{"red":{"table":"1001","interface":["zdiag0"]}}}}`
)

// vrfCapableAutoLoadedBGPPlugins lists the 12 plugins whose network/instance/*/bgp
// ConfigNeed auto-loads them whenever a named network instance carries a bgp block.
var vrfCapableAutoLoadedBGPPlugins = []string{
	pluginNameBGP,
	"bgp-rib",
	"bgp-rs",
	"bgp-gr",
	"bgp-role",
	"bgp-rpki",
	"bgp-filter-community",
	"bgp-filter-irr",
	"bgp-hostname",
	"bgp-softver",
	"bgp-llnh",
	"bgp-route-refresh",
}

// vrfCapableNonAutoLoadedBGPPlugins lists the 5 VRF-capable BGP plugins that are
// loaded by bus/policy/config references rather than by a bare instance bgp block.
var vrfCapableNonAutoLoadedBGPPlugins = []string{
	"bgp-rr",
	"bgp-aigp",
	"bgp-rpki-decorator",
	"bgp-filter-path-asn",
	"bgp-filter-family",
}

// vrfCapableAllBGPPlugins lists all 18 built-in BGP plugins that support named
// network instances (spec-vrf-4e-2-bgp-vrf-engine Phase 1 / AC-11).
var vrfCapableAllBGPPlugins = append(
	append(slices.Clone(vrfCapableAutoLoadedBGPPlugins), vrfTestPluginAdjRIBIn),
	vrfCapableNonAutoLoadedBGPPlugins...,
)

// vrfDefaultOnlyBGPPlugins lists the 5 router-global default-instance-only BGP
// plugins that must never advertise network-instance support (AC-52).
var vrfDefaultOnlyBGPPlugins = []string{
	"bgp-bmp",
	"bgp-ls-export",
	"bgp-epe",
	"bgp-healthcheck",
	"bgp-watchdog",
}

func vrfConfigWithInstanceBGP(includePrePolicy bool) map[string]any {
	bgpBlock := map[string]any{
		"router-id": vrfTestRouterID,
		"session": map[string]any{
			"asn": map[string]any{"local": "65001"},
		},
	}
	if includePrePolicy {
		bgpBlock["pre-policy-rib"] = map[string]any{"enabled": "true"}
	}
	return map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				vrfTestInstanceRed: map[string]any{
					"table":              vrfTestTableIDText,
					vrfTestInterfaceRoot: []any{vrfTestInterfaceEth1},
					configRootBGP:        bgpBlock,
				},
			},
		},
	}
}

func vrfConfigStaticOnly() map[string]any {
	return map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				vrfTestInstanceRed: map[string]any{
					"table":              vrfTestTableIDText,
					vrfTestInterfaceRoot: []any{vrfTestInterfaceEth1},
					vrfTestPluginStatic: map[string]any{
						"ipv4": map[string]any{
							"198.51.100.0/24": map[string]any{"next-hop": "10.0.0.1"},
						},
					},
				},
			},
		},
	}
}

func hasInstanceNeed(niReg *registry.Registration, path []string, provider string) bool {
	return slices.ContainsFunc(niReg.ConfigNeeds, func(need registry.ConfigNeed) bool {
		return need.Value == registry.AnyValue &&
			slices.Equal(need.Path, path) &&
			slices.Equal(need.Providers, []string{provider})
	})
}

func tierOfPlugin(tiers [][]string, name string) int {
	for i, tier := range tiers {
		if slices.Contains(tier, name) {
			return i
		}
	}
	return -1
}

// TestNestedInstanceConfigDelivery verifies Phase 1 VRF BGP wiring:
//   - a VRF-only `network { instance red { bgp { ... } } }` (no top-level `bgp`)
//     auto-loads `bgp` and every VRF-capable BGP plugin wired on
//     `network/instance/*/bgp` via `ResolveDependencies` / `ConfigNeeds`, with a
//     cycle-free dependency graph;
//   - a `static`-only network instance pulls zero BGP plugins;
//   - `DeclaredRootEntries` and `BuildPluginConfigSections` deliver the instance
//     `ConfigSection` with `Root: "network/instance/*/bgp"`, instance name, table
//     ID, and member interfaces, and `parseInstanceBGPSection` unwraps and guards
//     it cleanly;
//   - `PluginSupportsNetworkInstance` returns true for all 18 VRF-capable BGP
//     plugins and false for all 5 default-only BGP plugins and any newly
//     registered synthetic plugin without VRF support.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 1 (AC-11, AC-20, AC-52).
// PREVENTS: a VRF-only BGP config failing to auto-load BGP plugins, a static-only
// VRF pulling in BGP daemons, instance metadata being lost on delivery, or a
// default-only/unregistered plugin silently claiming VRF capability.
func TestNestedInstanceConfigDelivery(t *testing.T) {
	t.Run("vrf bgp block auto-loads bgp and vrf-capable plugins without top-level bgp", func(t *testing.T) {
		bgpReg := registry.Lookup(pluginNameBGP)
		require.NotNil(t, bgpReg, "bgp plugin must be registered")
		assert.Contains(t, bgpReg.ConfigRoots, configRootBGP)
		assert.Contains(t, bgpReg.ConfigRoots, instanceRootBGP)

		niReg := registry.Lookup(instancePlugin)
		require.NotNil(t, niReg, "network-instance plugin must be registered")

		bgpPath := []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP}
		for _, name := range vrfCapableAutoLoadedBGPPlugins {
			reg := registry.Lookup(name)
			require.NotNilf(t, reg, "plugin %q must be registered", name)
			assert.Containsf(t, reg.ConfigRoots, instanceRootBGP,
				"plugin %q must declare %s in ConfigRoots", name, instanceRootBGP)
			assert.Truef(t, hasInstanceNeed(niReg, bgpPath, name),
				"network-instance must carry ConfigNeed %v -> %q", bgpPath, name)
		}

		adjReg := registry.Lookup(vrfTestPluginAdjRIBIn)
		require.NotNil(t, adjReg)
		assert.Contains(t, adjReg.ConfigRoots, vrfTestInstancePrePol)
		prePolicyPath := []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP, "pre-policy-rib"}
		assert.True(t, hasInstanceNeed(niReg, prePolicyPath, vrfTestPluginAdjRIBIn),
			"network-instance must carry ConfigNeed %v -> %q", prePolicyPath, vrfTestPluginAdjRIBIn)

		for _, reader := range []string{"bgp-filter-path-asn", "bgp-filter-family"} {
			reg := registry.Lookup(reader)
			require.NotNilf(t, reg, "plugin %q must be registered", reader)
			assert.NotContainsf(t, reg.ConfigRoots, instanceRootBGP,
				"read-only plugin %q must not own %s in ConfigRoots", reader, instanceRootBGP)
			assert.Containsf(t, reg.ConfigReads, instanceRootBGP,
				"read-only plugin %q must declare %s in ConfigReads", reader, instanceRootBGP)
			assert.Falsef(t, hasInstanceNeed(niReg, bgpPath, reader),
				"read-only plugin %q must not auto-load on %v", reader, bgpPath)
		}

		for _, flagged := range []string{"bgp-rr", "bgp-aigp", "bgp-rpki-decorator"} {
			reg := registry.Lookup(flagged)
			require.NotNilf(t, reg, "plugin %q must be registered", flagged)
			assert.Truef(t, reg.SupportsNetworkInstance,
				"plugin %q must declare SupportsNetworkInstance", flagged)
			assert.Falsef(t, hasInstanceNeed(niReg, bgpPath, flagged),
				"plugin %q must not auto-load on a bare instance bgp block", flagged)
		}

		cfg := vrfConfigWithInstanceBGP(false)
		resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfg))
		require.NoError(t, err)

		for _, name := range vrfCapableAutoLoadedBGPPlugins {
			assert.Containsf(t, resolved, name, "VRF bgp block must auto-load %q", name)
		}
		assert.Contains(t, resolved, vrfTestPluginAdjRIBIn,
			"bgp-adj-rib-in is pulled via bgp-rpki dependency when VRF bgp loads")

		for _, name := range vrfDefaultOnlyBGPPlugins {
			assert.NotContainsf(t, resolved, name, "default-only plugin %q must not load for VRF bgp", name)
		}
		for _, name := range vrfCapableNonAutoLoadedBGPPlugins {
			assert.NotContainsf(t, resolved, name, "non-auto-loaded plugin %q must not load for bare VRF bgp", name)
		}
		assert.NotContains(t, resolved, vrfTestPluginStatic, "VRF bgp config must not pull static")

		_, err = registry.TopologicalTiers(resolved, nil)
		require.NoError(t, err, "VRF bgp dependency graph must be cycle-free")
	})

	t.Run("static-only network instance loads zero bgp plugins", func(t *testing.T) {
		cfg := vrfConfigStaticOnly()
		resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfg))
		require.NoError(t, err)
		assert.Contains(t, resolved, vrfTestPluginStatic, "static-only VRF must load static")

		for _, name := range vrfCapableAllBGPPlugins {
			assert.NotContainsf(t, resolved, name, "static-only VRF must not load %q", name)
		}
		for _, name := range vrfDefaultOnlyBGPPlugins {
			assert.NotContainsf(t, resolved, name, "static-only VRF must not load %q", name)
		}
	})

	t.Run("declared root entries and sections deliver instance metadata and parse cleanly", func(t *testing.T) {
		cfg := vrfConfigWithInstanceBGP(true)
		entries, err := config.DeclaredRootEntries(nil, cfg, []string{configRootBGP, instanceRootBGP})
		require.NoError(t, err)
		require.Len(t, entries, 2, "top-level bgp entry plus one named-instance red entry")

		assert.Equal(t, configRootBGP, entries[0].Root)
		assert.False(t, entries[0].InCandidate, "no top-level bgp block is configured")

		instEntry := entries[1]
		assert.Equal(t, instanceRootBGP, instEntry.Root)
		assert.Equal(t, "network/instance/red/bgp", instEntry.Path)
		assert.Equal(t, vrfTestInstanceRed, instEntry.NetworkInstance)
		assert.Equal(t, vrfTestTableID, instEntry.Table)
		assert.Equal(t, []string{vrfTestInterfaceEth1}, instEntry.Interfaces)
		assert.True(t, instEntry.InCandidate)

		sections, err := config.BuildPluginConfigSections(cfg, []string{configRootBGP, instanceRootBGP})
		require.NoError(t, err)
		require.Len(t, sections, 1, "only the configured instance bgp section is delivered")

		gotSection := sections[0]
		assert.Equal(t, instanceRootBGP, gotSection.Root)
		assert.Equal(t, vrfTestInstanceRed, gotSection.NetworkInstance)
		assert.Equal(t, vrfTestTableID, gotSection.Table)
		assert.Equal(t, []string{vrfTestInterfaceEth1}, gotSection.Interfaces)

		parsed, err := parseInstanceBGPSection(sdk.ConfigSection{
			Root:            gotSection.Root,
			NetworkInstance: gotSection.NetworkInstance,
			Table:           gotSection.Table,
			Interfaces:      gotSection.Interfaces,
			Data:            gotSection.Data,
		})
		require.NoError(t, err)
		assert.Equal(t, vrfTestRouterID, parsed["router-id"])

		// Empty removal payload parses as an empty tree without error.
		removed, err := parseInstanceBGPSection(sdk.ConfigSection{
			Root:            instanceRootBGP,
			NetworkInstance: vrfTestInstanceRed,
			Table:           vrfTestTableID,
			Data:            "{}",
		})
		require.NoError(t, err)
		assert.Empty(t, removed)

		// Fail-closed guardrails on malformed or mismatched instance sections.
		badCases := []struct {
			name    string
			section sdk.ConfigSection
		}{
			{
				name:    "missing instance name",
				section: sdk.ConfigSection{Root: instanceRootBGP, Table: vrfTestTableID, Data: gotSection.Data},
			},
			{
				name: "default instance rejected on wildcard root",
				section: sdk.ConfigSection{
					Root:            instanceRootBGP,
					NetworkInstance: ni.DefaultName,
					Table:           vrfTestTableID,
					Data:            gotSection.Data,
				},
			},
			{
				name: "mismatched instance key in JSON payload",
				section: sdk.ConfigSection{
					Root:            instanceRootBGP,
					NetworkInstance: "blue",
					Table:           vrfTestTableID,
					Data:            gotSection.Data,
				},
			},
			{
				name: "table id outside VRF bounds",
				section: sdk.ConfigSection{
					Root:            instanceRootBGP,
					NetworkInstance: vrfTestInstanceRed,
					Table:           254,
					Data:            gotSection.Data,
				},
			},
			{
				name: "malformed JSON",
				section: sdk.ConfigSection{
					Root:            instanceRootBGP,
					NetworkInstance: vrfTestInstanceRed,
					Table:           vrfTestTableID,
					Data:            "{not-json",
				},
			},
		}
		for _, tc := range badCases {
			_, err := parseInstanceBGPSection(tc.section)
			assert.Errorf(t, err, "parseInstanceBGPSection must reject %s", tc.name)
		}

		// bgp-adj-rib-in receives its own nested pre-policy-rib instance section.
		prePolSections, err := config.BuildPluginConfigSections(cfg, []string{vrfTestPrePolicyRoot, vrfTestInstancePrePol})
		require.NoError(t, err)
		require.Len(t, prePolSections, 1)
		assert.Equal(t, vrfTestInstancePrePol, prePolSections[0].Root)
		assert.Equal(t, vrfTestInstanceRed, prePolSections[0].NetworkInstance)
		assert.Equal(t, vrfTestTableID, prePolSections[0].Table)
	})

	t.Run("PluginSupportsNetworkInstance covers 18 VRF plugins and refuses default-only and synthetic plugins", func(t *testing.T) {
		for _, name := range vrfCapableAllBGPPlugins {
			assert.Truef(t, registry.PluginSupportsNetworkInstance(name),
				"PluginSupportsNetworkInstance(%q) must be true", name)
		}
		assert.True(t, registry.PluginSupportsNetworkInstance(vrfTestPluginStatic),
			"existing VRF-capable plugin static must report true")

		for _, name := range vrfDefaultOnlyBGPPlugins {
			assert.Falsef(t, registry.PluginSupportsNetworkInstance(name),
				"default-only plugin %q must report false", name)
		}

		snap := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snap) })
		const syntheticName = "bgp-synthetic-default-only-test"
		require.NoError(t, registry.Register(registry.Registration{
			Name:        syntheticName,
			Description: "synthetic default-only BGP plugin for AC-52 verification",
			ConfigRoots: []string{configRootBGP + "/synthetic"},
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
		}))
		assert.False(t, registry.PluginSupportsNetworkInstance(syntheticName),
			"newly registered plugin without VRF metadata must return false (AC-52)")
	})
}

// TestInstanceEngineAppliesAfterInterfaces proves that interface and VRF
// placement operations strictly precede BGP instance config application in both
// the startup dependency tiers and the transaction operation dependency graph.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 1 (AC-20) -- VRF device creation
// and interface enslavement always complete before BGP binds VRF sockets.
// PREVENTS: BGP applying a VRF instance before the kernel VRF device exists or
// before member interfaces are enslaved and addressed.
func TestInstanceEngineAppliesAfterInterfaces(t *testing.T) {
	t.Run("startup dependency tiers order interface before bgp and bgp plugins", func(t *testing.T) {
		bgpReg := registry.Lookup(pluginNameBGP)
		require.NotNil(t, bgpReg)
		assert.Contains(t, bgpReg.StartAfter, vrfTestInterfaceRoot,
			"bgp must declare StartAfter interface so VRF devices settle first")
		assert.Equal(t, registry.ApplyStageDefault, bgpReg.ApplyStage)
		assert.NotNil(t, bgpReg.RoutingDistance.ResolveKey,
			"bgp must keep dynamic routing distance resolution for Phase 5b ordering")

		ifaceReg := registry.Lookup(vrfTestInterfaceRoot)
		require.NotNil(t, ifaceReg)
		assert.Equal(t, registry.ApplyStageInterface, ifaceReg.ApplyStage)

		cfg := vrfConfigWithInstanceBGP(false)
		resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfg))
		require.NoError(t, err)
		tiers, err := registry.TopologicalTiers(resolved, nil)
		require.NoError(t, err)

		ifaceTier := tierOfPlugin(tiers, vrfTestInterfaceRoot)
		niTier := tierOfPlugin(tiers, instancePlugin)
		bgpTier := tierOfPlugin(tiers, pluginNameBGP)
		require.GreaterOrEqual(t, ifaceTier, 0, "interface must be in resolved tiers")
		require.GreaterOrEqual(t, niTier, 0, "network-instance must be in resolved tiers")
		require.GreaterOrEqual(t, bgpTier, 0, "bgp must be in resolved tiers")
		assert.Less(t, ifaceTier, niTier, "interface must start before network-instance")
		assert.Less(t, ifaceTier, bgpTier, "interface must start before bgp")

		for _, dependent := range []string{
			"bgp-gr",
			"bgp-role",
			"bgp-rpki",
			"bgp-filter-community",
			"bgp-filter-irr",
			"bgp-hostname",
			"bgp-softver",
			"bgp-llnh",
			"bgp-route-refresh",
		} {
			depTier := tierOfPlugin(tiers, dependent)
			require.GreaterOrEqual(t, depTier, 0, "%s must be in resolved tiers", dependent)
			assert.Lessf(t, ifaceTier, depTier, "interface must start before %s", dependent)
			assert.Lessf(t, bgpTier, depTier, "bgp must start before %s", dependent)
		}
	})

	t.Run("operation dependency graph orders VRF interface placement before bgp apply", func(t *testing.T) {
		decomposer, ok := tx.OperationDecomposerFor(vrfTestInterfaceRoot)
		require.True(t, ok, "interface decomposer must be registered")

		ifaceOps, err := decomposer(context.Background(), tx.DecomposeRequest{
			TransactionID: "tx-vrf-bgp-order",
			Root:          vrfTestInterfaceRoot,
			ActiveRoot:    vrfTestIfaceDummy,
			CandidateRoot: vrfTestIfaceDummy,
			Further: map[string]tx.RootSides{
				ni.ConfigRoot: {
					Active:    "{}",
					Candidate: vrfTestNetworkRed,
				},
			},
		})
		require.NoError(t, err)
		require.NotEmpty(t, ifaceOps, "creating VRF red with member zdiag0 must produce interface operations")

		hasPlace := slices.ContainsFunc(ifaceOps, func(op tx.ConfigOperation) bool {
			return op.Type == "place-interfaces"
		})
		require.True(t, hasPlace, "interface decomposer must emit place-interfaces for VRF creation; got %v", ifaceOps)

		bgpApply := tx.SectionApplyNode(pluginNameBGP, nil)
		allOps := append(slices.Clone(ifaceOps), bgpApply)
		// Reverse input order so only constraint rules and solver phases can
		// place interface/VRF operations ahead of BGP apply.
		slices.Reverse(allOps)

		graph, err := tx.BuildOperationGraph(allOps, tx.ConstraintRules())
		require.NoError(t, err)
		sorted, err := tx.TopologicalSortWithPriorities(graph, tx.RoutingPriorities{
			pluginNameBGP: vrfTestBGPDistance,
		})
		require.NoError(t, err)

		bgpIndex := slices.IndexFunc(sorted, func(op tx.ConfigOperation) bool {
			return op.ID == bgpApply.ID
		})
		require.GreaterOrEqual(t, bgpIndex, 0, "bgp section-apply node must remain in sorted plan")

		for i, op := range sorted {
			if op.Owner == vrfTestInterfaceRoot {
				assert.Lessf(t, i, bgpIndex,
					"interface operation %s (%s) must execute before %s", op.ID, op.Type, bgpApply.ID)
			}
		}

		mgmtBoundary := tx.ManagementBoundaryIndex(sorted)
		assert.LessOrEqual(t, mgmtBoundary, bgpIndex,
			"bgp routing apply must execute in Zone 3 after Zone 2 interface addressing")
	})
}
