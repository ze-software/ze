// Design: docs/architecture/plugin/plugin-system.md -- the FIB writer that runs for a configuration
// Related: startup_autoload.go -- getConfigPathAutoLoaded, the selection of boot
// Related: ../../config/fib_writers.go -- FIBWritersThatWillRun

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// Goal: config.FIBWritersThatWillRun, which reads a configuration alone, answers the
// writers that boot loads.
// Method: for each way a writer is chosen, give one configuration to that function and
// to the selection of boot, over the plugins of this build. No plugin starts.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The writer that runs".
// PREVENTS: a prediction that names fib-kernel while a foreign program has its name.
// Boot then loads no writer of ze, so nothing of ze keeps a route over a restart.
func TestFIBWritersThatWillRunAskBoot(t *testing.T) {
	const ldp = "ldp { lsr-id 192.0.2.1; }\n"
	foreign := func(name string) string {
		return "bus { endpoint " + name + ` { external { run "/opt/my-fib"; } } }` + "\n"
	}
	for _, tc := range []struct {
		name string
		text string
		cli  []string // what `--plugin` gives
		want []string
	}{
		{name: "a producer", text: ldp, want: []string{"fib-kernel"}},
		{name: "a producer on vpp", text: "interface { backend vpp; }\n" + ldp, want: []string{"fib-vpp"}},
		{name: "a written writer", text: "fib { kernel { } }\n", want: []string{"fib-kernel"}},
		{name: "a written writer beside a producer", text: "fib { dummy { } }\n" + ldp, want: []string{"fib-dummy"}},
		{name: "an endpoint runs a writer under another name", text: "bus { endpoint mine { internal fib-kernel; } }\n" + ldp, want: []string{"fib-kernel"}},
		{name: "a writer on the command line", text: ldp, cli: []string{"ze.fib-dummy"}, want: []string{"fib-dummy"}},
		{name: "a foreign program has the name of the writer", text: foreign("fib-kernel") + ldp},
		{name: "the same beside the block of that writer", text: foreign("fib-kernel") + "fib { kernel { } }\n" + ldp},
		{name: "a foreign program has the name of another writer", text: foreign("fib-vpp") + ldp},
		{name: "a foreign program on the command line", text: ldp, cli: []string{"/opt/bin/fib-kernel"}},
		{name: "a foreign program with its own name", text: foreign("my-fib") + ldp, want: []string{"fib-kernel"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := config.CommandLinePlugins()
			t.Cleanup(func() { config.RecordCommandLinePlugins(saved) })
			config.RecordCommandLinePlugins(tc.cli)
			schema, err := config.YANGSchema()
			require.NoError(t, err)
			tree, err := config.NewParser(schema).Parse(tc.text)
			require.NoError(t, err)

			boot := bootFIBWriters(t, tree, tc.cli)
			assert.ElementsMatch(t, tc.want, boot, "what boot loads")
			writers, err := config.FIBWritersThatWillRun(tree)
			require.NoError(t, err)
			assert.ElementsMatch(t, boot, writers)
		})
	}
}

// bootFIBWriters answers the FIB writers of ze that boot loads for tree and cli: the
// ones among the plugins the loader hands the server, and the ones the server adds.
func bootFIBWriters(t *testing.T, tree *config.Tree, cli []string) []string {
	t.Helper()
	treeMap := tree.ToMap()
	needHolds := config.ConfigNeedHolds(treeMap)
	declared, err := config.ExtractPluginsFromTree(tree)
	require.NoError(t, err)
	declared, err = config.MergeCliPlugins(declared, cli)
	require.NoError(t, err)
	declared, err = config.ExpandDependencies(declared, needHolds)
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	plane, err := config.ResolvePrimaryDataPlaneFromMap(treeMap, schema)
	require.NoError(t, err)

	s := &Server{
		config: &ServerConfig{
			ConfigNeedHolds: needHolds, ConfiguredPaths: config.CollectContainerPaths(tree),
			DataPlane: plane, Plugins: declared,
		},
		registry: plugin.NewPluginRegistry(), loadedPlugins: make(map[string]bool),
	}
	added, err := s.getConfigPathPlugins()
	require.NoError(t, err)

	var writers []string
	for _, started := range [][]plugin.PluginConfig{declared, added} {
		for i := range started {
			if name := started[i].CompiledIdentity(); registry.ProgramsFIB(name) {
				writers = append(writers, name)
			}
		}
	}
	return writers
}
