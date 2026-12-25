// Design: docs/architecture/plugin/plugin-system.md -- a block in a network instance starts its owner
// Related: startup_autoload.go -- getConfigPathPlugins
// Related: reload_dataplane_writer.go -- selectReloadAutoLoadWithReasons
// Related: instance_autoload_test.go -- the same rule with fixture plugins

package server

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: spec-vrf-4a AC-36 -- a `redistribute` block that only the network instance
// red holds loads the redistribution orchestrator, at boot and at the reload that adds
// the block. The same config with no such block loads it at neither.
// PREVENTS: a rule in an instance that a commit accepts and that nothing reads, because
// a declared root that crosses a list loads no plugin.
// METHOD: the plugins this binary registers, which include the real orchestrator
// (plugin/all), and the two selections of the engine.
//
// MUTATION: remove the registerInstanceNeed call from the init of
// internal/plugins/redistribute, and it is red.
func TestInstanceRedistributeLoadsOrchestrator(t *testing.T) {
	const orchestrator = "redistribute-orchestrator"
	build := func(withBlock bool) *config.Tree {
		red := config.NewTree()
		red.Set("table", "1001")
		if withBlock {
			destination := config.NewTree()
			destination.AddListEntry("import", "static", config.NewTree())
			red.GetOrCreateContainer("redistribute").AddListEntry("destination", "bgp", destination)
		}
		tree := config.NewTree()
		tree.GetOrCreateContainer("network").AddListEntry("instance", "red", red)
		return tree
	}
	running := build(false).ToMap()

	for _, tc := range []struct {
		name      string
		withBlock bool
	}{
		{"with the block", true},
		{"without the block", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := build(tc.withBlock)
			treeMap := tree.ToMap()
			s := &Server{
				config: &ServerConfig{
					ConfigNeedHolds: config.ConfigNeedHolds(treeMap), ConfiguredPaths: config.CollectContainerPaths(tree),
					DataPlane: ConfigDataPlane(treeMap),
				},
				registry: plugin.NewPluginRegistry(), loadedPlugins: make(map[instancekey.Key]bool),
			}
			started, err := s.getConfigPathPlugins()
			require.NoError(t, err)
			var boot []string
			for i := range started {
				boot = append(boot, started[i].Name)
			}
			// No root is added: `network` is in the running config already, so its
			// owner runs. The need belongs to that owner.
			const owner = "network-instance"
			manager := process.NewProcessManager(nil)
			require.NoError(t, manager.Add(keytest.Default(owner), process.NewProcess(plugin.PluginConfig{
				Name: owner, CompiledPlugin: owner, Internal: true,
			})))
			s.procManager.Store(manager)
			entries, err := s.selectReloadAutoLoadWithReasons(running, treeMap, nil, nil, nil, true)
			require.NoError(t, err)
			reload := autoLoadedNames(entries)

			require.Equal(t, tc.withBlock, slices.Contains(boot, orchestrator), "boot loads %v", boot)
			require.Equal(t, tc.withBlock, slices.Contains(reload, orchestrator), "reload loads %v", reload)
		})
	}
}
