// VALIDATES: spec-show-rib-8-isis AC-13 -- a boot whose config declares a
// compiled NeedsDataPlane producer as an explicit bus endpoint (in-process,
// `process separate`, or under an alias) and chooses no FIB plugin starts the
// data-plane writer, with its own dependencies, in the config-path phase,
// before the explicit phase starts the producer; a foreign `external { run }`
// program named like that producer starts no writer.
// PREVENTS: `bus { endpoint isis { internal isis; } }` running IS-IS with no
// fib-kernel and no rib, so its routes reach no kernel table and `show rib
// isis` is refused.

package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// Fixture names, registered under a registry snapshot so the judgement sees
// only them and no shipped producer or writer.
const (
	explicitProducer     = "explicit-producer-fixture"
	explicitProducerRoot = "explicit-producer-root"
	explicitPlane        = "explicit-plane-fixture"
	explicitWriter       = "explicit-writer-fixture"
	explicitWriterRoot   = "xfib/explicit-writer"
	explicitWriterDep    = "explicit-writer-dep-fixture"
)

// registerExplicitProducerFixtures registers a NeedsDataPlane producer owning
// one config root, a writer programming the fixture data plane, and the
// writer's hard dependency (as rib is fib-kernel's).
func registerExplicitProducerFixtures(t *testing.T) {
	t.Helper()
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	run := func(net.Conn) int { return 0 }
	cli := func([]string) int { return 0 }
	regs := []registry.Registration{
		{Name: explicitWriterDep, Description: "test writer dependency", RunEngine: run, CLIHandler: cli},
		{
			Name: explicitProducer, Description: "test producer", RunEngine: run, CLIHandler: cli,
			NeedsDataPlane: true, ConfigRoots: []string{explicitProducerRoot},
		},
		{
			Name: explicitWriter, Description: "test writer", RunEngine: run, CLIHandler: cli,
			ProgramsFIB: true, DataPlane: explicitPlane, ConfigRoots: []string{explicitWriterRoot},
			Dependencies: []string{explicitWriterDep},
		},
	}
	for i := range regs {
		require.NoError(t, registry.Register(regs[i]))
	}
}

// explicitProducerServer is a boot server whose config holds the producer's
// section, selects the fixture data plane, and declares configured.
func explicitProducerServer(configured []plugin.PluginConfig) *Server {
	return &Server{
		config: &ServerConfig{
			ConfigNeedHolds: holdsForEmptyConfig,
			ConfiguredPaths: []string{explicitProducerRoot},
			DataPlane:       explicitPlane,
			Plugins:         configured,
		},
		registry:      plugin.NewPluginRegistry(),
		loadedPlugins: make(map[instancekey.Key]bool),
	}
}

// TestExplicitProducerEndpointStartsTheDataPlaneWriter proves an explicit
// compiled producer endpoint is a producer of the boot judgement. Method: the
// config-path phase of a boot whose only producer is the explicit endpoint,
// in each process mode, then the phase split boot makes from it.
func TestExplicitProducerEndpointStartsTheDataPlaneWriter(t *testing.T) {
	registerExplicitProducerFixtures(t)

	for name, endpoint := range map[string]plugin.PluginConfig{
		"in-process":       {Name: explicitProducer, CompiledPlugin: explicitProducer, Internal: true},
		"process separate": {Name: explicitProducer, CompiledPlugin: explicitProducer, SeparateProcess: true},
		"aliased endpoint": {Name: "producer-alias", CompiledPlugin: explicitProducer, Internal: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := explicitProducerServer([]plugin.PluginConfig{endpoint})

			got, err := s.getConfigPathAutoLoaded()
			require.NoError(t, err)
			reasons := make(map[string]AutoLoadReason, len(got))
			for i := range got {
				reasons[got[i].Config.Name] = got[i].Reason
			}

			assert.NotContains(t, reasons, explicitProducer,
				"the explicit endpoint starts the producer; the config-path phase must not start a second copy")
			require.Contains(t, reasons, explicitWriter,
				"an explicit producer endpoint with no FIB choice must start the writer of the selected data plane")
			assert.Equal(t, AutoLoadReasonDataPlane, reasons[explicitWriter].Kind)
			assert.Equal(t, "data plane "+explicitPlane+" for "+explicitProducer, reasons[explicitWriter].ImpliedBy(),
				"the writer's reason must name the producer that needs it")
			require.Contains(t, reasons, explicitWriterDep, "the writer must bring its own hard dependency")
			assert.Equal(t, AutoLoadReasonDependency, reasons[explicitWriterDep].Kind)
			assert.Equal(t, explicitWriter, reasons[explicitWriterDep].Source)

			first, remaining, err := startupSelectedPhases(autoLoadedConfigs(got), s.config.Plugins)
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{explicitWriter, explicitWriterDep}, configNames(first),
				"the writer and its dependency start in the config-path phase")
			assert.Equal(t, []string{endpoint.Name}, configNames(remaining),
				"the producer starts in the explicit phase, after its writer")
		})
	}

	t.Run("explicit writer endpoint is the FIB choice", func(t *testing.T) {
		s := explicitProducerServer([]plugin.PluginConfig{
			{Name: explicitProducer, CompiledPlugin: explicitProducer, Internal: true},
			{Name: explicitWriter, CompiledPlugin: explicitWriter, Internal: true},
		})
		got, err := s.getConfigPathAutoLoaded()
		require.NoError(t, err)
		assert.Empty(t, got, "a configured writer is already chosen, so the engine adds none")
	})
}

// TestForeignExternalEndpointNamedLikeAProducerStartsNoWriter proves a foreign
// program is not the compiled registration that shares its name: it declares
// its own needs over the protocol, so boot neither auto-loads the compiled
// producer beside it nor starts a writer for it.
func TestForeignExternalEndpointNamedLikeAProducerStartsNoWriter(t *testing.T) {
	registerExplicitProducerFixtures(t)

	foreign := plugin.PluginConfig{Name: explicitProducer, Run: "/usr/local/bin/foreign-producer"}
	require.True(t, foreign.RunsExternalProgram(), "the fixture must be a foreign external program")
	s := explicitProducerServer([]plugin.PluginConfig{foreign})

	got, err := s.getConfigPathAutoLoaded()
	require.NoError(t, err)
	assert.Empty(t, got, "a foreign program named like a producer must start no writer")
}
