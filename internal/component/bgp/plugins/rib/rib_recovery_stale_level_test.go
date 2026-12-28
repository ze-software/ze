// Design: docs/architecture/plugin/rib-storage-design.md -- the stale level in a recovery snapshot
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a long-lived stale route
// Related: rib_recovery.go -- recoveryCandidateWithLabels

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// TestRecoverySurvivorNamesItsStaleLevel verifies that an election's answer
// says which survivors are stale, and at which level.
//
// VALIDATES: a fresh survivor answers level 0 and is first; one marked
// long-lived stale while its session is up answers level 2, on the callback and
// on the command a forked bgp-rib answers.
// PREVENTS: the reactor sending a long-lived stale survivor as a fresh route.
// Method: two sources, one of them marked stale by the command bgp-gr sends.
func TestRecoverySurvivorNamesItsStaleLevel(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	recoveryTestCleanup(t, r)
	dest := netip.MustParseAddr("192.0.2.20")
	stale, fresh := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
	raw := []byte{24, 198, 51, 100}
	recoveryReceived(t, r, stale, 101, 701, raw, 200, 80, false, nil)
	recoveryReceived(t, r, fresh, 102, 702, raw, 100, 81, false, nil)
	status, _, err := r.markStaleCommand([]string{stale.String(), "60", "2"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	request := ribevents.RecoveryRequest{Destination: dest, DestinationOwner: 201, Family: family.IPv4Unicast,
		Keys: []ribevents.RecoveryKey{recoveryKey(raw)}}
	outcomes, err := r.recoveryRoutes(request)
	require.NoError(t, err)
	require.Len(t, outcomes, 1)
	require.Equal(t, []netip.Addr{fresh, stale}, recoverySources(outcomes[0]))
	require.Equal(t, uint8(0), outcomes[0].Survivors[0].StaleLevel)
	require.Equal(t, uint8(2), outcomes[0].Survivors[1].StaleLevel)

	status, answer, err := r.recoveryCommand("", []string{dest.String(), "201", family.IPv4Unicast.String(),
		"false", "false", ribevents.FormatRecoveryKey(&request.Keys[0])})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Equal(t, outcomes, answer)
}
