package detect

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface" // registers `interface backend`, which names the data plane
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// init stands in for the flow-export plugin, which this package does not link
// and every shipped build with the ze_flowexport tag has. The check asks the
// registry for it before it names a flow-export command.
func init() {
	if registry.Has(flowExportPlugin) {
		return
	}
	err := registry.Register(registry.Registration{
		Name:              flowExportPlugin,
		Description:       "stand-in for the doctor tests",
		RunsInProcessOnly: true,
		RunEngine:         func(net.Conn) int { return 0 },
	})
	if err != nil {
		panic("BUG: anomaly detect test: flow-export stand-in refused: " + err.Error())
	}
}

// TestCheckFeatureSourceOnVPP checks the data plane conntrack cannot see.
//
// VALIDATES: under `interface backend vpp` the finding says Ze has no source of
// flow records there and turns the detector off, also with a conntrack block
// that Ze refuses. Under `kernel` the usual fix stays.
// PREVENTS: a fix that the commit refuses, because conntrack is kernel-only.
func TestCheckFeatureSourceOnVPP(t *testing.T) {
	for _, conntrack := range []string{"false", "true"} {
		tree := enabledAnomalyTree()
		tree.GetOrCreateContainer("interface").Set("backend", "vpp")
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", conntrack)
		diags := checkFeatureSource(registry.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 1, "conntrack %s", conntrack)
		assert.Equal(t, "doctor-anomaly-detect-no-feature-source", diags[0].Code)
		assert.Equal(t, "set anomaly detect enabled false", diags[0].Fix)
		assert.Contains(t, diags[0].Message, "no source of flow records on VPP")
	}

	kernel := enabledAnomalyTree()
	kernel.GetOrCreateContainer("interface").Set("backend", "kernel")
	diags := checkFeatureSource(registry.DoctorCheckContext{Tree: kernel})
	require.Len(t, diags, 1)
	assert.Equal(t, "set flow-export conntrack enabled true", diags[0].Fix)
}

// TestCheckFeatureSourceWithoutFlowExport checks a build that has no
// flow-export plugin.
//
// VALIDATES: the finding names the missing build tag, and its fix is a command
// that build has.
// PREVENTS: a fix the build answers with an unknown-command error.
// METHOD: an empty registry stands for the build, restored when the test ends.
func TestCheckFeatureSourceWithoutFlowExport(t *testing.T) {
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()

	diags := checkFeatureSource(registry.DoctorCheckContext{Tree: enabledAnomalyTree()})
	require.Len(t, diags, 1)
	assert.Equal(t, "set anomaly detect enabled false", diags[0].Fix)
	assert.Contains(t, diags[0].Message, "build tag ze_flowexport")
	assert.NotContains(t, diags[0].Message, "set flow-export")
}

func enabledAnomalyTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("anomaly").GetOrCreateContainer("detect").Set("enabled", "true")
	return tree
}

func TestCheckFeatureSourceWarnsWhenNoSource(t *testing.T) {
	// VALIDATES: anomaly-detect enabled + no flow source -> a warning diagnostic.
	diags := checkFeatureSource(registry.DoctorCheckContext{Tree: enabledAnomalyTree()})
	require.Len(t, diags, 1)
	assert.Equal(t, "doctor-anomaly-detect-no-feature-source", diags[0].Code)
	assert.Equal(t, "warning", diags[0].Severity)
	assert.Equal(t, "set flow-export conntrack enabled true", diags[0].Fix)
}

// TestCheckFeatureSourceSilentWithSource holds the one source that feeds the
// detector: conntrack flow records.
//
// VALIDATES: `flow-export conntrack enabled true` silences the check, alone and
// beside a traffic usage block.
// METHOD: the check over a config tree holding each block. The test used to
// expect silence for an empty traffic usage block and an empty flow-export
// block. Neither publishes a flow record, so both are warning cases now
// (TestCheckFeatureSourceWarnsWithoutConntrack).
func TestCheckFeatureSourceSilentWithSource(t *testing.T) {
	fe := enabledAnomalyTree()
	fe.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	assert.Empty(t, checkFeatureSource(registry.DoctorCheckContext{Tree: fe}))

	both := enabledAnomalyTree()
	both.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	both.GetOrCreateContainer("traffic").GetOrCreateContainer("usage").Set("enabled", "true")
	assert.Empty(t, checkFeatureSource(registry.DoctorCheckContext{Tree: both}))
}

// TestCheckFeatureSourceWarnsWithoutConntrack holds each configuration that
// looks like a source and publishes no flow record.
//
// VALIDATES: the warning, its exact fix, and a message that says no incident
// will be reported and that traffic usage is no substitute.
// PREVENTS: `ze doctor` passing a detector that can report nothing, because a
// flow-export or traffic usage block is present.
func TestCheckFeatureSourceWarnsWithoutConntrack(t *testing.T) {
	usage := func(tree *config.Tree) *config.Tree {
		return tree.GetOrCreateContainer("traffic").GetOrCreateContainer("usage")
	}
	cases := []struct {
		name  string
		build func(tree *config.Tree)
	}{
		{"flow-export empty", func(tree *config.Tree) {
			tree.GetOrCreateContainer("flow-export")
		}},
		{"conntrack disabled", func(tree *config.Tree) {
			tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "false")
		}},
		{"traffic usage disabled", func(tree *config.Tree) {
			usage(tree).Set("enabled", "false")
		}},
		{"traffic usage without interface", func(tree *config.Tree) {
			usage(tree).Set("enabled", "true")
			usage(tree).Set("track-ip", "true")
		}},
		{"traffic usage counting addresses", func(tree *config.Tree) {
			usage(tree).Set("enabled", "true")
			usage(tree).Set("track-ip", "true")
			eth0 := config.NewTree()
			eth0.Set("track-ip", "true")
			usage(tree).GetOrCreateContainer("interfaces").AddListEntry("interface", "eth0", eth0)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := enabledAnomalyTree()
			tc.build(tree)
			diags := checkFeatureSource(registry.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, "doctor-anomaly-detect-no-feature-source", diags[0].Code)
			assert.Equal(t, "warning", diags[0].Severity)
			assert.Equal(t, "set flow-export conntrack enabled true", diags[0].Fix)
			assert.Contains(t, diags[0].Message, "no incident will be reported")
			assert.Contains(t, diags[0].Message, "`traffic usage` is no substitute")
		})
	}
}

func TestCheckFeatureSourceSilentWhenDisabled(t *testing.T) {
	notEnabled := config.NewTree()
	notEnabled.GetOrCreateContainer("anomaly").GetOrCreateContainer("detect").Set("enabled", "false")
	assert.Empty(t, checkFeatureSource(registry.DoctorCheckContext{Tree: notEnabled}))

	assert.Empty(t, checkFeatureSource(registry.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkFeatureSource(registry.DoctorCheckContext{Tree: nil}))
}

func TestDetectDoctorCheckRegistered(t *testing.T) {
	// VALIDATES: the plugin registers the feature-source doctor check so `ze doctor`
	// runs it and removing anomaly-detect removes the check.
	found := false
	for _, c := range registry.PluginDoctorChecks() {
		if c.Name == "anomaly-detect-feature-source" {
			found = true
			break
		}
	}
	assert.True(t, found, "doctor check anomaly-detect-feature-source not registered via Registration.DoctorChecks")
}
