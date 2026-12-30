// Design: docs/architecture/plugin/rib-storage-design.md -- which routes an election ranks
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, a stale route is forwarded as another
// Related: rib_recovery.go -- recoveryEligibleLocked

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// TestElectionRanksRetainedRouteOfItsInstance asks for the routes of a client in a
// network instance, while the default instance holds another route for the prefix.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (i): the retained route of
// that instance is ranked, and no route of the other instance.
// PREVENTS: a client in one instance sent the route of another.
func TestElectionRanksRetainedRouteOfItsInstance(t *testing.T) {
	restarting, elsewhere := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
	raw := []byte{24, 198, 51, 100}
	red, _ := sourceLeaseTestRIB(t, true)
	recoveryTestCleanup(t, red)
	red.networkInstance = "red"
	recoveryReceived(t, red, restarting, 101, 701, raw, 100, 80, false, nil)
	red.peerUp[101], red.retainedPeers[101] = false, true
	other, _ := sourceLeaseTestRIB(t, true)
	recoveryTestCleanup(t, other)
	recoveryReceived(t, other, elsewhere, 102, 702, raw, 200, 81, false, nil)
	other.peerUp[102] = true
	rp := &ribPlugin{ribs: map[string]*RIBManager{"": other, "red": red}, defaultRIB: other}

	ask := func(instance string) []netip.Addr {
		t.Helper()
		outcomes, err := rp.recoveryRoutes(ribevents.RecoveryRequest{NetworkInstance: instance,
			Destination: netip.MustParseAddr("192.0.2.20"), DestinationOwner: 201, Family: family.IPv4Unicast,
			Keys: []ribevents.RecoveryKey{recoveryKey(raw)}})
		require.NoError(t, err)
		require.Len(t, outcomes, 1)
		return recoverySources(outcomes[0])
	}
	require.Equal(t, []netip.Addr{restarting}, ask("red"))
	require.Equal(t, []netip.Addr{elsewhere}, ask(""))
}

// TestRFC4724ElectionRanksRetainedRoute ranks the route of a source that is down
// beside a fresh one.
//
// RFC requirement: RFC4724-4.2-5 positive -- an election answers the level-1 stale route of a source that is down first when it has the higher LOCAL_PREF, and second when it has the lower one.
// RFC requirement: RFC9494-4.4-1 positive -- the same election answers that route after the fresh one at level 2, although it has the higher LOCAL_PREF.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (a), (e), (g) and (q)
// at the ranking: a retained route at stale level 1 is ranked by its attributes
// alone, one at level 2 comes after every fresh route, and a source with
// nothing retained is left out.
// PREVENTS: a client left without a prefix that Ze retains, or moved to a worse
// route while it holds a retained one.
func TestRFC4724ElectionRanksRetainedRoute(t *testing.T) {
	restarting, fresh := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
	raw := []byte{24, 198, 51, 100}
	rank := func(t *testing.T, retained bool, level string, restartingPref, freshPref byte) []netip.Addr {
		t.Helper()
		r, _ := sourceLeaseTestRIB(t, true)
		recoveryTestCleanup(t, r)
		recoveryReceived(t, r, restarting, 101, 701, raw, restartingPref, 80, false, nil)
		recoveryReceived(t, r, fresh, 102, 702, raw, freshPref, 81, false, nil)
		r.peerUp[101], r.peerUp[102] = false, true
		if retained {
			r.retainedPeers[101] = true
		}
		if level != "" {
			status, _, err := r.markStaleCommand([]string{restarting.String(), "60", level})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
		}
		outcomes, err := r.recoveryRoutes(ribevents.RecoveryRequest{Destination: netip.MustParseAddr("192.0.2.20"),
			DestinationOwner: 201, Family: family.IPv4Unicast, Keys: []ribevents.RecoveryKey{recoveryKey(raw)}})
		require.NoError(t, err)
		require.Len(t, outcomes, 1)
		return recoverySources(outcomes[0])
	}
	t.Run("better attributes in the Restart Time", func(t *testing.T) {
		require.Equal(t, []netip.Addr{restarting, fresh}, rank(t, true, "1", 200, 100))
	})
	t.Run("worse attributes in the Restart Time", func(t *testing.T) {
		require.Equal(t, []netip.Addr{fresh, restarting}, rank(t, true, "1", 100, 200))
	})
	t.Run("long-lived stale", func(t *testing.T) {
		require.Equal(t, []netip.Addr{fresh, restarting}, rank(t, true, "2", 200, 100))
	})
	t.Run("nothing retained", func(t *testing.T) {
		require.Equal(t, []netip.Addr{fresh}, rank(t, false, "", 200, 100))
	})
}
