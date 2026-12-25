package server

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// registerStage1DependencyPlugins registers a provider and a dependent whose
// registry row and Stage 1 declaration both name the provider as a hard
// dependency, the shape bgp-gr has with bgp-rib.
func registerStage1DependencyPlugins(t *testing.T, provider, dependent string) {
	t.Helper()
	registerLifecyclePlugin(t, provider, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(provider, conn)
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	})
	registerLifecyclePluginWithDeps(t, dependent, []string{provider}, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(dependent, conn)
		if err := p.Run(context.Background(), &sdk.Registration{Dependencies: []string{provider}}); err != nil {
			return 1
		}
		return 0
	})
}

// TestStage1DependencyAcceptsAutoLoadedProvider proves a Stage 1 dependency
// is satisfied by a provider the daemon auto-loaded, not only by one the
// operator wrote in a `bus { }` block.
//
// VALIDATES: a plugin auto-loaded for a config root, whose dependency the
// registry resolution started beside it, passes its own Stage 1 declaration.
// PREVENTS: `ze start` refusing the web harness's BGP config with
// `plugin "bgp-gr" requires "bgp-rib"`: bgp-gr and bgp-rib are both
// auto-loaded for `bgp { }`, and the Stage 1 check read only the operator's
// plugin list.
// Method: one startup phase holding both plugins, as resolveAutoLoadWithReasons builds
// it, over a server whose config names no plugin.
func TestStage1DependencyAcceptsAutoLoadedProvider(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const provider = "stage1-dep-provider"
	const dependent = "stage1-dep-dependent"
	registerStage1DependencyPlugins(t, provider, dependent)

	s, _ := newLifecycleStartupServer(t)
	require.False(t, s.hasConfiguredPlugin(keytest.Default(provider)), "the provider must come from auto-load, not the config")

	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: provider, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: dependent, Internal: true, Encoder: plugin.EncodingJSON},
	})
	require.NoError(t, err)
}

// TestStage1DependencyRefusesAbsentProvider proves the Stage 1 check still
// refuses a dependency nothing configured and nothing started.
//
// VALIDATES: the refusal names the plugin and the dependency it lacks, and,
// since the provider is in this build, the internal block that loads it
// (spec-operator-errors-name-the-fix AC-10), as an ErrMissingDependency.
// PREVENTS: the auto-load acceptance above turning into accepting any name.
// Method: a startup phase holding the dependent alone.
func TestStage1DependencyRefusesAbsentProvider(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const provider = "stage1-absent-provider"
	const dependent = "stage1-absent-dependent"
	registerStage1DependencyPlugins(t, provider, dependent)

	s, _ := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: dependent, Internal: true, Encoder: plugin.EncodingJSON},
	})
	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrMissingDependency)
	var missing *registry.MissingDependencyError
	require.ErrorAs(t, err, &missing)
	assert.Equal(t, `plugin "stage1-absent-dependent" needs plugin "stage1-absent-provider", and the configuration does not load it`+"\n"+
		`"stage1-absent-dependent" does not work without "stage1-absent-provider", so ze refuses to start it`+"\n"+
		`fix: add 'bus { endpoint stage1-absent-provider { internal stage1-absent-provider; } }' to the config, `+
		`or remove the configuration that loads "stage1-absent-dependent"`, missing.Error())
	assert.Contains(t, err.Error(), missing.Error())
}

// TestStage1RefusesDependencyCycle proves that a forked external program whose
// Stage 1 ordering declaration closes a dependency cycle with the daemon's
// selected plugins is refused at Stage 1 with an operator error naming both
// plugins, the edge, and the fix, and is never registered.
//
// VALIDATES: AC-14 -- Stage 1 refuses cyclic dependencies, optional
// dependencies, and start-after edges against both compiled and external
// selected plugins.
// PREVENTS: a forked program introducing a cycle that startupSelectedPhases
// never saw, which would leave peer-state delivery order undefined at runtime.
func TestStage1RefusesDependencyCycle(t *testing.T) {
	t.Run("external program closes cycle with selected compiled plugin", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		const compiledName = "stage1-cycle-compiled"
		const externalName = "stage1-cycle-external"

		require.NoError(t, registry.Register(registry.Registration{
			Name:        compiledName,
			Description: "compiled plugin ordered after externalName",
			StartAfter:  []string{externalName},
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
		}))

		s, _ := newLifecycleStartupServer(t)
		s.config.Plugins = []plugin.PluginConfig{
			{Name: compiledName, Internal: true, Run: "ze." + compiledName},
			{Name: externalName, Run: "/usr/local/bin/stage1-cycle-external"},
		}
		s.markPluginLoaded(keytest.Default(compiledName))

		extProc := process.NewProcess(s.config.Plugins[1])
		sink := &engineStartupSink{s: s, proc: extProc}

		err := sink.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Dependencies:    []string{compiledName},
		})
		require.Error(t, err)
		require.ErrorIs(t, err, registry.ErrCircularDependency)
		opErr, isOper := errors.AsType[*opererr.Error](err)
		require.True(t, isOper, "Stage 1 cycle refusal must be an *opererr.Error")
		assert.Contains(t, opErr.Problem(), externalName)
		assert.Contains(t, opErr.Problem(), compiledName)
		assert.Contains(t, opErr.Problem(), "dependencies")
		assert.Contains(t, opErr.Fix(), "remove")
		assert.Contains(t, opErr.Fix(), compiledName)
		assert.Nil(t, s.registry.LookupRegistration(externalName),
			"refused external plugin must not be registered")
	})

	t.Run("two external programs close cycle through Stage 1", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		const extA = "stage1-cycle-ext-a"
		const extB = "stage1-cycle-ext-b"

		s, _ := newLifecycleStartupServer(t)
		s.config.Plugins = []plugin.PluginConfig{
			{Name: extA, Run: "/usr/local/bin/ext-a"},
			{Name: extB, Run: "/usr/local/bin/ext-b"},
		}

		sinkA := &engineStartupSink{s: s, proc: process.NewProcess(s.config.Plugins[0])}
		require.NoError(t, sinkA.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			StartAfter:      []string{extB},
		}))

		sinkB := &engineStartupSink{s: s, proc: process.NewProcess(s.config.Plugins[1])}
		err := sinkB.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			OptionalDependencies: []string{extA},
		})
		require.Error(t, err)
		require.ErrorIs(t, err, registry.ErrCircularDependency)
		opErr, isOper := errors.AsType[*opererr.Error](err)
		require.True(t, isOper, "Stage 1 cycle refusal must be an *opererr.Error")
		assert.Contains(t, opErr.Problem(), extB)
		assert.Contains(t, opErr.Problem(), extA)
		assert.Contains(t, opErr.Problem(), "optional-dependencies")
		assert.Contains(t, opErr.Fix(), "remove")
		assert.Contains(t, opErr.Fix(), extA)
		assert.Nil(t, s.registry.LookupRegistration(extB),
			"refused external plugin must not be registered")
	})
}

// TestStage1AcceptsEdgeToUnselectedPlugin proves the AC-14 survivor: an
// external program's optional-dependencies or start-after edge naming a plugin
// that is not selected by this daemon is inert in TopologicalGraphTiers and
// must be accepted at Stage 1, even when that unselected plugin is registered
// globally with a reverse edge.
//
// VALIDATES: AC-14 survivor -- edges to unselected plugins do not fail Stage 1.
// PREVENTS: over-broad cycle checking against unselected registry entries
// refusing valid third-party ordering declarations.
func TestStage1AcceptsEdgeToUnselectedPlugin(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const unselected = "stage1-unselected-plugin"
	const externalName = "stage1-ext-solo"

	// Register unselected globally with a back-edge to externalName so the test
	// proves unselected plugins are excluded from the daemon's selected graph.
	require.NoError(t, registry.Register(registry.Registration{
		Name:         unselected,
		Description:  "unselected compiled plugin with reverse edge",
		Dependencies: []string{externalName},
		RunEngine:    func(net.Conn) int { return 0 },
		CLIHandler:   func([]string) int { return 0 },
	}))

	s, _ := newLifecycleStartupServer(t)
	s.config.Plugins = []plugin.PluginConfig{
		{Name: externalName, Run: "/usr/local/bin/stage1-ext-solo"},
	}

	sink := &engineStartupSink{s: s, proc: process.NewProcess(s.config.Plugins[0])}
	err := sink.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion:      rpc.ProtocolVersion,
		OptionalDependencies: []string{unselected},
		StartAfter:           []string{unselected},
	})
	require.NoError(t, err)
	require.NotNil(t, s.registry.LookupRegistration(externalName))
}
