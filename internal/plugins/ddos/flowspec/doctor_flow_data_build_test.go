package flowspec

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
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
			panic("BUG: ddos flowspec test: " + name + " stand-in refused: " + err.Error())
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

// TestFlowDataCheckOffersWhatTheBuildHas drives builds that lack one flow
// source plugin, and the one that has both. A build that lacks both refuses
// `ddos detect enabled true` before doctor runs this check.
//
// VALIDATES: the whole fix holds only commands the build has. With flow-export
// absent, a starved fallback gets the traffic usage commands, and no build tag
// is named. When no source in the build can feed what is starved, the message
// names the missing build tags and the fix is a command that build has.
// PREVENTS: a fix the build answers with an unknown-command error, or one with
// a placeholder in it.
func TestFlowDataCheckOffersWhatTheBuildHas(t *testing.T) {
	const (
		conntrackFix = "set flow-export conntrack enabled true"
		usageFix     = "set traffic usage enabled true\nset traffic usage interfaces interface eth0 track-ip true"
		removeFix    = "delete ddos flowspec"
		askInterface = "list the interface to watch under `traffic usage interfaces interface`"
	)
	fallback := func(then func(*config.Tree)) *config.Tree {
		tree := enforceFlowDataTree()
		tree.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
		then(tree)
		return tree
	}
	nothing := func(*config.Tree) {}
	conntrackOn := func(tree *config.Tree) {
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	}
	both := []string{flowExportPlugin, trafficUsagePlugin}
	usageOnly := []string{trafficUsagePlugin}
	conntrackOnly := []string{flowExportPlugin}
	noData, noVictim := codeDoctorDDoSFlowspecNoFlowData, codeDoctorDDoSFlowspecFallbackNoVictim
	cases := map[string]struct {
		plugins []string
		tree    *config.Tree
		code    string
		fix     string
		says    string
		omits   []string
	}{
		"both, rules fed, none listed": {both, fallback(conntrackOn), noVictim, "ze show interface", askInterface, []string{"build tag"}},
		"conntrack only, rules starved": {
			conntrackOnly, fallback(nothing), noData, conntrackFix, "`blackhole-fallback` announces none either", []string{"traffic usage", "build tag"},
		},
		"conntrack only, fallback starved": {
			conntrackOnly, fallback(conntrackOn), noVictim, "set ddos flowspec blackhole-fallback false",
			"this ze was built without the build tag ze_trafficusage", []string{"ze_flowexport", askInterface},
		},
		"traffic usage only, fallback starved, none listed": {
			usageOnly, fallback(nothing), noData, "ze show interface", askInterface, []string{"build tag"},
		},
		"traffic usage only, fallback starved, listed": {
			usageOnly, fallback(listEth0), noData, usageFix, "only the `blackhole-fallback` rule can be announced", []string{"build tag", askInterface},
		},
		"traffic usage only, fallback acts": {
			usageOnly, fallback(nameVictims), noData, removeFix, "It still announces the blackhole-fallback rule", []string{"ze_trafficusage", askInterface},
		},
		"traffic usage only, no fallback": {
			usageOnly, enforceFlowDataTree(), noData, removeFix, "this ze was built without the build tag ze_flowexport", []string{"ze_trafficusage", askInterface},
		},
		"traffic usage only, alert": {
			usageOnly, flowDataTree(), noData, removeFix, "this ze was built without the build tag ze_flowexport", []string{"set ddos flowspec", askInterface},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			buildWithOnly(t, tc.plugins...)
			diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tc.tree})
			require.Len(t, diags, 1)
			assert.Equal(t, tc.code, diags[0].Code)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, tc.says)
			for _, text := range tc.omits {
				assert.NotContains(t, diags[0].Message, text)
			}
		})
	}
}

// TestDetectorOffOffersWhatTheBuildHas drives an enforcing responder whose
// detector is off, in builds that lack one or more of the plugins the fix names.
//
// VALIDATES: the responder is reported under its own code, and the whole fix is
// commands the build has and accepts. A build in which no rule could be
// announced even then removes the responder and names the build tags.
// PREVENTS: `ddos flowspec response-level enforce` passing `ze doctor` while no
// attack is ever reported to it, and a fix the commit refuses.
func TestDetectorOffOffersWhatTheBuildHas(t *testing.T) {
	const (
		enable       = "set ddos detect enabled true"
		characterize = "set ddos detect characterize-enable true"
		conntrack    = "set flow-export conntrack enabled true"
		usageFix     = "set traffic usage enabled true\nset traffic usage interfaces interface eth0 track-ip true"
		removeFix    = "delete ddos flowspec"
		askInterface = "list the interface to watch under `traffic usage interfaces interface`"
		noFlowExport = "this ze was built without the build tag ze_flowexport"
		withSources  = "enables the sources the rules are built from"
	)
	nothing := func(*config.Tree) {}
	conntrackOn := func(tree *config.Tree) {
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	}
	fallback := func(then func(*config.Tree)) func(*config.Tree) {
		return func(tree *config.Tree) {
			tree.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
			then(tree)
		}
	}
	all := []string{detectorPlugin, flowExportPlugin, trafficUsagePlugin}
	usageOnly := []string{detectorPlugin, trafficUsagePlugin}
	cases := map[string]struct {
		plugins   []string
		configure func(*config.Tree)
		fix       string
		says      string
		omits     []string
	}{
		"no source":     {all, nothing, enable + "\n" + conntrack, withSources, []string{"build tag", askInterface}},
		"rules are fed": {all, conntrackOn, enable, "The fix turns the detector on", []string{"build tag", askInterface}},
		"characterization off": {all, func(tree *config.Tree) {
			tree.GetContainerPath("ddos/detect").Set("characterize-enable", "false")
			conntrackOn(tree)
		}, enable + "\n" + characterize, withSources, []string{"build tag"}},
		"fallback, interface listed": {
			all, fallback(listEth0), enable + "\n" + conntrack + "\n" + usageFix, withSources, []string{askInterface},
		},
		"fallback, none listed": {all, fallback(nothing), enable + "\n" + conntrack, askInterface, []string{"build tag"}},
		"no flow-export, fallback listed": {
			usageOnly, fallback(listEth0), enable + "\n" + usageFix, withSources, []string{"build tag", askInterface},
		},
		"no flow-export, no fallback": {usageOnly, nothing, removeFix, noFlowExport, []string{"ze_trafficusage", askInterface}},
		"no flow source": {
			[]string{detectorPlugin}, fallback(nothing), removeFix, noFlowExport + " and without the build tag ze_trafficusage", []string{askInterface},
		},
		"no detector": {
			[]string{flowExportPlugin, trafficUsagePlugin}, nothing, removeFix, "this ze was built without the build tag ze_ddos", []string{"ze_flowexport"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			buildWithOnly(t, tc.plugins...)
			tree := enforceFlowDataTree()
			tree.GetContainerPath("ddos/detect").Set("enabled", "false")
			tc.configure(tree)
			diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, "doctor-ddos-flowspec-no-detector", diags[0].Code)
			assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, "`ddos detect enabled` is not true")
			assert.Contains(t, diags[0].Message, "if another plugin on this router publishes the attack events")
			assert.Contains(t, diags[0].Message, tc.says)
			for _, text := range tc.omits {
				assert.NotContains(t, diags[0].Message, text)
			}
		})
	}
}

// TestDetectorOffFixEndsEveryFinding applies the lines of the longest fix.
//
// VALIDATES: after one pass the check reports neither the detector nor the flow
// data nor the fallback.
// PREVENTS: a fix that trades one finding for the next.
func TestDetectorOffFixEndsEveryFinding(t *testing.T) {
	buildWithOnly(t, detectorPlugin, flowExportPlugin, trafficUsagePlugin)
	tree := enforceFlowDataTree()
	tree.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	detect := tree.GetContainerPath("ddos/detect")
	detect.Set("enabled", "false")
	detect.Set("characterize-enable", "false")
	listEth0(tree)
	diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	require.Equal(t, "set ddos detect enabled true\nset ddos detect characterize-enable true\nset flow-export conntrack enabled true\n"+
		"set traffic usage enabled true\nset traffic usage interfaces interface eth0 track-ip true", diags[0].Fix)

	detect.Set("enabled", "true")
	detect.Set("characterize-enable", "true")
	tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	tree.GetContainerPath("traffic/usage").Set("enabled", "true")
	for _, listed := range tree.GetContainerPath("traffic/usage/interfaces").GetList("interface") {
		listed.Set("track-ip", "true")
	}
	assert.Empty(t, checkFlowData(diagnostic.DoctorCheckContext{Tree: tree}))
}

// TestDetectorOffWithoutADetectBlock checks a responder with no `ddos detect`
// section at all, on both data planes.
//
// VALIDATES: an absent section is reported as a disabled one is, and on VPP the
// fix removes the responder, because no flow record exists there.
// PREVENTS: a fix that turns the detector on where it can feed no rule.
func TestDetectorOffWithoutADetectBlock(t *testing.T) {
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	if !registry.Has(detectorPlugin) {
		require.NoError(t, registerSourceStandIn(detectorPlugin))
	}
	tree := config.NewTree()
	tree.GetOrCreateContainer("ddos").GetOrCreateContainer("flowspec").Set("response-level", responseEnforce)
	diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorDDoSFlowspecNoDetector, diags[0].Code)
	assert.Equal(t, "set ddos detect enabled true\nset flow-export conntrack enabled true", diags[0].Fix)

	tree.GetOrCreateContainer("interface").Set("backend", "vpp")
	diags = checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorDDoSFlowspecNoDetector, diags[0].Code)
	assert.Equal(t, "delete ddos flowspec", diags[0].Fix)
	assert.Contains(t, diags[0].Message, "no source of flow records on VPP")
}
