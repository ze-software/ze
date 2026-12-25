// Related: plugin_graph.go -- pluginGraph, pluginTiers
// Related: startup_optional.go -- droppedHardDependency, leftOutRegistrations, rootLoader
// Related: startup_api_count.go -- apiShares

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// TestPluginLookupsAskAnInstance asks each structure that finds a plugin about
// two copies of one plugin, in the default network instance and in red.
//
// VALIDATES: AC-9, AC-12. What is recorded or ordered for one copy is found for
// that copy only.
// PREVENTS: a lookup by name alone, which gives the other copy.
//
// Each row names its own mutation.
func TestPluginLookupsAskAnInstance(t *testing.T) {
	// MUTATION: make graphNode.serves answer true for every target; or let it
	// answer true for a copy of the default instance.
	t.Run("a plugin waits for the copy of its own instance", func(t *testing.T) {
		edges := &registry.StartupDeps{
			Dependencies: []string{"role", "rib"}, OptionalDependencies: []string{"filter"},
		}
		graph := pluginGraph([]graphNode{
			{key: keytest.Default("gr"), implementation: "gr", edges: edges, perInstance: true},
			{key: keytest.Named("red", "gr"), implementation: "gr", edges: edges, perInstance: true},
			{key: keytest.Default("role"), implementation: "role", perInstance: true},
			{key: keytest.Named("red", "role"), implementation: "role", perInstance: true},
			{key: keytest.Default("rib"), implementation: "rib"},
			{key: keytest.Default("filter"), implementation: "filter", perInstance: true},
		})
		assert.Equal(t, keytest.Defaults("role", "rib", "filter"), graph[keytest.Default("gr")])
		assert.Equal(t, []instancekey.Key{keytest.Named("red", "role"), keytest.Default("rib")},
			graph[keytest.Named("red", "gr")],
			"red has no copy of filter, and the default copy does not stand in for it")
		assert.Len(t, graph, 6, "every process is a node")
	})

	// MUTATION: make graphNode.serves answer true for every target.
	t.Run("a shared plugin waits for the default copy", func(t *testing.T) {
		graph := pluginGraph([]graphNode{
			{key: keytest.Default("bgp"), implementation: "bgp", edges: &registry.StartupDeps{StartAfter: []string{"role"}}},
			{key: keytest.Default("role"), implementation: "role", perInstance: true},
			{key: keytest.Named("red", "role"), implementation: "role", perInstance: true},
		})
		assert.Equal(t, keytest.Defaults("role"), graph[keytest.Default("bgp")])
	})

	// MUTATION: drop the sort of a tier in registry.GraphTiers; answer
	// instancekey.Key.Scope().Name() in keyNames.
	t.Run("a tier has the default copy first, and is logged by name", func(t *testing.T) {
		tiers, err := pluginTiers(map[instancekey.Key][]instancekey.Key{
			keytest.Named("red", "a"): keytest.Defaults("rib"),
			keytest.Default("z"):      keytest.Defaults("rib"),
			keytest.Default("rib"):    nil,
		})
		require.NoError(t, err)
		assert.Equal(t, [][]instancekey.Key{
			keytest.Defaults("rib"), {keytest.Default("z"), keytest.Named("red", "a")},
		}, tiers)
		assert.Equal(t, [][]string{{"rib"}, {"z", "a"}}, tierNames(tiers))
	})

	// MUTATION: ask plugin.DefaultKey(left.registration) in registrationKey.
	t.Run("a plugin left out in red is not left out in the default instance", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })
		registerOptionalStub(t, &registry.Registration{Name: "role"})
		registerOptionalStub(t, &registry.Registration{Name: "gr", Dependencies: []string{"role"}})
		proc := process.NewProcess(plugin.PluginConfig{Name: "gr", Internal: true})

		inRed := &Server{optionalLeftOut: []optionalLeftOut{{key: keytest.Named("red", "role"), registration: "role"}}}
		assert.Empty(t, droppedHardDependency(proc, inRed.leftOutRegistrations()))
		assert.True(t, inRed.inOptionalLeftOut(keytest.Named("red", "role")))
		assert.False(t, inRed.inOptionalLeftOut(keytest.Default("role")))

		inDefault := &Server{optionalLeftOut: []optionalLeftOut{{key: keytest.Default("role"), registration: "role"}}}
		assert.Equal(t, "role", droppedHardDependency(proc, inDefault.leftOutRegistrations()))
	})

	// MUTATION: ask plugin.DefaultKey(loader) in rootLoader.
	t.Run("the plugin that runs without another is in its instance", func(t *testing.T) {
		s := &Server{optionalLeftOut: []optionalLeftOut{
			{key: keytest.Named("red", "interface"), registration: "interface", loadedBy: "connected"},
			{key: keytest.Default("interface"), registration: "interface", loadedBy: "connected"},
			{key: keytest.Default("connected"), registration: "connected", loadedBy: "bgp"},
		}}
		assert.Equal(t, "connected", s.rootLoader(&s.optionalLeftOut[0]), "connected runs in red")
		assert.Equal(t, "bgp", s.rootLoader(&s.optionalLeftOut[1]))
	})

	// MUTATION: settle plugin.DefaultKey(key.Name()) in apiShares.settle; drop
	// its Validate check.
	t.Run("each copy has its own share of the API readiness count", func(t *testing.T) {
		var shares apiShares
		assert.True(t, shares.settle(keytest.Named("red", "role")))
		assert.True(t, shares.settle(keytest.Default("role")), "the default copy still owes its share")
		assert.False(t, shares.settle(keytest.Named("red", "role")))
		assert.False(t, shares.settle(instancekey.Key{}), "a key that states no instance has no share")
		assert.Len(t, shares.settled, 2)
	})

	// MUTATION: fill held and ask it with plugin.DefaultKey of the name in
	// withRetiredBootRouting.
	t.Run("a retired copy is kept beside a running one of the same name", func(t *testing.T) {
		running := process.NewProcess(plugin.PluginConfig{Name: "ospf", Internal: true})
		retired := process.NewProcess(plugin.PluginConfig{Name: "ospf", Internal: true})
		s := &Server{bootRouting: map[instancekey.Key]bootRoutingPlugin{keytest.Named("red", "ospf"): {proc: retired}}}
		procs := s.withRetiredBootRouting([]*process.Process{running})
		require.Len(t, procs, 2)
		assert.Same(t, retired, procs[1])

		s.bootRouting = map[instancekey.Key]bootRoutingPlugin{keytest.Default("ospf"): {proc: retired}}
		assert.Len(t, s.withRetiredBootRouting([]*process.Process{running}), 1)
	})
}
