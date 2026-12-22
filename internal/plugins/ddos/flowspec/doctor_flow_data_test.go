package flowspec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface" // registers `interface backend`, which names the data plane
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// flowDataTree builds a configuration with the FlowSpec responder and an
// enabled detector.
func flowDataTree() *config.Tree {
	tree := config.NewTree()
	ddos := tree.GetOrCreateContainer("ddos")
	ddos.GetOrCreateContainer("detect").Set("enabled", "true")
	ddos.GetOrCreateContainer("flowspec").Set("action", "discard")
	return tree
}

// TestFlowDataCheckReportsAResponderThatCannotAct drives each configuration that
// leaves the detector with no flow record.
// VALIDATES: a FlowSpec responder the detector can never feed is reported, with
// the command that feeds it.
// PREVENTS: `traffic usage` or a collector-only `flow-export` silencing the
// report while no rule is ever announced.
func TestFlowDataCheckReportsAResponderThatCannotAct(t *testing.T) {
	const enableConntrack = "set flow-export conntrack enabled true"
	cases := map[string]struct {
		configure func(*config.Tree)
		fix       string
	}{
		"no source": {func(*config.Tree) {}, enableConntrack},
		"traffic usage only": {func(tree *config.Tree) {
			usage := tree.GetOrCreateContainer("traffic").GetOrCreateContainer("usage")
			usage.Set("enabled", "true")
			usage.Set("track-ip", "true")
		}, enableConntrack},
		"flow-export without conntrack": {func(tree *config.Tree) {
			tree.GetOrCreateContainer("flow-export")
		}, enableConntrack},
		"characterization off": {func(tree *config.Tree) {
			tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
			tree.GetContainerPath("ddos/detect").Set("characterize-enable", "false")
		}, "set ddos detect characterize-enable true"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tree := flowDataTree()
			tc.configure(tree)
			diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorDDoSFlowspecNoFlowData, diags[0].Code)
			assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
			assert.Equal(t, tc.fix, diags[0].Fix)
			assert.Contains(t, diags[0].Message, "announces no rule for any attack")
		})
	}
}

// enforceFlowDataTree is flowDataTree with a responder that announces rules.
func enforceFlowDataTree() *config.Tree {
	tree := flowDataTree()
	tree.GetContainerPath(configRoot).Set("response-level", responseEnforce)
	return tree
}

// nameVictims makes `traffic usage` count addresses on one interface.
func nameVictims(tree *config.Tree) {
	usage := tree.GetOrCreateContainer("traffic").GetOrCreateContainer("usage")
	usage.Set("enabled", "true")
	usage.Set("track-ip", "true")
	usage.GetOrCreateContainer("interfaces").AddListEntry("interface", "eth0", config.NewTree())
}

// flowDataMessageOf returns the message of the one finding tree gives.
func flowDataMessageOf(t *testing.T, tree *config.Tree) string {
	t.Helper()
	diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	return diags[0].Message
}

// TestFlowDataCheckAlertNamesTheResponseLevel checks the default response-level.
// VALIDATES: in alert the message gives the response level as the reason no rule
// is announced, names the command that announces rules, and promises no
// blackhole-fallback rule, written or not.
// PREVENTS: an operator enabling conntrack and still waiting for a rule.
func TestFlowDataCheckAlertNamesTheResponseLevel(t *testing.T) {
	unset := flowDataTree()
	written := flowDataTree()
	written.GetContainerPath(configRoot).Set("response-level", "alert")
	fallback := flowDataTree()
	fallback.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	nameVictims(fallback)
	for name, tree := range map[string]*config.Tree{"unset": unset, "written": written, "with fallback": fallback} {
		t.Run(name, func(t *testing.T) {
			message := flowDataMessageOf(t, tree)
			assert.Contains(t, message, "`ddos flowspec response-level` is alert")
			assert.Contains(t, message, "set ddos flowspec response-level enforce")
			assert.NotContains(t, message, "blackhole-fallback")
		})
	}
}

// TestFlowDataCheckEnforceWithoutFallback checks the plain enforce message.
// VALIDATES: the missing flow data is the only reason given.
func TestFlowDataCheckEnforceWithoutFallback(t *testing.T) {
	message := flowDataMessageOf(t, enforceFlowDataTree())
	assert.Contains(t, message, "announces no rule for any attack")
	assert.NotContains(t, message, "response-level")
	assert.NotContains(t, message, "blackhole-fallback")
}

// TestFlowDataCheckFallbackClaimsOnlyWhatIsLost checks the message while
// blackhole-fallback still answers a critical attack.
// VALIDATES: the finding does not say that no rule is ever announced.
func TestFlowDataCheckFallbackClaimsOnlyWhatIsLost(t *testing.T) {
	tree := enforceFlowDataTree()
	tree.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	nameVictims(tree)
	message := flowDataMessageOf(t, tree)
	assert.Contains(t, message, "only the blackhole-fallback rule")
	assert.NotContains(t, message, "no rule for any attack")
}

// TestFlowDataCheckFallbackWithoutAVictim checks blackhole-fallback with no
// source that names the victim, which announce refuses.
// VALIDATES: the finding promises no fallback rule and names what the fallback
// needs. Conntrack with characterization off is the same case: its flows are
// never read.
func TestFlowDataCheckFallbackWithoutAVictim(t *testing.T) {
	noSource := enforceFlowDataTree()
	noSource.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	unread := enforceFlowDataTree()
	unread.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	unread.GetContainerPath("ddos/detect").Set("characterize-enable", "false")
	unread.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	for name, tree := range map[string]*config.Tree{"no source": noSource, "characterization off": unread} {
		t.Run(name, func(t *testing.T) {
			message := flowDataMessageOf(t, tree)
			assert.Contains(t, message, "announces no rule for any attack")
			assert.Contains(t, message, "`blackhole-fallback` announces none either")
			assert.NotContains(t, message, "only the blackhole-fallback rule")
		})
	}
}

// TestFlowDataCheckReportsAFallbackThatCanNeverAct checks blackhole-fallback
// beside conntrack, which feeds every other rule.
// VALIDATES: the fallback is reported until traffic usage names the victim, the
// message keeps the promise of the other rules, and the fix is the traffic
// usage command for the interface already listed. In alert, and with the
// fallback off, there is nothing to report.
// PREVENTS: an operator relying on a rule ze can never announce.
func TestFlowDataCheckReportsAFallbackThatCanNeverAct(t *testing.T) {
	fed := func(configure func(*config.Tree)) []diagnostic.Diagnostic {
		tree := enforceFlowDataTree()
		tree.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
		tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
		configure(tree)
		return checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	}

	diags := fed(func(tree *config.Tree) {
		nameVictims(tree)
		tree.GetContainerPath("traffic/usage").Set("track-ip", "false")
	})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorDDoSFlowspecFallbackNoVictim, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Equal(t, "set traffic usage interfaces interface eth0 track-ip true", diags[0].Fix)
	assert.Contains(t, diags[0].Message, "never announces the `blackhole-fallback` rule")
	assert.Contains(t, diags[0].Message, "rules built from flow data are still announced")

	assert.Empty(t, fed(nameVictims))
	assert.Empty(t, fed(func(tree *config.Tree) { tree.GetContainerPath(configRoot).Set("response-level", "alert") }))
	assert.Empty(t, fed(func(tree *config.Tree) { tree.GetContainerPath(configRoot).Set("blackhole-fallback", "false") }))
}

// TestFlowDataCheckStarvedFallbackFix checks a responder with no source at all.
// VALIDATES: with an interface listed under traffic usage, one pass of the fix
// feeds the rules and the fallback. With none listed the fix is the conntrack
// command alone, and the message asks for the interface.
// PREVENTS: a fix with a placeholder in it.
func TestFlowDataCheckStarvedFallbackFix(t *testing.T) {
	const askInterface = "list the interface to watch under `traffic usage interfaces interface`"
	unlisted := enforceFlowDataTree()
	unlisted.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: unlisted})
	require.Len(t, diags, 1)
	assert.Equal(t, "set flow-export conntrack enabled true", diags[0].Fix)
	assert.Contains(t, diags[0].Message, askInterface)

	listed := enforceFlowDataTree()
	listed.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	listEth0(listed)
	diags = checkFlowData(diagnostic.DoctorCheckContext{Tree: listed})
	require.Len(t, diags, 1)
	assert.Equal(t, "set flow-export conntrack enabled true\nset traffic usage enabled true\n"+
		"set traffic usage interfaces interface eth0 track-ip true", diags[0].Fix)
	assert.NotContains(t, diags[0].Message, askInterface)
}

// TestFlowDataCheckOnVPP checks the data plane no flow record comes from.
// VALIDATES: under `interface backend vpp` the finding says so and removes the
// responder, whatever its settings and sources.
// PREVENTS: a fix that the commit refuses, because conntrack is kernel-only.
func TestFlowDataCheckOnVPP(t *testing.T) {
	fallback := enforceFlowDataTree()
	fallback.GetContainerPath(configRoot).Set("blackhole-fallback", "true")
	nameVictims(fallback)
	for name, tree := range map[string]*config.Tree{"alert": flowDataTree(), "enforce with fallback": fallback} {
		t.Run(name, func(t *testing.T) {
			tree.GetOrCreateContainer("interface").Set("backend", "vpp")
			diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorDDoSFlowspecNoFlowData, diags[0].Code)
			assert.Equal(t, "delete ddos flowspec", diags[0].Fix)
			assert.Contains(t, diags[0].Message, "no source of flow records on VPP")
			assert.NotContains(t, diags[0].Message, "set ddos flowspec")
		})
	}
}

// TestFlowDataCheckNamesEveryCause checks a responder starved twice.
// VALIDATES: both settings are named, and the fix holds both commands, so one
// pass ends the finding.
func TestFlowDataCheckNamesEveryCause(t *testing.T) {
	tree := enforceFlowDataTree()
	tree.GetContainerPath("ddos/detect").Set("characterize-enable", "false")
	diags := checkFlowData(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Message, "characterize-enable")
	assert.Contains(t, diags[0].Message, "flow-export conntrack enabled")
	assert.Equal(t, "set ddos detect characterize-enable true\nset flow-export conntrack enabled true", diags[0].Fix)
}

// TestFlowDataCheckSilent covers the configurations with nothing to report.
// VALIDATES: a fed responder, an alert responder beside a disabled detector, an
// absent responder and an unread configuration are no finding.
func TestFlowDataCheckSilent(t *testing.T) {
	fed := flowDataTree()
	fed.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	assert.Empty(t, checkFlowData(diagnostic.DoctorCheckContext{Tree: fed}))

	disabled := flowDataTree()
	disabled.GetContainerPath("ddos/detect").Set("enabled", "false")
	assert.Empty(t, checkFlowData(diagnostic.DoctorCheckContext{Tree: disabled}))

	noResponder := config.NewTree()
	noResponder.GetOrCreateContainer("ddos").GetOrCreateContainer("detect").Set("enabled", "true")
	assert.Empty(t, checkFlowData(diagnostic.DoctorCheckContext{Tree: noResponder}))

	assert.Empty(t, checkFlowData(diagnostic.DoctorCheckContext{}))
}

// TestFlowDataCheckRegistered proves `ze doctor` runs the check and `ze show
// diagnostic` explains each code it reports, a build without flow-export
// included.
func TestFlowDataCheckRegistered(t *testing.T) {
	names := make([]string, 0, 8)
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		names = append(names, check.Name)
	}
	assert.Contains(t, names, flowDataCheck.Name)
	codes := []string{codeDoctorDDoSFlowspecNoDetector, codeDoctorDDoSFlowspecNoFlowData, codeDoctorDDoSFlowspecFallbackNoVictim}
	assert.ElementsMatch(t, codes, flowDataCheck.Codes)
	for _, code := range codes {
		require.NotNil(t, diagnostic.Lookup(code), code)
	}
	assert.Contains(t, diagnostic.Lookup(codeDoctorDDoSFlowspecNoFlowData).Description, "built without `flow-export`")
}
