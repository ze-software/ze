// Design: docs/architecture/doctor-and-health-checks.md -- configured families the RIB cannot store
// Related: doctor_config.go -- the check under test

package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	splitterlessFamily = "ipv4/splitterless"
	unknownFamily      = "ipv4/registered-at-stage-1"
	storableFamily     = "ipv4/unicast"
)

// registerSplitterlessFamily makes this process know a family that has no
// NLRI splitter.
func registerSplitterlessFamily(t *testing.T) {
	t.Helper()
	added, err := family.RegisterFamilyBatch([]family.FamilyRegistration{
		{AFI: family.AFIIPv4, SAFI: family.SAFI(242), AFIName: "ipv4", SAFIName: "splitterless"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { family.UnregisterFamilyBatch(added) })

	fam, known := family.LookupFamily(splitterlessFamily)
	require.True(t, known, "precondition: the family is known")
	require.False(t, nlrisplit.Supported(fam), "precondition: the family has no splitter")
}

// addFamilies states families on a peer or a group, each with its mode.
func addFamilies(node *config.Tree, modes map[string]string) {
	session := node.GetOrCreateContainer("session")
	for name, mode := range modes {
		entry := config.NewTree()
		if mode != "" {
			entry.Set("mode", mode)
		}
		session.AddListEntry("family", name, entry)
	}
}

// VALIDATES: spec-doctor-coverage-7-bgp-plugins AC-4 (local half): a family a
// peer states, or takes from its group, is reported when no splitter frames
// it, with the peer, the family, what is lost and one command as the fix.
// PREVENTS: an offline `ze doctor` passing a config whose routes the RIB will
// not store.
func TestDoctorConfiguredFamilyUnstorable(t *testing.T) {
	registerSplitterlessFamily(t)

	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer("bgp")

	standalone := config.NewTree()
	addFamilies(standalone, map[string]string{storableFamily: "", splitterlessFamily: "", unknownFamily: ""})
	bgp.AddListEntry("peer", "standalone", standalone)

	disabled := config.NewTree()
	addFamilies(disabled, map[string]string{splitterlessFamily: "disable"})
	bgp.AddListEntry("peer", "disabled", disabled)

	group := config.NewTree()
	addFamilies(group, map[string]string{splitterlessFamily: ""})
	group.AddListEntry("peer", "member", config.NewTree())
	bgp.AddListEntry("group", "transit", group)

	findings := checkConfiguredFamilies(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, findings, 2, "one finding for each peer whose session carries the family")

	var messages []string
	for _, finding := range findings {
		assert.Equal(t, codeDoctorBGPFamilyUnstorable, finding.Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), finding.Severity)
		assert.Contains(t, finding.Message, splitterlessFamily)
		assert.Contains(t, finding.Message, "not be stored, selected, shown, or re-sent")
		assertSingleCommandFix(t, finding.Fix)
		messages = append(messages, finding.Message)
	}
	joined := messages[0] + messages[1]
	assert.Contains(t, joined, "peer standalone ")
	assert.Contains(t, joined, "peer member ")
	assert.NotContains(t, joined, unknownFamily, "a plugin may register the family at Stage 1")

	assert.Empty(t, checkConfiguredFamilies(registry.DoctorCheckContext{Tree: tree, DaemonConfig: true}),
		"bgp-rib-runtime-health answers in the daemon")
}

// VALIDATES: AC-4: the check is registered under its code, and a config with
// nothing to report draws nothing.
// PREVENTS: a check no `ze doctor` runs, or a finding on a healthy config.
func TestDoctorConfiguredFamilyCheckRegisteredAndQuiet(t *testing.T) {
	registered := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != familyConfigDoctorName {
			continue
		}
		registered = true
		assert.Equal(t, pluginName, check.PluginName)
		assert.Equal(t, rpc.DoctorPhasePostConfig, check.Phase)
		assert.Equal(t, []string{codeDoctorBGPFamilyUnstorable}, check.Codes)
	}
	assert.True(t, registered, "register.go declares the check in the plugin registration")
	assert.NotNil(t, diagnostic.Lookup(codeDoctorBGPFamilyUnstorable), "ze show diagnostic describes the code")

	tree := config.NewTree()
	peer := config.NewTree()
	addFamilies(peer, map[string]string{storableFamily: ""})
	tree.GetOrCreateContainer("bgp").AddListEntry("peer", "healthy", peer)
	assert.Empty(t, checkConfiguredFamilies(registry.DoctorCheckContext{Tree: tree}))
	assert.Empty(t, checkConfiguredFamilies(registry.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkConfiguredFamilies(registry.DoctorCheckContext{}))
}
