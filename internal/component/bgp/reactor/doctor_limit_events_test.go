// Design: docs/guide/operational-reports.md -- BGP operation queue and prefix limit incidents.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

func TestTeardownQueueFullRaisesWarning(t *testing.T) {
	for _, path := range []string{"disconnected", "initial sync"} {
		t.Run(path, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			ps := newTestPeerSettingsWithPrefix(10, 8)
			p := NewPeer(ps)
			if path == "initial sync" {
				p.session = NewSession(ps)
				p.session.sendingInitialRoutes.Store(1)
			}
			p.opQueueMax = 1
			require.NoError(t, p.Teardown(4, ""))
			require.Empty(t, report.Warnings())
			require.ErrorIs(t, p.Teardown(4, ""), ErrOpQueueFull)
			warnings := report.Warnings()
			require.Len(t, warnings, 1)
			require.Equal(t, codeDoctorBGPOpQueueFull, warnings[0].Code)
			require.Equal(t, ps.Address.String(), warnings[0].Subject)
			require.Contains(t, warnings[0].Message, "teardown")
			require.Equal(t, "set bgp peer "+ps.Address.String()+" behavior op-queue-size 2", warnings[0].Fix)
		})
	}
}

// An UPDATE may cross the maximum without a previous threshold warning.
// A later session cannot clear the incident that recorded the dropped routes.
func TestPrefixMaximumCrossedWithoutWarningReportsIncident(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	ps := newTestPeerSettingsWithPrefix(10, 8)
	ps.PrefixTeardown = map[string]bool{"ipv4/unicast": false}
	s := NewSession(ps)
	for range 2 {
		notif, dropped := s.applyPrefixCheck(ipv4UKey, 11)
		require.Nil(t, notif)
		require.True(t, dropped)
	}
	s.clearReportedWarnings()
	issues := sessionProblemEvents(CodeDoctorBGPPrefixThreshold)
	require.Len(t, issues, 1)
	require.Equal(t, prefixThresholdSubject(ps.Address.String(), "ipv4/unicast"), issues[0].Subject)
	require.Contains(t, issues[0].Message, "11")
	require.Contains(t, issues[0].Message, "10")
	require.Contains(t, issues[0].Fix, "session family ipv4/unicast prefix maximum")
}
