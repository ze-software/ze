// Design: docs/architecture/doctor-and-health-checks.md -- bounded historical events.
// Related: filter_denial_diagnostic.go -- the two ingress denial producers.

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestIngressDenialNotWithdrawnRaisesItsCodeForThePeer checks the event a denial that could not become withdrawals raises.
//
// VALIDATES: a denied UPDATE whose announcements could not become withdrawals
// reaches the report bus once per peer per window, under its declared event
// code, with the peer as subject and the clear command its message names.
// PREVENTS: the failure being only logged, so show doctor never lists it, or
// a looping peer flooding the shared error ring.
func TestIngressDenialNotWithdrawnRaisesItsCodeForThePeer(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	metadata := diagnostic.Lookup(codeIngressDenialNotWithdrawn)
	require.NotNil(t, metadata)
	require.NotEmpty(t, metadata.Description)
	require.Contains(t, diagnostic.EventCodes(), codeIngressDenialNotWithdrawn)

	peer := netip.MustParseAddr("192.0.2.1")
	reportIngressDenialNotWithdrawn(peer, "import:reject")
	reportIngressDenialNotWithdrawn(peer, "import:reject")
	issues := report.Errors(0)
	require.Len(t, issues, 1, "a repeated denial must not flood the shared event ring")
	require.Equal(t, reportSourceBGP, issues[0].Source)
	require.Equal(t, codeIngressDenialNotWithdrawn, issues[0].Code)
	require.Equal(t, "192.0.2.1", issues[0].Subject)
	require.Equal(t, "ze clear bgp rib in 192.0.2.1", issues[0].Fix)
	require.LessOrEqual(t, len(issues[0].Fix), report.FixMax)
	require.Equal(t, ingressDenialNotWithdrawnMessage, issues[0].Message)

	reportIngressDenialNotWithdrawn(netip.MustParseAddr("192.0.2.2"), "import:reject")
	issues = report.Errors(0)
	require.Len(t, issues, 2, "another peer's denial must still produce its own event")
	require.Empty(t, report.Warnings(), "a transient denial must not leave an active warning")
}

// TestIngressDeniedSubsetRaisesItsCodeForThePeer checks the event a partial denial that could not be separated raises.
//
// VALIDATES: a partial accept whose refused routes could not be extracted
// reaches the report bus once per peer per window, under its declared event
// code, with the peer as subject and the config editor as the fix.
// PREVENTS: the fail-closed run being only logged, so show doctor never
// explains why the accepted routes of the UPDATE are missing.
func TestIngressDeniedSubsetRaisesItsCodeForThePeer(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	metadata := diagnostic.Lookup(codeIngressDeniedSubset)
	require.NotNil(t, metadata)
	require.NotEmpty(t, metadata.Description)
	require.Contains(t, diagnostic.EventCodes(), codeIngressDeniedSubset)

	reportIngressDeniedSubset("192.0.2.1", "import", modifyFailureMalformed)
	reportIngressDeniedSubset("192.0.2.1", "import", modifyFailureOverflow)
	issues := report.Errors(0)
	require.Len(t, issues, 1, "a repeated extraction failure must not flood the shared event ring")
	require.Equal(t, reportSourceBGP, issues[0].Source)
	require.Equal(t, codeIngressDeniedSubset, issues[0].Code)
	require.Equal(t, "192.0.2.1", issues[0].Subject)
	require.Equal(t, "ze config edit", issues[0].Fix)
	require.Equal(t, ingressDeniedSubsetMessage, issues[0].Message)

	reportIngressDeniedSubset("192.0.2.2", "import", modifyFailureMalformed)
	issues = report.Errors(0)
	require.Len(t, issues, 2, "another peer's extraction failure must still produce its own event")
	require.Empty(t, report.Warnings(), "a transient extraction failure must not leave an active warning")
}
