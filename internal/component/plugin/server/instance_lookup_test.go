// Related: ../registry/plugin_graph.go -- PluginGraph
// Related: plugin_graph.go -- pluginTiers, implementationOf
// Related: startup_optional.go -- droppedHardDependency, leftOutRegistrations, rootLoader
// Related: startup_api_count.go -- apiShares
// Related: server.go -- isPluginLoaded, hasConfiguredPlugin
// Related: autoload_reasons.go -- configReasonNames, AutoLoadReasonFor
// Related: startup.go -- missingDependency
// Related: startup_claims.go -- advertiseClaims, UnheldRoles, unbackedClaims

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
	// MUTATION: make registry.GraphNode.serves answer true for every target; or
	// let it answer true for a copy of the default instance.
	t.Run("a plugin waits for the copy of its own instance", func(t *testing.T) {
		edges := &registry.StartupDeps{
			Dependencies: []string{"role", "rib"}, OptionalDependencies: []string{"filter"},
		}
		graph := registry.PluginGraph([]registry.GraphNode{
			{Key: keytest.Default("gr"), Implementation: "gr", Edges: edges, PerInstance: true},
			{Key: keytest.Named("red", "gr"), Implementation: "gr", Edges: edges, PerInstance: true},
			{Key: keytest.Default("role"), Implementation: "role", PerInstance: true},
			{Key: keytest.Named("red", "role"), Implementation: "role", PerInstance: true},
			{Key: keytest.Default("rib"), Implementation: "rib"},
			{Key: keytest.Default("filter"), Implementation: "filter", PerInstance: true},
		})
		assert.Equal(t, keytest.Defaults("role", "rib", "filter"), graph[keytest.Default("gr")])
		assert.Equal(t, []instancekey.Key{keytest.Named("red", "role"), keytest.Default("rib")},
			graph[keytest.Named("red", "gr")],
			"red has no copy of filter, and the default copy does not stand in for it")
		assert.Len(t, graph, 6, "every process is a node")
	})

	// MUTATION: make registry.GraphNode.serves answer true for every target.
	t.Run("a shared plugin waits for the default copy", func(t *testing.T) {
		graph := registry.PluginGraph([]registry.GraphNode{
			{Key: keytest.Default("bgp"), Implementation: "bgp", Edges: &registry.StartupDeps{StartAfter: []string{"role"}}},
			{Key: keytest.Default("role"), Implementation: "role", PerInstance: true},
			{Key: keytest.Named("red", "role"), Implementation: "role", PerInstance: true},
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

	// MUTATION: read s.loadedPlugins[plugin.DefaultKey(key.Name())] in
	// isPluginLoaded.
	t.Run("a plugin marked loaded is loaded in its instance only", func(t *testing.T) {
		inDefault := &Server{loadedPlugins: make(map[instancekey.Key]bool)}
		inDefault.markPluginLoaded(keytest.Default("role"))
		assert.True(t, inDefault.isPluginLoaded(keytest.Default("role")))
		assert.False(t, inDefault.isPluginLoaded(keytest.Named("red", "role")))

		inRed := &Server{loadedPlugins: make(map[instancekey.Key]bool)}
		inRed.markPluginLoaded(keytest.Named("red", "role"))
		assert.True(t, inRed.isPluginLoaded(keytest.Named("red", "role")))
		assert.False(t, inRed.isPluginLoaded(keytest.Default("role")))
	})

	// MUTATION: ask pm.BlocksIn(instancekey.Default(), key.Name()) in
	// isPluginLoaded.
	t.Run("a process makes its plugin loaded in its instance only", func(t *testing.T) {
		pm := process.NewProcessManager(nil)
		require.NoError(t, pm.Add(keytest.Default("role"),
			process.NewProcess(plugin.PluginConfig{Name: "role", Internal: true})))
		s := &Server{}
		s.procManager.Store(pm)
		assert.True(t, s.isPluginLoaded(keytest.Default("role")))
		assert.False(t, s.isPluginLoaded(keytest.Named("red", "role")))
	})

	// MUTATION: drop the comparison of the scopes in hasConfiguredPlugin.
	t.Run("an endpoint of the configuration is in the default instance only", func(t *testing.T) {
		s := &Server{config: &ServerConfig{Plugins: []plugin.PluginConfig{{Name: "role", Internal: true}}}}
		assert.True(t, s.hasConfiguredPlugin(keytest.Default("role")))
		assert.False(t, s.hasConfiguredPlugin(keytest.Named("red", "role")))
	})

	// The reasons go into the store directly: a plugin.PluginConfig holds no
	// instance yet, so recordAutoLoadReasons can record none for red.
	//
	// MUTATION: drop the comparison of the scopes in configReasonNames.
	t.Run("a reason to load a plugin counts in its instance only", func(t *testing.T) {
		s := &Server{config: &ServerConfig{Plugins: []plugin.PluginConfig{{Name: "written", Internal: true}}}}
		reason := AutoLoadReason{Kind: AutoLoadReasonConfigPath, Source: "bgp"}
		store := s.autoLoadStore(true)
		store.reasons[keytest.Default("gr")] = reason
		store.reasons[keytest.Named("red", "role")] = reason

		got, recorded := s.AutoLoadReasonFor(keytest.Named("red", "role"))
		assert.True(t, recorded)
		assert.Equal(t, reason, got)
		_, recorded = s.AutoLoadReasonFor(keytest.Default("role"))
		assert.False(t, recorded, "role has its reason in red")
		_, recorded = s.AutoLoadReasonFor(keytest.Named("red", "gr"))
		assert.False(t, recorded, "gr has its reason in the default instance")

		red := keytest.Named("red", "role").Scope()
		assert.Equal(t, []string{"role"}, s.configReasonNames(red))
		assert.Equal(t, []string{"gr"}, s.configReasonNames(instancekey.Default()))

		starting := []plugin.PluginConfig{{Name: "unrecorded", Internal: true}}
		assert.Equal(t, []string{"role"}, s.requiredRoots(red, starting),
			"what the default instance requires is not required in red")
		inDefault := s.requiredRoots(instancekey.Default(), starting)
		assert.Subset(t, inDefault, []string{"written", "gr", "unrecorded"})
		assert.NotContains(t, inDefault, "role")
	})

	// MUTATION: answer plugin.DefaultKey(name) in both cases in servingKey.
	t.Run("a dependency is looked for where it serves the instance", func(t *testing.T) {
		perInstance := func(string) bool { return true }
		shared := func(string) bool { return false }
		s := &Server{loadedPlugins: make(map[instancekey.Key]bool)}
		s.markPluginLoaded(keytest.Default("role"))

		dep, missing := s.missingDependency(keytest.Named("red", "gr"), []string{"role"}, perInstance)
		assert.True(t, missing, "the default copy of role does not serve red")
		assert.Equal(t, "role", dep)
		_, missing = s.missingDependency(keytest.Default("gr"), []string{"role"}, perInstance)
		assert.False(t, missing)
		_, missing = s.missingDependency(keytest.Named("red", "gr"), []string{"role"}, shared)
		assert.False(t, missing, "the one process of a shared plugin serves red")

		s.markPluginLoaded(keytest.Named("red", "role"))
		_, missing = s.missingDependency(keytest.Named("red", "gr"), []string{"role"}, perInstance)
		assert.False(t, missing)
	})

	// MUTATION: drop the comparison of the scopes in advertiseClaims.
	t.Run("a claim is told to the plugins of its instance only", func(t *testing.T) {
		registerClaimingPlugin(t, "claimant", "replay")
		s := &Server{loadedPlugins: make(map[instancekey.Key]bool)}
		s.markPluginLoaded(keytest.Named("red", "claimant"))

		assert.Empty(t, s.advertiseClaims(keytest.Default("rib")))
		assert.Empty(t, s.advertisedClaimants(), "nobody was told of the claim yet")
		assert.Equal(t, []string{"replay"}, s.advertiseClaims(keytest.Named("red", "rib")))
		assert.Equal(t, map[claimIn][]instancekey.Key{
			{scope: keytest.Named("red", "rib").Scope(), token: "replay"}: {keytest.Named("red", "claimant")},
		}, s.advertisedClaimants())
	})

	// MUTATION: drop the comparison of the scopes in UnheldRoles.
	t.Run("a claim is taken back in its instance only", func(t *testing.T) {
		s := &Server{}
		s.recordAdvertisedClaim("replay", keytest.Default("claimant"))
		assert.Empty(t, s.UnheldRoles(keytest.Named("red", "claimant").Scope(), nil, nil),
			"nobody claimed the role in red")
		assert.Equal(t, []string{"replay"}, s.UnheldRoles(instancekey.Default(), nil, nil))
	})

	// MUTATION: compare the names of the claimants with proc.Name() in
	// UnheldRoles.
	t.Run("the default copy does not hold the role that red claims", func(t *testing.T) {
		inDefault := []*process.Process{process.NewProcess(plugin.PluginConfig{Name: "claimant", Internal: true})}
		s := &Server{}
		s.recordAdvertisedClaim("replay", keytest.Named("red", "claimant"))
		assert.Equal(t, []string{"replay"}, s.UnheldRoles(keytest.Named("red", "claimant").Scope(), inDefault, nil))

		s = &Server{}
		s.recordAdvertisedClaim("replay", keytest.Default("claimant"))
		assert.Empty(t, s.UnheldRoles(instancekey.Default(), inDefault, nil))
	})

	// MUTATION: compare plugin.DefaultKey of the two tokens in unbackedClaims.
	t.Run("unbacked claims are ordered by instance, then by token", func(t *testing.T) {
		s := &Server{}
		s.recordAdvertisedClaim("b", keytest.Named("red", "claimant"))
		s.recordAdvertisedClaim("z", keytest.Default("claimant"))
		s.recordAdvertisedClaim("a", keytest.Named("red", "claimant"))
		red := keytest.Named("red", "claimant").Scope()
		assert.Equal(t, []claimIn{
			{scope: instancekey.Default(), token: "z"}, {scope: red, token: "a"}, {scope: red, token: "b"},
		}, s.unbackedClaims())
	})
}
