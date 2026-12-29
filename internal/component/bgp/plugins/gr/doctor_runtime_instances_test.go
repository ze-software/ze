// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-gr.
// Related: doctor_runtime.go -- parseGRRuntimeConfigOver, runningRuntimeConfig
// Related: gr_advertise_stale.go -- newRuntimeConfigTx

package gr

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseGRRuntimeConfig parses a delivery with no running configuration under it.
func parseGRRuntimeConfig(sections []sdk.ConfigSection) (grRuntimeConfig, bool, error) {
	return parseGRRuntimeConfigOver(grRuntimeConfig{}, sections)
}

// omissionBGP is a bgp block with one graceful-restart peer, configured for
// ipv4/unicast and, with omitted, for a family Ze cannot store.
func omissionBGP(peer string, omitted bool) string {
	families := `{"ipv4/unicast":{}}`
	if omitted {
		families = `{"ipv4/unicast":{},"` + ribLessFamily + `":{}}`
	}
	return `{"peer":{"` + peer + `":{
		"connection":{"remote":{"ip":"` + peer + `"}},
		"session":{"family":` + families + `,
			"capability":{"graceful-restart":{"short-lived":{"family":` + families + `}}}}}}}`
}

// omissionSection is the section a delivery holds for one network instance, ""
// being the default one.
func omissionSection(instance, bgp string) sdk.ConfigSection {
	if instance == "" {
		return sdk.ConfigSection{Root: configRootBGP, Data: `{"bgp":` + bgp + `}`}
	}
	return sdk.ConfigSection{
		Root: instanceRootBGP, NetworkInstance: instance,
		Data: `{"network":{"instance":{"` + instance + `":{"bgp":` + bgp + `}}}}`,
	}
}

// TestDoctorGROmissionsSurviveOtherInstanceReload commits changes to one
// network instance at a time, which is all bgp-gr is told of at a reload.
//
// VALIDATES: the bgp-gr-runtime check reports the omitted families of every
// instance after a commit that changed one of them.
// PREVENTS: a commit that edits one instance ending the warning for a neighbor
// of another, while Ze still omits its family.
func TestDoctorGROmissionsSurviveOtherInstanceReload(t *testing.T) {
	registerRIBLessFamily(t)
	gp, _, _ := newDoctorTestGRPlugin(t)
	tx := gp.newRuntimeConfigTx(&filterapitest.Notifier{})

	const global, red, blue = "192.0.2.10", "192.0.2.20", "192.0.2.30"
	requireWarned := func(when string, want ...string) {
		t.Helper()
		var warned []string
		for _, finding := range gp.runtimeDoctorCheck() {
			if finding.Code != codeDoctorBGPGRCapability {
				continue
			}
			for _, peer := range []string{global, red, blue} {
				if strings.Contains(finding.Message, "for peer "+peer+" ") {
					warned = append(warned, peer)
				}
			}
		}
		assert.ElementsMatch(t, want, warned, when)
	}
	commit := func(sections ...sdk.ConfigSection) {
		t.Helper()
		require.NoError(t, tx.Verify(sections))
		require.NoError(t, tx.Apply())
	}

	require.NoError(t, tx.Configure([]sdk.ConfigSection{
		omissionSection("", omissionBGP(global, true)),
		omissionSection("red", omissionBGP(red, true)),
		omissionSection("blue", omissionBGP(blue, true)),
	}))
	requireWarned("at start", global, red, blue)

	commit(omissionSection("red", omissionBGP(red, false)))
	requireWarned("red alone is corrected", global, blue)

	require.NoError(t, tx.Rollback())
	requireWarned("the correction is rolled back", global, red, blue)

	commit(omissionSection("", omissionBGP(global, false)))
	requireWarned("the default instance alone is corrected", red, blue)

	commit(sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: "blue", Data: `{}`})
	requireWarned("instance blue is gone", red)
}
