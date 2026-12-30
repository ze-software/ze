// Design: docs/architecture/plugin/plugin-system.md -- the FIB writer that runs for a configuration
// Related: ../fib_writers.go -- FIBWritersThatWillRun

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// Goal: every caller learns which FIB writers a start loads from the configuration and
// the `--plugin` of the process.
// Method: ask about one configuration for each way a writer is chosen, over the
// plugins of this build, and compare with a fixed list. This test does not ask boot.
// TestFIBWritersThatWillRunAskBoot (internal/component/plugin/server) does.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The writer that runs".
// PREVENTS: a router with static routes, OSPF or IS-IS and no `fib` block that is
// read as one with no writer, and one that runs BGP alone read as one with it. A
// writer given with `--plugin` that is left out, or replaced by one that does not run.
// A foreign program under the name of a FIB plugin that is read as that plugin.
func TestFIBWritersThatWillRunMatchBoot(t *testing.T) {
	block := func() map[string]any { return map[string]any{} }
	vpp := map[string]any{"backend": "vpp"}
	for _, tc := range []struct {
		name string
		tree map[string]any
		cli  []string // what `--plugin` gives
		want []string
	}{
		{"written", map[string]any{"bgp": block(), "fib": map[string]any{"kernel": block()}}, nil, []string{"fib-kernel"}},
		{"static", map[string]any{"bgp": block(), "static": block()}, nil, []string{"fib-kernel"}},
		{"ospf", map[string]any{"bgp": block(), "ospf": block()}, nil, []string{"fib-kernel"}},
		{"isis", map[string]any{"bgp": block(), "isis": block()}, nil, []string{"fib-kernel"}},
		{"static on vpp", map[string]any{"static": block(), "interface": vpp}, nil, []string{"fib-vpp"}},
		{"both written on vpp", map[string]any{"bgp": block(), "interface": vpp, "fib": map[string]any{"kernel": block(), "vpp": block()}}, nil, []string{"fib-kernel", "fib-vpp"}},
		{"a chosen writer stands alone beside a producer", map[string]any{"static": block(), "fib": map[string]any{"dummy": block()}}, nil, []string{"fib-dummy"}},
		{"bgp alone", map[string]any{"bgp": block()}, nil, nil},
		{"static, a writer on the command line", map[string]any{"bgp": block(), "static": block()}, []string{"ze.fib-dummy"}, []string{"fib-dummy"}},
		{"bgp alone, a writer on the command line", map[string]any{"bgp": block()}, []string{"ze.fib-kernel"}, []string{"fib-kernel"}},
		{"static, a foreign program named fib-kernel", map[string]any{"bgp": block(), "static": block(), "bus": map[string]any{"endpoint": map[string]any{
			"fib-kernel": map[string]any{"external": map[string]any{"run": "/opt/my-fib"}},
		}}}, nil, nil},
		{"static, a foreign program named fib-kernel on the command line", map[string]any{"bgp": block(), "static": block()}, []string{"/opt/bin/fib-kernel"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := config.CommandLinePlugins()
			t.Cleanup(func() { config.RecordCommandLinePlugins(saved) })
			config.RecordCommandLinePlugins(tc.cli)
			tree, err := config.TreeFromPluginMap(tc.tree)
			require.NoError(t, err)
			writers, err := config.FIBWritersThatWillRun(tree)
			require.NoError(t, err)
			assert.Equal(t, tc.want, writers)
		})
	}
}
