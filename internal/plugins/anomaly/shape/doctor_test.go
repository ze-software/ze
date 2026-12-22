// VALIDATES: the armed-without-firewall readiness check warns only when armed and
// no firewall is configured, and that the check is registered so `ze doctor` runs it.
// PREVENTS: silently enabling autonomous enforcement with no backend to apply it.

package shape

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// init registers the kernel backend that every accepted configuration selects by
// default. This test binary links no real backend, and importing iface
// makes the config loader judge the data plane. No test loads it.
func init() {
	if err := iface.RegisterBackend("kernel", func() (iface.Backend, error) {
		return nil, errors.New("this test binary has no interface backend")
	}); err != nil {
		panic("BUG: test interface backend registration refused: " + err.Error())
	}
}

func armedShapeTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("anomaly").GetOrCreateContainer("shape").Set("mode", "armed")
	return tree
}

func TestCheckFirewallWarnsWhenArmedNoFirewall(t *testing.T) {
	diags := checkFirewall(registry.DoctorCheckContext{Tree: armedShapeTree()})
	require.Len(t, diags, 1)
	assert.Equal(t, "doctor-anomaly-shape-armed-no-firewall", diags[0].Code)
	assert.Equal(t, "warning", diags[0].Severity)
}

func TestCheckFirewallSilentWhenShadowOrFirewallPresent(t *testing.T) {
	// firewall configured -> no warning even in armed mode.
	withFw := armedShapeTree()
	withFw.GetOrCreateContainer("firewall")
	assert.Empty(t, checkFirewall(registry.DoctorCheckContext{Tree: withFw}))

	// shadow mode -> nothing to enforce, no warning.
	shadow := config.NewTree()
	shadow.GetOrCreateContainer("anomaly").GetOrCreateContainer("shape").Set("mode", "shadow")
	assert.Empty(t, checkFirewall(registry.DoctorCheckContext{Tree: shadow}))

	// absent / nil trees.
	assert.Empty(t, checkFirewall(registry.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkFirewall(registry.DoctorCheckContext{Tree: nil}))
}

func TestShapeDoctorCheckRegistered(t *testing.T) {
	var names []string
	for _, c := range registry.PluginDoctorChecks() {
		names = append(names, c.Name)
	}
	assert.Contains(t, names, "anomaly-shape-firewall")
	assert.Contains(t, names, "anomaly-shape-detector")
	assert.NotNil(t, diagnostic.Lookup("doctor-anomaly-shape-no-detector"))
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

// TestCheckDetectorOffersWhatTheBuildHas drives an armed responder whose
// detector is off, in builds that lack one of the plugins the fix names.
//
// VALIDATES: the responder is reported under its own code, and the whole fix is
// commands the build has. Where the detector cannot be turned on or fed, the fix
// is shadow mode and the message names the build tag. Applying the fix ends the
// finding.
// PREVENTS: an armed responder passing `ze doctor` while no anomaly is ever
// reported to it.
func TestCheckDetectorOffersWhatTheBuildHas(t *testing.T) {
	const (
		enable    = "set anomaly detect enabled true"
		conntrack = "set flow-export conntrack enabled true"
		shadow    = "set anomaly shape mode shadow"
	)
	nothing := func(*config.Tree) {}
	conntrackOn := func(tree *config.Tree) {
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	}
	both := []string{detectorPlugin, flowExportPlugin}
	cases := map[string]struct {
		plugins   []string
		configure func(*config.Tree)
		fix       string
		says      string
	}{
		"nothing configured": {both, nothing, enable + "\n" + conntrack, "the flow records it reads"},
		"detector written false": {both, func(tree *config.Tree) {
			tree.GetOrCreateContainer("anomaly").GetOrCreateContainer("detect").Set("enabled", "false")
			conntrackOn(tree)
		}, enable, "The fix turns the detector on"},
		"no flow-export": {[]string{detectorPlugin}, nothing, shadow, "this ze was built without the build tag ze_flowexport"},
		"no detector":    {[]string{flowExportPlugin}, conntrackOn, shadow, "this ze was built without the build tag ze_anomaly"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			saved := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(saved) })
			registry.Reset()
			addPlugins(t, tc.plugins...)
			tree := armedShapeTree()
			tc.configure(tree)
			diags := checkDetector(registry.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, "doctor-anomaly-shape-no-detector", diags[0].Code)
			assert.Equal(t, "warning", diags[0].Severity)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, "`anomaly detect enabled` is not true")
			assert.Contains(t, diags[0].Message, "if another plugin on this router publishes the anomaly events")
			assert.Contains(t, diags[0].Message, tc.says)

			if tc.fix == shadow {
				tree.GetContainerPath(configRoot).Set("mode", ModeShadow)
			} else {
				tree.GetOrCreateContainer("anomaly").GetOrCreateContainer("detect").Set("enabled", "true")
			}
			assert.Empty(t, checkDetector(registry.DoctorCheckContext{Tree: tree}), "the fix ends the finding")
		})
	}
}

// TestCheckDetectorOnVPP checks the data plane no flow record comes from.
//
// VALIDATES: under `interface backend vpp` the fix is shadow mode.
// PREVENTS: a fix that the commit refuses, because conntrack is kernel-only.
func TestCheckDetectorOnVPP(t *testing.T) {
	addPlugins(t, detectorPlugin, flowExportPlugin)
	tree := armedShapeTree()
	tree.GetOrCreateContainer("interface").Set("backend", "vpp")
	diags := checkDetector(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, "set anomaly shape mode shadow", diags[0].Fix)
	assert.Contains(t, diags[0].Message, "no source of them on VPP")
}

// TestCheckDetectorSilent covers the configurations with nothing to report.
//
// VALIDATES: an enabled detector, shadow mode, a pulled kill switch, an absent
// responder and an unread configuration are no finding.
func TestCheckDetectorSilent(t *testing.T) {
	enabled := armedShapeTree()
	enabled.GetOrCreateContainer("anomaly").GetOrCreateContainer("detect").Set("enabled", "true")
	shadow := armedShapeTree()
	shadow.GetContainerPath(configRoot).Set("mode", ModeShadow)
	killed := armedShapeTree()
	killed.GetContainerPath(configRoot).Set("kill-switch", "true")
	for name, tree := range map[string]*config.Tree{"enabled": enabled, "shadow": shadow, "killed": killed, "no responder": config.NewTree()} {
		assert.Empty(t, checkDetector(registry.DoctorCheckContext{Tree: tree}), name)
	}
	assert.Empty(t, checkDetector(registry.DoctorCheckContext{}))
}
