// Design: docs/architecture/plugin/plugin-relationships.md -- a plugin another running plugin requires keeps running, shown as implied
// Related: autoload_required.go -- keepRequiredProcesses, reattributeAutoLoadReasons, recordImpliedEndpointReasons

package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

const (
	reqKeeper     = "test-keeper"
	reqKeeperRoot = "test-keeper-section"
	reqRequired   = "test-required"
	reqDependRoot = "test-required-section"
	reqUnrelated  = "test-unrelated"
	reqOtherRoot  = "test-unrelated-section"
	reqMissing    = "test-missing-hard-dep"
)

func registerRequiredStub(t *testing.T, template *registry.Registration) {
	t.Helper()
	reg := *template
	reg.Description = "required-dependency test plugin"
	reg.RunEngine = func(net.Conn) int { return 0 }
	reg.CLIHandler = func([]string) int { return 0 }
	require.NoError(t, registry.Register(reg))
}

func impliedByName(endpoints []config.ImpliedEndpoint) map[string]config.ImpliedEndpoint {
	out := make(map[string]config.ImpliedEndpoint, len(endpoints))
	for _, ep := range endpoints {
		out[ep.Name] = ep
	}
	return out
}

func mustReason(t *testing.T, s *Server, name string) AutoLoadReason {
	t.Helper()
	reason, ok := s.AutoLoadReasonFor(keytest.Default(name))
	require.True(t, ok, "no recorded reason for %s", name)
	return reason
}

// newRequiredFixture registers a keeper that depends on required by edge
// ("hard", "optional" or "missing", the last adding an unregistered hard
// dependency), each owning its own section, beside an unrelated owner. All
// three run, auto-loaded for their sections.
func newRequiredFixture(t *testing.T, edge string) *Server {
	t.Helper()
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	keeperReg := registry.Registration{Name: reqKeeper, ConfigRoots: []string{reqKeeperRoot}}
	switch edge {
	case "hard":
		keeperReg.Dependencies = []string{reqRequired}
	case "optional":
		keeperReg.OptionalDependencies = []string{reqRequired}
	case "missing":
		keeperReg.OptionalDependencies = []string{reqRequired}
		keeperReg.Dependencies = []string{reqMissing}
	default:
		t.Fatalf("unknown edge %q", edge)
	}
	registerRequiredStub(t, &keeperReg)
	registerRequiredStub(t, &registry.Registration{Name: reqRequired, ConfigRoots: []string{reqDependRoot}})
	registerRequiredStub(t, &registry.Registration{Name: reqUnrelated, ConfigRoots: []string{reqOtherRoot}})

	s := &Server{config: &ServerConfig{}}
	pm := process.NewProcessManager(nil)
	for _, name := range []string{reqKeeper, reqRequired, reqUnrelated} {
		require.NoError(t, pm.Add(keytest.Default(name), process.NewProcess(plugin.PluginConfig{Name: name})))
	}
	s.procManager.Store(pm)
	s.recordAutoLoadReasons([]AutoLoadedEndpoint{
		impliedEntry(reqKeeper, AutoLoadReason{Kind: AutoLoadReasonConfigPath, Source: reqKeeperRoot}),
		impliedEntry(reqRequired, AutoLoadReason{Kind: AutoLoadReasonConfigPath, Source: reqDependRoot}),
		impliedEntry(reqUnrelated, AutoLoadReason{Kind: AutoLoadReasonConfigPath, Source: reqOtherRoot}),
	})
	return s
}

// TestWrittenEndpointDependencyListedAsImplied resolves a written endpoint's
// dependencies the way boot loads them and asks both `| implied` producers.
//
// VALIDATES: a dependency that config.ExpandDependencies adds for a written
// `bus` endpoint is marked Implied, and both the live view
// (Server.AutoLoadedEndpoints after recordImpliedEndpointReasons) and the
// offline view (EvaluateImpliedEndpoints) list it with the written endpoint as
// its reason, hard and optional alike, while the written endpoint itself is
// never listed. An added dependency that owns a config section the config
// holds is implied by that section.
// PREVENTS: a plugin running because a written endpoint pulled it being shown
// nowhere: the BGP RIB written as `bus { endpoint bgp-rib { ... } }` loads the
// connected routes plugin, and `| implied` did not list it.
func TestWrittenEndpointDependencyListedAsImplied(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		writer     = "test-written-owner"
		hardDep    = "test-written-hard-dep"
		optional   = "test-written-optional-dep"
		optionRoot = "test-optional-section"
	)
	registerRequiredStub(t, &registry.Registration{
		Name:                 writer,
		Dependencies:         []string{hardDep},
		OptionalDependencies: []string{optional},
	})
	registerRequiredStub(t, &registry.Registration{Name: hardDep})
	registerRequiredStub(t, &registry.Registration{Name: optional, ConfigRoots: []string{optionRoot}})

	written := []plugin.PluginConfig{{Name: writer, CompiledPlugin: writer, Internal: true, Encoder: "json"}}
	plugins, err := config.ExpandDependencies(written, config.ConfigNeedHolds(map[string]any{}))
	require.NoError(t, err)
	for _, p := range plugins {
		assert.Equal(t, p.Name != writer, p.Implied, "Implied on %s", p.Name)
	}

	t.Run("live", func(t *testing.T) {
		s := &Server{config: &ServerConfig{
			Plugins:         plugins,
			ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
		}}
		s.recordImpliedEndpointReasons()
		got := impliedByName(s.AutoLoadedEndpoints())
		assert.NotContains(t, got, writer, "a written endpoint is never implied")
		assert.Equal(t, AutoLoadReasonDependency, got[hardDep].ReasonKind)
		assert.Equal(t, "dependency of "+writer, got[hardDep].ImpliedBy)
		assert.Equal(t, AutoLoadReasonDependency, got[optional].ReasonKind)
		assert.Equal(t, "optional dependency of "+writer, got[optional].ImpliedBy)
	})

	t.Run("live, the added dependency's own section is written", func(t *testing.T) {
		s := &Server{config: &ServerConfig{
			Plugins:         plugins,
			ConfiguredPaths: []string{optionRoot},
			ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{optionRoot: map[string]any{}}),
		}}
		s.recordImpliedEndpointReasons()
		got := impliedByName(s.AutoLoadedEndpoints())
		assert.Equal(t, AutoLoadReasonConfigPath, got[optional].ReasonKind)
		assert.Equal(t, optionRoot, got[optional].ReasonSource)
		assert.Equal(t, "dependency of "+writer, got[hardDep].ImpliedBy)
	})

	t.Run("offline", func(t *testing.T) {
		tree := config.NewTree()
		endpoint := config.NewTree()
		endpoint.Set("internal", writer)
		tree.GetOrCreateContainer("bus").AddListEntry("endpoint", writer, endpoint)

		got := impliedByName(EvaluateImpliedEndpoints(tree))
		assert.NotContains(t, got, writer, "a written endpoint is never implied")
		assert.Equal(t, "dependency of "+writer, got[hardDep].ImpliedBy)
		assert.Equal(t, "optional dependency of "+writer, got[optional].ImpliedBy)
	})
}

// TestReloadKeepsRootOwnerARunningPluginRequires removes the config section
// of a plugin another running plugin depends on.
//
// VALIDATES: a reload that removes a plugin's own section keeps the plugin
// when a plugin that keeps running pulls it as a hard or an unconditional
// optional dependency (keepRequiredProcesses over
// registry.ResolveDependencies), also for a nil tree; a plugin nothing
// requires still stops with its section, and removing both sections stops
// both.
// PREVENTS: removing a written `connected { }` block stopping the connected
// routes plugin the BGP RIB still depends on, so connected routes leave the
// Loc-RIB until the next restart.
func TestReloadKeepsRootOwnerARunningPluginRequires(t *testing.T) {
	for _, edge := range []string{"hard", "optional"} {
		t.Run(edge, func(t *testing.T) {
			s := newRequiredFixture(t, edge)
			left := map[string]any{reqKeeperRoot: map[string]any{}, reqOtherRoot: map[string]any{}}
			assert.Empty(t, s.collectProcessesForRemovedConfigPaths([]string{reqDependRoot}, left),
				"a plugin a running plugin requires keeps running")
			assert.False(t, s.collectProcessesForRemovedConfigPaths([]string{reqDependRoot}, nil)[reqRequired],
				"a nil tree keeps a hard or unconditional optional dependency")
			assert.True(t, s.collectProcessesForRemovedConfigPaths([]string{reqOtherRoot}, map[string]any{reqKeeperRoot: map[string]any{}})[reqUnrelated],
				"a plugin nothing requires stops with its section")
			both := s.collectProcessesForRemovedConfigPaths([]string{reqKeeperRoot, reqDependRoot}, map[string]any{reqOtherRoot: map[string]any{}})
			assert.True(t, both[reqKeeper])
			assert.True(t, both[reqRequired], "with its dependent gone, nothing keeps it")
		})
	}
}

// TestReloadRecordsAKeptOwnerAsTheDependency re-attributes a kept owner after
// the stop.
//
// VALIDATES: reattributeAutoLoadReasons records a plugin kept for its
// dependent as that plugin's dependency, so `| implied` lists it, a plugin
// whose section stays keeps its reason, and a later removal of the dependent
// stops the kept plugin as an orphan.
// PREVENTS: a kept plugin left recorded for a section it no longer has, which
// no orphan pass would ever stop.
func TestReloadRecordsAKeptOwnerAsTheDependency(t *testing.T) {
	s := newRequiredFixture(t, "optional")
	s.reattributeAutoLoadReasons(map[string]any{reqKeeperRoot: map[string]any{}, reqOtherRoot: map[string]any{}})

	reason := mustReason(t, s, reqRequired)
	assert.Equal(t, AutoLoadReasonDependency, reason.Kind)
	assert.Equal(t, reqKeeper, reason.Source)
	assert.Equal(t, AutoLoadReasonConfigPath, mustReason(t, s, reqUnrelated).Kind, "a plugin whose section stays keeps its reason")
	assert.Equal(t, "optional dependency of "+reqKeeper, impliedByName(s.AutoLoadedEndpoints())[reqRequired].ImpliedBy)

	stops := s.collectProcessesForRemovedConfigPaths([]string{reqKeeperRoot}, map[string]any{reqOtherRoot: map[string]any{}})
	assert.True(t, stops[reqKeeper])
	assert.True(t, stops[reqRequired], "a kept plugin recorded as a dependency stops with the plugin that required it")
}

// TestReloadRestoredSectionMovesReasonBack writes a kept owner's section again.
//
// VALIDATES: reattributeAutoLoadReasons records a plugin recorded as a
// dependency for its own section once the tree holds that section again.
// PREVENTS: a compensation or a later reload that restores `connected { }`
// leaving connected recorded as the BGP RIB's dependency.
func TestReloadRestoredSectionMovesReasonBack(t *testing.T) {
	s := newRequiredFixture(t, "optional")
	s.recordAutoLoadReasons([]AutoLoadedEndpoint{impliedEntry(reqRequired, AutoLoadReason{Kind: AutoLoadReasonDependency, Source: reqKeeper})})

	s.reattributeAutoLoadReasons(map[string]any{reqKeeperRoot: map[string]any{}, reqDependRoot: map[string]any{}, reqOtherRoot: map[string]any{}})
	reason := mustReason(t, s, reqRequired)
	assert.Equal(t, AutoLoadReasonConfigPath, reason.Kind)
	assert.Equal(t, reqDependRoot, reason.Source)
}

// TestReloadThatWritesTheSectionKeepsTheOrphanedOwner removes the dependent
// and writes the dependency's section in one reload, before any
// re-attribution ran.
//
// VALIDATES: keepRequiredProcesses keeps a plugin the orphan pass collected
// when the tree the stop leaves holds its own section.
// PREVENTS: one reload that removes `bgp` and adds `connected { }` stopping
// connected, because the orphan pass read its recorded dependency reason and
// reattributeAutoLoadReasons runs only after the stop.
func TestReloadThatWritesTheSectionKeepsTheOrphanedOwner(t *testing.T) {
	s := newRequiredFixture(t, "optional")
	s.recordAutoLoadReasons([]AutoLoadedEndpoint{impliedEntry(reqRequired, AutoLoadReason{Kind: AutoLoadReasonDependency, Source: reqKeeper})})

	stops := s.collectProcessesForRemovedConfigPaths([]string{reqKeeperRoot}, map[string]any{reqDependRoot: map[string]any{}, reqOtherRoot: map[string]any{}})
	assert.True(t, stops[reqKeeper])
	assert.False(t, stops[reqRequired], "a plugin whose section the new tree holds never stops as an orphan")
}

// TestReloadRefusedWhenSurvivorDependenciesDoNotResolve removes a section
// while a surviving plugin declares a hard dependency this build lacks.
//
// VALIDATES: selectReloadAutoLoadWithReasons refuses the reload, naming the
// missing dependency, before any stop executes; the stop collectors answer
// the collected set unreduced (keepRequiredOrAll).
// PREVENTS: a reload stopping plugins when what the survivors require is
// unknown, or silently keeping nothing without saying why.
func TestReloadRefusedWhenSurvivorDependenciesDoNotResolve(t *testing.T) {
	s := newRequiredFixture(t, "missing")
	left := map[string]any{reqKeeperRoot: map[string]any{}, reqOtherRoot: map[string]any{}}

	_, err := s.selectReloadAutoLoadWithReasons(nil, left, nil, []string{reqDependRoot}, nil, false)
	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrMissingDependency)
	assert.Contains(t, err.Error(), reqMissing)

	assert.True(t, s.collectProcessesForRemovedConfigPaths([]string{reqDependRoot}, left)[reqRequired],
		"the collectors answer the unreduced set when the keep cannot resolve")
}
