// Design: docs/architecture/doctor-and-health-checks.md -- the interface failures that reach ze show doctor
// Related: doctor_report.go -- the reports under test

package iface

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func findReportWarning(code, subject string) *report.Issue {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == code && warnings[i].Subject == subject {
			return &warnings[i]
		}
	}
	return nil
}

// VALIDATES: a router whose IPv6 default route is refused is a warning with a code and an error
// event that names the interface, the router, the cause and a command.
// PREVENTS: an uplink with no IPv6 default route that ze show doctor does not mention.
//
// MUTATION: remove the reportDefaultRouteFailed call from handleRouterDiscovered.
func TestRefusedRouterRouteIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	require.NotNil(t, diagnostic.Lookup(codeDoctorIfaceDefaultRoute))
	require.Contains(t, diagnostic.EventCodes(), codeDoctorIfaceDefaultRoute)

	fb := setupFakeBackendForTest(t)
	fb.addRouteErr = errors.New("netlink error: network is unreachable")
	var out bytes.Buffer
	routers := map[routerKey]routerEntry{}
	handleRouterDiscovered(`{"name":"eth0","router-ip":"fe80::1"}`, routers, map[string]int{"eth0": 5},
		slog.New(slog.NewTextHandler(&out, nil)))

	require.Empty(t, routers, "a route that was not written is not tracked")
	require.Contains(t, out.String(), "level=WARN")
	require.Contains(t, out.String(), "code="+codeDoctorIfaceDefaultRoute)
	issue := findReportErrorByCode(codeDoctorIfaceDefaultRoute)
	require.NotNil(t, issue)
	require.Equal(t, "eth0 router fe80::1", issue.Subject)
	require.Contains(t, issue.Message, "network is unreachable")
	require.Equal(t, "ip -6 neigh del fe80::1 dev eth0", issue.Fix)
}

// VALIDATES: an interface that names a sysctl profile nobody defined has one warning with a
// code, which ends when a later config names profiles that exist.
// PREVENTS: a spelling error in a profile name that leaves the settings out in silence, and a
// warning that stays after its correction.
//
// MUTATION: remove the reportUnknownProfiles call from applySysctlProfiles, or the ClearWarning
// from reportUnknownProfiles.
func TestUnknownSysctlProfileIsReportedUntilCorrected(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	require.NotNil(t, diagnostic.Lookup(codeDoctorIfaceSysctlProfile))
	require.Contains(t, diagnostic.EventCodes(), codeDoctorIfaceSysctlProfile)

	previous := GetEventBus()
	SetEventBus(&testEventBus{})
	t.Cleanup(func() { SetEventBus(previous) })
	const known = "test-doctor-report-profile"
	sysctlreg.RegisterProfile(sysctlreg.ProfileDef{Name: known, Settings: []sysctlreg.ProfileSetting{
		{Key: "net.ipv4.conf.<iface>.rp_filter", Value: "1"},
	}})
	t.Cleanup(func() { sysctlreg.DeregisterProfile(known) })

	out := logFrom(t, func() { applySysctlProfiles("eth0", []string{"no-such-profile", known, "no-such-profile"}) })
	require.Contains(t, out, "code="+codeDoctorIfaceSysctlProfile)
	require.Contains(t, out, "profile=no-such-profile ", "a name written twice is reported once")
	issue := findReportWarning(codeDoctorIfaceSysctlProfile, "eth0")
	require.NotNil(t, issue)
	require.Contains(t, issue.Message, "no-such-profile")
	require.Equal(t, "ze show sysctl profiles", issue.Fix)

	out = logFrom(t, func() { applySysctlProfiles("eth0", []string{known}) })
	require.NotContains(t, out, codeDoctorIfaceSysctlProfile)
	require.Nil(t, findReportWarning(codeDoctorIfaceSysctlProfile, "eth0"))
}

// VALIDATES: an undo whose placement step failed is one error event with the cause, although
// the apply of the previous config succeeded.
// PREVENTS: a kernel that refuses a step of an undo, which only the log mentions.
//
// MUTATION: remove the reportUndoStepFailed call from configUndo.run.
func TestFailedStepOfAnUndoIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	require.NotNil(t, diagnostic.Lookup(codeDoctorIfaceUndoStep))
	require.Contains(t, diagnostic.EventCodes(), codeDoctorIfaceUndoStep)

	b := &fakeBackend{ifaces: map[string]fakeIface{}}
	useAsRunning(t, b, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) })
	previous := &ifaceConfig{Dummy: []ifaceEntry{{Name: "dum0"}}}
	undo, err := newConfigUndo(&ifaceConfig{}, previous, b)
	require.NoError(t, err)
	placement := sdk.NewJournal()
	require.NoError(t, placement.Record(func() error { return nil }, func() error { return errInstanceWrite }))
	place := ifacePlaceOperation()
	journals := map[string]*sdk.Journal{operationJournalKey("tx1", place.ID): placement}

	out := logFrom(t, func() {
		require.NoError(t, undo.run(otherOperations{journals: journals, txID: "tx1"}, previous))
	})
	require.Contains(t, out, "code="+codeDoctorIfaceUndoStep)
	issue := findReportErrorByCode(codeDoctorIfaceUndoStep)
	require.NotNil(t, issue)
	require.Contains(t, issue.Message, errInstanceWrite.Error())
	require.Equal(t, "ze show interface", issue.Fix)
}
