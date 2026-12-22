package local

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// init registers the kernel backends that every accepted configuration selects by
// default. This test binary links no real backend, and importing iface
// makes the config loader judge the data plane. No test loads them.
func init() {
	if err := iface.RegisterBackend("kernel", func() (iface.Backend, error) {
		return nil, errors.New("this test binary has no interface backend")
	}); err != nil {
		panic("BUG: test interface backend registration refused: " + err.Error())
	}
	if err := firewall.RegisterBackend("kernel", func() (firewall.Backend, error) {
		return nil, errors.New("this test binary has no firewall backend")
	}); err != nil {
		panic("BUG: test firewall backend registration refused: " + err.Error())
	}
}

// addPlugins registers a stand-in for each named plugin the test binary does
// not link, and takes them out again when the test ends.
func addPlugins(t *testing.T, names ...string) {
	t.Helper()
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	for _, name := range names {
		if registry.Has(name) {
			continue
		}
		require.NoError(t, registry.Register(registry.Registration{
			Name:              name,
			Description:       "stand-in for the doctor tests",
			RunsInProcessOnly: true,
			RunEngine:         func(net.Conn) int { return 0 },
		}))
	}
}

// buildWithOnly makes the registry hold the named plugins and no other, as a
// build without the rest does, and restores it when the test ends.
func buildWithOnly(t *testing.T, names ...string) {
	t.Helper()
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()
	addPlugins(t, names...)
}

// enforcingTree is a configuration whose local responder drops attacks and that
// says nothing of the detector.
func enforcingTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("ddos").GetOrCreateContainer("local").Set("response-level", responseEnforce)
	return tree
}

// listEth0 lists one interface under traffic usage and leaves the rest of the
// block at its defaults, so traffic usage counts nothing yet.
func listEth0(tree *config.Tree) {
	tree.GetOrCreateContainer("traffic").GetOrCreateContainer("usage").
		GetOrCreateContainer("interfaces").AddListEntry("interface", "eth0", config.NewTree())
}

// TestDetectorCheckOffersWhatTheBuildHas drives an enforcing responder whose
// detector is off, in builds that lack one or more of the plugins the fix names.
//
// VALIDATES: the responder is reported under its own code, and the whole fix is
// commands the build has and accepts: the detector, and the source that names
// the victim when none does. A build that cannot turn the detector on removes
// the responder and names the build tags.
// PREVENTS: `ddos local response-level enforce` passing `ze doctor` while no
// attack is ever reported to it, and a fix the commit refuses.
func TestDetectorCheckOffersWhatTheBuildHas(t *testing.T) {
	const (
		enable       = "set ddos detect enabled true"
		characterize = "set ddos detect characterize-enable true"
		conntrack    = "set flow-export conntrack enabled true"
		usageFix     = "set traffic usage enabled true\nset traffic usage interfaces interface eth0 track-ip true"
		remove       = "delete ddos local"
		askInterface = "list the interface to watch under `traffic usage interfaces interface`"
	)
	nothing := func(*config.Tree) {}
	conntrackOn := func(tree *config.Tree) {
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	}
	characterizeOff := func(tree *config.Tree) {
		tree.GetOrCreateContainer("ddos").GetOrCreateContainer("detect").Set("characterize-enable", "false")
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
		"nothing configured": {all, nothing, enable + "\n" + conntrack, "flow records", []string{askInterface, "build tag"}},
		"detector written false": {all, func(tree *config.Tree) {
			tree.GetOrCreateContainer("ddos").GetOrCreateContainer("detect").Set("enabled", "false")
			conntrackOn(tree)
		}, enable, "The fix turns the detector on", []string{askInterface, "build tag"}},
		"characterization off": {all, characterizeOff, enable + "\n" + characterize + "\n" + conntrack, "flow records", []string{"build tag"}},
		"traffic usage names the victim": {all, func(tree *config.Tree) {
			characterizeOff(tree)
			listEth0(tree)
			usage := tree.GetContainerPath("traffic/usage")
			usage.Set("enabled", "true")
			usage.Set("track-ip", "true")
		}, enable, "The fix turns the detector on", []string{askInterface, "build tag"}},
		"no flow-export, listed": {usageOnly, listEth0, enable + "\n" + usageFix, "address counts", []string{"flow-export", askInterface, "build tag"}},
		"no flow-export, none listed": {
			usageOnly, nothing, enable, askInterface, []string{"flow-export", "build tag"},
		},
		"no flow source": {
			[]string{detectorPlugin}, nothing, remove,
			"this ze was built without the build tag ze_flowexport and without the build tag ze_trafficusage", []string{"set ", askInterface},
		},
		"no detector": {
			[]string{flowExportPlugin, trafficUsagePlugin}, nothing, remove,
			"this ze was built without the build tag ze_ddos", []string{"set ", askInterface},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			buildWithOnly(t, tc.plugins...)
			tree := enforcingTree()
			tc.configure(tree)
			diags := checkDetector(registry.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, "doctor-ddos-local-no-detector", diags[0].Code)
			assert.Equal(t, "warning", diags[0].Severity)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, "`ddos detect enabled` is not true")
			assert.Contains(t, diags[0].Message, "if another plugin on this router publishes the attack events")
			assert.Contains(t, diags[0].Message, tc.says)
			for _, text := range tc.omits {
				assert.NotContains(t, diags[0].Message, text)
			}

			if !strings.HasPrefix(tc.fix, enable) {
				return
			}
			tree.GetOrCreateContainer("ddos").GetOrCreateContainer("detect").Set("enabled", "true")
			assert.Empty(t, checkDetector(registry.DoctorCheckContext{Tree: tree}), "the fix ends the finding")
		})
	}
}

// TestDetectorCheckOnVPP checks the data plane the detector names no victim on.
//
// VALIDATES: under `interface backend vpp` the fix removes the responder, also
// with traffic usage counting addresses.
// PREVENTS: a fix that turns the detector on and still gives the responder
// nothing, or that the commit refuses, because conntrack is kernel-only.
func TestDetectorCheckOnVPP(t *testing.T) {
	addPlugins(t, detectorPlugin, flowExportPlugin, trafficUsagePlugin)
	tree := enforcingTree()
	listEth0(tree)
	tree.GetContainerPath("traffic/usage").Set("enabled", "true")
	tree.GetContainerPath("traffic/usage").Set("track-ip", "true")
	tree.GetOrCreateContainer("interface").Set("backend", "vpp")
	diags := checkDetector(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, "delete ddos local", diags[0].Fix)
	assert.Contains(t, diags[0].Message, "cannot name the victim of an attack on VPP")
}

// TestDetectorCheckSilent covers the configurations with nothing to report.
//
// VALIDATES: an enabled detector, an alert responder (written or by default),
// an absent responder and an unread configuration are no finding.
func TestDetectorCheckSilent(t *testing.T) {
	enabled := enforcingTree()
	enabled.GetOrCreateContainer("ddos").GetOrCreateContainer("detect").Set("enabled", "true")
	alert := enforcingTree()
	alert.GetContainerPath(configRoot).Set("response-level", "alert")
	unset := config.NewTree()
	unset.GetOrCreateContainer("ddos").GetOrCreateContainer("local")
	for name, tree := range map[string]*config.Tree{"enabled": enabled, "alert": alert, "unset": unset, "no responder": config.NewTree()} {
		assert.Empty(t, checkDetector(registry.DoctorCheckContext{Tree: tree}), name)
	}
	assert.Empty(t, checkDetector(registry.DoctorCheckContext{}))
}

// TestDetectorCheckRegistered proves `ze doctor` runs the check and `ze show
// diagnostic` explains its code.
func TestDetectorCheckRegistered(t *testing.T) {
	var names []string
	for _, check := range registry.PluginDoctorChecks() {
		names = append(names, check.Name)
	}
	assert.Contains(t, names, "ddos-local-detector")
	assert.Contains(t, detectorCheck.Codes, codeDoctorDDoSLocalNoDetector)
	require.NotNil(t, diagnostic.Lookup(codeDoctorDDoSLocalNoDetector))
}
