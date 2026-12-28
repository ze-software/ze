// Design: docs/architecture/plugin/plugin-system.md -- registration fields, config needs
// Design: docs/guide/redistribution.md -- connected auto-load via import connected
// Related: register.go -- SupportsNetworkInstance and list-key ConfigNeeds on redistribute-orchestrator

package connected

import (
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/configneedtest"
	_ "github.com/ze-software/ze/internal/component/config/redistribute/yang" // register ze-redistribute-conf schema
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance" // register network-instance owner and YANG schema
	_ "github.com/ze-software/ze/internal/plugins/redistribute"    // register redistribute-orchestrator owner
)

// TestImportConnectedLoadsConnected proves AC-44: `import connected` with no
// `connected { }` block and no top-level `bgp { }` block auto-loads `connected`
// via list-key ConfigNeed declarations in both a named network instance
// (`red { redistribute { destination bgp { import connected; } } }`) and
// top-level redistribution (`redistribute { destination ospf { import connected; } }`).
//
// VALIDATES: SupportsNetworkInstance on connected, list-key ConfigNeed schema
// paths on redistribute-orchestrator, ResolveDependencies auto-load without a
// connected or top-level bgp block, and acyclicity of the dependency graph.
// PREVENTS: `import connected` silently pulling nothing when neither a
// `connected` block nor top-level `bgp` is configured, or introducing a
// connected <-> redistribute-orchestrator startup cycle.
func TestImportConnectedLoadsConnected(t *testing.T) {
	assert.True(t, registry.PluginSupportsNetworkInstance(pluginName),
		"connected must declare SupportsNetworkInstance")

	configneedtest.RequirePathsInSchemaForTest(t, "redistribute-orchestrator")

	// Register a minimal interface stub if not already linked, so
	// network-instance's dependency on "interface" resolves without pulling
	// the full interface backend into this leaf package test.
	if registry.Lookup("interface") == nil {
		snap := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snap) })
		require.NoError(t, registry.Register(registry.Registration{
			Name:        "interface",
			Description: "Stub interface provider for ResolveDependencies test",
			RunEngine: func(net.Conn) int {
				return 0
			},
			CLIHandler: func([]string) int {
				return 0
			},
		}))
	}
	if registry.Lookup("sysctl") == nil {
		snap := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snap) })
		require.NoError(t, registry.Register(registry.Registration{
			Name:        "sysctl",
			Description: "Stub sysctl provider for ResolveDependencies test",
			RunEngine: func(net.Conn) int {
				return 0
			},
			CLIHandler: func([]string) int {
				return 0
			},
		}))
	}

	// 1. Named network instance `red { redistribute { destination bgp { import connected; } } }`
	// with NO `connected` block and NO top-level `bgp` block.
	instTree := config.NewTree()
	red := config.NewTree()
	red.Set("table", "1001")
	redDest := config.NewTree()
	redDest.AddListEntry("import", pluginName, config.NewTree())
	red.GetOrCreateContainer("redistribute").AddListEntry("destination", "bgp", redDest)
	instTree.GetOrCreateContainer("network").AddListEntry("instance", "red", red)

	resolvedInst, err := registry.ResolveDependencies(
		[]string{"network-instance"},
		nil,
		config.ConfigNeedHolds(instTree.ToPluginMap()),
	)
	require.NoError(t, err)
	assert.True(t, slices.Contains(resolvedInst, "redistribute-orchestrator"),
		"network-instance redistribute block must pull redistribute-orchestrator: %v", resolvedInst)
	assert.True(t, slices.Contains(resolvedInst, pluginName),
		"network instance red import connected must pull connected: %v", resolvedInst)

	// 2. Top-level `redistribute { destination ospf { import connected; } }`
	// with NO `connected` block and NO `bgp` block.
	topOSPF := config.NewTree()
	ospfDest := config.NewTree()
	ospfDest.AddListEntry("import", pluginName, config.NewTree())
	topOSPF.GetOrCreateContainer("redistribute").AddListEntry("destination", "ospf", ospfDest)

	resolvedTop, err := registry.ResolveDependencies(
		[]string{"redistribute-orchestrator"},
		nil,
		config.ConfigNeedHolds(topOSPF.ToPluginMap()),
	)
	require.NoError(t, err)
	assert.True(t, slices.Contains(resolvedTop, pluginName),
		"top-level destination ospf import connected must pull connected: %v", resolvedTop)

	// 3. Top-level `redistribute { destination ospf { import static; } }`
	// must NOT pull connected.
	staticOnly := config.NewTree()
	staticDest := config.NewTree()
	staticDest.AddListEntry("import", "static", config.NewTree())
	staticOnly.GetOrCreateContainer("redistribute").AddListEntry("destination", "ospf", staticDest)

	resolvedStatic, err := registry.ResolveDependencies(
		[]string{"redistribute-orchestrator"},
		nil,
		config.ConfigNeedHolds(staticOnly.ToPluginMap()),
	)
	require.NoError(t, err)
	assert.False(t, slices.Contains(resolvedStatic, pluginName),
		"import static alone must not pull connected: %v", resolvedStatic)
}
