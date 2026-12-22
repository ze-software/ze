package detect

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// init stands in for the two flow source plugins, which this package does not
// link and every shipped build has. The check asks the registry for them before
// it names their commands.
func init() {
	for _, name := range []string{flowExportPlugin, trafficUsagePlugin} {
		if registry.Has(name) {
			continue
		}
		if err := registerSourceStandIn(name); err != nil {
			panic("BUG: ddos detect test: " + name + " stand-in refused: " + err.Error())
		}
	}
}

func registerSourceStandIn(name string) error {
	return registry.Register(registry.Registration{
		Name:              name,
		Description:       "stand-in for the doctor tests",
		RunsInProcessOnly: true,
		RunEngine:         func(net.Conn) int { return 0 },
	})
}

// buildWithOnly makes the registry hold the named plugins and no other, as a
// build without the rest does, and restores it when the test ends.
func buildWithOnly(t *testing.T, names ...string) {
	t.Helper()
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()
	for _, name := range names {
		require.NoError(t, registerSourceStandIn(name))
	}
}

// listEth0 lists one interface under traffic usage and leaves the rest of the
// block at its defaults, so traffic usage counts nothing yet.
func listEth0(tree *config.Tree) {
	tree.GetOrCreateContainer("traffic").GetOrCreateContainer("usage").
		GetOrCreateContainer("interfaces").AddListEntry("interface", "eth0", config.NewTree())
}

// TestCheckFlowSourceOffersWhatTheBuildHas drives builds that lack one
// flow source plugin. A build that lacks both refuses `ddos detect enabled true`
// before doctor runs this check.
//
// VALIDATES: with one source in the build the whole fix is that source's
// commands, and no build tag is named. Traffic usage with no listed interface
// gives the command that shows the interfaces, and the message asks for one.
// PREVENTS: a fix the build answers with an unknown-command error, or one with
// a placeholder in it.
func TestCheckFlowSourceOffersWhatTheBuildHas(t *testing.T) {
	const (
		conntrackFix = "set flow-export conntrack enabled true"
		usageFix     = "set traffic usage enabled true\nset traffic usage interfaces interface eth0 track-ip true"
		askInterface = "list the interface to watch under `traffic usage interfaces interface`"
	)
	nothing := func(*config.Tree) {}
	characterizeOff := func(tree *config.Tree) {
		tree.GetContainerPath(configRoot).Set("characterize-enable", "false")
	}
	usageOnly := []string{trafficUsagePlugin}
	conntrackOnly := []string{flowExportPlugin}
	cases := map[string]struct {
		plugins   []string
		configure func(*config.Tree)
		fix       string
		says      string
		omits     []string
	}{
		"traffic usage only, none listed": {usageOnly, nothing, "ze show interface", askInterface, []string{"flow-export", "build tag"}},
		"traffic usage only, listed":      {usageOnly, listEth0, usageFix, "only `traffic usage`", []string{"flow-export", "build tag", askInterface}},
		"traffic usage only, characterization off, none listed": {
			usageOnly, characterizeOff, "ze show interface", askInterface, []string{"flow-export", "build tag"},
		},
		"traffic usage only, characterization off, listed": {usageOnly, func(tree *config.Tree) {
			characterizeOff(tree)
			listEth0(tree)
		}, usageFix, "`ddos detect characterize-enable` is false", []string{"flow-export", "build tag", askInterface}},
		"conntrack only": {conntrackOnly, nothing, conntrackFix, "names the victim", []string{"traffic usage", "build tag"}},
		"conntrack only, characterization off": {
			conntrackOnly, characterizeOff, "set ddos detect characterize-enable true\n" + conntrackFix,
			"`ddos detect characterize-enable` is false", []string{"traffic usage", "build tag"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			buildWithOnly(t, tc.plugins...)
			tree := enabledDetectTree()
			tc.configure(tree)
			diags := checkFlowSource(registry.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorDDoSDetectNoFlowSource, diags[0].Code)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, tc.says)
			for _, text := range tc.omits {
				assert.NotContains(t, diags[0].Message, text)
			}
		})
	}
}
